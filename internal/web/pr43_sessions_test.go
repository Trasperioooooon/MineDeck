package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/mcp"
)

func TestPR43Audit_Verified_SessionDigestReload(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	pr43Web(t)
	const ip = "192.168.1.21"
	rec, token := sessions.Create(ip, "test-sentinel", false)
	path := sessionsFilePath()
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(original, []byte(token)) {
		t.Fatal("raw token on disk")
	}
	if s, ok := newSessionManager().Authenticate(token, ip); !ok || s.ID != rec.ID {
		t.Fatal("positive control failed to reload")
	}
	for _, name := range []string{"missing", "empty", "offline-change", "password-off"} {
		t.Run(name, func(t *testing.T) {
			var disk map[string]json.RawMessage
			if err := json.Unmarshal(original, &disk); err != nil {
				t.Fatal(err)
			}
			cfg := app.GetConfig()
			t.Cleanup(func() {
				if _, err := app.UpdateConfig(func(c *app.Config) error { *c = cfg; return nil }); err != nil {
					t.Error(err)
				}
			})
			switch name {
			case "missing":
				delete(disk, "passwordHashDigest")
			case "empty":
				disk["passwordHashDigest"] = json.RawMessage(`""`)
			default:
				if _, err := app.UpdateConfig(func(c *app.Config) error {
					c.AccessPasswordHash = "test-sentinel-changed"
					if name == "password-off" {
						c.AccessPasswordHash = ""
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			raw, err := json.Marshal(disk)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if _, ok := newSessionManager().Authenticate(token, ip); ok {
				t.Fatal("stale session accepted")
			}
			clean, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var saved sessionsDisk
			if err := json.Unmarshal(clean, &saved); err != nil || len(saved.Sessions) != 0 ||
				saved.PasswordHashDigest != digestPasswordHash(app.GetConfig().AccessPasswordHash) {
				t.Fatalf("stale records were not replaced: %v", err)
			}
		})
	}
}

func TestPR43Audit_Verified_PasswordChangeCleanup(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	h := pr43Web(t)
	check := func(want int) {
		t.Helper()
		sessions.mu.Lock()
		defer sessions.mu.Unlock()
		if sessions.webPwChanging != want {
			t.Fatalf("active password changes=%d, want %d", sessions.webPwChanging, want)
		}
	}
	// 请求在解析 JSON 阶段失败，必须执行 defer 且不能干扰另一位写入者。
	end := sessions.BeginWebPasswordChange()
	defer end()
	r := httptest.NewRequest("PUT", "http://127.0.0.1/api/config", strings.NewReader("{"))
	r.RemoteAddr = "127.0.0.1:30000"
	r.Header.Set("X-Token", getLocalToken())
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatalf("invalid config response=%d", w.Code)
	}
	check(1)
	// 普通不改密码的 PUT /api/config 不应增加改密过渡计数（N5）。
	rPlain := httptest.NewRequest("PUT", "http://127.0.0.1/api/config", strings.NewReader(`{"backupKeep":12}`))
	rPlain.RemoteAddr = "127.0.0.1:30000"
	rPlain.Header.Set("X-Token", getLocalToken())
	rPlain.Header.Set("Content-Type", "application/json")
	wPlain := httptest.NewRecorder()
	h.ServeHTTP(wPlain, rPlain)
	if wPlain.Code != 200 {
		t.Fatalf("non-password config response=%d", wPlain.Code)
	}
	check(1)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			finish := sessions.BeginWebPasswordChange()
			finish()
			finish()
		})
	}
	wg.Wait()
	check(1)
	// 确定性地让 CLI 重置落在这段时间内，验证其清理和最终的同步。
	const ip = "192.168.1.21"
	rec, tok := sessions.Create(ip, "test-sentinel", false)
	var cancelled atomic.Int32
	defer sessions.RegisterSSE(rec.ID, false, func() { cancelled.Add(1) })()
	hash, err := app.HashAccessPassword("Test-Sentinel!2026")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(map[string]string{"passwordHash": hash})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "http://localhost/_local/passwd", bytes.NewReader(payload))
	req = req.WithContext(mcp.WithLocalSocket(req.Context()))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Token", getLocalToken())
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	end()
	check(0)
	if out.Code != 200 || app.GetConfig().AccessPasswordHash != hash || cancelled.Load() != 1 {
		t.Fatalf("reset status=%d cancellations=%d", out.Code, cancelled.Load())
	}
	if _, ok := sessions.Authenticate(tok, ip); ok {
		t.Error("old session survived reset")
	}
	if _, ok := newSessionManager().Authenticate(tok, ip); ok {
		t.Error("old session survived reload")
	}
}

func TestPR43Audit_Verified_RemoteSwitchRevocation(t *testing.T) {
	pr43Web(t)
	rec, token := sessions.Create("192.168.1.21", "test-sentinel", false)
	var remote, local atomic.Int32
	defer sessions.RegisterSSE(rec.ID, false, func() { remote.Add(1) })()
	defer sessions.RegisterSSE("", true, func() { local.Add(1) })()
	for _, mode := range []string{app.ListenModeLocal, app.ListenModeLAN} {
		cfg, err := app.UpdateConfig(func(c *app.Config) error { c.ListenMode = mode; return nil })
		if err != nil {
			t.Fatal(err)
		}
		sessions.SyncConfig(cfg)
	}
	if _, ok := sessions.Authenticate(token, "192.168.1.21"); ok || remote.Load() != 1 || local.Load() != 0 {
		t.Fatalf("session=%t remote cancellations=%d local=%d", ok, remote.Load(), local.Load())
	}
}

func TestPR43Audit_Verified_LimiterCapacity(t *testing.T) {
	now := time.Unix(1900000000, 0)
	l := newLoginRateLimiter()
	l.nowFn = func() time.Time { return now }
	l.globalStrictTill = now.Add(time.Minute)
	// 严防窗口按子网计数，封禁记录是另一张表。这里全程不发登录请求。
	for i := 0; i < 4096; i++ {
		l.strictBuckets[fmt.Sprintf("test-%d", i)] = &bucketRateState{lastReq: now}
	}
	l.strictBuckets["test-0"].lastReq = now.Add(-strictSubnetWindow)
	ip := netip.MustParseAddr("192.0.2.10")
	for i := 0; i < 3; i++ {
		ok, retry, _ := l.CheckBeforeBcrypt(ip)
		if ok != (i < 2) || !ok && retry <= 0 {
			t.Fatalf("index=%d allowed=%t retry=%d", i, ok, retry)
		}
	}
	if len(l.strictBuckets) != 4096 || l.strictBuckets["test-0"] != nil {
		t.Fatalf("unexpected bucket eviction, count=%d", len(l.strictBuckets))
	}
	for i := 0; i < maxTrackedSources; i++ {
		key := fmt.Sprintf("test-%d", i)
		l.sources[key] = &sourceLimitState{key: key, lastSeen: now}
	}
	l.sources["test-0"].banUntil = now.Add(time.Hour)
	l.sources["test-0"].lastSeen = now.Add(-2 * time.Minute)
	l.sources["test-1"].lastSeen = now.Add(-time.Minute)
	l.mu.Lock()
	l.evictIfFullLocked(now)
	l.mu.Unlock()
	if l.sources["test-0"] == nil || l.sources["test-1"] != nil || len(l.sources) != maxTrackedSources-1 {
		t.Fatal("expected oldest unbanned source to be evicted first")
	}
}

func TestPR43Audit_Verified_LimiterConcurrency(t *testing.T) {
	l := newLoginRateLimiter()
	ip := netip.MustParseAddr("192.0.2.10")
	release, ok := l.AcquireSourceInflight(ip)
	if !ok {
		t.Fatal("first caller rejected")
	}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if r, ok := l.AcquireSourceInflight(ip); ok {
				r()
				t.Error("concurrent request for the same source admitted")
			}
		})
	}
	wg.Wait()
	release()
	if r, ok := l.AcquireSourceInflight(ip); ok {
		r()
	} else {
		t.Fatal("source slot not released")
	}
	var releases []func()
	for range loginMaxConcurrent() {
		r, ok := l.AcquireBcryptPool(t.Context(), ip)
		if !ok {
			t.Fatal("unexpected rejection below capacity")
		}
		releases = append(releases, r)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	l.beforeSelectHook = cancel
	if r, ok := l.AcquireBcryptPool(ctx, ip); ok {
		r()
		t.Fatal("unexpected grant beyond capacity")
	}
	for _, r := range releases {
		r()
		r()
	}
	if l.poolActive != 0 || len(l.bucketOrder) != 0 || len(l.bucketQueues) != 0 {
		t.Fatal("cancelled waiter or active slot left behind")
	}
}
