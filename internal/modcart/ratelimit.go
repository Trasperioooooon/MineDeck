package modcart

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---- Modrinth 的限流（#45）----
//
// 官方接口的额度持续恢复。Reset 是恢复全部额度所需的秒数，不必等到全部恢复才发下一条。
// 只在余量低时按每分钟的限额分散请求。镜像的限流策略未知，仍然按原有固定窗口排队。
// 真正收到 429 时遵守服务器的等待要求，超过调用方期限则及时返回。

// rateReserve 还剩几个时开始排队：同时在路上的请求最多 workers 个（closure.go），再留一个余量。
const rateReserve = workers + 2

// rateRetries 撞上 429 以后最多再等几回。
const rateRetries = 5

// rateMaxWait 一次最多等多久（Modrinth 的窗口是一分钟；头里给的更长时也按这个算，免得一个坏头让人干等）。
const rateMaxWait = 65 * time.Second

type hostRate struct {
	known        bool
	limit        int
	remaining    int           // 已扣除本机发出的请求
	resetAt      time.Time     // 按发出时间估算，用于排除迟到响应
	openAt       time.Time     // 按收到时间估算的完整恢复时间
	next         time.Time     // 低余量时，所有调用方共用的下一次发送时间
	interval     time.Duration // 只在官方接口按速率等待时非零
	blockedUntil time.Time     // 429 后允许重试的时刻，用来识别此前发出的迟到响应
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

// waitUntil 等到允许再次查询的时刻，ctx 先到期时不等、直接报 rateErr（取消的原样返回）。
// 按「等到哪一刻」而不是「等多久」：几个并发的请求一起等同一次重置时，谁先醒都不会把别人的等待拉长。
func (s *Service) waitUntil(ctx context.Context, until time.Time, limit int, pacing bool) error {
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
	// 按速率发出的请求相隔约 200 毫秒，逐次提示会淹没安装日志。
	if !pacing || d >= time.Second {
		notifyWait(ctx, d, reason)
	}
	if err := s.sleepUntil(ctx, until); err != nil {
		if ctx.Err() == context.Canceled {
			return ctx.Err()
		}
		return rateErr(d, reason)
	}
	return nil
}

// acquire 在锁内扣减额度或预约下一次发送，实际等待不持锁。
func (s *Service) acquire(ctx context.Context, host string) error {
	for {
		g := s.gate
		g.mu.Lock()
		h := g.hosts[host]
		now := s.now()
		if h == nil || !h.known || !now.Before(h.openAt) || h.remaining > rateReserve {
			if h != nil && h.known && now.Before(h.openAt) {
				h.remaining--
			}
			g.mu.Unlock()
			return nil
		}
		until, limit, pacing := h.openAt, h.limit, h.interval > 0
		if pacing {
			if h.next.IsZero() {
				h.next = now.Add(time.Duration(rateReserve+1-h.remaining) * h.interval)
			}
			if !now.Before(h.next) {
				h.next = now.Add(h.interval)
				g.mu.Unlock()
				return nil
			}
			if h.next.Before(until) {
				until = h.next
			}
		}
		if until.Sub(now) > rateMaxWait {
			until = now.Add(rateMaxWait)
		}
		g.mu.Unlock()
		if err := s.waitUntil(ctx, until, limit, pacing); err != nil {
			return err
		}
	}
}

// 普通响应必须同时有余量和重置秒数。网关返回的 503 也可能带 Retry-After，
// 它不表示配额已刷新，只有 429 才能单独采用该字段。
func rateHeaders(hdr http.Header, limited bool) (remaining int, wait time.Duration, ok bool) {
	remaining, err := strconv.Atoi(hdr.Get("X-Ratelimit-Remaining"))
	if !limited && (err != nil || remaining < 0) {
		return 0, 0, false
	}
	reset, err := strconv.Atoi(hdr.Get("X-Ratelimit-Reset"))
	if limited && (err != nil || reset < 0) {
		reset, err = strconv.Atoi(hdr.Get("Retry-After"))
	}
	if err != nil || reset < 0 {
		return 0, 0, false
	}
	return remaining, time.Duration(min(reset, int(rateMaxWait/time.Second))) * time.Second, true
}

// observe 收到响应头时更新余量，返回 429 时该等多久（头里没写返回 0）。
// 用接收时刻计算等待，避免把请求到达上游前的耗时算进重置倒计时。
func (s *Service) observe(host string, hdr http.Header, code int, sentAt time.Time) time.Duration {
	limited := code == http.StatusTooManyRequests
	remaining, wait, ok := rateHeaders(hdr, limited)
	if !ok {
		return 0
	}
	limit, err := strconv.Atoi(hdr.Get("X-Ratelimit-Limit"))
	if err != nil || limit < 0 {
		limit = 0
	}
	official := strings.EqualFold(strings.TrimSuffix(host, ":443"), "api.modrinth.com")
	var interval time.Duration
	if official && limit > rateReserve {
		interval = time.Minute / time.Duration(limit)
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
	resetAt, openAt := sentAt.Add(wait), now.Add(wait)
	switch {
	case limited:
		return h.throttle(now, wait, limit, interval, hdr.Get("Retry-After"), official)
	case now.Before(h.blockedUntil) || official && sentAt.Before(h.blockedUntil):
		// 重试已经开始时，限流前发出的请求仍有可能刚收到成功响应。
		return 0
	case !resetAt.After(now):
		// 它说的那个窗口按发出时刻算已经结束：不拿它拦后面的请求，真没重置会回 429
	case !h.known || !now.Before(h.openAt) || resetAt.Sub(h.resetAt) > time.Second:
		*h = hostRate{known: true, limit: limit, remaining: remaining, resetAt: resetAt, openAt: openAt,
			interval: interval, blockedUntil: h.blockedUntil}
	case h.resetAt.Sub(resetAt) > time.Second:
		// 上一个窗口发出去的，这一个窗口才回来
	default:
		h.remaining = min(h.remaining, remaining)
	}
	return 0
}

// 官方接口的 Reset 是全部恢复所需的秒数，截去小数。另留一秒补足舍入误差，
// 再等出在途请求的余量。明确给出 Retry-After 时优先使用它。其他主机沿用窗口等待。
func (h *hostRate) throttle(now time.Time, wait time.Duration, limit int, interval time.Duration, retryAfter string, official bool) time.Duration {
	// Retry-After 只决定首次重试。到时若额度还未完全恢复，其他调用方仍需按间隔发送。
	until := now.Add(max(time.Second, wait))
	next := hostRate{known: true, limit: limit, interval: interval, openAt: until}
	if seconds, err := strconv.Atoi(retryAfter); official && err == nil && seconds >= 0 {
		until = now.Add(time.Duration(max(1, min(seconds, int(rateMaxWait/time.Second)))) * time.Second)
	} else if interval > 0 && wait >= time.Minute-time.Second {
		// 秒数向下取整，59 也可能表示接近完整的一分钟。
		partial := wait + time.Second - time.Minute + time.Duration(rateReserve+1)*interval
		until = now.Add(max(time.Second, partial))
	} else if !official && h.remaining == 0 && h.openAt.After(until) {
		until = h.openAt
	}
	if h.blockedUntil.After(until) {
		until = h.blockedUntil
	}
	if next.openAt.Before(until) {
		next.openAt = until
	}
	next.resetAt = next.openAt
	next.next, next.blockedUntil = until, until
	*h = next
	return until.Sub(now)
}
