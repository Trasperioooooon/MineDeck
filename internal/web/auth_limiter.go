package web

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"math"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	loginMaxConcurrent  = 8
	loginPoolWaitMax    = 2 * time.Second
	maxTrackedSources   = 10000
	failWindow          = 15 * time.Minute
	banDuration15m      = 15 * time.Minute
	banDuration2h       = 2 * time.Hour
	banUpgradeWindow    = 24 * time.Hour
	banSummaryInterval  = 5 * time.Minute
	globalStrictWindow  = 5 * time.Minute
	globalStrictTrigger = 40
	globalStrictDur     = 5 * time.Minute
	strictSubnetWindow  = 10 * time.Second
	strictSubnetMaxReqs = 2
	strictBanDuration   = 30 * time.Minute
	knownGoodMaxAge     = 30 * 24 * time.Hour
)

type sourceLimitState struct {
	key              string
	rawIP            string
	bucket           string
	failTimes        []time.Time
	consecutiveFails int
	cooldownUntil    time.Time
	banUntil         time.Time
	ban15mHistory    []time.Time
	suppressedCount  int
	lastSummaryAt    time.Time
	lastSeen         time.Time
}

type bucketRateState struct {
	reqs []time.Time
}

type loginPoolWaiter struct {
	bucket string
	ch     chan struct{}
}

type loginRateLimiter struct {
	mu               sync.Mutex
	nowFn            func() time.Time
	sources          map[string]*sourceLimitState
	strictBuckets    map[string]*bucketRateState
	knownGoodSubnets map[string]time.Time
	globalFails      []time.Time
	globalStrictTill time.Time

	poolActive  int
	busySources map[string]bool
	waiters     []*loginPoolWaiter
	rrCursor    int
}

var loginLimiter = newLoginRateLimiter()

func newLoginRateLimiter() *loginRateLimiter {
	return &loginRateLimiter{
		nowFn:            time.Now,
		sources:          make(map[string]*sourceLimitState),
		strictBuckets:    make(map[string]*bucketRateState),
		knownGoodSubnets: make(map[string]time.Time),
		busySources:      make(map[string]bool),
	}
}

func (l *loginRateLimiter) now() time.Time {
	if l.nowFn != nil {
		return l.nowFn()
	}
	return time.Now()
}

func resetLoginLimiterForTest() {
	loginLimiter.mu.Lock()
	loginLimiter.sources = make(map[string]*sourceLimitState)
	loginLimiter.strictBuckets = make(map[string]*bucketRateState)
	loginLimiter.knownGoodSubnets = make(map[string]time.Time)
	loginLimiter.globalFails = nil
	loginLimiter.globalStrictTill = time.Time{}
	loginLimiter.poolActive = 0
	loginLimiter.busySources = make(map[string]bool)
	loginLimiter.waiters = nil
	loginLimiter.mu.Unlock()
}

// NormalizeSourceKey IPv4 按 /32，IPv6 按 /64 前缀归一化。
func NormalizeSourceKey(addr netip.Addr) string {
	if !addr.IsValid() {
		return "unknown"
	}
	a := addr.Unmap()
	if a.Is4() {
		return a.String()
	}
	return netip.PrefixFrom(a, 64).Masked().String()
}

// NormalizeSubnetBucket IPv4 按 /24，IPv6 按 /48 前缀分组。
func NormalizeSubnetBucket(addr netip.Addr) string {
	if !addr.IsValid() {
		return "unknown"
	}
	a := addr.Unmap()
	if a.Is4() {
		return netip.PrefixFrom(a, 24).Masked().String()
	}
	return netip.PrefixFrom(a, 48).Masked().String()
}

func (l *loginRateLimiter) isKnownGoodLocked(bucket string, now time.Time) bool {
	ts, ok := l.knownGoodSubnets[bucket]
	if !ok {
		return false
	}
	if now.Sub(ts) > knownGoodMaxAge {
		delete(l.knownGoodSubnets, bucket)
		return false
	}
	return true
}

func (l *loginRateLimiter) flushSuppressedLocked(st *sourceLimitState, now time.Time, force bool) {
	if st == nil || st.suppressedCount == 0 {
		return
	}
	if !force && now.Sub(st.lastSummaryAt) < banSummaryInterval {
		return
	}
	count := st.suppressedCount
	st.suppressedCount = 0
	st.lastSummaryAt = now
	ip := st.rawIP
	if ip == "" {
		ip = st.key
	}
	// 解锁外写审计，避免慢 I/O 持锁（用 goroutine 异步落盘在单测中会竞态；这里拷贝数据并短暂释放也可，但 auditMu 很快；注意不要死锁，这里不调用回 limiter）。
	appendAuthAudit(AuthAuditEvent{
		TS:     now.UTC(),
		Event:  "ban_suppressed_summary",
		IP:     ip,
		Device: "限流聚合",
		Detail: itoaCountSummary(count),
	})
}

func itoaCountSummary(n int) string {
	return "该地址在封禁期内又被拦截 " + intString(n) + " 次"
}

func intString(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func (l *loginRateLimiter) evictIfFullLocked(now time.Time) {
	if len(l.sources) < maxTrackedSources {
		return
	}
	var victimUnbanned *sourceLimitState
	var victimAny *sourceLimitState
	for _, st := range l.sources {
		if !st.banUntil.After(now) {
			if victimUnbanned == nil || st.lastSeen.Before(victimUnbanned.lastSeen) {
				victimUnbanned = st
			}
		}
		if victimAny == nil || st.lastSeen.Before(victimAny.lastSeen) {
			victimAny = st
		}
	}
	victim := victimUnbanned
	if victim == nil {
		victim = victimAny
	}
	if victim != nil {
		delete(l.sources, victim.key)
	}
}

// CheckBeforeBcrypt 在进入 bcrypt 池前先查限流、冷却、封禁与严防分桶。
func (l *loginRateLimiter) CheckBeforeBcrypt(addr netip.Addr) (allowed bool, retryAfter int, msg string) {
	now := l.now()
	srcKey := NormalizeSourceKey(addr)
	bucket := NormalizeSubnetBucket(addr)

	l.mu.Lock()
	defer l.mu.Unlock()

	if st := l.sources[srcKey]; st != nil {
		st.lastSeen = now
		if st.banUntil.After(now) {
			st.suppressedCount++
			l.flushSuppressedLocked(st, now, false)
			sec := int(math.Ceil(st.banUntil.Sub(now).Seconds()))
			if sec < 1 {
				sec = 1
			}
			return false, sec, "登录尝试失败次数过多，该来源已被临时限制"
		}
		if st.suppressedCount > 0 {
			l.flushSuppressedLocked(st, now, true)
		}
		if st.cooldownUntil.After(now) {
			sec := int(math.Ceil(st.cooldownUntil.Sub(now).Seconds()))
			if sec < 1 {
				sec = 1
			}
			return false, sec, "登录尝试过于频繁，请稍后再试"
		}
	}

	if l.globalStrictTill.After(now) && !l.isKnownGoodLocked(bucket, now) {
		bst := l.strictBuckets[bucket]
		if bst == nil {
			bst = &bucketRateState{}
			l.strictBuckets[bucket] = bst
		}
		cutoff := now.Add(-strictSubnetWindow)
		kept := bst.reqs[:0]
		for _, t := range bst.reqs {
			if t.After(cutoff) {
				kept = append(kept, t)
			}
		}
		bst.reqs = kept
		if len(bst.reqs) >= strictSubnetMaxReqs {
			sec := int(math.Ceil(bst.reqs[0].Add(strictSubnetWindow).Sub(now).Seconds()))
			if sec < 1 {
				sec = 1
			}
			return false, sec, "当前处于全局严防期，该网段请求过于频繁，请稍后再试"
		}
		bst.reqs = append(bst.reqs, now)
	}
	return true, 0, ""
}

// acquireLogin 兼容旧测试与并发名额探测：同一来源不重复占用，总并发上限 loginMaxConcurrent。
func acquireLogin(r *http.Request) (release func(), ok bool) {
	addr, valid := parseRemoteIP(r.RemoteAddr)
	src := NormalizeSourceKey(addr)
	if !valid {
		src = strings.TrimSpace(r.RemoteAddr)
	}
	loginLimiter.mu.Lock()
	defer loginLimiter.mu.Unlock()
	if loginLimiter.busySources[src] || loginLimiter.poolActive >= loginMaxConcurrent {
		return nil, false
	}
	loginLimiter.busySources[src] = true
	loginLimiter.poolActive++
	return func() {
		loginLimiter.mu.Lock()
		delete(loginLimiter.busySources, src)
		loginLimiter.poolActive--
		loginLimiter.wakeNextLocked()
		loginLimiter.mu.Unlock()
	}, true
}

func (l *loginRateLimiter) wakeNextLocked() {
	if l.poolActive >= loginMaxConcurrent || len(l.waiters) == 0 {
		return
	}
	// 轮转按网段分桶公平唤醒不同网段等待者
	n := len(l.waiters)
	if l.rrCursor >= n {
		l.rrCursor = 0
	}
	w := l.waiters[l.rrCursor]
	l.waiters = append(l.waiters[:l.rrCursor], l.waiters[l.rrCursor+1:]...)
	if len(l.waiters) > 0 {
		l.rrCursor = l.rrCursor % len(l.waiters)
	} else {
		l.rrCursor = 0
	}
	close(w.ch)
}

func (l *loginRateLimiter) AcquireSourceInflight(addr netip.Addr) (release func(), ok bool) {
	src := NormalizeSourceKey(addr)
	l.mu.Lock()
	if l.busySources[src] {
		l.mu.Unlock()
		return nil, false
	}
	l.busySources[src] = true
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		delete(l.busySources, src)
		l.mu.Unlock()
	}, true
}

// AcquireBcryptPool 按来源网段分桶公平排队获取 bcrypt 槽位（最长等 2 秒）。
func (l *loginRateLimiter) AcquireBcryptPool(ctx context.Context, addr netip.Addr) (release func(), ok bool) {
	bucket := NormalizeSubnetBucket(addr)

	l.mu.Lock()
	if l.poolActive < loginMaxConcurrent && len(l.waiters) == 0 {
		l.poolActive++
		l.mu.Unlock()
		return func() { l.releasePool() }, true
	}
	w := &loginPoolWaiter{bucket: bucket, ch: make(chan struct{})}
	l.waiters = append(l.waiters, w)
	l.mu.Unlock()

	timer := time.NewTimer(loginPoolWaitMax)
	defer timer.Stop()
	select {
	case <-w.ch:
		l.mu.Lock()
		if l.poolActive < loginMaxConcurrent {
			l.poolActive++
			l.mu.Unlock()
			return func() { l.releasePool() }, true
		}
		l.mu.Unlock()
		return nil, false
	case <-timer.C:
	case <-ctx.Done():
	}

	l.mu.Lock()
	for i, item := range l.waiters {
		if item == w {
			l.waiters = append(l.waiters[:i], l.waiters[i+1:]...)
			break
		}
	}
	l.mu.Unlock()
	return nil, false
}

func (l *loginRateLimiter) releasePool() {
	l.mu.Lock()
	l.poolActive--
	l.wakeNextLocked()
	l.mu.Unlock()
}

// RecordFailure 记录一次登录密码验证失败并返回本次应补齐的随机抖动时长、是否新触发封禁与 Retry-After。
func (l *loginRateLimiter) RecordFailure(addr netip.Addr, ua string) (jitterTarget time.Duration, banned bool, retryAfter int) {
	now := l.now()
	srcKey := NormalizeSourceKey(addr)
	bucket := NormalizeSubnetBucket(addr)
	rawIP := addr.Unmap().String()
	if !addr.IsValid() {
		rawIP = "unknown"
	}

	l.mu.Lock()
	st := l.sources[srcKey]
	if st == nil {
		l.evictIfFullLocked(now)
		st = &sourceLimitState{key: srcKey, bucket: bucket}
		l.sources[srcKey] = st
	}
	st.rawIP = rawIP
	st.lastSeen = now

	// 15 分钟滑动窗口失败数
	cutFail := now.Add(-failWindow)
	kept := st.failTimes[:0]
	for _, t := range st.failTimes {
		if t.After(cutFail) {
			kept = append(kept, t)
		}
	}
	kept = append(kept, now)
	st.failTimes = kept
	st.consecutiveFails++
	nFails := len(st.failTimes)

	// 全局 5 分钟 40 次失败阈值触发严防模式
	gCut := now.Add(-globalStrictWindow)
	gKept := l.globalFails[:0]
	for _, t := range l.globalFails {
		if t.After(gCut) {
			gKept = append(gKept, t)
		}
	}
	gKept = append(gKept, now)
	l.globalFails = gKept
	if len(l.globalFails) >= globalStrictTrigger {
		l.globalStrictTill = now.Add(globalStrictDur)
	}

	strict := l.globalStrictTill.After(now) && !l.isKnownGoodLocked(bucket, now)
	switch {
	case strict && st.consecutiveFails >= 2:
		st.banUntil = now.Add(strictBanDuration)
		st.lastSummaryAt = now
		banned = true
		retryAfter = int(strictBanDuration.Seconds())
	case nFails >= 5:
		// 24 小时内累计 3 次 15 分钟封禁 -> 升封 2 小时
		cut24 := now.Add(-banUpgradeWindow)
		bh := st.ban15mHistory[:0]
		for _, t := range st.ban15mHistory {
			if t.After(cut24) {
				bh = append(bh, t)
			}
		}
		bh = append(bh, now)
		st.ban15mHistory = bh
		dur := banDuration15m
		if len(bh) >= 3 {
			dur = banDuration2h
		}
		st.banUntil = now.Add(dur)
		st.failTimes = nil // 重置窗口以便解封后重新累计
		st.lastSummaryAt = now
		banned = true
		retryAfter = int(dur.Seconds())
	case nFails == 4:
		st.cooldownUntil = now.Add(15 * time.Second)
		retryAfter = 15
	case nFails == 3:
		st.cooldownUntil = now.Add(5 * time.Second)
		retryAfter = 5
	default:
		jitterTarget = randomJitter(500*time.Millisecond, 800*time.Millisecond)
	}
	l.mu.Unlock()

	if banned {
		appendAuthAudit(AuthAuditEvent{
			TS:     now.UTC(),
			Event:  "ban_triggered",
			IP:     rawIP,
			Device: deviceFromUA(ua),
			Detail: "触发临时封禁（" + intString(retryAfter/60) + " 分钟）",
		})
	} else {
		appendAuthAudit(AuthAuditEvent{
			TS:     now.UTC(),
			Event:  "login_failed",
			IP:     rawIP,
			Device: deviceFromUA(ua),
		})
	}
	return jitterTarget, banned, retryAfter
}

// RecordSuccess 清零该来源失败计数，并记录熟客网段。
func (l *loginRateLimiter) RecordSuccess(addr netip.Addr) {
	now := l.now()
	srcKey := NormalizeSourceKey(addr)
	bucket := NormalizeSubnetBucket(addr)

	l.mu.Lock()
	if st := l.sources[srcKey]; st != nil {
		if st.suppressedCount > 0 {
			l.flushSuppressedLocked(st, now, true)
		}
		delete(l.sources, srcKey)
	}
	if bucket != "unknown" {
		l.knownGoodSubnets[bucket] = now
	}
	l.mu.Unlock()
}

// Unban 清除指定 IP（或 "all" / 空串清除全部）的限流与封禁记录，返回清除条目数。
func (l *loginRateLimiter) Unban(target string) int {
	now := l.now()
	t := strings.TrimSpace(target)
	l.mu.Lock()
	defer l.mu.Unlock()

	if t == "" || strings.EqualFold(t, "all") {
		n := len(l.sources)
		for _, st := range l.sources {
			l.flushSuppressedLocked(st, now, true)
		}
		l.sources = make(map[string]*sourceLimitState)
		l.strictBuckets = make(map[string]*bucketRateState)
		l.globalFails = nil
		l.globalStrictTill = time.Time{}
		return n
	}

	var keys []string
	if a, err := netip.ParseAddr(strings.Trim(t, "[]")); err == nil {
		keys = append(keys, NormalizeSourceKey(a))
		delete(l.strictBuckets, NormalizeSubnetBucket(a))
	} else if p, err := netip.ParsePrefix(t); err == nil {
		keys = append(keys, p.Masked().String())
		delete(l.strictBuckets, p.Masked().String())
	} else {
		keys = append(keys, t)
	}

	removed := 0
	for _, k := range keys {
		if st := l.sources[k]; st != nil {
			l.flushSuppressedLocked(st, now, true)
			delete(l.sources, k)
			removed++
		}
	}
	return removed
}

func randomJitter(minDur, maxDur time.Duration) time.Duration {
	span := maxDur - minDur
	if span <= 0 {
		return minDur
	}
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return minDur + span/2
	}
	v := binary.LittleEndian.Uint64(buf[:])
	return minDur + time.Duration(v%uint64(span+1))
}
