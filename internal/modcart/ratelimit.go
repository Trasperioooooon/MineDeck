package modcart

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// ---- Modrinth 的限流（#45）----
//
// Modrinth 每个 IP 每分钟给 300 个请求，响应头里写着：X-Ratelimit-Limit（300）、X-Ratelimit-Remaining（这一分钟还剩几个）、
// X-Ratelimit-Reset（还有几秒到下一分钟）。待装清单放到 200 项以后，一次没有缓存的前置检查就要三百多个请求，超过一分钟的额度，
// 原来撞上 429 等 1.5 秒再试一次就报错，人看到的是「Modrinth 暂时不可用」。现在：
//   - 每个响应都记下这个主机这一分钟还剩几个、几秒后重置；还剩的不多于 rateReserve 个（同时在路上的请求可能还会用掉几个）时，
//     新请求等到重置再发；发出去之前先在本地减一，几个并发的请求不会一起冲过线；
//   - 还是撞上 429 时，按 X-Ratelimit-Reset（没有就看 Retry-After）等到重置再试，最多 rateRetries 次；
//   - 要等的时间超过调用方给的时限时不干等，直接报告额度和等待时间（rateErr）；
//   - 要等的时候告诉调用方（WithWaitNotice：安装任务在日志里写一句），界面上的前置检查只是慢一些。
// 响应头里没有这几项的主机（比如镜像站不给）不排队，撞上 429 时照旧等一会儿再试一次。

// rateReserve 还剩几个时就停下来等重置：同时在路上的请求最多 workers 个（closure.go），再留一个余量。
const rateReserve = workers + 2

// rateRetries 撞上 429 以后最多再等几回。
const rateRetries = 5

// rateMaxWait 一次最多等多久（Modrinth 的窗口是一分钟；头里给的更长时也按这个算，免得一个坏头让人干等）。
const rateMaxWait = 65 * time.Second

type hostRate struct {
	known     bool      // 收到过带限流头的响应
	limit     int       // 当前窗口的请求上限，响应未给出时为 0
	remaining int       // 这一分钟还剩几个（本地发出去时先减一）
	previous  time.Time // 上一个已结束窗口的截止时刻，用于排除迟到的响应
	resetAt   time.Time // 什么时候重置
}

type rateGate struct {
	mu    sync.Mutex
	hosts map[string]*hostRate
}

func newRateGate() *rateGate { return &rateGate{hosts: map[string]*hostRate{}} }

type waitNoticeKey struct{}

// WithWaitNotice 因为限流要等的时候调 fn（等多久、额度说明）。安装任务用它在日志里写一句，免得人以为卡住了。
func WithWaitNotice(ctx context.Context, fn func(time.Duration, string)) context.Context {
	return context.WithValue(ctx, waitNoticeKey{}, fn)
}

func notifyWait(ctx context.Context, d time.Duration, reason string) {
	if fn, ok := ctx.Value(waitNoticeKey{}).(func(time.Duration, string)); ok && fn != nil {
		fn(d, reason)
	}
}

// rateErr 要等的时间超过了调用方给的时限。
func rateErr(d time.Duration, reason string) error {
	return errorf(502, "%s，这次要查的太多，还要等 %d 秒；稍后再试", reason, int(d.Seconds()+0.999))
}

// waitUntil 等到 until（限流重置的那一刻），ctx 先到期时不等、直接报 rateErr（取消的原样返回）。
// 按「等到哪一刻」而不是「等多久」：几个并发的请求一起等同一次重置时，谁先醒都不会把别人的等待拉长。
func (s *Service) waitUntil(ctx context.Context, until time.Time, limit int) error {
	if ctx.Err() == context.Canceled {
		return ctx.Err()
	}
	d := until.Sub(s.now())
	if d <= 0 {
		return nil
	}
	reason := "Modrinth 限制了请求次数"
	if limit > 0 {
		reason = "Modrinth 每分钟最多查 " + strconv.Itoa(limit) + " 次"
	}
	if dl, ok := ctx.Deadline(); ok && until.After(dl) {
		return rateErr(d, reason)
	}
	notifyWait(ctx, d, reason)
	if err := s.sleepUntil(ctx, until); err != nil {
		if ctx.Err() == context.Canceled {
			return ctx.Err()
		}
		return rateErr(d, reason)
	}
	return nil
}

// acquire 发请求之前：这个主机这一分钟快用完了就等到重置；能发就在本地先减一。
func (s *Service) acquire(ctx context.Context, host string) error {
	for {
		g := s.gate
		g.mu.Lock()
		h := g.hosts[host]
		now := s.now()
		if h == nil || !h.known || !now.Before(h.resetAt) || h.remaining > rateReserve {
			if h != nil && h.known && now.Before(h.resetAt) {
				h.remaining--
			}
			g.mu.Unlock()
			return nil
		}
		until, limit := h.resetAt, h.limit
		if until.Sub(now) > rateMaxWait {
			until = now.Add(rateMaxWait)
		}
		g.mu.Unlock()
		if err := s.waitUntil(ctx, until, limit); err != nil {
			return err
		}
	}
}

// observe 收到响应以后按限流头更新这个主机的状态（sentAt 是请求发出去的时刻）。返回 429 时该等多久（头里没写返回 0）。
// 用收到响应头的时刻计算等待，避免把请求到达上游前的耗时算进重置倒计时。
// 仅判断是不是新窗口时用发出时刻估算最早重置时间，迟到的旧响应不能把剩余额度调高。
func (s *Service) observe(host string, hdr http.Header, code int, sentAt time.Time) time.Duration {
	limit, errL := strconv.Atoi(hdr.Get("X-Ratelimit-Limit"))
	if errL != nil || limit < 0 {
		limit = 0
	}
	remaining, errR := strconv.Atoi(hdr.Get("X-Ratelimit-Remaining"))
	reset, errS := strconv.Atoi(hdr.Get("X-Ratelimit-Reset"))
	wait := time.Duration(0)
	if errS == nil && reset >= 0 {
		wait = time.Duration(min(reset, int(rateMaxWait/time.Second))) * time.Second
	} else if ra, err := strconv.Atoi(hdr.Get("Retry-After")); err == nil && ra >= 0 {
		wait = time.Duration(min(ra, int(rateMaxWait/time.Second))) * time.Second
	}
	if code == http.StatusTooManyRequests && wait == 0 && errS != nil && hdr.Get("Retry-After") == "" {
		return 0 // 没说等多久：照旧短等一下再试一次（doJSON）
	}
	g := s.gate
	g.mu.Lock()
	defer g.mu.Unlock()
	h := g.hosts[host]
	if h == nil {
		h = &hostRate{}
		g.hosts[host] = h
	}
	now := s.now()
	resetAt := now.Add(wait)
	if h.known && !now.Before(h.resetAt) {
		h.previous = h.resetAt
	}
	// 跨窗口返回的普通响应不能让已经等过的请求再等一次。明确的 429 仍按本次提示等待。
	if code != http.StatusTooManyRequests && sentAt.Before(h.previous) && sentAt.Add(wait).Sub(h.previous) <= time.Second {
		return 0
	}
	switch {
	case code == http.StatusTooManyRequests:
		if wait == 0 {
			resetAt = now.Add(time.Second)
		}
		if h.known && h.remaining == 0 && h.resetAt.After(resetAt) {
			resetAt = h.resetAt
		}
		h.known, h.remaining, h.resetAt, h.limit = true, 0, resetAt, limit
		return resetAt.Sub(now)
	case errR != nil || errS != nil || reset < 0:
		return 0
	case !h.known || !now.Before(h.resetAt) || sentAt.Add(wait).Sub(h.resetAt) > time.Second:
		// 第一次见、上一分钟已经过去、或者头里的重置时间明显更晚（新的一分钟）：以头为准
		h.known, h.remaining, h.resetAt, h.limit = true, remaining, resetAt, limit
	case h.resetAt.Sub(resetAt) > time.Second:
		// 上一分钟发出去的、这一分钟才回来：它说的「还剩几个」是上一分钟的，不管
	default:
		// 同一分钟里：几个并发的响应回来的先后不定，取小的（本地发出去时已经先减过）
		h.remaining = min(h.remaining, remaining)
		if resetAt.After(h.resetAt) {
			h.resetAt = resetAt
		}
		if limit > 0 {
			h.limit = limit
		}
	}
	return 0
}
