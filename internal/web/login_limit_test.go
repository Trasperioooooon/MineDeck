package web

import (
	"context"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// 登录请求体有上限：没登录的人发一个很大的 JSON，不会被整份读进来（v3.1.0 正式版前检查 B-1）。
func TestLoginBodyLimit(t *testing.T) {
	e := newFullEnv(t)
	big := `{"pad":"` + strings.Repeat("x", 64<<10) + `","password":"x"}`
	e.call(t, "POST", "/api/login", big, http.StatusRequestEntityTooLarge, fromLAN, noToken)
	e.call(t, "POST", "/api/login", `{"password":"`+lanPass+`"}`, 200, fromLAN, noToken)
}

// 同一个来源同时只校验一个登录：第一个还在校验（猜错要等 0.7 秒）时，第二个直接回 429；
// 别的来源不受影响；第一个结束以后，同一个来源又能登录（B-1）。
func TestLoginOneAtATimePerSource(t *testing.T) {
	e := newFullEnv(t)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		e.call(t, "POST", "/api/login", `{"password":"wrong"}`, 401, fromLAN, noToken)
	}()
	time.Sleep(200 * time.Millisecond) // 让第一个先进到校验里
	e.call(t, "POST", "/api/login", `{"password":"wrong"}`, http.StatusTooManyRequests, fromLAN, noToken)
	other := func(r *http.Request) { r.RemoteAddr = "192.168.1.99:52001" }
	e.call(t, "POST", "/api/login", `{"password":"`+lanPass+`"}`, 200, other, noToken)
	wg.Wait()
	e.call(t, "POST", "/api/login", `{"password":"`+lanPass+`"}`, 200, fromLAN, noToken)
}

// 全部来源加起来同时最多校验 loginMaxConcurrent() 个：测试真实入口 AcquireBcryptPool + AcquireSourceInflight 及 strictBuckets 容量上限。
func TestLoginGlobalLimit(t *testing.T) {
	lim := newLoginRateLimiter()
	lim.poolWaitMax = 20 * time.Millisecond
	capN := loginMaxConcurrent()
	var releases []func()
	for i := 0; i < capN; i++ {
		ip := netip.MustParseAddr("192.168.7." + strconv.Itoa(i+1))
		rel, ok := lim.AcquireBcryptPool(context.Background(), ip)
		if !ok {
			t.Fatalf("第 %d 个来源应能占到名额", i+1)
		}
		releases = append(releases, rel)
	}
	extraIP := netip.MustParseAddr("192.168.7.200")
	if _, ok := lim.AcquireBcryptPool(context.Background(), extraIP); ok {
		t.Fatal("名额满了还能立即占到")
	}
	for _, rel := range releases {
		rel()
	}
	if rel, ok := lim.AcquireBcryptPool(context.Background(), extraIP); !ok {
		t.Fatal("放掉以后应能再占")
	} else {
		rel()
	}

	// 同源 inflight 单名额校验
	sRel, ok := lim.AcquireSourceInflight(extraIP)
	if !ok {
		t.Fatal("AcquireSourceInflight first call should succeed")
	}
	if _, ok2 := lim.AcquireSourceInflight(extraIP); ok2 {
		t.Fatal("AcquireSourceInflight must reject concurrent same-source call")
	}
	sRel()
	if sRel2, ok3 := lim.AcquireSourceInflight(extraIP); !ok3 {
		t.Fatal("AcquireSourceInflight after release should succeed")
	} else {
		sRel2()
	}

	// strictBuckets 容量上限验证
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	lim.nowFn = func() time.Time { return now }
	lim.mu.Lock()
	lim.globalStrictTill = now.Add(time.Hour)
	lim.mu.Unlock()
	for i := 0; i < maxStrictBuckets+128; i++ {
		ip := netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i & 0xff), 1})
		_, _, _ = lim.CheckBeforeBcrypt(ip)
		now = now.Add(time.Millisecond)
	}
	lim.mu.Lock()
	gotBuckets := len(lim.strictBuckets)
	lim.mu.Unlock()
	if gotBuckets > maxStrictBuckets {
		t.Fatalf("strictBuckets len=%d exceeded cap %d", gotBuckets, maxStrictBuckets)
	}
}
