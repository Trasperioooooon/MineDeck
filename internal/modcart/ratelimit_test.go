package modcart

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"minedeck/internal/dl"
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

func TestOfficialLowQuotaRecoversGradually(t *testing.T) {
	clock := newFakeClock()
	s := New(t.TempDir(), "")
	useClock(s, clock)
	const host = "api.modrinth.com"
	h := http.Header{"X-Ratelimit-Limit": {"300"}, "X-Ratelimit-Remaining": {"1"}, "X-Ratelimit-Reset": {"59"}}
	start := clock.now()
	s.observe(host, h, http.StatusOK, start)
	for i := 0; i < 4; i++ {
		if err := s.acquire(t.Context(), host); err != nil {
			t.Fatal(err)
		}
	}
	elapsed := clock.now().Sub(start)
	if elapsed < 4*time.Second/5 || elapsed > 3*time.Second {
		t.Errorf("低余量时应按补充速度逐个发请求，实际 %v", elapsed)
	}
	s.observe("mirror.example", h, http.StatusOK, clock.now())
	start = clock.now()
	if err := s.acquire(t.Context(), "mirror.example"); err != nil || clock.now().Sub(start) != 59*time.Second {
		t.Fatalf("不能假定镜像站使用相同的限流方式：%v", err)
	}
}

func TestOfficialRetryAfterOverridesPacing(t *testing.T) {
	clock := newFakeClock()
	s := New(t.TempDir(), "")
	useClock(s, clock)
	const host = "api.modrinth.com"
	low := http.Header{"X-Ratelimit-Limit": {"300"}, "X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"60"}}
	start := clock.now()
	s.observe(host, low, http.StatusOK, start)
	h := low.Clone()
	h.Set("Retry-After", "4")
	s.observe(host, h, http.StatusTooManyRequests, start)
	// 收到之前发出的成功响应，仍应遵守明确的等待要求。
	s.observe(host, low, http.StatusOK, start.Add(-time.Second))
	if err := s.acquire(t.Context(), host); err != nil || clock.now().Sub(start) != 4*time.Second {
		t.Fatalf("429 应以 Retry-After 为准：%v，等待 %v", err, clock.now().Sub(start))
	}
}

func TestOfficial429FullRecoveryIsNotNextRequest(t *testing.T) {
	clock := newFakeClock()
	s := New(t.TempDir(), "")
	useClock(s, clock)
	const host = "api.modrinth.com"
	start := clock.now()
	h := http.Header{"X-Ratelimit-Limit": {"300"}, "X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"60"}}
	wait := s.observe(host, h, http.StatusTooManyRequests, start)
	if err := s.acquire(t.Context(), host); err != nil {
		t.Fatal(err)
	}
	if elapsed := clock.now().Sub(start); elapsed != wait || elapsed < time.Second || elapsed > 4*time.Second {
		t.Errorf("应等待恢复部分额度，实际 %v", elapsed)
	}
	before := clock.now()
	if err := s.acquire(t.Context(), host); err != nil || clock.now().Sub(before) < 200*time.Millisecond {
		t.Error("恢复后需要错开发送")
	}
}

func TestOfficialPaceAfterMissingProject(t *testing.T) {
	clock := newFakeClock()
	s := New(t.TempDir(), "")
	useClock(s, clock)
	const host = "api.modrinth.com"
	start := clock.now()
	h := http.Header{"X-Ratelimit-Limit": {"300"}, "X-Ratelimit-Remaining": {"8"}, "X-Ratelimit-Reset": {"58"}}
	s.observe(host, h, http.StatusNotFound, start)
	notices := 0
	ctx := WithWaitNotice(t.Context(), func(time.Duration, string) { notices++ })
	for range 6 {
		if err := s.acquire(ctx, host); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := clock.now().Sub(start); elapsed != 1200*time.Millisecond || notices != 0 {
		t.Fatalf("缺少项目仍应按速率排队，短等待不反复写入日志，实际 %v，通知 %d 次", elapsed, notices)
	}
}

// 清单并行补齐前置时，多个工作协程共用同一个发送时刻，不能同时消耗刚恢复的一份额度。
func TestOfficialLowQuotaSharesSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const host = "api.modrinth.com"
		s := New(t.TempDir(), "")
		start := time.Now()
		s.observe(host, http.Header{"X-Ratelimit-Limit": {"300"}, "X-Ratelimit-Remaining": {"1"}, "X-Ratelimit-Reset": {"59"}}, http.StatusOK, start)
		var used atomic.Int32
		done := make(chan error, workers)
		for range workers {
			go func() {
				for range 5 {
					if err := s.acquire(t.Context(), host); err != nil {
						done <- err
						return
					}
					// 按每 200 毫秒恢复一次查询额度上报余量，距完全恢复的时间向下取整。
					remaining := min(300, 1+int(time.Since(start)/(200*time.Millisecond))) - int(used.Add(1))
					if remaining < 0 {
						t.Errorf("透支请求额度：%d", remaining)
					}
					hdr := http.Header{"X-Ratelimit-Limit": {"300"}, "X-Ratelimit-Remaining": {strconv.Itoa(remaining)}, "X-Ratelimit-Reset": {strconv.Itoa((300 - remaining) / 5)}}
					s.observe(host, hdr, http.StatusOK, time.Now())
				}
				done <- nil
			}()
		}
		for range workers {
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
		t.Logf("并行查询耗时 %v", time.Since(start))
		if elapsed := time.Since(start); elapsed < workers*time.Second || elapsed > workers*time.Second+4*time.Second {
			t.Errorf("300 次/分钟时 %d 次并发查询应按恢复速度发送，实际用时 %v", 5*workers, elapsed)
		}
	})
}

// 429 上的 Reset 是恢复全部额度的时长，截去小数后可能只剩 59 秒。
// 下一次请求能在调用方的期限内发出时，不应直接报告等待超时。
func TestOfficial429RoundedResetWithinDeadline(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		old := dl.Client
		defer func() { dl.Client = old }()
		var requests int
		dl.Client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			requests++
			status := http.StatusOK
			h := make(http.Header)
			if requests == 1 {
				status = http.StatusTooManyRequests
				h = http.Header{"X-Ratelimit-Limit": {"300"}, "X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"59"}}
			}
			return &http.Response{StatusCode: status, Header: h, Request: r, Body: io.NopCloser(strings.NewReader("{}"))}, nil
		})}
		ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
		defer cancel()
		start := time.Now()
		err := New(dir, "").doJSON(ctx, http.MethodGet, "https://api.modrinth.com/v2/version/test", nil, &struct{}{})
		if elapsed := time.Since(start); err != nil || requests != 2 || elapsed < time.Second || elapsed > 4*time.Second {
			t.Fatalf("59 秒的完整恢复时间不应阻止部分恢复后的重试：请求 %d 次，耗时 %v，错误 %v", requests, elapsed, err)
		}
	})
}

// 等到 Retry-After 时只放行第一项。其余请求共享同一个恢复速度。
func TestOfficialRetryAfterStaggersWaiters(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		const host = "api.modrinth.com"
		s := New(dir, "")
		start := time.Now()
		h := http.Header{"X-Ratelimit-Limit": {"300"}, "X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {"60"}, "Retry-After": {"4"}}
		s.observe(host, h, http.StatusTooManyRequests, start)
		sent := make(chan time.Duration, workers)
		for range workers {
			go func() {
				if err := s.acquire(t.Context(), host); err != nil {
					t.Error(err)
				}
				sent <- time.Since(start)
			}()
		}
		for i := range workers {
			if elapsed, want := <-sent, 4*time.Second+time.Duration(i)*200*time.Millisecond; elapsed != want {
				t.Errorf("请求 %d 于 %v 发出，应为 %v", i+1, elapsed, want)
			}
		}
	})
}

func TestOfficialRetryAfterIgnoresLateSuccess(t *testing.T) {
	const host = "api.modrinth.com"
	// 短窗口还可以分辨迟到的成功响应：按其旧头部计算的恢复时间可能更晚。
	for _, reset := range []string{"6", "60"} {
		t.Run(reset, func(t *testing.T) {
			clock := newFakeClock()
			s := New(t.TempDir(), "")
			useClock(s, clock)
			start := clock.now()
			h := http.Header{"X-Ratelimit-Limit": {"300"}, "X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {reset}, "Retry-After": {"4"}}
			s.observe(host, h, http.StatusTooManyRequests, start)
			if err := s.acquire(t.Context(), host); err != nil {
				t.Fatal(err)
			}
			old := http.Header{"X-Ratelimit-Limit": {"300"}, "X-Ratelimit-Remaining": {"20"}, "X-Ratelimit-Reset": {"56"}}
			s.observe(host, old, http.StatusOK, start.Add(-time.Millisecond))
			if err := s.acquire(t.Context(), host); err != nil || clock.now().Sub(start) != 4200*time.Millisecond {
				t.Fatalf("迟到响应不应放开等待中的请求：%v，%v", clock.now().Sub(start), err)
			}
		})
	}
}
