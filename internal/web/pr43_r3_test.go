package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"minedeck/internal/app"
	"minedeck/internal/mcp"
	"minedeck/internal/ops"
)

// TestPR43R3_M2_DoubleDotInstanceNameLocalMediaCookie 验证 M2：
// 实例名称包含连续两个点（如 Survival..2026、等等..再说）时，本机仅凭 amh_local_media Cookie
// 访问控制台、图标、日志文本与备份下载不被 401 误拦，同时路径穿越 /../ 与反斜杠仍被严格拒绝。
func TestPR43R3_M2_DoubleDotInstanceNameLocalMediaCookie(t *testing.T) {
	e := newSecurityEnv(t)
	tok, err := LoadOrCreateLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	setLocalToken(tok)

	mediaCookie := &http.Cookie{
		Name:  localMediaCookieName + "_27333",
		Value: localMediaCookieValue(tok),
	}

	allowedPaths := []string{
		"/api/instances/Survival..2026/icon",
		"/api/instances/%E7%AD%89%E7%AD%89..%E5%86%8D%E8%AF%B4/icon",
		"/api/instances/Survival..2026/console/text",
		"/api/instances/Survival..2026/backups/download",
	}
	for _, p := range allowedPaths {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:27333"+p, nil)
		req.RemoteAddr = "127.0.0.1:52001"
		req.Host = "127.0.0.1:27333"
		req.AddCookie(mediaCookie)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code == http.StatusUnauthorized {
			t.Errorf("valid instance path %q with local media cookie must not return 401, got 401 (%s)", p, rec.Body.String())
		}
	}

	// 路径穿越段 /../、/./ 与反斜杠仍须拒绝
	for _, badPath := range []string{
		"/api/instances/../icon",
		"/api/instances/./icon",
		"/api/instances/a\\b/icon",
		"/api/instances/foo/..",
	} {
		if _, ok := splitRouteSegments(badPath); ok {
			t.Errorf("splitRouteSegments(%q) must return false", badPath)
		}
	}
	travReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:27333/api/instances/../icon", nil)
	travReq.RemoteAddr = "127.0.0.1:52002"
	travReq.Host = "127.0.0.1:27333"
	travReq.AddCookie(mediaCookie)
	travRec := httptest.NewRecorder()
	e.h.ServeHTTP(travRec, travReq)
	if travRec.Code != http.StatusUnauthorized {
		t.Errorf("traversal path with local media cookie expected 401, got %d", travRec.Code)
	}
}

// TestPR43R3_M3_WeakPasswordOnlyOnLinuxHeadless 验证 M3(Go)：
// 短密码登录时，Windows（!IsLinuxHeadless）下 /api/login、/api/auth/me、/api/app 的 weakPassword 恒为 false；
// Linux 无界面版下上述三个接口均返回 weakPassword=true。
func TestPR43R3_M3_WeakPasswordOnlyOnLinuxHeadless(t *testing.T) {
	e := newSecurityEnv(t)
	shortPw := "123456"
	hash, err := bcrypt.GenerateFromPassword([]byte(shortPw), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModeLAN
		c.ListenLAN = true
		c.AccessPasswordHash = string(hash)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	checkPlatform := func(headless bool, wantWeak bool) {
		t.Helper()
		restore := app.SetLinuxHeadlessForTest(headless)
		defer restore()
		sessions = newSessionManager()
		resetLoginLimiterForTest()

		loginReq := httptest.NewRequest(http.MethodPost, "http://192.168.1.10:27333/api/login", strings.NewReader(`{"password":"`+shortPw+`"}`))
		loginReq.RemoteAddr = "192.168.1.50:5501"
		loginReq.Host = "192.168.1.10:27333"
		loginReq.Header.Set("Content-Type", "application/json")
		loginReq.Header.Set("Origin", "http://192.168.1.10:27333")
		loginRec := httptest.NewRecorder()
		e.h.ServeHTTP(loginRec, loginReq)
		if loginRec.Code != http.StatusOK {
			t.Fatalf("headless=%v login status=%d body=%s", headless, loginRec.Code, loginRec.Body.String())
		}
		var loginOut struct {
			Data struct {
				WeakPassword bool `json:"weakPassword"`
			} `json:"data"`
		}
		if err := json.Unmarshal(loginRec.Body.Bytes(), &loginOut); err != nil {
			t.Fatal(err)
		}
		if loginOut.Data.WeakPassword != wantWeak {
			t.Fatalf("headless=%v /api/login weakPassword=%v want %v", headless, loginOut.Data.WeakPassword, wantWeak)
		}

		var ck *http.Cookie
		for _, c := range loginRec.Result().Cookies() {
			if c.Name == sessionCookieHTTP {
				ck = c
			}
		}
		if ck == nil {
			t.Fatalf("headless=%v missing session cookie", headless)
		}

		meReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:27333/api/auth/me", nil)
		meReq.RemoteAddr = "192.168.1.50:5502"
		meReq.Host = "192.168.1.10:27333"
		meReq.AddCookie(ck)
		meRec := httptest.NewRecorder()
		e.h.ServeHTTP(meRec, meReq)
		var meOut struct {
			Data struct {
				WeakPassword bool `json:"weakPassword"`
			} `json:"data"`
		}
		if err := json.Unmarshal(meRec.Body.Bytes(), &meOut); err != nil {
			t.Fatal(err)
		}
		if meOut.Data.WeakPassword != wantWeak {
			t.Fatalf("headless=%v /api/auth/me weakPassword=%v want %v", headless, meOut.Data.WeakPassword, wantWeak)
		}

		appReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:27333/api/app", nil)
		appReq.RemoteAddr = "192.168.1.50:5503"
		appReq.Host = "192.168.1.10:27333"
		appReq.AddCookie(ck)
		appRec := httptest.NewRecorder()
		e.h.ServeHTTP(appRec, appReq)
		var appOut struct {
			WeakPassword bool `json:"weakPassword"`
			Data         struct {
				WeakPassword bool `json:"weakPassword"`
			} `json:"data"`
		}
		if err := json.Unmarshal(appRec.Body.Bytes(), &appOut); err != nil {
			t.Fatal(err)
		}
		if appOut.WeakPassword != wantWeak || appOut.Data.WeakPassword != wantWeak {
			t.Fatalf("headless=%v /api/app weakPassword=(%v,%v) want %v", headless, appOut.WeakPassword, appOut.Data.WeakPassword, wantWeak)
		}
	}

	checkPlatform(false, false)
	checkPlatform(true, true)
}

// TestPR43R3_W1_And_S3_SessionCookiePolicyByPlatform 验证 W1 与 S3：
//  1. W1：Windows（!IsLinuxHeadless）不落盘 data/sessions.json，Cookie 不带 Max-Age/Expires，重启后需重登；
//  2. S3：Linux（IsLinuxHeadless）落盘 sessions.json，Cookie Max-Age 按会话 30 天绝对到期时间下发，
//     活跃使用超过 7 天不掉线，闲置超过 7 天仍由服务端 LastActiveAt 判定失效。
func TestPR43R3_W1_And_S3_SessionCookiePolicyByPlatform(t *testing.T) {
	e := newSecurityEnv(t)
	hash, err := bcrypt.GenerateFromPassword([]byte(testStrongPass), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModeLAN
		c.ListenLAN = true
		c.AccessPasswordHash = string(hash)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	doLogin := func() (*http.Cookie, string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "http://192.168.1.10:27333/api/login", strings.NewReader(`{"password":"`+testStrongPass+`"}`))
		req.RemoteAddr = "192.168.1.55:6001"
		req.Host = "192.168.1.10:27333"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://192.168.1.10:27333")
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("login failed: %d %s", rec.Code, rec.Body.String())
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == sessionCookieHTTP {
				return c, rec.Header().Get("Set-Cookie")
			}
		}
		t.Fatal("missing session cookie")
		return nil, ""
	}

	// --- W1: Windows / Desktop ---
	restoreDesktop := app.SetLinuxHeadlessForTest(false)
	sessions = newSessionManager()
	winCookie, winSetCookie := doLogin()
	if winCookie.MaxAge != 0 || !winCookie.Expires.IsZero() || strings.Contains(winSetCookie, "Max-Age") || strings.Contains(winSetCookie, "Expires") {
		t.Fatalf("W1: desktop cookie must not set Max-Age or Expires, got %q (%+v)", winSetCookie, winCookie)
	}
	sessDiskPath := filepath.Join(app.DataDir(), sessionsFilename)
	if _, err := os.Stat(sessDiskPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("W1: desktop must not write data/sessions.json, stat err=%v", err)
	}
	// 模拟程序重启：重建 sessionManager 后旧 Cookie 必须失效（401）
	sessions = newSessionManager()
	meReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:27333/api/auth/me", nil)
	meReq.RemoteAddr = "192.168.1.55:6002"
	meReq.Host = "192.168.1.10:27333"
	meReq.AddCookie(winCookie)
	meRec := httptest.NewRecorder()
	e.h.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusUnauthorized {
		t.Fatalf("W1: desktop session must not survive restart, got %d", meRec.Code)
	}
	restoreDesktop()

	// --- S3: Linux Headless ---
	restoreLinux := app.SetLinuxHeadlessForTest(true)
	defer restoreLinux()
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	sessions = newSessionManager()
	sessions.nowFn = func() time.Time { return now }

	linuxCookie, _ := doLogin()
	want30d := int(sessionAbsoluteExpiry.Seconds())
	if linuxCookie.MaxAge != want30d {
		t.Fatalf("S3: linux cookie MaxAge=%d, want 30d (%d)", linuxCookie.MaxAge, want30d)
	}
	if _, err := os.Stat(sessDiskPath); err != nil {
		t.Fatalf("S3: linux must persist data/sessions.json: %v", err)
	}
	// 模拟重启：重载会话仍有效
	sessions = newSessionManager()
	sessions.nowFn = func() time.Time { return now }
	callMe := func() int {
		r := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:27333/api/auth/me", nil)
		r.RemoteAddr = "192.168.1.55:6003"
		r.Host = "192.168.1.10:27333"
		r.AddCookie(linuxCookie)
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, r)
		return w.Code
	}
	if code := callMe(); code != http.StatusOK {
		t.Fatalf("S3: reloaded linux session expected 200, got %d", code)
	}
	// 第 6 天活跃、第 12 天活跃均有效（不因原 7 天 Cookie 写死而掉线）
	now = now.Add(6 * 24 * time.Hour)
	if code := callMe(); code != http.StatusOK {
		t.Fatalf("S3: day-6 active session expected 200, got %d", code)
	}
	now = now.Add(6 * 24 * time.Hour)
	if code := callMe(); code != http.StatusOK {
		t.Fatalf("S3: day-12 active session expected 200, got %d", code)
	}
	// 连续闲置超过 7 天后由服务端 LastActiveAt 判定失效
	now = now.Add(7*24*time.Hour + time.Minute)
	if code := callMe(); code != http.StatusUnauthorized {
		t.Fatalf("S3: idle >7d session expected 401, got %d", code)
	}
}

// TestPR43R3_S1_WebPasswordChangeKickedSelfClearsOtherSessions 验证 S1：
// 网页已登录会话改密码时，若自身会话在鉴权通过后、轮换前恰好被踢出导致 RotateAfterPasswordChange 返回 ok=false，
// 必须走 ClearAll 清除其余所有旧会话并断开其 SSE。
func TestPR43R3_S1_WebPasswordChangeKickedSelfClearsOtherSessions(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e := newSecurityEnv(t)
	hash, err := bcrypt.GenerateFromPassword([]byte(testStrongPass), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModeLAN
		c.ListenLAN = true
		c.AccessPasswordHash = string(hash)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	sessA, tokA := sessions.Create("192.168.1.60", "BrowserA", false)
	sessB, tokB := sessions.Create("192.168.1.61", "BrowserB", false)
	var sseBCancelled atomic.Int32
	defer sessions.RegisterSSE(sessB.ID, false, func() { sseBCancelled.Add(1) })()

	// 在 currentPassword 校验通过后立即踢掉 sessA，确定性复现 RotateAfterPasswordChange 返回 ok=false
	origPop := populateRemoteCaller
	t.Cleanup(func() { populateRemoteCaller = origPop })
	populateRemoteCaller = func(c *ops.Caller, sessionID string, remoteAdmin bool, verifyCurrentPw func(string) error) {
		origPop(c, sessionID, remoteAdmin, func(pw string) error {
			if err := verifyCurrentPw(pw); err != nil {
				return err
			}
			sessions.Revoke(sessA.ID, "192.168.1.61", "BrowserB", "session_kicked", "并发踢出测试")
			return nil
		})
	}

	body := `{"lanPassword":"NewStr0ng!Pass#2026","currentPassword":"` + testStrongPass + `"}`
	req := httptest.NewRequest(http.MethodPut, "http://192.168.1.10:27333/api/config", strings.NewReader(body))
	req.RemoteAddr = "192.168.1.60:5501"
	req.Host = "192.168.1.10:27333"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://192.168.1.10:27333")
	req.Header.Set("X-CSRF-Token", sessA.CSRFToken)
	req.AddCookie(&http.Cookie{Name: sessionCookieHTTP, Value: tokA})
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/config status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 其余旧会话 sessB 必须已被全量清理且 SSE 立即断开
	if _, ok := sessions.Authenticate(tokB, "192.168.1.61"); ok {
		t.Fatalf("S1: other session B survived after kicked caller changed password")
	}
	if sseBCancelled.Load() != 1 {
		t.Fatalf("S1: other session B SSE cancellation=%d, want 1", sseBCancelled.Load())
	}
	if list := sessions.List(); len(list) != 0 {
		t.Fatalf("S1: expected 0 remaining sessions, got %d", len(list))
	}
}

// TestPR43R3_S2_LoginRejectsIfPasswordChangedDuringBcrypt 验证 S2：
// 登录校验密码通过后、建会话前若配置中的密码哈希被并发修改（如 CLI passwd），
// 必须拒绝建会话并返回 401「密码已更改，请重新登录」，同时覆盖旧版 SHA-256 升级分支。
func TestPR43R3_S2_LoginRejectsIfPasswordChangedDuringBcrypt(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e := newSecurityEnv(t)

	for _, tc := range []struct {
		name     string
		makeHash func(pw string) string
		oldPass  string
		newPass  string
	}{
		{
			name: "bcrypt",
			makeHash: func(pw string) string {
				h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.MinCost)
				if err != nil {
					t.Fatal(err)
				}
				return string(h)
			},
			oldPass: testStrongPass,
			newPass: "Changed!Pass#2026",
		},
		{
			name: "legacy-sha256",
			makeHash: func(pw string) string {
				sum := sha256.Sum256([]byte(pw))
				return hex.EncodeToString(sum[:])
			},
			oldPass: "Legacy!Pass#2026",
			newPass: "Changed2!Pass#2026",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sessions = newSessionManager()
			resetLoginLimiterForTest()
			oldHash := tc.makeHash(tc.oldPass)
			newHashBytes, err := bcrypt.GenerateFromPassword([]byte(tc.newPass), bcrypt.MinCost)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := app.UpdateConfig(func(c *app.Config) error {
				c.ListenMode = app.ListenModeLAN
				c.ListenLAN = true
				c.AccessPasswordHash = oldHash
				return nil
			}); err != nil {
				t.Fatal(err)
			}

			origHook := loginAfterVerifyHook
			t.Cleanup(func() { loginAfterVerifyHook = origHook })
			loginAfterVerifyHook = func() {
				_, _ = app.UpdateConfig(func(c *app.Config) error {
					c.AccessPasswordHash = string(newHashBytes)
					return nil
				})
				sessions.ClearAll("127.0.0.1", "MineDeck CLI", "并发改密")
				sessions.NoteHashChangedLocally(string(newHashBytes), true)
			}

			req := httptest.NewRequest(http.MethodPost, "http://192.168.1.10:27333/api/login", strings.NewReader(`{"password":"`+tc.oldPass+`"}`))
			req.RemoteAddr = "192.168.1.70:5501"
			req.Host = "192.168.1.10:27333"
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "http://192.168.1.10:27333")
			rec := httptest.NewRecorder()
			e.h.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "密码已更改") {
				t.Fatalf("S2(%s): expected 401 with 密码已更改, got %d body=%s", tc.name, rec.Code, rec.Body.String())
			}
			if len(rec.Result().Cookies()) != 0 {
				t.Fatalf("S2(%s): rejected login must not issue cookies: %+v", tc.name, rec.Result().Cookies())
			}
			if len(sessions.List()) != 0 {
				t.Fatalf("S2(%s): rejected login must not create session, got %d", tc.name, len(sessions.List()))
			}
			if got := app.GetConfig().AccessPasswordHash; got != string(newHashBytes) {
				t.Fatalf("S2(%s): legacy upgrade must not overwrite newer password hash", tc.name)
			}
		})
	}
}

// TestPR43R3_S6_PublicRequiresAllowedHostsAndDowngradeCookie 验证 S6：
// 1. ValidateListenConfig 在 public 模式下即使已配 TLS 证书也一律要求 allowedHosts 非空；
// 2. 配置为 public 但缺 TLS 与反代而被 effectiveSecureMode 降级为 lan 时，useHostCookieOnly 不再误卡 amh_session。
func TestPR43R3_S6_PublicRequiresAllowedHostsAndDowngradeCookie(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e := newSecurityEnv(t)

	// 1. ValidateListenConfig: public + TLS 但 allowedHosts 为空必须拒绝
	for _, hosts := range [][]string{nil, {}, {"", "  "}} {
		cfg := app.Config{
			ListenMode:   app.ListenModePublic,
			TLSCertFile:  "/tmp/cert.pem",
			TLSKeyFile:   "/tmp/key.pem",
			AllowedHosts: hosts,
		}
		if err := ValidateListenConfig(cfg); err == nil {
			t.Fatalf("S6: public + TLS with empty allowedHosts=%v must be rejected", hosts)
		}
	}
	if err := ValidateListenConfig(app.Config{
		ListenMode:   app.ListenModePublic,
		TLSCertFile:  "/tmp/cert.pem",
		TLSKeyFile:   "/tmp/key.pem",
		AllowedHosts: []string{"panel.example.com"},
	}); err != nil {
		t.Fatalf("S6: valid public + TLS + allowedHosts failed: %v", err)
	}

	// 2. 降级 lan 场景：cfg.ListenMode=public 但无 TLS/无反代 -> 实际生效模式 info.Mode=lan，明文 HTTP 登录后 amh_session 可正常鉴权
	hash, err := bcrypt.GenerateFromPassword([]byte(testStrongPass), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModePublic
		c.ListenLAN = true
		c.TLSCertFile = ""
		c.TLSKeyFile = ""
		c.TrustedProxies = nil
		c.AllowedHosts = nil
		c.AccessPasswordHash = string(hash)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	cfg := app.GetConfig()
	if useHostCookieOnly(reqAuthInfo{Mode: app.ListenModeLAN, IsHTTPS: false, DirectLocal: false}, cfg) {
		t.Fatalf("S6: useHostCookieOnly must use effective info.Mode=lan, not raw cfg public")
	}

	loginReq := httptest.NewRequest(http.MethodPost, "http://192.168.1.10:27333/api/login", strings.NewReader(`{"password":"`+testStrongPass+`"}`))
	loginReq.RemoteAddr = "192.168.1.80:5501"
	loginReq.Host = "192.168.1.10:27333"
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.Header.Set("Origin", "http://192.168.1.10:27333")
	loginRec := httptest.NewRecorder()
	e.h.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("S6: downgraded lan HTTP login failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	var ck *http.Cookie
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == sessionCookieHTTP {
			ck = c
		}
	}
	if ck == nil {
		t.Fatalf("S6: expected amh_session cookie in downgraded lan HTTP mode")
	}
	meReq := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:27333/api/auth/me", nil)
	meReq.RemoteAddr = "192.168.1.80:5502"
	meReq.Host = "192.168.1.10:27333"
	meReq.AddCookie(ck)
	meRec := httptest.NewRecorder()
	e.h.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusOK {
		t.Fatalf("S6: downgraded lan HTTP /api/auth/me must return 200 (no login loop), got %d %s", meRec.Code, meRec.Body.String())
	}
}

// TestPR43R3_S7_LocalPasswdAndConfigReportWriteError 验证 S7(web)：
// 当 config.json 或 sessions.json 落盘失败时，/_local/passwd 与 /_local/config 必须返回 500 报错。
func TestPR43R3_S7_LocalPasswdAndConfigReportWriteError(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e := newSecurityEnv(t)
	tok, err := LoadOrCreateLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	setLocalToken(tok)
	oldHash, err := bcrypt.GenerateFromPassword([]byte(testStrongPass), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfigStrict(func(c *app.Config) error {
		c.ListenMode = app.ListenModeLAN
		c.ListenLAN = true
		c.AccessPasswordHash = string(oldHash)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	callLocal := func(path string, payload map[string]any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "http://localhost"+path, bytes.NewReader(raw))
		req = req.WithContext(mcp.WithLocalSocket(req.Context()))
		req.RemoteAddr = "@"
		req.Host = "localhost"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Token", tok)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte("NewStr0ng!Pass#99"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}

	// 1. config.json 被目录占位无法写盘 -> /_local/passwd 和 /_local/config 均回 500
	cfgPath := app.ConfigFile()
	_ = os.Remove(cfgPath)
	if err := os.Mkdir(cfgPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if rec := callLocal("/_local/passwd", map[string]any{"passwordHash": string(newHash)}); rec.Code != http.StatusInternalServerError {
		t.Fatalf("S7: /_local/passwd with unwritable config.json expected 500, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := callLocal("/_local/config", map[string]any{"listenMode": "local"}); rec.Code != http.StatusInternalServerError {
		t.Fatalf("S7: /_local/config with unwritable config.json expected 500, got %d %s", rec.Code, rec.Body.String())
	}
	// 清理 config.json 目录占位恢复可写
	if err := os.Remove(cfgPath); err != nil {
		t.Fatal(err)
	}

	// 2. data/sessions.json 被目录占位无法写盘 -> /_local/passwd 与切 local 的 /_local/config 回 500
	sessPath := sessionsFilePath()
	_ = os.Remove(sessPath)
	if err := os.Mkdir(sessPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if rec := callLocal("/_local/passwd", map[string]any{"passwordHash": string(newHash)}); rec.Code != http.StatusInternalServerError {
		t.Fatalf("S7: /_local/passwd with unwritable sessions.json expected 500, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := callLocal("/_local/config", map[string]any{"listenMode": "local"}); rec.Code != http.StatusInternalServerError {
		t.Fatalf("S7: /_local/config(local) with unwritable sessions.json expected 500, got %d %s", rec.Code, rec.Body.String())
	}
}

// TestPR43R3_N2_PublicForbiddenHostOmitsLANIPHint 验证 N2：
// Linux 公网模式（public）下 403 主机名错误页与 API 报错不得提示「改用局域网 IP」，但仍保留 --add-allowed-host 指引。
func TestPR43R3_N2_PublicForbiddenHostOmitsLANIPHint(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e := newSecurityEnv(t)
	hash, err := bcrypt.GenerateFromPassword([]byte(testStrongPass), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModePublic
		c.ListenLAN = true
		c.TrustedProxies = []string{"127.0.0.1"}
		c.AllowedHosts = []string{"allowed.example.com"}
		c.AccessPasswordHash = string(hash)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	for _, targetPath := range []string{"/", "/api/app"} {
		req := httptest.NewRequest(http.MethodGet, "https://unknown.example.com"+targetPath, nil)
		req.RemoteAddr = "127.0.0.1:4567"
		req.Host = "unknown.example.com"
		req.Header.Set("X-Forwarded-For", "198.51.100.42")
		req.Header.Set("X-Forwarded-Proto", "https")
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("N2(%s): expected 403, got %d", targetPath, rec.Code)
		}
		body := rec.Body.String()
		if strings.Contains(body, "局域网 IP") {
			t.Fatalf("N2(%s): public mode 403 must not suggest 局域网 IP: %s", targetPath, body)
		}
		if !strings.Contains(body, "minedeck config --add-allowed-host") {
			t.Fatalf("N2(%s): public mode 403 missing --add-allowed-host hint: %s", targetPath, body)
		}
	}
}

// TestPR43R3_N3_AuthUnbanCIDRPrefixMatching 验证 N3：
// auth-unban 传入 /32、/24、IPv6 /128 等 CIDR 前缀时按包含/交集匹配清理 sources 与 strictBuckets。
func TestPR43R3_N3_AuthUnbanCIDRPrefixMatching(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	l := newLoginRateLimiter()
	l.nowFn = func() time.Time { return now }

	banAddr := func(raw string) {
		a := netip.MustParseAddr(raw)
		for i := 0; i < 5; i++ {
			l.RecordFailure(a, "TestUA")
		}
		l.mu.Lock()
		l.strictBuckets[NormalizeSubnetBucket(a)] = &bucketRateState{lastReq: now}
		l.mu.Unlock()
	}

	banAddr("198.51.100.10")
	banAddr("198.51.100.11")
	banAddr("198.51.101.20")
	banAddr("2001:db8:1::5")

	// /32 精准解封单 IPv4
	if removed := l.Unban("198.51.100.10/32"); removed != 1 {
		t.Fatalf("N3: Unban(198.51.100.10/32) removed=%d, want 1", removed)
	}
	if ok, _, _ := l.CheckBeforeBcrypt(netip.MustParseAddr("198.51.100.10")); !ok {
		t.Fatalf("N3: 198.51.100.10 should be unbanned after /32")
	}
	if ok, _, _ := l.CheckBeforeBcrypt(netip.MustParseAddr("198.51.100.11")); ok {
		t.Fatalf("N3: 198.51.100.11 must remain banned")
	}

	// /24 批量解封剩余同段 IPv4，不影响其他 /24
	if removed := l.Unban("198.51.100.0/24"); removed != 1 {
		t.Fatalf("N3: Unban(198.51.100.0/24) removed=%d, want 1", removed)
	}
	if ok, _, _ := l.CheckBeforeBcrypt(netip.MustParseAddr("198.51.100.11")); !ok {
		t.Fatalf("N3: 198.51.100.11 should be unbanned after /24")
	}
	if ok, _, _ := l.CheckBeforeBcrypt(netip.MustParseAddr("198.51.101.20")); ok {
		t.Fatalf("N3: 198.51.101.20 must remain banned")
	}
	l.mu.Lock()
	_, bucket100Exists := l.strictBuckets["198.51.100.0/24"]
	_, bucket101Exists := l.strictBuckets["198.51.101.0/24"]
	l.mu.Unlock()
	if bucket100Exists || !bucket101Exists {
		t.Fatalf("N3: strictBuckets mismatch: 100=%v 101=%v", bucket100Exists, bucket101Exists)
	}

	// IPv6 /128 与归一化后的 /64 来源键交集匹配并清掉 /48 bucket
	if removed := l.Unban("2001:db8:1::9/128"); removed != 1 {
		t.Fatalf("N3: Unban(2001:db8:1::9/128) removed=%d, want 1", removed)
	}
	if ok, _, _ := l.CheckBeforeBcrypt(netip.MustParseAddr("2001:db8:1::5")); !ok {
		t.Fatalf("N3: 2001:db8:1::5 should be unbanned after /128 within same /64")
	}
}
