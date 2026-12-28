package modcart

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRateResetAfterSlowRequest(t *testing.T) {
	clock := newFakeClock()
	s := New(t.TempDir(), "")
	useClock(s, clock)
	const host = "example.test"
	sent := clock.now()
	clock.advance(12 * time.Second)
	headers := http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"15"}, "X-Ratelimit-Limit": {"42"}}
	s.observe(host, headers, http.StatusOK, sent)
	ctx, cancel := context.WithDeadline(t.Context(), clock.now().Add(5*time.Second))
	defer cancel()
	if err := s.acquire(ctx, host); err == nil || !strings.Contains(err.Error(), "42 次") || !strings.Contains(err.Error(), "15 秒") {
		t.Fatalf("应从收到响应时计算重置时间，并采用实际额度：%v", err)
	}
	start := clock.now()
	var message string
	waiting := WithWaitNotice(t.Context(), func(_ time.Duration, reason string) { message = reason })
	if err := s.acquire(waiting, host); err != nil || clock.now().Sub(start) != 15*time.Second || !strings.Contains(message, "42 次") {
		t.Fatalf("没有等待完整窗口：%v %v", clock.now().Sub(start), err)
	}
}

func TestRateResetRetryAfter(t *testing.T) {
	clock := newFakeClock()
	s := New(t.TempDir(), "")
	useClock(s, clock)
	sent := clock.now()
	clock.advance(time.Minute)
	s.observe("example.test", http.Header{"Retry-After": {"10"}}, http.StatusTooManyRequests, sent)
	ctx, cancel := context.WithDeadline(t.Context(), clock.now().Add(time.Second))
	defer cancel()
	if err := s.acquire(ctx, "example.test"); err == nil || !strings.Contains(err.Error(), "10 秒") || strings.Contains(err.Error(), "300") {
		t.Fatalf("只有 Retry-After 时不能臆测额度：%v", err)
	}
}

func TestLateRateResponseKeepsWindow(t *testing.T) {
	clock := newFakeClock()
	s := New(t.TempDir(), "")
	useClock(s, clock)
	const host = "example.test"
	earlier := clock.now()
	clock.advance(20 * time.Second)
	s.observe(host, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"30"}}, http.StatusOK, clock.now())
	s.observe(host, http.Header{"X-Ratelimit-Remaining": {"100"}, "X-Ratelimit-Reset": {"35"}}, http.StatusOK, earlier)
	start := clock.now()
	if err := s.acquire(t.Context(), host); err != nil || clock.now().Sub(start) != 30*time.Second {
		t.Fatalf("迟到的响应不应改变已确定的重置时刻：%v %v", clock.now().Sub(start), err)
	}
}

func TestRateIgnoresPreviousWindow(t *testing.T) {
	clock := newFakeClock()
	s := New(t.TempDir(), "")
	useClock(s, clock)
	const host = "example.test"
	sent := clock.now()
	headers := http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"60"}}
	s.observe(host, headers, http.StatusOK, sent)
	clock.advance(time.Minute)
	for _, fresh := range []bool{false, true} {
		if fresh {
			s.observe(host, http.Header{"X-Ratelimit-Remaining": {"80"}, "X-Ratelimit-Reset": {"60"}}, http.StatusOK, clock.now())
		}
		s.observe(host, headers, http.StatusOK, sent)
		start := clock.now()
		if err := s.acquire(t.Context(), host); err != nil || !clock.now().Equal(start) {
			t.Fatalf("上一窗口的响应不应重复触发等待：%v %v", clock.now().Sub(start), err)
		}
	}
}

func TestRateFasterResponseStillExhaustsWindow(t *testing.T) {
	clock := newFakeClock()
	s := New(t.TempDir(), "")
	useClock(s, clock)
	const host = "example.test"
	sent := clock.now()
	clock.advance(5 * time.Second)
	s.observe(host, http.Header{"X-Ratelimit-Remaining": {"20"}, "X-Ratelimit-Reset": {"30"}}, http.StatusOK, sent)
	s.observe(host, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"25"}}, http.StatusOK, clock.now())
	start := clock.now()
	if err := s.acquire(t.Context(), host); err != nil || clock.now().Sub(start) != 30*time.Second {
		t.Fatalf("同一窗口的快响应报告耗尽时必须等待：%v %v", err, clock.now().Sub(start))
	}
}

func TestRateEarlyNewWindowIgnoresLateOldWindow(t *testing.T) {
	clock := newFakeClock()
	s := New(t.TempDir(), "")
	useClock(s, clock)
	const host = "example.test"
	sent := clock.now()
	clock.advance(5 * time.Second)
	s.observe(host, http.Header{"X-Ratelimit-Remaining": {"20"}, "X-Ratelimit-Reset": {"30"}}, http.StatusOK, sent)
	clock.advance(26 * time.Second)
	s.observe(host, http.Header{"X-Ratelimit-Remaining": {"90"}, "X-Ratelimit-Reset": {"59"}}, http.StatusOK, clock.now())
	s.observe(host, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"30"}}, http.StatusOK, sent)
	start := clock.now()
	if err := s.acquire(t.Context(), host); err != nil || !clock.now().Equal(start) {
		t.Fatalf("应以新窗口为准：%v %v", err, clock.now().Sub(start))
	}
}

func TestRateRoundedResetDoesNotChargeNextWindow(t *testing.T) {
	for _, tc := range []struct {
		name   string
		prior  bool
		offset time.Duration
	}{
		{"恰好在估计的重置时刻发出", true, 0},
		{"截断后提前放行", true, 250 * time.Millisecond},
		{"第一批请求跨窗口返回", false, 250 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := newFakeClock()
			s := New(t.TempDir(), "")
			useClock(s, clock)
			const host = "example.test"
			if tc.prior {
				s.observe(host, http.Header{"X-Ratelimit-Remaining": {"8"}, "X-Ratelimit-Reset": {"5"}}, http.StatusOK, clock.now())
			}
			clock.advance(5*time.Second + tc.offset)
			oldSent := clock.now()
			// 请求在旧窗口最后不足一秒时发出，重置秒数为 0，响应晚于新窗口的请求。
			clock.advance(900 * time.Millisecond)
			s.observe(host, http.Header{"X-Ratelimit-Remaining": {"299"}, "X-Ratelimit-Reset": {"59"}}, http.StatusOK, clock.now())
			s.observe(host, http.Header{"X-Ratelimit-Remaining": {"7"}, "X-Ratelimit-Reset": {"0"}}, http.StatusOK, oldSent)
			start := clock.now()
			ctx, cancel := context.WithDeadline(t.Context(), start.Add(30*time.Second))
			defer cancel()
			if err := s.acquire(ctx, host); err != nil || !clock.now().Equal(start) {
				t.Fatalf("旧响应耗尽了新窗口的余量：%v，等待 %v", err, clock.now().Sub(start))
			}
		})
	}
}

func TestIncompleteRateHeadersLeaveWindowIntact(t *testing.T) {
	for _, hdr := range []http.Header{
		{"Retry-After": {"60"}},
		{"X-Ratelimit-Remaining": {"0"}, "Retry-After": {"60"}},
		{"X-Ratelimit-Remaining": {"-1"}, "X-Ratelimit-Reset": {"60"}},
		{"X-Ratelimit-Reset": {"60"}},
	} {
		clock := newFakeClock()
		s := New(t.TempDir(), "")
		useClock(s, clock)
		const host = "example.test"
		s.observe(host, http.Header{"X-Ratelimit-Remaining": {"20"}, "X-Ratelimit-Reset": {"10"}}, http.StatusOK, clock.now())
		s.observe(host, hdr, http.StatusServiceUnavailable, clock.now())
		s.observe(host, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"10"}}, http.StatusOK, clock.now())
		start := clock.now()
		if err := s.acquire(t.Context(), host); err != nil || clock.now().Sub(start) != 10*time.Second {
			t.Errorf("无效响应头 %v 破坏当前窗口：%v，等待 %v", hdr, err, clock.now().Sub(start))
		}
	}
}

func TestRateWindowAllowsOneSecondRounding(t *testing.T) {
	clock := newFakeClock()
	s := New(t.TempDir(), "")
	useClock(s, clock)
	const host = "example.test"
	sent := clock.now()
	clock.advance(5 * time.Second)
	s.observe(host, http.Header{"X-Ratelimit-Remaining": {"30"}, "X-Ratelimit-Reset": {"30"}}, http.StatusOK, sent)
	// 第二次回程更快，两个推算范围只差一秒。要接受新的余量，但仍按首次响应计算放行时间。
	s.observe(host, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"24"}}, http.StatusOK, clock.now())
	start := clock.now()
	if err := s.acquire(t.Context(), host); err != nil || clock.now().Sub(start) != 30*time.Second {
		t.Fatalf("同一窗口的整秒误差不应漏掉耗尽通知：%v，等待 %v", err, clock.now().Sub(start))
	}
}
