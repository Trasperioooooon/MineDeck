package web

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/ai"
	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/inst"
	"minedeck/internal/mcp"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/tunnel"
)

func TestCrossPackageRemoteAdminFullChain(t *testing.T) {
	oldBase, oldSrv, oldBak, oldCache, oldRt := app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir
	oldMode, oldLocalPort, oldAdminPort, oldTLS, oldLoop := app.RuntimeListenMode, app.RuntimeLocalPort, app.LocalAdminPort(), app.RuntimeTLS, app.RuntimeTrustLoopbackProx
	oldTok := getLocalToken()
	oldPopulate := populateRemoteCaller
	oldReady := app.StorageReady()
	oldCfg := app.GetConfig()
	oldReloader := activeCertReloader

	oldForceRemote := testForceLinuxRemoteAdmin
	testForceLinuxRemoteAdmin = true
	restoreLinuxCatalog := catalog.SetForceLinuxPlatformForTest(true)

	resetLoginLimiterForTest()
	sessions = newSessionManager()
	clearUnseenAlerts()
	app.ResetAllowLocalAIURL()

	t.Cleanup(func() {
		testForceLinuxRemoteAdmin = oldForceRemote
		restoreLinuxCatalog()
		SetActiveCertReloader(oldReloader)
		resetLoginLimiterForTest()
		sessions = newSessionManager()
		clearUnseenAlerts()
		setLocalToken(oldTok)
		populateRemoteCaller = oldPopulate
		app.ResetAllowLocalAIURL()
		app.SetStorageReady(false)
		_, _ = app.UpdateConfig(func(c *app.Config) error {
			*c = oldCfg
			return nil
		})
		app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir = oldBase, oldSrv, oldBak, oldCache, oldRt
		app.RuntimeListenMode, app.RuntimeLocalPort, app.RuntimeTLS, app.RuntimeTrustLoopbackProx = oldMode, oldLocalPort, oldTLS, oldLoop
		app.SetLocalAdminPort(oldAdminPort)
		app.SetStorageReady(oldReady)
	})

	base := t.TempDir()
	app.Base = base
	app.ServersDir = filepath.Join(base, "servers")
	app.BackupsDir = filepath.Join(base, "backups")
	app.CacheDir = filepath.Join(base, "cache")
	app.RuntimesDir = filepath.Join(base, "runtimes")
	app.SetStorageReady(true)
	if err := app.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	if _, err := app.EnsureDataDir(); err != nil {
		t.Fatal(err)
	}

	// 创建一个停止态实例以便远程会话打开真实 SSE 控制台流
	instDir := filepath.Join(app.ServersDir, "s1")
	if err := os.MkdirAll(instDir, 0o755); err != nil {
		t.Fatal(err)
	}
	instJSON, _ := json.Marshal(inst.Settings{
		Name:         "生存服",
		Core:         "vanilla",
		MC:           "1.21.1",
		JavaMajor:    21,
		XmxMB:        2048,
		XmsMB:        1024,
		LaunchTarget: "jar:server.jar",
	})
	if err := os.WriteFile(filepath.Join(instDir, "instance.json"), instJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(instDir, "server.properties"), []byte("server-port=25565\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tok1, err := LoadOrCreateLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	hash, err := app.HashAccessPassword(testStrongPass)
	if err != nil {
		t.Fatal(err)
	}
	certPath, keyPath, _, _, err := GenerateSelfSignedCert(base, []string{"panel.example.com"}, false)
	if err != nil {
		t.Fatal(err)
	}
	reloader, err := NewCertReloader(certPath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	SetActiveCertReloader(reloader)

	// 先分配回环主端口与独立 localPort（模拟 main.go 真实监听分口）
	mainLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer mainLn.Close()
	mainPort := mainLn.Addr().(*net.TCPAddr).Port

	localLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer localLn.Close()
	localPort := localLn.Addr().(*net.TCPAddr).Port

	if _, err := app.UpdateConfig(func(c *app.Config) error {
		*c = app.Config{
			Source:             "auto",
			ListenMode:         app.ListenModePublic,
			ListenLAN:          true,
			LocalPort:          localPort,
			TLSCertFile:        certPath,
			TLSKeyFile:         keyPath,
			TrustedProxies:     []string{"127.0.0.1"},
			AllowedHosts:       []string{"panel.example.com", fmt.Sprintf("127.0.0.1:%d", mainPort)},
			AccessPasswordHash: hash,
			AllowLocalAIURL:    false,
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.RuntimeListenMode = app.ListenModePublic
	app.RuntimeTLS = true
	app.RuntimeLocalPort = localPort
	app.RuntimeTrustLoopbackProx = true

	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	nd := &noDial{}
	aiSvc := ai.NewService(ai.Options{Dir: filepath.Join(base, "data", "ai"), Keys: app.Secrets(), HTTP: nd.client(), Mirrors: dl.GHMirrors})
	var shutdownCalled atomic.Bool
	reg := catalog.New(catalog.Env{
		Mgr:   mgr,
		Tun:   tun,
		AI:    aiSvc,
		Port:  mainPort,
		Token: tok1,
		Shutdown: func() {
			shutdownCalled.Store(true)
		},
	})
	asst := catalog.NewAssistant(reg, aiSvc, tok1)
	mcpSvc := catalog.NewMCP(reg, tok1)
	mcpSvc.Start(localPort, localPort)
	defer mcpSvc.Stop()

	// 真实组装 web.New（不覆盖 populateRemoteCaller），并验证 localPort 自动同步至 app.SetLocalAdminPort
	handler := New(mgr, tun, reg, asst, WithMCP(mcpSvc))
	if got := app.LocalAdminPort(); got != localPort {
		t.Fatalf("app.LocalAdminPort() = %d, want %d after web.New", got, localPort)
	}

	mainSrv := &http.Server{
		Handler:           handler,
		TLSConfig:         reloader.TLSConfig(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() { _ = mainSrv.ServeTLS(mainLn, "", "") }()
	defer mainSrv.Close()

	localSrv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ConnContext: func(ctx context.Context, _ net.Conn) context.Context {
			return WithLocalPort(ctx)
		},
	}
	go func() { _ = localSrv.Serve(localLn) }()
	defer localSrv.Close()

	tlsClient := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	plainClient := &http.Client{Timeout: 10 * time.Second}

	doRemoteTLS := func(method, path, body, csrf string, cookie *http.Cookie, extraHdrs map[string]string) (*http.Response, []byte) {
		t.Helper()
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req, err := http.NewRequest(method, fmt.Sprintf("https://127.0.0.1:%d%s", mainPort, path), rdr)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "panel.example.com"
		req.Header.Set("X-Forwarded-For", "198.51.100.77")
		req.Header.Set("X-Forwarded-Proto", "https")
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if method != http.MethodGet && method != http.MethodHead {
			req.Header.Set("Origin", "https://panel.example.com")
		}
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		for k, v := range extraHdrs {
			req.Header.Set(k, v)
		}
		resp, err := tlsClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}

	// 1. 未登录返回 401；直连 MineDeck 自身主代理口与无令牌 localPort 均不会获得 Local 或 RemoteAdmin
	respUnauth, _ := doRemoteTLS("GET", "/api/app", "", "", nil, nil)
	if respUnauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /api/app = %d, want 401", respUnauth.StatusCode)
	}

	mainDirectReq, _ := http.NewRequest("GET", fmt.Sprintf("https://127.0.0.1:%d/api/app", mainPort), nil)
	mainDirectReq.Header.Set("X-Token", tok1) // 主代理口即便带上真实本机令牌也绝不授予 Local
	mainDirectResp, err := tlsClient.Do(mainDirectReq)
	if err != nil {
		t.Fatal(err)
	}
	mainDirectResp.Body.Close()
	if mainDirectResp.StatusCode == http.StatusOK {
		t.Fatalf("direct connection to proxy main port must not gain Local/RemoteAdmin, got 200")
	}

	mainProxiedTokResp, _ := doRemoteTLS("GET", "/api/app", "", "", nil, map[string]string{"X-Token": tok1})
	if mainProxiedTokResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("proxied request with X-Token must still return 401, got %d", mainProxiedTokResp.StatusCode)
	}

	localNoTokReq, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/api/app", localPort), nil)
	localNoTokResp, err := plainClient.Do(localNoTokReq)
	if err != nil {
		t.Fatal(err)
	}
	localNoTokResp.Body.Close()
	if localNoTokResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated localPort /api/app = %d, want 401", localNoTokResp.StatusCode)
	}

	// 2. HTTPS 密码登录拿会话 Cookie + CSRF，且严守 c.Local == false && c.RemoteAdmin == true
	loginTLS := func(pw, clientIP string) (*http.Cookie, string, string) {
		t.Helper()
		req, _ := http.NewRequest("POST", fmt.Sprintf("https://127.0.0.1:%d/api/login", mainPort), strings.NewReader(fmt.Sprintf(`{"password":%q}`, pw)))
		req.Host = "panel.example.com"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://panel.example.com")
		req.Header.Set("X-Forwarded-For", clientIP)
		req.Header.Set("X-Forwarded-Proto", "https")
		resp, err := tlsClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("login failed status=%d body=%s", resp.StatusCode, b)
		}
		var sessCookie *http.Cookie
		for _, c := range resp.Cookies() {
			if c.Name == sessionCookieHTTPS {
				sessCookie = c
			}
		}
		if sessCookie == nil || !sessCookie.Secure || !sessCookie.HttpOnly {
			t.Fatalf("expected Secure HttpOnly __Host-minedeck_session, got %+v", sessCookie)
		}
		var out struct {
			Data struct {
				SessionID string `json:"sessionId"`
				CSRFToken string `json:"csrfToken"`
			} `json:"data"`
		}
		if err := json.Unmarshal(b, &out); err != nil || out.Data.CSRFToken == "" || out.Data.SessionID == "" {
			t.Fatalf("invalid login response: %s", b)
		}
		return sessCookie, out.Data.CSRFToken, out.Data.SessionID
	}

	sessCookie1, csrf1, _ := loginTLS(testStrongPass, "198.51.100.77")

	meResp, meBody := doRemoteTLS("GET", "/api/auth/me", "", "", sessCookie1, nil)
	if meResp.StatusCode != http.StatusOK || !strings.Contains(string(meBody), `"local":false`) || !strings.Contains(string(meBody), `"remoteAdmin":true`) {
		t.Fatalf("/api/auth/me unexpected: status=%d body=%s", meResp.StatusCode, meBody)
	}
	appResp, appBody := doRemoteTLS("GET", "/api/app", "", "", sessCookie1, nil)
	if appResp.StatusCode != http.StatusOK || !strings.Contains(string(appBody), `"local":false`) {
		t.Fatalf("/api/app for remote admin must report local=false, got status=%d body=%s", appResp.StatusCode, appBody)
	}

	// 即便远程管理员拿着会话 Cookie 访问 localPort（不带 X-Token），也绝不获得 Local 权限
	lpSessReq, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/api/app", localPort), nil)
	lpSessReq.AddCookie(&http.Cookie{Name: sessionCookieHTTPS, Value: sessCookie1.Value})
	lpSessResp, err := plainClient.Do(lpSessReq)
	if err != nil {
		t.Fatal(err)
	}
	lpSessBody, _ := io.ReadAll(lpSessResp.Body)
	lpSessResp.Body.Close()
	if lpSessResp.StatusCode != http.StatusOK || !strings.Contains(string(lpSessBody), `"local":false`) {
		t.Fatalf("localPort with session cookie (no X-Token) must keep local=false: status=%d body=%s", lpSessResp.StatusCode, lpSessBody)
	}

	// 3. 远程管理员调用 AllowRemoteAdmin 操作返回 200，调用纯 LocalOnly 操作返回 403
	respAllow1, bAllow1 := doRemoteTLS("GET", "/api/creating-leftovers", "", "", sessCookie1, nil)
	if respAllow1.StatusCode != http.StatusOK {
		t.Fatalf("AllowRemoteAdmin GET /api/creating-leftovers = %d body=%s", respAllow1.StatusCode, bAllow1)
	}
	respAllow2, bAllow2 := doRemoteTLS("PUT", "/api/ai/assistant", `{"lan":true}`, csrf1, sessCookie1, nil)
	if respAllow2.StatusCode != http.StatusOK {
		t.Fatalf("AllowRemoteAdmin PUT /api/ai/assistant = %d body=%s", respAllow2.StatusCode, bAllow2)
	}
	respAllow3, bAllow3 := doRemoteTLS("PUT", "/api/ai/quota", `{"assistant":10000}`, csrf1, sessCookie1, nil)
	if respAllow3.StatusCode != http.StatusOK {
		t.Fatalf("AllowRemoteAdmin PUT /api/ai/quota = %d body=%s", respAllow3.StatusCode, bAllow3)
	}

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{"POST", "/api/javas/add", `{"path":"/usr/bin/java"}`},
		{"POST", "/api/world/scan", `{"path":"/tmp"}`},
		{"GET", "/api/mcp/config", ""},
	} {
		rStrict, bStrict := doRemoteTLS(tc.method, tc.path, tc.body, csrf1, sessCookie1, nil)
		if rStrict.StatusCode != http.StatusForbidden {
			t.Fatalf("strict LocalOnly %s %s expected 403, got %d body=%s", tc.method, tc.path, rStrict.StatusCode, bStrict)
		}
	}

	// 非本机隧道/建服端口守卫：禁止针对 MineDeck 自身主端口与 localPort（通过 app.LocalAdminPort 接线）
	for _, port := range []int{mainPort, localPort} {
		rTun, bTun := doRemoteTLS("POST", "/api/tunnels",
			fmt.Sprintf(`{"provider":"custom","name":"bad-port","serverAddr":"frp.example.com","serverPort":7000,"remotePort":30001,"localPort":%d}`, port),
			csrf1, sessCookie1, nil)
		if rTun.StatusCode != http.StatusForbidden {
			t.Fatalf("tunnel targeting MineDeck port %d expected 403, got %d body=%s", port, rTun.StatusCode, bTun)
		}
		rInst, bInst := doRemoteTLS("POST", "/api/instances",
			fmt.Sprintf(`{"name":"bad-inst","core":"vanilla","mc":"1.21.1","port":%d,"eula":true}`, port),
			csrf1, sessCookie1, nil)
		if rInst.StatusCode != http.StatusForbidden {
			t.Fatalf("instance.create targeting MineDeck port %d expected 403, got %d body=%s", port, rInst.StatusCode, bInst)
		}
	}

	// 4. 远程管理员打开真实 SSE 流，验证未带/带错 currentPassword 前 4 次 403，第 5 次 401 并吊销会话切断活跃 SSE
	openLiveSSE := func(cookie *http.Cookie) (<-chan error, func()) {
		t.Helper()
		sseReq, _ := http.NewRequest("GET", fmt.Sprintf("https://127.0.0.1:%d/api/instances/%s/console", mainPort, "生存服"), nil)
		sseReq.Host = "panel.example.com"
		sseReq.Header.Set("X-Forwarded-For", "198.51.100.77")
		sseReq.Header.Set("X-Forwarded-Proto", "https")
		sseReq.Header.Set("Sec-Fetch-Site", "same-origin")
		sseReq.AddCookie(cookie)
		sseResp, err := (&http.Client{
			Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		}).Do(sseReq)
		if err != nil {
			t.Fatal(err)
		}
		if sseResp.StatusCode != http.StatusOK {
			sseResp.Body.Close()
			t.Fatalf("SSE open status=%d, want 200", sseResp.StatusCode)
		}
		// 写入一行控制台消息并等待客户端至少读到一条 SSE 帧，确保流已进入实时订阅等待态
		if i, gerr := mgr.Get("生存服"); gerr == nil {
			i.Console.Append("sse-ready-ping")
		}
		rd := bufio.NewReader(sseResp.Body)
		firstLine, err := rd.ReadString('\n')
		if err != nil || !strings.HasPrefix(firstLine, "data:") {
			sseResp.Body.Close()
			t.Fatalf("SSE initial frame failed: line=%q err=%v", firstLine, err)
		}
		closedCh := make(chan error, 1)
		go func() {
			_, rerr := io.Copy(io.Discard, rd)
			sseResp.Body.Close()
			closedCh <- rerr
		}()
		return closedCh, func() { _ = sseResp.Body.Close() }
	}

	sseClosed1, closeSSE1 := openLiveSSE(sessCookie1)
	defer closeSSE1()

	// 未带 currentPassword 调 POST /api/shutdown 和 PUT /api/config 改密码/listenLan -> 403，且不切断 SSE
	rNoPw1, _ := doRemoteTLS("POST", "/api/shutdown", `{}`, csrf1, sessCookie1, nil)
	if rNoPw1.StatusCode != http.StatusForbidden {
		t.Fatalf("POST /api/shutdown without currentPassword expected 403, got %d", rNoPw1.StatusCode)
	}
	rNoPw2, _ := doRemoteTLS("PUT", "/api/config", `{"listenLan":false}`, csrf1, sessCookie1, nil)
	if rNoPw2.StatusCode != http.StatusForbidden {
		t.Fatalf("PUT /api/config listenLan without currentPassword expected 403, got %d", rNoPw2.StatusCode)
	}

	// 带错 currentPassword 前 4 次返回 403，SSE 仍保持连接
	for i := 1; i <= 4; i++ {
		var r *http.Response
		var b []byte
		if i%2 == 1 {
			r, b = doRemoteTLS("POST", "/api/shutdown", `{"currentPassword":"Wrong!Pass123"}`, csrf1, sessCookie1, nil)
		} else {
			r, b = doRemoteTLS("PUT", "/api/config", `{"lanPassword":"NewStr0ng!Pass#2026","currentPassword":"Wrong!Pass123"}`, csrf1, sessCookie1, nil)
		}
		if r.StatusCode != http.StatusForbidden {
			t.Fatalf("bad currentPassword attempt %d expected 403, got %d body=%s", i, r.StatusCode, b)
		}
		select {
		case <-sseClosed1:
			t.Fatalf("SSE must remain open before 5th failure (attempt %d)", i)
		default:
		}
	}

	// 第 5 次带错 currentPassword 返回 401，立即吊销会话并切断活跃 SSE
	r5, b5 := doRemoteTLS("POST", "/api/shutdown", `{"currentPassword":"Wrong!Pass123"}`, csrf1, sessCookie1, nil)
	if r5.StatusCode != http.StatusUnauthorized {
		t.Fatalf("5th bad currentPassword expected 401, got %d body=%s", r5.StatusCode, b5)
	}
	select {
	case <-sseClosed1:
	case <-time.After(2 * time.Second):
		t.Fatal("5th bad currentPassword must immediately disconnect active SSE")
	}
	rAfterRevoke, _ := doRemoteTLS("GET", "/api/app", "", "", sessCookie1, nil)
	if rAfterRevoke.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked session must return 401, got %d", rAfterRevoke.StatusCode)
	}

	// 另开会话，带正确 currentPassword 改密码成功并换发新会话令牌 + CSRF，再用新会话触发 POST /api/shutdown
	sessCookie2, csrf2, _ := loginTLS(testStrongPass, "198.51.100.78")
	const newStrongPass = "R0tated!Str0ng#2026"
	rChangePw, bChangePw := doRemoteTLS("PUT", "/api/config",
		fmt.Sprintf(`{"lanPassword":%q,"currentPassword":%q}`, newStrongPass, testStrongPass),
		csrf2, sessCookie2, nil)
	if rChangePw.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/config change password expected 200, got %d body=%s", rChangePw.StatusCode, bChangePw)
	}
	var rotatedCookie *http.Cookie
	for _, c := range rChangePw.Cookies() {
		if c.Name == sessionCookieHTTPS {
			rotatedCookie = c
		}
	}
	var chResp struct {
		CSRFToken string `json:"csrfToken"`
	}
	_ = json.Unmarshal(bChangePw, &chResp)
	if rotatedCookie == nil || rotatedCookie.Value == sessCookie2.Value || chResp.CSRFToken == "" || chResp.CSRFToken == csrf2 {
		t.Fatalf("password change must rotate session cookie and CSRF token: cookie=%+v body=%s", rotatedCookie, bChangePw)
	}

	rShut, bShut := doRemoteTLS("POST", "/api/shutdown", fmt.Sprintf(`{"currentPassword":%q}`, newStrongPass), chResp.CSRFToken, rotatedCookie, nil)
	if rShut.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/shutdown with rotated session & valid currentPassword expected 200, got %d body=%s", rShut.StatusCode, bShut)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !shutdownCalled.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !shutdownCalled.Load() {
		t.Fatal("POST /api/shutdown did not invoke Shutdown callback")
	}

	// 5. local.sock 执行 token-reset 后，NewRedactor（含 MCP 脱敏器）立即脱敏轮换后的新令牌
	redactor := catalog.NewRedactor(tok1)
	resetReq, _ := http.NewRequest("POST", "http://localhost/_local/token-reset", bytes.NewReader(nil))
	resetReq = resetReq.WithContext(mcp.WithLocalSocket(resetReq.Context()))
	resetReq.RemoteAddr = "@"
	resetReq.Host = "localhost"
	resetReq.Header.Set("X-Token", tok1)
	resetRec := httptest.NewRecorder()
	handler.ServeHTTP(resetRec, resetReq)
	if resetRec.Code != http.StatusOK {
		t.Fatalf("/_local/token-reset code=%d body=%s", resetRec.Code, resetRec.Body.String())
	}
	tok2 := CurrentLocalToken()
	if tok2 == "" || tok2 == tok1 {
		t.Fatalf("token-reset did not rotate local token: tok1=%q tok2=%q", tok1, tok2)
	}
	// 旧令牌 tok1 在 localPort 立即失效（401），新令牌 tok2 可用（200）
	oldTokReq, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/api/app", localPort), nil)
	oldTokReq.Header.Set("X-Token", tok1)
	oldTokResp, err := plainClient.Do(oldTokReq)
	if err != nil {
		t.Fatal(err)
	}
	oldTokResp.Body.Close()
	if oldTokResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old local token after reset expected 401 on localPort, got %d", oldTokResp.StatusCode)
	}
	newTokReq, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/api/app", localPort), nil)
	newTokReq.Header.Set("X-Token", tok2)
	newTokResp, err := plainClient.Do(newTokReq)
	if err != nil {
		t.Fatal(err)
	}
	newTokResp.Body.Close()
	if newTokResp.StatusCode != http.StatusOK {
		t.Fatalf("new local token after reset expected 200 on localPort, got %d", newTokResp.StatusCode)
	}
	if got := redactor.Text("auth=" + tok2); got != "auth=***" || strings.Contains(got, tok2) {
		t.Fatalf("Redactor did not mask rotated token tok2: got %q", got)
	}
	// 同时验证复合 JSON 与运行中 AI 助手 / MCP 共用的脱敏逻辑动态纳入新令牌
	if got := redactor.JSON(map[string]string{"tok": tok2}); !strings.Contains(got, `"tok":"***"`) || strings.Contains(got, tok2) {
		t.Fatalf("Redactor.JSON did not mask rotated token tok2: got %q", got)
	}

	// 6. AllowLocalAIURL 随 Config.AllowLocalAIURL（经 /_local/config）即时生效
	if app.AllowLocalAIURL() {
		t.Fatal("expected AllowLocalAIURL() == false initially")
	}
	cfgReq, _ := http.NewRequest("POST", "http://localhost/_local/config", strings.NewReader(`{"allowLocalAiUrl":true}`))
	cfgReq = cfgReq.WithContext(mcp.WithLocalSocket(cfgReq.Context()))
	cfgReq.RemoteAddr = "@"
	cfgReq.Host = "localhost"
	cfgReq.Header.Set("Content-Type", "application/json")
	cfgReq.Header.Set("X-Token", tok2)
	cfgRec := httptest.NewRecorder()
	handler.ServeHTTP(cfgRec, cfgReq)
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("/_local/config allowLocalAiUrl=true code=%d body=%s", cfgRec.Code, cfgRec.Body.String())
	}
	if !app.AllowLocalAIURL() {
		t.Fatal("expected app.AllowLocalAIURL() == true immediately after /_local/config")
	}

	// 验证动态放开 AllowLocalAIURL 后，远程管理员可通过真实 /api/ai/provider 选用 ollama 预设（无需重启）
	sessCookie3, csrf3, _ := loginTLS(newStrongPass, "198.51.100.79")
	rOllama, bOllama := doRemoteTLS("PUT", "/api/ai/provider", `{"preset":"ollama","model":"qwen3:8b"}`, csrf3, sessCookie3, nil)
	if rOllama.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/ai/provider ollama after AllowLocalAIURL=true expected 200, got %d body=%s", rOllama.StatusCode, bOllama)
	}
}
