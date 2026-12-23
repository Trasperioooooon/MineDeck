package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/mcp"
	"minedeck/internal/transfer"
)

func pr43Web(t *testing.T) http.Handler {
	t.Helper()
	return pr43WebEnv(t).h
}

func pr43WebEnv(t *testing.T) *secEnv {
	t.Helper()
	e := newSecurityEnv(t)
	if _, err := LoadOrCreateLocalToken(); err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode, c.AccessPasswordHash = app.ListenModeLAN, "test-sentinel"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestPR43Audit_Verified_TCPRoutes(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	h := pr43Web(t)
	for _, tc := range []struct {
		method, path string
		token        bool
		want         int
	}{
		{"GET", "/", false, 200},
		{"GET", "/api/auth/probe", false, 200},
		{"GET", "/api/app", false, 401},
		{"GET", "/api/instances", false, 401},
		{"GET", "/bg/wall.png", false, 401},
		{"GET", "/api/transfer/download/test-sentinel", false, 401},
		{"POST", "/api/transfer/upload", false, 401},
		{"GET", "/mcp", false, 405},
		{"POST", "/mcp", true, 403},
		{"POST", "/_local/config", false, 403},
		{"POST", "/_local/config", true, 403},
		{"POST", "/_local/passwd", true, 403},
		{"POST", "/_local/tls-regen", true, 403},
		{"POST", "/_local/token-reset", true, 403},
		{"POST", "/_local/auth-unban", true, 403},
		{"GET", "/api/auth/me", true, 200},
	} {
		r := httptest.NewRequest(tc.method, "http://127.0.0.1:27333"+tc.path, nil)
		r.RemoteAddr = "127.0.0.1:30000"
		if tc.token {
			r.Header.Set("X-Token", getLocalToken())
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s token=%t: got %d, want %d", tc.method, tc.path, tc.token, w.Code, tc.want)
		}
	}
}

func TestPR43Audit_Verified_DownloadTaskScope(t *testing.T) {
	e := pr43WebEnv(t)
	dir := transfer.RemoteDownloadsDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const ip = "192.168.1.21"
	_, tok := sessions.Create(ip, "test-sentinel", false)
	for _, tc := range []struct {
		kind, file string
		linux      bool
		want       int
	}{
		{"transfer-out", filepath.Join(dir, "sentinel.mdpack"), true, 200},
		{"transfer-out", filepath.Join(dir, "sentinel.mdpack"), false, 403},
		{"transfer-out", filepath.Join(dir, "sentinel.txt"), true, 403},
		{"transfer-out", filepath.Join(app.Base, "sentinel.mdpack"), true, 403},
		{"other", filepath.Join(dir, "sentinel.mdpack"), true, 400},
	} {
		if err := os.WriteFile(tc.file, []byte("test-sentinel"), 0600); err != nil {
			t.Fatal(err)
		}
		task, _ := e.mgr.Tasks.New("test-sentinel", nil)
		task.SetKind(tc.kind)
		task.Finish(tc.file)
		r := httptest.NewRequest("GET", "http://192.168.1.10/api/transfer/download/"+task.ID(), nil)
		r.RemoteAddr = ip + ":30000"
		r.AddCookie(&http.Cookie{Name: sessionCookieHTTP, Value: tok})
		w := httptest.NewRecorder()
		restore := app.SetLinuxHeadlessForTest(tc.linux)
		e.h.ServeHTTP(w, r)
		restore()
		if w.Code != tc.want || (w.Body.String() == "test-sentinel") != (tc.want == 200) {
			t.Errorf("kind=%s linux=%t got=%d want=%d", tc.kind, tc.linux, w.Code, tc.want)
		}
		if tc.want == 200 && (w.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;")) {
			t.Error("missing download response headers")
		}
	}
}

// 回归测试（D4/D5）：/_local/config 与 /_local/tls-regen 独立拦截越界端口。
func TestPR43Audit_Regression_LocalConfigPortRange(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	h := pr43Web(t)
	before := app.GetConfig()
	for _, tc := range []struct {
		name, path, body string
	}{
		{"localPort-high", "/_local/config", `{"localPort":65536}`},
		{"localPort-zero", "/_local/config", `{"localPort":0}`},
		{"addAllowedHosts-port-high", "/_local/config", `{"addAllowedHosts":["panel.example.test"],"port":65536}`},
		{"addAllowedHosts-port-neg", "/_local/config", `{"addAllowedHosts":["panel.example.test"],"port":-1}`},
		{"tlsRegen-port-high", "/_local/tls-regen", `{"force":true,"hosts":["panel.example.test"],"port":65536}`},
		{"tlsRegen-port-neg", "/_local/tls-regen", `{"force":true,"hosts":["panel.example.test"],"port":-1}`},
	} {
		req := httptest.NewRequest("POST", "http://localhost"+tc.path, strings.NewReader(tc.body))
		req = req.WithContext(mcp.WithLocalSocket(req.Context()))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Token", getLocalToken())
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		after := app.GetConfig()
		if rec.Code != 400 || after.LocalPort != before.LocalPort || len(after.AllowedHosts) != len(before.AllowedHosts) || after.HasTLS() != before.HasTLS() {
			t.Errorf("%s: expected 400 and unchanged config, got status=%d stored=%d effective=%d hosts=%v", tc.name, rec.Code, after.LocalPort, after.EffectiveLocalPort(), after.AllowedHosts)
		}
	}
}

func TestPR43Audit_Verified_MediaAndTokenRotation(t *testing.T) {
	h := pr43Web(t)
	tok := getLocalToken()
	if reread, err := LoadOrCreateLocalToken(); err != nil || reread != tok {
		t.Fatalf("token re-load failed: %v", err)
	}
	const base = "http://127.0.0.1:27333"
	r := httptest.NewRequest("GET", base+"/api/auth/me", nil)
	r.RemoteAddr = "127.0.0.1:30000"
	r.Header.Set("X-Token", tok)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var media *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "amh_local_media_27333" {
			media = c
		}
	}
	if w.Code != 200 || media == nil || !media.HttpOnly || media.SameSite != http.SameSiteLaxMode {
		t.Fatal("missing local media cookie or attributes")
	}
	allowed := func(method, target string, local bool) bool {
		req := httptest.NewRequest(method, target, nil)
		req.AddCookie(media)
		return isLocalMediaStream(req, local)
	}
	if !allowed("GET", base+"/bg/wall.png", true) || !allowed("HEAD", base+"/bg/wall.png", true) ||
		allowed("GET", base+"/api/app", true) || allowed("POST", base+"/bg/wall.png", true) ||
		allowed("GET", "http://127.0.0.1:27334/bg/wall.png", true) || allowed("GET", base+"/bg/wall.png", false) {
		t.Fatal("media route, method, port or locality mismatch")
	}
	if _, err := ResetLocalToken(); err != nil {
		t.Fatal(err)
	}
	if allowed("GET", base+"/bg/wall.png", true) {
		t.Error("media cookie remained valid after token rotation")
	}
}

func TestPR43Audit_Verified_ProxyIdentity(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	r := httptest.NewRequest("POST", "http://127.0.0.1:27333/mcp", nil)
	r.RemoteAddr = "[::ffff:127.0.0.1]:30000"
	for _, mode := range []string{app.ListenModeLocal, app.ListenModeLAN, app.ListenModePublic} {
		info, _, err := ResolveClientIP(r, app.Config{}, mode, false, false)
		if err != nil || !info.DirectLocal || info.FromTrustedProxy || !info.ClientIP.Is4() {
			t.Fatalf("mapped direct peer: mode=%s info=%+v err=%v", mode, info, err)
		}
		for _, header := range []string{"X-Forwarded-For", "X-Forwarded-Proto", "X-Forwarded-Host", "Forwarded", "X-Real-IP", "Via", "CF-Connecting-IP"} {
			q := r.Clone(r.Context())
			q.Header.Set(header, "test-sentinel")
			info, status, err := ResolveClientIP(q, app.Config{}, mode, false, false)
			if err == nil || status != http.StatusForbidden || info.DirectLocal || info.FromTrustedProxy {
				t.Errorf("mode=%s header=%s status=%d err=%v", mode, header, status, err)
			}
		}
	}
	cfg := app.Config{TrustedProxies: []string{"127.0.0.1", "192.0.2.10"}}
	local, _, err := ResolveClientIP(r, cfg, app.ListenModePublic, true, false)
	if err != nil || !local.DirectLocal || local.FromTrustedProxy || local.OnProxyMain {
		t.Fatalf("dedicated listener: info=%+v err=%v", local, err)
	}
	r.Header.Add("X-Forwarded-For", "192.0.2.30")
	r.Header.Add("X-Forwarded-For", "192.0.2.10")
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("X-Forwarded-Host", "panel.example.test")
	info, _, err := ResolveClientIP(r, cfg, app.ListenModePublic, false, false)
	if err != nil || !info.FromTrustedProxy || !info.OnProxyMain || info.DirectLocal || !info.IsHTTPS ||
		info.ClientIP.String() != "192.0.2.30" || EffectiveHostForOrigin(r, info) != "panel.example.test" {
		t.Fatalf("single-protocol proxy: info=%+v err=%v", info, err)
	}
	r.Header.Set("X-Forwarded-Proto", "http")
	if _, code, err := ResolveClientIP(r, cfg, app.ListenModePublic, false, false); err == nil || code != 403 {
		t.Errorf("public plain HTTP: status=%d err=%v", code, err)
	}
}

func TestPR43Audit_Verified_HostAndDNSCache(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	prevLookup, prevIf := lookupLANHostIPs, interfaceAddrsFn
	t.Cleanup(func() {
		lookupLANHostIPs, interfaceAddrsFn = prevLookup, prevIf
		resetLocalInterfaceIPsCacheForTest()
	})
	resetLocalInterfaceIPsCacheForTest()
	interfaceAddrsFn = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPAddr{IP: net.ParseIP("192.168.1.10")}, &net.IPAddr{IP: net.ParseIP("fd00::10")}}, nil
	}
	calls := 0
	lookupLANHostIPs = func(context.Context, string) ([]netip.Addr, error) {
		calls++
		last := "fd00::10"
		if calls > 1 {
			last = "fd00::11"
		}
		return []netip.Addr{netip.MustParseAddr("192.168.1.10"), netip.MustParseAddr(last)}, nil
	}
	const name = "test_panel.example.test"
	for _, host := range []string{name, "TEST_PANEL.example.test.:27333"} {
		if err := ValidateAllowedHostEntries([]string{host}); err != nil || !isAllowedHostValue(host, app.Config{}, app.ListenModeLAN, false, false) {
			t.Fatalf("local dual-stack host %q: %v", host, err)
		}
	}
	lanHostDNSMu.Lock()
	ent := lanHostDNSCache[name]
	ttl := time.Until(ent.expiresAt)
	ent.expiresAt = time.Now().Add(-time.Second)
	lanHostDNSCache[name] = ent
	lanHostDNSMu.Unlock()
	if calls != 1 || ttl < 55*time.Second || ttl > time.Minute {
		t.Fatalf("cache lookups=%d TTL=%v", calls, ttl)
	}
	if isAllowedHostValue(name, app.Config{}, app.ListenModeLAN, false, false) || calls != 2 {
		t.Fatal("expected refreshed mixed local/non-local result to be rejected")
	}
	for i := 0; i < 513; i++ {
		if _, err := lookupLANHostIPsCached(t.Context(), fmt.Sprintf("host%d.example.test", i)); err != nil {
			t.Fatal(err)
		}
	}
	lanHostDNSMu.Lock()
	size := len(lanHostDNSCache)
	lanHostDNSMu.Unlock()
	if size != 512 {
		t.Fatalf("cache size=%d, want 512", size)
	}
	hosts := []string{"panel.example.test", "[fd00::10]:8443"}
	if err := ValidateAllowedHostEntries(hosts); err != nil || !hostMatchesAllowedList("panel.example.test:443", true, hosts) ||
		!hostMatchesAllowedList("[fd00:0::10]:8443", true, hosts) || hostMatchesAllowedList("panel.example.test:8443", true, hosts) {
		t.Fatalf("HTTPS default port or IPv6 normalization: %v", err)
	}
}

func TestPR43Audit_Verified_SessionCookieSelection(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/app", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookieHTTP, Value: "test-plain"})
	r.AddCookie(&http.Cookie{Name: sessionCookieHTTPS, Value: "test-secure"})
	r.AddCookie(&http.Cookie{Name: sessionCookieHTTPS, Value: "test-second"})
	for _, tc := range []struct {
		info reqAuthInfo
		want string
	}{
		{reqAuthInfo{Mode: app.ListenModeLAN}, "test-plain"},
		{reqAuthInfo{Mode: app.ListenModeLAN, IsHTTPS: true}, "test-secure"},
		{reqAuthInfo{Mode: app.ListenModePublic}, "test-secure"},
		{reqAuthInfo{Mode: app.ListenModePublic, DirectLocal: true}, "test-plain"},
	} {
		if got := readSessionCookie(r, tc.info, app.Config{}); got != tc.want {
			t.Errorf("cookie source mismatch for mode=%q https=%v local=%v", tc.info.Mode, tc.info.IsHTTPS, tc.info.DirectLocal)
		}
	}
}

func TestPR43Audit_Verified_SessionWrites(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	pr43Web(t)
	s, token := sessions.Create("192.168.1.21", "test-sentinel", false)
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		for _, tc := range []struct {
			name, origin, ref, site, csrf string
			want                          int
		}{
			{"ok", "http://192.168.1.10", "", "same-origin", s.CSRFToken, 204},
			{"referer", "", "http://192.168.1.10/page", "", s.CSRFToken, 204},
			{"missing-csrf", "http://192.168.1.10", "", "same-origin", "", 403},
			{"other-origin", "http://192.168.1.11", "", "", s.CSRFToken, 403},
			{"other-port", "", "http://192.168.1.10:8443/page", "", s.CSRFToken, 403},
			{"cross-site", "", "", "cross-site", s.CSRFToken, 403},
			{"same-site", "", "", "same-site", s.CSRFToken, 403},
		} {
			path := "/api/config"
			if method == "POST" {
				path = "/api/transfer/upload"
			}
			r := httptest.NewRequest(method, "http://192.168.1.10"+path, strings.NewReader("test-sentinel"))
			r.RemoteAddr = "192.168.1.21:30500"
			r.AddCookie(&http.Cookie{Name: sessionCookieHTTP, Value: token})
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("Referer", tc.ref)
			r.Header.Set("Sec-Fetch-Site", tc.site)
			r.Header.Set("X-CSRF-Token", tc.csrf)
			w := httptest.NewRecorder()
			reached := false
			guardUploads(secure(nil, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				reached = true
				w.WriteHeader(204)
			}))).ServeHTTP(w, r)
			if w.Code != tc.want || reached != (tc.want == 204) {
				t.Errorf("%s %s: status=%d reached=%v", method, tc.name, w.Code, reached)
			}
		}
	}
}

func TestPR43Audit_Verified_AppAndViews(t *testing.T) {
	prev := app.RuntimeListenMode
	t.Cleanup(func() { app.RuntimeListenMode = prev })
	app.RuntimeListenMode = app.ListenModeLAN
	t.Cleanup(app.SetLinuxHeadlessForTest(false))
	e := newFullEnv(t)
	t.Cleanup(e.mcp.Stop)
	for _, tc := range []struct {
		name            string
		headless, local bool
	}{
		{"desktop-local", false, true}, {"desktop-session", false, false}, {"linux-session", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(app.SetLinuxHeadlessForTest(tc.headless))
			var opts []reqOpt
			auth := "token"
			if !tc.local {
				opts, auth = []reqOpt{fromLAN}, "session"
			}
			for _, path := range []string{"/api/app", "/api/ai/settings", "/api/instances/生存服/gameai", "/api/instances/生存服/voice"} {
				w := e.call(t, "GET", path, "", 200, opts...)
				var top map[string]any
				if err := json.Unmarshal(w.Body.Bytes(), &top); err != nil {
					t.Fatal(err)
				}
				data, ok := top["data"].(map[string]any)
				if !ok {
					t.Fatalf("%s missing data", path)
				}
				want := map[string]any{"local": tc.local, "canManage": tc.local || tc.headless}
				if path == "/api/app" {
					want["platform"], want["headless"], want["remoteAdmin"] = runtime.GOOS, tc.headless, tc.headless && !tc.local
					want["authMode"], want["remoteSwitchLocked"], want["tlsSelfSigned"] = auth, false, false
					want["listenMode"], want["effectiveListenMode"] = app.ListenModeLAN, app.ListenModeLAN
					for k, v := range want {
						if top[k] != v {
							t.Errorf("top.%s=%v want %v", k, top[k], v)
						}
					}
					for _, k := range []string{"sessionId", "csrfToken", "weakPassword"} {
						_, present := data[k]
						if present == tc.local || data[k] != top[k] {
							t.Errorf("inconsistent %s presence or value", k)
						}
					}
				}
				for k, v := range want {
					if data[k] != v {
						t.Errorf("%s data.%s=%v want %v", path, k, data[k], v)
					}
				}
			}
		})
	}
	if len(e.dials.list()) != 0 {
		t.Error("view tried to dial")
	}
}

// 回归测试（D3）：自定义目录的同名证书不得被识别为内置自签证书，也不得在未传 --force 时被 tls-regen 覆盖。
func TestPR43Audit_Regression_CustomCertDisplay(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	h := pr43Web(t)
	dir := filepath.Join(app.Base, "custom")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cert, key := filepath.Join(dir, app.SelfSignedCertFilename), filepath.Join(dir, "panel.key")
	makeTestCertFiles(t, cert, key, 43, time.Now())
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.TLSCertFile, c.TLSKeyFile = cert, key
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "https://127.0.0.1/api/app", nil)
	r.RemoteAddr = "127.0.0.1:30000"
	r.Header.Set("X-Token", getLocalToken())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var result struct {
		TLS  *bool `json:"tlsSelfSigned"`
		Data struct {
			TLS *bool `json:"tlsSelfSigned"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 200 || result.TLS == nil || result.Data.TLS == nil {
		t.Fatalf("app contract: status=%d err=%v", w.Code, err)
	}
	if *result.TLS || *result.Data.TLS {
		t.Fatalf("custom pair reported as built-in: top=%t data=%t", *result.TLS, *result.Data.TLS)
	}
	if _, err := RegenerateSelfSignedTLS(app.Base, []string{"panel.example.test"}, false, 27333, false); !errors.Is(err, ErrTLSRegenRequiresForce) {
		t.Fatalf("expected ErrTLSRegenRequiresForce for custom cert sharing built-in basename, got %v", err)
	}
}
