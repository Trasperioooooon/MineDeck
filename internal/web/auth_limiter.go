package web

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"math"
	"net/netip"
	"runtime"
	"strings"
	"sync"
	"time"

	"minedeck/internal/msg"
)

const (
	loginPoolWaitMax    = 2 * time.Second
	maxTrackedSources   = 10000
	maxStrictBuckets    = 4096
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
	reqs    []time.Time
	lastReq time.Time
}

type loginPoolWaiter struct {
	bucket  string
	ch      chan struct{}
	granted bool
}

type loginRateLimiter struct {
	mu               sync.Mutex
	nowFn            func() time.Time
	sources          map[string]*sourceLimitState
	strictBuckets    map[string]*bucketRateState
	knownGoodSubnets map[string]time.Time
	globalFails      []time.Time
	globalStrictTill time.Time

	poolActive       int
	poolWaitMax      time.Duration
	beforeSelectHook func() // 仅测试注入：在入队后、select 前触发，用于确定性复现并发唤醒与取消竞态
	busySources      map[string]bool
	bucketQueues     map[string][]*loginPoolWaiter
	bucketOrder      []string
}

var loginLimiter = newLoginRateLimiter()

func newLoginRateLimiter() *loginRateLimiter {
	return &loginRateLimiter{
		nowFn:            time.Now,
		sources:          make(map[string]*sourceLimitState),
		strictBuckets:    make(map[string]*bucketRateState),
		knownGoodSubnets: make(map[string]time.Time),
		poolWaitMax:      loginPoolWaitMax,
		busySources:      make(map[string]bool),
		bucketQueues:     make(map[string][]*loginPoolWaiter),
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
	loginLimiter.poolWaitMax = loginPoolWaitMax
	loginLimiter.busySources = make(map[string]bool)
	loginLimiter.bucketQueues = make(map[string][]*loginPoolWaiter)
	loginLimiter.bucketOrder = nil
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
func (l *loginRateLimiter) CheckBeforeBcrypt(addr netip.Addr) (allowed bool, retryAfter int, err error) {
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
			return false, sec, msg.Errorf("login.limits.tooMany", nil, "登录尝试失败次数过多，该来源已被临时限制")
		}
		if st.suppressedCount > 0 {
			l.flushSuppressedLocked(st, now, true)
		}
		if st.cooldownUntil.After(now) {
			sec := int(math.Ceil(st.cooldownUntil.Sub(now).Seconds()))
			if sec < 1 {
				sec = 1
			}
			return false, sec, msg.Errorf("login.limits.busy", nil, "登录尝试过于频繁，请稍后再试")
		}
	}

	if l.globalStrictTill.After(now) && !l.isKnownGoodLocked(bucket, now) {
		cutoff := now.Add(-strictSubnetWindow)
		bst := l.strictBuckets[bucket]
		if bst == nil {
			if len(l.strictBuckets) >= maxStrictBuckets {
				for k, b := range l.strictBuckets {
					if !b.lastReq.After(cutoff) {
						delete(l.strictBuckets, k)
					}
				}
				if len(l.strictBuckets) >= maxStrictBuckets {
					var oldestKey string
					var oldestTime time.Time
					for k, b := range l.strictBuckets {
						if oldestKey == "" || b.lastReq.Before(oldestTime) {
							oldestKey = k
							oldestTime = b.lastReq
						}
					}
					if oldestKey != "" {
						delete(l.strictBuckets, oldestKey)
					}
				}
			}
			bst = &bucketRateState{}
			l.strictBuckets[bucket] = bst
		}
		kept := bst.reqs[:0]
		for _, t := range bst.reqs {
			if t.After(cutoff) {
				kept = append(kept, t)
			}
		}
		bst.reqs = kept
		bst.lastReq = now
		if len(bst.reqs) >= strictSubnetMaxReqs {
			sec := int(math.Ceil(bst.reqs[0].Add(strictSubnetWindow).Sub(now).Seconds()))
			if sec < 1 {
				sec = 1
			}
			return false, sec, msg.Errorf("login.limits.temporarilyLocked", nil, "当前处于全局严防期，该网段请求过于频繁，请稍后再试")
		}
		bst.reqs = append(bst.reqs, now)
	}
	return true, 0, nil
}

func loginMaxConcurrent() int {
	return min(8, max(2, runtime.NumCPU()))
}

func (l *loginRateLimiter) enqueueWaiterLocked(w *loginPoolWaiter) {
	if l.bucketQueues == nil {
		l.bucketQueues = make(map[string][]*loginPoolWaiter)
	}
	if len(l.bucketQueues[w.bucket]) == 0 {
		l.bucketOrder = append(l.bucketOrder, w.bucket)
	}
	l.bucketQueues[w.bucket] = append(l.bucketQueues[w.bucket], w)
}

func (l *loginRateLimiter) removeWaiterLocked(w *loginPoolWaiter) bool {
	q := l.bucketQueues[w.bucket]
	for i, item := range q {
		if item == w {
			q = append(q[:i], q[i+1:]...)
			if len(q) == 0 {
				delete(l.bucketQueues, w.bucket)
				for j, b := range l.bucketOrder {
					if b == w.bucket {
						l.bucketOrder = append(l.bucketOrder[:j], l.bucketOrder[j+1:]...)
						break
					}
				}
			} else {
				l.bucketQueues[w.bucket] = q
			}
			return true
		}
	}
	return false
}

// popNextWaiterLocked 优先唤醒 30 天内曾成功登录过的熟客网段，其次在不同来源网段（/24 或 /48）间公平轮转。
func (l *loginRateLimiter) popNextWaiterLocked(now time.Time) *loginPoolWaiter {
	if len(l.bucketOrder) == 0 {
		return nil
	}
	chosenIdx := -1
	for i, b := range l.bucketOrder {
		if len(l.bucketQueues[b]) > 0 && l.isKnownGoodLocked(b, now) {
			chosenIdx = i
			break
		}
	}
	if chosenIdx < 0 {
		for i, b := range l.bucketOrder {
			if len(l.bucketQueues[b]) > 0 {
				chosenIdx = i
				break
			}
		}
	}
	if chosenIdx < 0 {
		l.bucketOrder = nil
		return nil
	}
	b := l.bucketOrder[chosenIdx]
	q := l.bucketQueues[b]
	w := q[0]
	q = q[1:]
	l.bucketOrder = append(l.bucketOrder[:chosenIdx], l.bucketOrder[chosenIdx+1:]...)
	if len(q) > 0 {
		l.bucketQueues[b] = q
		l.bucketOrder = append(l.bucketOrder, b)
	} else {
		delete(l.bucketQueues, b)
	}
	return w
}

func (l *loginRateLimiter) releasePoolLocked() {
	if w := l.popNextWaiterLocked(l.now()); w != nil {
		// 直接移交并发槽所有权给下一个等待者（poolActive 不减不增），消除丢唤醒与抢槽竞态
		w.granted = true
		close(w.ch)
		return
	}
	if l.poolActive > 0 {
		l.poolActive--
	}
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

// AcquireBcryptPool 按来源网段分桶公平排队（30 天熟客网段优先）获取 bcrypt 槽位（最长等 2 秒）。
func (l *loginRateLimiter) AcquireBcryptPool(ctx context.Context, addr netip.Addr) (release func(), ok bool) {
	if ctx.Err() != nil {
		return nil, false
	}
	bucket := NormalizeSubnetBucket(addr)

	l.mu.Lock()
	if l.poolActive < loginMaxConcurrent() && len(l.bucketOrder) == 0 {
		l.poolActive++
		l.mu.Unlock()
		var once sync.Once
		return func() { once.Do(l.releasePool) }, true
	}
	waitMax := l.poolWaitMax
	if waitMax <= 0 {
		waitMax = loginPoolWaitMax
	}
	w := &loginPoolWaiter{bucket: bucket, ch: make(chan struct{})}
	l.enqueueWaiterLocked(w)
	hook := l.beforeSelectHook
	l.mu.Unlock()

	if hook != nil {
		hook()
	}

	timer := time.NewTimer(waitMax)
	defer timer.Stop()
	select {
	case <-w.ch:
		var once sync.Once
		return func() { once.Do(l.releasePool) }, true
	case <-timer.C:
	case <-ctx.Done():
	}

	l.mu.Lock()
	if w.granted {
		// 竞态兜底：w 已被唤醒移交槽位却同时命中超时/取消，必须立即将槽位转交给下一个等待者或归还池
		l.releasePoolLocked()
		l.mu.Unlock()
		return nil, false
	}
	l.removeWaiterLocked(w)
	l.mu.Unlock()
	return nil, false
}

func (l *loginRateLimiter) releasePool() {
	l.mu.Lock()
	l.releasePoolLocked()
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
		jitterTarget = randomJitter(500*time.Millisecond, 800*time.Millisecond)
	case nFails == 3:
		st.cooldownUntil = now.Add(5 * time.Second)
		retryAfter = 5
		jitterTarget = randomJitter(500*time.Millisecond, 800*time.Millisecond)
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

	if a, err := netip.ParseAddr(strings.Trim(t, "[]")); err == nil {
		k := NormalizeSourceKey(a)
		delete(l.strictBuckets, NormalizeSubnetBucket(a))
		if st := l.sources[k]; st != nil {
			l.flushSuppressedLocked(st, now, true)
			delete(l.sources, k)
			return 1
		}
		return 0
	}
	if p, err := netip.ParsePrefix(t); err == nil {
		if p.Addr().Is4In6() && p.Bits() >= 96 {
			p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
		}
		p = p.Masked()
		removed := 0
		for k, st := range l.sources {
			if sourceKeyMatchesPrefix(k, p) {
				l.flushSuppressedLocked(st, now, true)
				delete(l.sources, k)
				removed++
			}
		}
		for bk := range l.strictBuckets {
			if bk == p.String() {
				delete(l.strictBuckets, bk)
				continue
			}
			if bp, perr := netip.ParsePrefix(bk); perr == nil && p.Overlaps(bp) {
				delete(l.strictBuckets, bk)
			}
		}
		return removed
	}

	if st := l.sources[t]; st != nil {
		l.flushSuppressedLocked(st, now, true)
		delete(l.sources, t)
		return 1
	}
	return 0
}

func sourceKeyMatchesPrefix(k string, p netip.Prefix) bool {
	if a, err := netip.ParseAddr(k); err == nil {
		return p.Contains(a.Unmap())
	}
	if kp, err := netip.ParsePrefix(k); err == nil {
		return p.Overlaps(kp)
	}
	return k == p.String()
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
