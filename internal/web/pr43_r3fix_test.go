package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"minedeck/internal/app"
	"minedeck/internal/mcp"
	"minedeck/internal/ops"
)

// PR #43 第三轮整改复核以后合并前的几处小改（会话、密码、配置写盘）。

// TestPR43R3Fix_LocalConfigReportsConfigWritten /_local/config 已经把配置写进去、只是清空会话文件失败时，
// 500 的报错里带 configWritten: true（命令行据此照样写证书）；config.json 本身写不进去的 500 不带。
func TestPR43R3Fix_LocalConfigReportsConfigWritten(t *testing.T) {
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
	newHash, err := bcrypt.GenerateFromPassword([]byte("NewStr0ng!Pass#77"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}

	callLocal := func(payload map[string]any) (int, map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "http://localhost/_local/config", bytes.NewReader(raw))
		req = req.WithContext(mcp.WithLocalSocket(req.Context()))
		req.RemoteAddr = "@"
		req.Host = "localhost"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Token", tok)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body
	}

	// 1. config.json 写不进去：500，不带 configWritten
	cfgPath := app.ConfigFile()
	_ = os.Remove(cfgPath)
	if err := os.Mkdir(cfgPath, 0o700); err != nil {
		t.Fatal(err)
	}
	code, body := callLocal(map[string]any{"passwordHash": string(newHash)})
	if code != http.StatusInternalServerError {
		t.Fatalf("unwritable config.json: want 500, got %d %v", code, body)
	}
	if _, has := body["configWritten"]; has {
		t.Fatalf("config.json write failure must not claim configWritten: %v", body)
	}
	if err := os.Remove(cfgPath); err != nil {
		t.Fatal(err)
	}

	// 2. 配置写进去了、清空会话文件失败：500，带 configWritten: true，新密码已经生效
	sessPath := sessionsFilePath()
	_ = os.Remove(sessPath)
	if err := os.Mkdir(sessPath, 0o700); err != nil {
		t.Fatal(err)
	}
	code, body = callLocal(map[string]any{"passwordHash": string(newHash)})
	if code != http.StatusInternalServerError || body["configWritten"] != true {
		t.Fatalf("sessions.json clear failure after config write: want 500 with configWritten=true, got %d %v", code, body)
	}
	if !strings.Contains(body["error"].(string), "配置已写入") {
		t.Fatalf("error text should still say the config was written: %v", body["error"])
	}
	if got := app.GetConfig().AccessPasswordHash; got != string(newHash) {
		t.Fatalf("config should already carry the new password hash")
	}
}

// TestPR43R3Fix_UnrelatedSaveDuringPasswordChangeKeepsChanger 设备 A 改密码的同时设备 B 存一个无关设置：
// B 取完改前的配置以后 A 改完了密码、轮换了自己的会话（B 被踢掉）。B 这次请求没带新密码，
// 不该被当成改了密码去走「轮换或全清」，A 刚换上的会话要还在。
func TestPR43R3Fix_UnrelatedSaveDuringPasswordChangeKeepsChanger(t *testing.T) {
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
	newHash, err := bcrypt.GenerateFromPassword([]byte("NewStr0ng!Pass#2026"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}

	sessA, _ := sessions.Create("192.168.1.62", "BrowserA", false)
	sessB, tokB := sessions.Create("192.168.1.63", "BrowserB", false)

	// B 的请求已经取完改前的配置（handleSetConfig 开头）、正要执行操作时，A 那边改完了密码
	var once sync.Once
	var tokANew string
	origPop := populateRemoteCaller
	t.Cleanup(func() { populateRemoteCaller = origPop })
	populateRemoteCaller = func(c *ops.Caller, sessionID string, remoteAdmin bool, verifyCurrentPw func(string) error) {
		origPop(c, sessionID, remoteAdmin, verifyCurrentPw)
		if sessionID != sessB.ID {
			return
		}
		once.Do(func() {
			if _, err := app.UpdateConfig(func(c *app.Config) error {
				c.AccessPasswordHash = string(newHash)
				return nil
			}); err != nil {
				t.Errorf("A's password change failed: %v", err)
				return
			}
			_, raw, ok := sessions.RotateAfterPasswordChange(sessA.ID, "192.168.1.62", "BrowserA")
			if !ok {
				t.Errorf("A's session rotation failed")
				return
			}
			tokANew = raw
			sessions.NoteHashChangedLocally(string(newHash), true)
		})
	}

	req := httptest.NewRequest(http.MethodPut, "http://192.168.1.10:27333/api/config", strings.NewReader(`{"backupKeep":12}`))
	req.RemoteAddr = "192.168.1.63:5502"
	req.Host = "192.168.1.10:27333"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://192.168.1.10:27333")
	req.Header.Set("X-CSRF-Token", sessB.CSRFToken)
	req.AddCookie(&http.Cookie{Name: sessionCookieHTTP, Value: tokB})
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("B's unrelated save: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if tokANew == "" {
		t.Fatalf("hook did not run: A's password change was not simulated")
	}
	if got := app.GetConfig().BackupKeep; got != 12 {
		t.Fatalf("B's unrelated setting not saved: backupKeep=%d", got)
	}
	if _, ok := sessions.Authenticate(tokANew, "192.168.1.62"); !ok {
		t.Fatalf("A's freshly rotated session was cleared by B's unrelated save")
	}
}

// TestPR43R3Fix_SessionsNotLoadedWhileRemoteAccessOff 关远程访问时会话文件没清掉（比如当时写盘失败），
// 之后在远程访问关着的状态下启动：不载入磁盘上的旧会话，把文件写空；再打开远程访问、重启，旧会话也不复活。
func TestPR43R3Fix_SessionsNotLoadedWhileRemoteAccessOff(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	newSecurityEnv(t)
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
	rec, tok := sessions.Create("192.168.1.64", "BrowserC", false)
	sessPath := sessionsFilePath()
	snapshot, err := os.ReadFile(sessPath)
	if err != nil || !strings.Contains(string(snapshot), rec.ID) {
		t.Fatalf("session should have been persisted: err=%v content=%s", err, snapshot)
	}

	// 切回仅本机（密码不变），当时没能清掉会话文件：文件里还是旧会话
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModeLocal
		c.ListenLAN = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessPath, snapshot, 0o600); err != nil {
		t.Fatal(err)
	}

	// 远程访问关着时重启：不载入，文件写空
	sessions = newSessionManager()
	if n := len(sessions.List()); n != 0 {
		t.Fatalf("remote access off: want no sessions loaded, got %d", n)
	}
	after, err := os.ReadFile(sessPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(after), rec.ID) {
		t.Fatalf("remote access off: sessions.json should have been rewritten empty, got %s", after)
	}

	// 重新打开远程访问再重启：旧会话不得复活
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModeLAN
		c.ListenLAN = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sessions = newSessionManager()
	if _, ok := sessions.Authenticate(tok, "192.168.1.64"); ok {
		t.Fatalf("old session revived after re-enabling remote access")
	}
}

// TestPR43R3Fix_LegacyHashConcurrentFirstLogin 老版本的无盐密码升级的那一刻，两台设备用同一个正确密码同时登录：
// 先到的那台把旧哈希升级成了 bcrypt，后到的这台没抢到升级，要拿现在的哈希再核一次、照常登录，
// 不能误收「密码已更改」。（密码真被改成别的、核不上时照旧拒，见 TestPR43R3_S2 的 legacy-sha256 一例。）
func TestPR43R3Fix_LegacyHashConcurrentFirstLogin(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e := newSecurityEnv(t)
	const legacyPass = "Legacy!Pass#2026"
	sum := sha256.Sum256([]byte(legacyPass))
	legacyHash := hex.EncodeToString(sum[:])
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModeLAN
		c.ListenLAN = true
		c.AccessPasswordHash = legacyHash
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	upgradedByOther, err := bcrypt.GenerateFromPassword([]byte(legacyPass), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}

	origHook := loginAfterVerifyHook
	t.Cleanup(func() { loginAfterVerifyHook = origHook })
	loginAfterVerifyHook = func() {
		// 另一台设备用同一个密码先登录完，把旧哈希升级成了 bcrypt
		_, _ = app.UpdateConfig(func(c *app.Config) error {
			if c.AccessPasswordHash == legacyHash {
				c.AccessPasswordHash = string(upgradedByOther)
			}
			return nil
		})
		sessions.NoteHashChangedLocally(string(upgradedByOther), true)
	}

	req := httptest.NewRequest(http.MethodPost, "http://192.168.1.10:27333/api/login", strings.NewReader(`{"password":"`+legacyPass+`"}`))
	req.RemoteAddr = "192.168.1.71:5501"
	req.Host = "192.168.1.10:27333"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://192.168.1.10:27333")
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("second device logging in with the same correct password: want 200, got %d %s", rec.Code, rec.Body.String())
	}
	hasCookie := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieHTTP && c.Value != "" {
			hasCookie = true
		}
	}
	if !hasCookie {
		t.Fatalf("successful login must issue a session cookie")
	}
	if got := app.GetConfig().AccessPasswordHash; got != string(upgradedByOther) {
		t.Fatalf("the hash upgraded by the first device must be kept, got %q", got)
	}
	if n := len(sessions.List()); n != 1 {
		t.Fatalf("want exactly 1 session, got %d", n)
	}
}
