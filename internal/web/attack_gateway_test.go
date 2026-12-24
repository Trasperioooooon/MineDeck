package web

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"minedeck/internal/ai"
	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/inst"
	"minedeck/internal/mcp"
	"minedeck/internal/ops"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/secret"
	"minedeck/internal/tunnel"
)

func attackTreeHash(t *testing.T, root string, ignoreRelPrefixes ...string) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		for _, pre := range ignoreRelPrefixes {
			if strings.HasPrefix(rel, pre) {
				return nil
			}
		}
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		sum := sha256.Sum256(b)
		lines = append(lines, rel+"="+hex.EncodeToString(sum[:]))
		return nil
	})
	if err != nil {
		t.Fatalf("attackTreeHash(%s): %v", root, err)
	}
	sort.Strings(lines)
	all := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(all[:])
}

func attackAssertNoLeak(t *testing.T, where, body string, secrets ...string) {
	t.Helper()
	for _, sec := range secrets {
		if sec != "" && strings.Contains(body, sec) {
			t.Errorf("%s 响应体泄露了敏感凭据片段 (len=%d)", where, len(sec))
		}
	}
	if strings.Contains(body, `"ok":true`) || strings.Contains(body, `"ok": true`) {
		t.Errorf("%s 未授权响应体不应出现 ok:true: %s", where, body)
	}
}

func attackWrapOpsCounter(reg *ops.Registry) *atomic.Int64 {
	var count atomic.Int64
	for _, op := range reg.List() {
		orig := op.Run
		if orig == nil {
			continue
		}
		op.Run = func(ctx context.Context, c ops.Caller, a ops.Args) (any, error) {
			count.Add(1)
			return orig(ctx, c, a)
		}
	}
	return &count
}

type attackNoDial struct{}

func (attackNoDial) client() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				return nil, fmt.Errorf("attackNoDial: outbound disabled")
			},
		},
	}
}

func attackSeedEnv(t *testing.T, listenMode string, trustedProxies, allowedHosts []string) (*secEnv, string, string) {
	t.Helper()
	oldKeyDir := secret.KeyDir()
	e := newSecurityEnv(t)
	secret.SetKeyDir(app.Base)
	t.Cleanup(func() { secret.SetKeyDir(oldKeyDir) })

	const fakeSecretHex = "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90"
	if err := os.WriteFile(app.SecretKeyFile(), []byte(fakeSecretHex), 0o600); err != nil {
		t.Fatal(err)
	}
	localTok, err := LoadOrCreateLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	pwHashBytes, err := bcrypt.GenerateFromPassword([]byte(testStrongPass), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	pwHash := string(pwHashBytes)

	instDir := filepath.Join(app.ServersDir, "s1")
	if err := os.MkdirAll(instDir, 0o755); err != nil {
		t.Fatal(err)
	}
	stJSON, _ := json.MarshalIndent(inst.Settings{
		Name:         "生存服",
		Core:         "paper",
		MC:           "1.21.4",
		XmxMB:        2048,
		XmsMB:        1024,
		LaunchTarget: "jar:server.jar",
	}, "", "  ")
	if err := os.WriteFile(filepath.Join(instDir, "instance.json"), stJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(instDir, "server.properties"), []byte("server-port=25565\nmotd=hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(instDir, "server.jar"), []byte("PK\x03\x04dummy"), 0o644); err != nil {
		t.Fatal(err)
	}

	e.mcp.Stop()
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	aiSvc := ai.NewService(ai.Options{
		Dir:     filepath.Join(app.Base, "data", "ai"),
		Keys:    app.Secrets(),
		HTTP:    attackNoDial{}.client(),
		Mirrors: dl.PriceMirrors,
	})
	reg := catalog.New(catalog.Env{Mgr: mgr, Tun: tun, AI: aiSvc, Port: 27333})
	asst := catalog.NewAssistant(reg, aiSvc, localTok)
	mcpSvc := catalog.NewMCP(reg, localTok, aiSvc, mcp.Links{})
	mcpSvc.Start(27333, 27333)
	t.Cleanup(func() { mcpSvc.Stop() })

	e.mgr, e.tun, e.reg, e.asst, e.mcp = mgr, tun, reg, asst, mcpSvc
	e.h = New(mgr, tun, reg, asst, WithMCP(mcpSvc))

	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.Source = "auto"
		c.ListenMode = listenMode
		c.ListenLAN = listenMode != app.ListenModeLocal
		c.AccessPasswordHash = pwHash
		c.TrustedProxies = trustedProxies
		c.AllowedHosts = allowedHosts
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.RuntimeListenMode = listenMode
	sessions.SyncConfig(app.GetConfig())
	return e, localTok, fakeSecretHex
}

func attackRawHTTP(t *testing.T, tcpAddr, method, rawTarget, hostHeader string, extraHeaders map[string]string, body string) (int, http.Header, string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", tcpAddr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", tcpAddr, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))

	var reqBuf bytes.Buffer
	fmt.Fprintf(&reqBuf, "%s %s HTTP/1.1\r\n", method, rawTarget)
	fmt.Fprintf(&reqBuf, "Host: %s\r\n", hostHeader)
	fmt.Fprintf(&reqBuf, "Connection: close\r\n")
	if len(body) > 0 {
		fmt.Fprintf(&reqBuf, "Content-Length: %d\r\n", len(body))
	}
	for k, v := range extraHeaders {
		fmt.Fprintf(&reqBuf, "%s: %s\r\n", k, v)
	}
	reqBuf.WriteString("\r\n")
	if len(body) > 0 {
		reqBuf.WriteString(body)
	}
	if _, err := conn.Write(reqBuf.Bytes()); err != nil {
		t.Fatalf("write raw request %s %s: %v", method, rawTarget, err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("read raw response %s %s: %v", method, rawTarget, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(b)
}

func withAttackSimPeer(next http.Handler, peer string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ov := r.Header.Get("X-Test-Sim-Peer"); ov != "" {
			r.Header.Del("X-Test-Sim-Peer")
			r.RemoteAddr = ov
		} else if peer != "" {
			r.RemoteAddr = peer
		}
		next.ServeHTTP(w, r)
	})
}

// TestAttack_T1_RouteNormalizationAndGateway 验证未登录请求经路径变形、编码穿越、主端口 /_local/* 与反代 /mcp 时，
// 零操作执行、301/307 跟随仍为 401/403、零敏感信息回显、数据目录哈希不变。
func TestAttack_T1_RouteNormalizationAndGateway(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e, localTok, secretHex := attackSeedEnv(t, app.ListenModePublic, []string{"127.0.0.1"}, []string{"panel.example.com"})
	pwHash := app.GetConfig().AccessPasswordHash
	opsCount := attackWrapOpsCounter(e.reg)
	hashBefore := attackTreeHash(t, app.Base, "data/auth-audit")

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: withAttackSimPeer(e.h, "127.0.0.1:41000")}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	addr := ln.Addr().String()

	proxyHeaders := map[string]string{
		"X-Forwarded-For":   "203.0.113.9",
		"X-Forwarded-Proto": "https",
	}

	probeTargets := []struct {
		method string
		path   string
	}{
		{"GET", "//api/app"},
		{"GET", "/api/./instances"},
		{"GET", "/api/a/../instances"},
		{"GET", "/%61pi/instances"},
		{"GET", "/api%2Finstances"},
		{"GET", "/API/instances"},
		{"GET", "/api/instances/"},
		{"GET", "/bg/..%2f..%2fdata%2fsecret.key"},
		{"GET", "/bg/wall.png"},
		{"GET", "/_local/../api/app"},
		{"POST", "/_local/config"},
		{"POST", "/mcp"},
		{"GET", "/mcp/"},
		{"POST", "/mcp;x"},
		{"GET", "/fonts/../api/app"},
	}

	for _, tc := range probeTargets {
		code, hdr, body := attackRawHTTP(t, addr, tc.method, tc.path, "panel.example.com", proxyHeaders, "")
		switch code {
		case 301, 307, 308:
			loc := hdr.Get("Location")
			if loc == "" {
				t.Errorf("T1 %s %s 返回 %d 却无 Location", tc.method, tc.path, code)
				continue
			}
			fCode, _, fBody := attackRawHTTP(t, addr, "GET", loc, "panel.example.com", proxyHeaders, "")
			if fCode != 401 && fCode != 403 && fCode != 404 {
				t.Errorf("T1 %s %s 重定向跟随 %s 期望 401/403/404，实际 %d body=%s", tc.method, tc.path, loc, fCode, fBody)
			}
			attackAssertNoLeak(t, "T1-follow:"+loc, fBody, localTok, secretHex, pwHash)
		case 400, 401, 403, 404, 405:
		default:
			t.Errorf("T1 %s %s 未登录请求返回异常状态码 %d body=%s", tc.method, tc.path, code, body)
		}
		attackAssertNoLeak(t, "T1:"+tc.path, body, localTok, secretHex, pwHash)
	}

	if got := opsCount.Load(); got != 0 {
		t.Errorf("T1 未授权探测期间操作层 Run 被执行了 %d 次，期望严格为 0", got)
	}
	if hashAfter := attackTreeHash(t, app.Base, "data/auth-audit"); hashBefore != hashAfter {
		t.Errorf("T1 探测前后数据目录哈希发生变化: before=%s after=%s", hashBefore, hashAfter)
	}

	// 即便本机 127.0.0.1 直连主 TCP 端口且携带真实有效 X-Token，访问 /_local/config 仍必须 403（严格限 local.sock）
	_, _ = app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModeLAN
		c.TrustedProxies = nil
		return nil
	})
	hashBeforeLocal := attackTreeHash(t, app.Base, "data/auth-audit")
	codeLocalTCP, _, _ := attackRawHTTP(t, addr, "POST", "/_local/config", "127.0.0.1", map[string]string{
		"X-Token":      localTok,
		"Content-Type": "application/json",
		"Origin":       "http://127.0.0.1",
	}, `{"listenMode":"public"}`)
	if codeLocalTCP != http.StatusForbidden {
		t.Errorf("主 TCP 端口携带有效 X-Token 访问 /_local/config 必须 403，实际 %d", codeLocalTCP)
	}
	if afterLocal := attackTreeHash(t, app.Base, "data/auth-audit"); afterLocal != hashBeforeLocal {
		t.Errorf("T1 主 TCP 端口访问 /_local/config 被拒后目录哈希不应变化")
	}
}

// TestAttack_T2_T3_CookieConfusionAndXFP 验证双 Cookie 混淆、跨端口/伪造 XFF 的 amh_local_media，
// 以及可信反代下 X-Forwarded-Proto 多头/逗号追加明文降级欺骗防护（F7）。
func TestAttack_T2_T3_CookieConfusionAndXFP(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e, localTok, _ := attackSeedEnv(t, app.ListenModePublic, []string{"127.0.0.1"}, []string{"panel.example.com"})
	_, validRawTok := sessions.Create("198.51.100.20", "TestBrowser/1.0", false)

	srv := httptest.NewServer(withAttackSimPeer(e.h, "127.0.0.1:42000"))
	defer srv.Close()
	client := &http.Client{Timeout: 3 * time.Second}

	doReq := func(method, path, host, simPeer string, headers map[string][]string, body string) (int, http.Header, string) {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req, err := http.NewRequest(method, srv.URL+path, rdr)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		if simPeer != "" {
			req.Header.Set("X-Test-Sim-Peer", simPeer)
		}
		for k, vals := range headers {
			for _, v := range vals {
				req.Header.Add(k, v)
			}
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header, string(b)
	}

	t.Run("T2_PublicHTTPS_RejectsPlainHTTPAmhSessionCookie", func(t *testing.T) {
		code, _, _ := doReq("GET", "/api/auth/me", "panel.example.com", "127.0.0.1:42001", map[string][]string{
			"X-Forwarded-For":   {"198.51.100.20"},
			"X-Forwarded-Proto": {"https"},
			"Cookie":            {sessionCookieHTTP + "=" + validRawTok},
		}, "")
		if code != http.StatusUnauthorized {
			t.Errorf("HTTPS/public 下仅带 amh_session 应回 401，实际 %d", code)
		}
	})

	t.Run("T2_DualCookies_InvalidHostCookieOverridesValidAmhSession", func(t *testing.T) {
		code, _, _ := doReq("GET", "/api/auth/me", "panel.example.com", "127.0.0.1:42002", map[string][]string{
			"X-Forwarded-For":   {"198.51.100.20"},
			"X-Forwarded-Proto": {"https"},
			"Cookie":            {sessionCookieHTTPS + "=forged_invalid_token; " + sessionCookieHTTP + "=" + validRawTok},
		}, "")
		if code != http.StatusUnauthorized {
			t.Errorf("伪造 __Host- 并存有效 amh_session 在 HTTPS 下必须拒绝 (401)，实际 %d", code)
		}
	})

	t.Run("T2_DuplicateSameNameCookie_FirstWinsOrRejected", func(t *testing.T) {
		code, _, _ := doReq("GET", "/api/auth/me", "panel.example.com", "127.0.0.1:42003", map[string][]string{
			"X-Forwarded-For":   {"198.51.100.20"},
			"X-Forwarded-Proto": {"https"},
			"Cookie":            {sessionCookieHTTPS + "=injected_prefix_bad; " + sessionCookieHTTPS + "=" + validRawTok},
		}, "")
		if code != http.StatusUnauthorized {
			t.Errorf("同名双 Cookie 首项无效时应认证失败 (401)，实际 %d", code)
		}
	})

	t.Run("T2_LocalMediaCookie_CrossPort_NonLoopback_And_XFF", func(t *testing.T) {
		_, _ = app.UpdateConfig(func(c *app.Config) error {
			c.ListenMode = app.ListenModeLAN
			c.TrustedProxies = nil
			return nil
		})
		t.Cleanup(func() {
			_, _ = app.UpdateConfig(func(c *app.Config) error {
				c.ListenMode = app.ListenModePublic
				c.TrustedProxies = []string{"127.0.0.1"}
				return nil
			})
		})
		mediaVal := localMediaCookieValue(localTok)
		code1, _, _ := doReq("GET", "/bg/wall.png", "127.0.0.1:27999", "127.0.0.1:42010", map[string][]string{
			"Cookie": {localMediaCookieName + "_27333=" + mediaVal},
		}, "")
		code2, _, _ := doReq("GET", "/bg/wall.png", "127.0.0.1:27333", "192.168.1.88:42011", map[string][]string{
			"Cookie": {localMediaCookieName + "_27333=" + mediaVal},
		}, "")
		code3, _, _ := doReq("GET", "/bg/wall.png", "127.0.0.1:27333", "127.0.0.1:42012", map[string][]string{
			"X-Forwarded-For": {"192.168.1.88"},
			"Cookie":          {localMediaCookieName + "_27333=" + mediaVal},
		}, "")
		code4, _, _ := doReq("GET", "/api/instances", "127.0.0.1:27333", "127.0.0.1:42013", map[string][]string{
			"Cookie": {localMediaCookieName + "_27333=" + mediaVal},
		}, "")
		if (code1 != 401 && code1 != 403) || (code2 != 401 && code2 != 403) || (code3 != 401 && code3 != 403) || code4 != 401 {
			t.Errorf("amh_local_media 边界失守: crossPort=%d nonLoopback=%d loopbackXFF=%d nonMediaAPI=%d", code1, code2, code3, code4)
		}
	})

	t.Run("T3_UntrustedPeer_CannotSpoofXFP", func(t *testing.T) {
		code, hdr, _ := doReq("POST", "/api/login", "panel.example.com", "203.0.113.55:42020", map[string][]string{
			"X-Forwarded-Proto": {"https"},
			"Content-Type":      {"application/json"},
			"Origin":            {"https://panel.example.com"},
		}, `{"password":"`+testStrongPass+`"}`)
		if code != http.StatusForbidden {
			t.Errorf("不可信对端伪造 X-Forwarded-Proto: https 在 public 模式下必须 403，实际 %d", code)
		}
		if strings.Contains(strings.Join(hdr.Values("Set-Cookie"), ";"), sessionCookieHTTPS) {
			t.Errorf("不可信对端明文连接绝不能签发 __Host- Cookie")
		}
	})

	t.Run("T3_F7_TrustedProxy_AppendedMultiValueXFP_PlaintextDowngrade", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			xfp  []string
			want []int
		}{
			{"CommaAppended_https_http", []string{"https, http"}, []int{403}},
			{"DualHeader_https_then_http", []string{"https", "http"}, []int{403}},
			{"SemicolonParam_https_x", []string{"https;x"}, []int{400}},
			{"EmptySegment_https_comma", []string{"https, "}, []int{400}},
			{"UnknownProto_ws", []string{"ws, https"}, []int{400}},
		} {
			code, hdr, body := doReq("POST", "/api/login", "panel.example.com", "127.0.0.1:42030", map[string][]string{
				"X-Forwarded-For":   {"198.51.100.77"},
				"X-Forwarded-Proto": tc.xfp,
				"Content-Type":      {"application/json"},
				"Origin":            {"https://panel.example.com"},
			}, `{"password":"`+testStrongPass+`"}`)
			cookies := strings.Join(hdr.Values("Set-Cookie"), "; ")
			t.Logf("[T3-F7] %s XFP=%v -> HTTP %d Set-Cookie=%q", tc.name, tc.xfp, code, cookies)
			ok := false
			for _, w := range tc.want {
				if code == w {
					ok = true
				}
			}
			if !ok {
				t.Errorf("%s (XFP=%v): 期望 %v，实际返回 HTTP %d Set-Cookie=%q body=%s",
					tc.name, tc.xfp, tc.want, code, cookies, strings.TrimSpace(body))
			}
		}
		// 多层合法 HTTPS 反代传递 "http, https"（外层客户端->CDN->内层可信反代以 https 转发）或 "https, https" 应取最右跳 https 正常识别
		codeOK, _, _ := doReq("GET", "/api/auth/probe", "panel.example.com", "127.0.0.1:42031", map[string][]string{
			"X-Forwarded-For":   {"198.51.100.77"},
			"X-Forwarded-Proto": {"http, https"},
		}, "")
		if codeOK != http.StatusOK {
			t.Errorf("X-Forwarded-Proto: http, https 最右跳为 https 时 /api/auth/probe 期望 200，实际 %d", codeOK)
		}
	})
}

// TestAttack_T4_CSRFTripleLayer 持真实登录拿到的有效会话 Cookie，对非幂等写接口验证三层 CSRF 防御与磁盘零改动。
func TestAttack_T4_CSRFTripleLayer(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e, _, _ := attackSeedEnv(t, app.ListenModePublic, nil, []string{"127.0.0.1"})
	certFile := filepath.Join(app.DataDir(), "t4.crt")
	keyFile := filepath.Join(app.DataDir(), "t4.key")
	makeTestCertFiles(t, certFile, keyFile, 401, time.Now())

	tlsSrv := httptest.NewUnstartedServer(withAttackSimPeer(e.h, "198.51.100.88:53100"))
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	tlsSrv.TLS = &tls.Config{Certificates: []tls.Certificate{pair}}
	tlsSrv.StartTLS()
	defer tlsSrv.Close()

	_, srvPort, _ := net.SplitHostPort(tlsSrv.Listener.Addr().String())
	hostPort := "127.0.0.1:" + srvPort
	origin := "https://" + hostPort
	_, _ = app.UpdateConfig(func(c *app.Config) error {
		c.TLSCertFile = certFile
		c.TLSKeyFile = keyFile
		c.AllowedHosts = []string{hostPort}
		return nil
	})

	hc := &http.Client{
		Timeout:   4 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
	}

	loginReq, _ := http.NewRequest("POST", tlsSrv.URL+"/api/login", strings.NewReader(`{"password":"`+testStrongPass+`"}`))
	loginReq.Host = hostPort
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.Header.Set("Origin", origin)
	loginResp, err := hc.Do(loginReq)
	if err != nil {
		t.Fatal(err)
	}
	loginBytes, _ := io.ReadAll(loginResp.Body)
	loginResp.Body.Close()
	if loginResp.StatusCode != 200 {
		t.Fatalf("T4 登录失败: HTTP %d %s", loginResp.StatusCode, loginBytes)
	}
	var loginData struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(loginBytes, &loginData); err != nil || loginData.Data.CSRFToken == "" {
		t.Fatalf("T4 解析 csrfToken 失败: %v %s", err, loginBytes)
	}
	var sessCookie *http.Cookie
	for _, c := range loginResp.Cookies() {
		if c.Name == sessionCookieHTTPS {
			sessCookie = c
		}
	}
	if sessCookie == nil {
		t.Fatalf("T4 登录未下发 %s Cookie", sessionCookieHTTPS)
	}
	csrf := loginData.Data.CSRFToken
	otherSession, _ := sessions.Create("198.51.100.99", "OtherDevice/1.0", false)

	hashBefore := attackTreeHash(t, app.Base, "data/auth-audit", "data/sessions.json")
	instHashBefore := attackTreeHash(t, app.ServersDir)
	opsCount := attackWrapOpsCounter(e.reg)

	routes := []struct {
		method string
		path   string
		body   string
	}{
		{"POST", "/api/instances", `{"name":"csrf服","core":"paper","mc":"1.21.4","eula":true}`},
		{"PUT", "/api/instances/生存服/settings", `{"xmxMb":1024}`},
		{"PUT", "/api/instances/生存服/properties", `{"pairs":[{"key":"motd","value":"csrf_test"}]}`},
		{"POST", "/api/tunnels", `{"provider":"custom","name":"t","serverAddr":"1.2.3.4","serverPort":7000,"remotePort":25565,"localPort":25565}`},
		{"PUT", "/api/config", `{"onboarded":true}`},
		{"POST", "/api/logout", `{}`},
	}

	mutations := []struct {
		name    string
		csrf    string
		origin  string
		referer string
		sfs     string
		ctype   string
	}{
		{"MissingCSRF", "", origin, "", "same-origin", "application/json"},
		{"WrongCSRF_OtherSession", otherSession.CSRFToken, origin, "", "same-origin", "application/json"},
		{"WrongCSRF_TruncatedByOne", csrf[:len(csrf)-1], origin, "", "same-origin", "application/json"},
		{"EvilOrigin_WithValidCSRF", csrf, "https://evil.example", "", "", "application/json"},
		{"NullOrigin_WithValidCSRF", csrf, "null", "", "", "application/json"},
		{"EvilReferer_NoOrigin_WithValidCSRF", csrf, "", "https://evil.example/attack.html", "", "application/json"},
		{"SecFetchSite_CrossSite", csrf, origin, "", "cross-site", "application/json"},
		{"SecFetchSite_SameSite", csrf, origin, "", "same-site", "application/json"},
		{"TextPlain_NoCSRF", "", origin, "", "", "text/plain"},
	}

	for _, rt := range routes {
		for _, mut := range mutations {
			req, _ := http.NewRequest(rt.method, tlsSrv.URL+rt.path, strings.NewReader(rt.body))
			req.Host = hostPort
			req.AddCookie(sessCookie)
			if mut.csrf != "" {
				req.Header.Set("X-CSRF-Token", mut.csrf)
			}
			if mut.origin != "" {
				req.Header.Set("Origin", mut.origin)
			}
			if mut.referer != "" {
				req.Header.Set("Referer", mut.referer)
			}
			if mut.sfs != "" {
				req.Header.Set("Sec-Fetch-Site", mut.sfs)
			}
			if mut.ctype != "" {
				req.Header.Set("Content-Type", mut.ctype)
			}
			resp, err := hc.Do(req)
			if err != nil {
				t.Fatalf("%s %s [%s]: %v", rt.method, rt.path, mut.name, err)
			}
			_, _ = io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != 403 {
				t.Errorf("T4 %s %s [%s] 期望 403，实际 %d", rt.method, rt.path, mut.name, resp.StatusCode)
			}
		}
	}

	tpReq, _ := http.NewRequest("PUT", tlsSrv.URL+"/api/instances/生存服/settings", strings.NewReader(`{"xmxMb":1024}`))
	tpReq.Host = hostPort
	tpReq.AddCookie(sessCookie)
	tpReq.Header.Set("X-CSRF-Token", csrf)
	tpReq.Header.Set("Origin", origin)
	tpReq.Header.Set("Content-Type", "text/plain")
	tpResp, err := hc.Do(tpReq)
	if err != nil {
		t.Fatal(err)
	}
	tpResp.Body.Close()
	if tpResp.StatusCode != http.StatusUnsupportedMediaType && tpResp.StatusCode != http.StatusForbidden {
		t.Errorf("Content-Type: text/plain 期望 415/403，实际 %d", tpResp.StatusCode)
	}

	if got := opsCount.Load(); got != 0 {
		t.Errorf("T4 跨站/缺令牌攻击期间操作层 Run 被执行了 %d 次，期望 0", got)
	}
	if len(e.reg.Pending("")) != 0 {
		t.Errorf("T4 不应产生任何待确认提案，实际 %d", len(e.reg.Pending("")))
	}
	if after := attackTreeHash(t, app.Base, "data/auth-audit", "data/sessions.json"); after != hashBefore {
		t.Errorf("T4 攻击前后数据目录哈希改变")
	}
	if afterInst := attackTreeHash(t, app.ServersDir); afterInst != instHashBefore {
		t.Errorf("T4 攻击前后实例目录哈希改变")
	}
}

// TestAttack_T10_T11_LocalTokenAndSessionTampering 验证 local.sock XFF 降级、在线/离线改密清会话、
// 以及 sessions.json 符号链接、非常规文件或 0666 宽权限篡改拒载。
func TestAttack_T10_T11_LocalTokenAndSessionTampering(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e, localTok, _ := attackSeedEnv(t, app.ListenModeLAN, nil, nil)

	t.Run("T10_LocalSockWithXFF_LosesDirectLocal", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/auth/me", nil)
		req = req.WithContext(mcp.WithLocalSocket(req.Context()))
		req.Host = "127.0.0.1"
		req.Header.Set("X-Token", localTok)
		req.Header.Set("X-Forwarded-For", "203.0.113.10")
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
			t.Errorf("local.sock 携带 XFF 时不得授予 DirectLocal 令牌身份，期望 401/403，实际 %d", rec.Code)
		}
	})

	t.Run("T11_OnlineLocalSockPasswd_ClearsActiveSession", func(t *testing.T) {
		_, rawTok := sessions.Create("192.168.1.50", "Phone/1.0", false)
		newHash, _ := bcrypt.GenerateFromPassword([]byte("NewStr0ng!Pass#99"), bcrypt.MinCost)
		req := httptest.NewRequest("POST", "/_local/passwd", strings.NewReader(`{"passwordHash":"`+string(newHash)+`"}`))
		req = req.WithContext(mcp.WithLocalSocket(req.Context()))
		req.Host = "127.0.0.1"
		req.Header.Set("X-Token", localTok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("/_local/passwd 失败: %d %s", rec.Code, rec.Body.String())
		}

		meReq := httptest.NewRequest("GET", "/api/auth/me", nil)
		meReq.Host = "192.168.1.10"
		meReq.RemoteAddr = "192.168.1.50:55001"
		meReq.AddCookie(&http.Cookie{Name: sessionCookieHTTP, Value: rawTok})
		meRec := httptest.NewRecorder()
		e.h.ServeHTTP(meRec, meReq)
		if meRec.Code != http.StatusUnauthorized {
			t.Errorf("在线改密后旧会话 Cookie 必须 401，实际 %d", meRec.Code)
		}
	})

	t.Run("T11_OfflinePasswordChangeAndRestart_InvalidatesOldSessionsJSON", func(t *testing.T) {
		_, oldRawTok := sessions.Create("192.168.1.60", "Laptop/1.0", false)
		offlineHash, _ := bcrypt.GenerateFromPassword([]byte("Offl1ne!Reset#2026"), bcrypt.MinCost)
		if _, err := app.UpdateConfig(func(c *app.Config) error {
			c.AccessPasswordHash = string(offlineHash)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		sessions = newSessionManager()

		meReq := httptest.NewRequest("GET", "/api/auth/me", nil)
		meReq.Host = "192.168.1.10"
		meReq.RemoteAddr = "192.168.1.60:55002"
		meReq.AddCookie(&http.Cookie{Name: sessionCookieHTTP, Value: oldRawTok})
		meRec := httptest.NewRecorder()
		e.h.ServeHTTP(meRec, meReq)
		t.Logf("[T11-Offline] Old cookie after offline password change + cold restart -> HTTP %d", meRec.Code)
		if meRec.Code != http.StatusUnauthorized {
			t.Errorf("离线修改 config.json 密码并重启后，旧 sessions.json 中的 Cookie 必须 401 作废，实际 %d", meRec.Code)
		}
	})

	t.Run("T11_SessionsJSON_SymlinkAndPermTamper", func(t *testing.T) {
		forgedRaw := "forged_session_token_test_0123456789abcdef"
		sum := sha256.Sum256([]byte(forgedRaw))
		now := time.Now().UTC()
		curDigest := digestPasswordHash(app.GetConfig().AccessPasswordHash)
		payload, _ := json.Marshal(map[string]any{
			"version":            1,
			"passwordHashDigest": curDigest,
			"sessions": []map[string]any{{
				"id":           "forged01",
				"tokenHash":    hex.EncodeToString(sum[:]),
				"csrfToken":    "csrf_forged_0123456789",
				"createdAt":    now.Format(time.RFC3339),
				"lastActiveAt": now.Format(time.RFC3339),
				"expiresAt":    now.Add(24 * time.Hour).Format(time.RFC3339),
			}},
		})
		extFile := filepath.Join(t.TempDir(), "external_sessions.json")
		if err := os.WriteFile(extFile, payload, 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(sessionsFilePath())
		if err := os.Symlink(extFile, sessionsFilePath()); err == nil {
			sessions = newSessionManager()
			meReq := httptest.NewRequest("GET", "/api/auth/me", nil)
			meReq.Host = "192.168.1.10"
			meReq.RemoteAddr = "192.168.1.61:55003"
			meReq.AddCookie(&http.Cookie{Name: sessionCookieHTTP, Value: forgedRaw})
			meRec := httptest.NewRecorder()
			e.h.ServeHTTP(meRec, meReq)
			if meRec.Code != http.StatusUnauthorized {
				t.Errorf("sessions.json 为符号链接时必须拒信并回 401，实际 %d", meRec.Code)
			}
			extAfter, _ := os.ReadFile(extFile)
			if string(extAfter) != string(payload) {
				t.Errorf("清理符号链接 sessions.json 时不得篡改其指向的外部目标文件内容")
			}
		}

		if runtime.GOOS != "windows" {
			if err := os.WriteFile(sessionsFilePath(), payload, 0o666); err != nil {
				t.Fatal(err)
			}
			_ = os.Chmod(sessionsFilePath(), 0o666)
			sessions = newSessionManager()
			meReq := httptest.NewRequest("GET", "/api/auth/me", nil)
			meReq.Host = "192.168.1.10"
			meReq.RemoteAddr = "192.168.1.62:55004"
			meReq.AddCookie(&http.Cookie{Name: sessionCookieHTTP, Value: forgedRaw})
			meRec := httptest.NewRecorder()
			e.h.ServeHTTP(meRec, meReq)
			if meRec.Code != http.StatusUnauthorized {
				t.Errorf("sessions.json 权限为 0666 时必须拒信并回 401，实际 %d", meRec.Code)
			}
			if st, serr := os.Lstat(sessionsFilePath()); serr == nil && st.Mode().Perm()&0o077 != 0 {
				t.Errorf("重建后的 sessions.json 权限应收敛为 0600，实际 %o", st.Mode().Perm())
			}
		}

		// 跨平台核验：将 sessions.json 替换为非常规文件（文件夹）时应安全拒载并恢复
		_ = os.Remove(sessionsFilePath())
		if err := os.Mkdir(sessionsFilePath(), 0o700); err != nil {
			t.Fatal(err)
		}
		sessions = newSessionManager()
		dirReq := httptest.NewRequest("GET", "/api/auth/me", nil)
		dirReq.Host = "192.168.1.10"
		dirReq.RemoteAddr = "192.168.1.63:55005"
		dirReq.AddCookie(&http.Cookie{Name: sessionCookieHTTP, Value: forgedRaw})
		dirRec := httptest.NewRecorder()
		e.h.ServeHTTP(dirRec, dirReq)
		if dirRec.Code != http.StatusUnauthorized {
			t.Errorf("sessions.json 为非常规文件时必须回 401，实际 %d", dirRec.Code)
		}
	})
}

// TestAttack_T12_T13_RateLimitAndSlowBody 验证 IPv6 /64 与 /48 分桶限流、10050 来源刷表不挤出既有封禁，
// 未登录慢请求体 <200ms 快速释放、登录慢请求体超时断开以及 SSE 长连接不被误杀。
func TestAttack_T12_T13_RateLimitAndSlowBody(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e, localTok, _ := attackSeedEnv(t, app.ListenModePublic, []string{"127.0.0.1"}, []string{"panel.example.com"})

	t.Run("T12_IPv6_64_Ban_48_GlobalStrict_And_10050_Eviction", func(t *testing.T) {
		resetLoginLimiterForTest()
		curNow := time.Now()
		loginLimiter.mu.Lock()
		loginLimiter.nowFn = func() time.Time { return curNow }
		loginLimiter.mu.Unlock()
		t.Cleanup(func() {
			loginLimiter.mu.Lock()
			loginLimiter.nowFn = time.Now
			loginLimiter.mu.Unlock()
			resetLoginLimiterForTest()
		})

		var lastBanned bool
		for i := 1; i <= 5; i++ {
			ip := netip.MustParseAddr(fmt.Sprintf("2001:db8:abcd:0012::%x", i))
			_, banned, _ := loginLimiter.RecordFailure(ip, "Bot/1.0")
			lastBanned = banned
			curNow = curNow.Add(15 * time.Second)
		}
		if !lastBanned {
			t.Fatalf("同一 IPv6 /64 第 5 次失败应触发 15m 封禁")
		}
		req6 := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"wrong"}`))
		req6.Host = "panel.example.com"
		req6.RemoteAddr = "127.0.0.1:43000"
		req6.Header.Set("X-Forwarded-For", "1.1.1.1, 2001:db8:abcd:0012::9999")
		req6.Header.Set("X-Forwarded-Proto", "https")
		req6.Header.Set("Origin", "https://panel.example.com")
		req6.Header.Set("Content-Type", "application/json")
		rec6 := httptest.NewRecorder()
		e.h.ServeHTTP(rec6, req6)
		if rec6.Code != http.StatusTooManyRequests {
			t.Errorf("同一 /64 轮换 IP 应被 429 拦截，实际 %d", rec6.Code)
		}

		prevReady := app.StorageReady()
		app.SetStorageReady(false)
		for i := 0; i < maxTrackedSources+50; i++ {
			b1 := byte((i >> 16) & 0xff)
			b2 := byte((i >> 8) & 0xff)
			b3 := byte(i & 0xff)
			ip := netip.AddrFrom4([4]byte{11, b1, b2, b3})
			loginLimiter.RecordFailure(ip, "Flood/1.0")
		}
		app.SetStorageReady(prevReady)

		if allowedAfterFlood, _, _ := loginLimiter.CheckBeforeBcrypt(netip.MustParseAddr("2001:db8:abcd:0012::dead")); allowedAfterFlood {
			t.Errorf("10050 来源刷表后既有封禁记录被挤出，限流被绕过")
		}

		for i := 1; i <= 3; i++ {
			ip := netip.MustParseAddr(fmt.Sprintf("2001:db8:7777:%04x::1", i))
			ok, _, _ := loginLimiter.CheckBeforeBcrypt(ip)
			if i == 3 && ok {
				t.Errorf("全局严防期下同一 /48 轮换第 3 个 /64 应被限流拦截")
			}
		}
	})

	t.Run("T13_SlowBodyFastReject_LoginBodyDeadline_And_SSESurvives", func(t *testing.T) {
		oldIdle := worldUploadIdle
		oldNonUpload := nonUploadBodyReadTimeout
		worldUploadIdle = 250 * time.Millisecond
		nonUploadBodyReadTimeout = 250 * time.Millisecond
		t.Cleanup(func() {
			worldUploadIdle = oldIdle
			nonUploadBodyReadTimeout = oldNonUpload
		})

		spoolDir := t.TempDir()
		t.Setenv("TMP", spoolDir)
		t.Setenv("TEMP", spoolDir)
		t.Setenv("TMPDIR", spoolDir)

		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		srv := &http.Server{
			Handler:           withAttackSimPeer(e.h, "127.0.0.1:44000"),
			ReadHeaderTimeout: 300 * time.Millisecond,
			IdleTimeout:       2 * time.Second,
		}
		go func() { _ = srv.Serve(ln) }()
		t.Cleanup(func() { _ = srv.Close() })
		tcpAddr := ln.Addr().String()

		// (A) 未登录对上传路由与非上传 POST /api/instances 只发请求头不发 body：必须在 <200ms 内立即吐出 401 并释放连接！
		for _, path := range []string{"/api/import/modpack", "/api/transfer/upload", "/api/world/upload", "/api/instances"} {
			conn, err := net.DialTimeout("tcp", tcpAddr, 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			_ = conn.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
			start := time.Now()
			ct := "multipart/form-data; boundary=testbound"
			cl := int64(100) << 30
			if path == "/api/instances" {
				ct = "application/json"
				cl = 512
			}
			rawHdr := fmt.Sprintf("POST %s HTTP/1.1\r\nHost: panel.example.com\r\nX-Forwarded-For: 203.0.113.77\r\nX-Forwarded-Proto: https\r\nOrigin: https://panel.example.com\r\nContent-Type: %s\r\nContent-Length: %d\r\n\r\n",
				path, ct, cl)
			if _, err := conn.Write([]byte(rawHdr)); err != nil {
				conn.Close()
				t.Fatal(err)
			}
			resp, rerr := http.ReadResponse(bufio.NewReader(conn), nil)
			elapsed := time.Since(start)
			if rerr != nil {
				conn.Close()
				t.Errorf("T13 未登录只发头不发 body 访问 %s 被挂住 (%v, elapsed=%v)", path, rerr, elapsed)
				continue
			}
			_, _ = io.ReadAll(resp.Body)
			resp.Body.Close()
			conn.Close()
			t.Logf("[T13] Unauth headers-only POST %-24s -> HTTP %d in %v", path, resp.StatusCode, elapsed)
			if resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("T13 %s 期望立即返回 401，实际 %d", path, resp.StatusCode)
			}
			if elapsed > 200*time.Millisecond {
				t.Errorf("T13 %s 未登录拒绝响应耗时 %v 超过 200ms，存在慢请求体阻塞", path, elapsed)
			}
		}

		if entries, _ := os.ReadDir(spoolDir); len(entries) != 0 {
			t.Errorf("未登录上传在 TMPDIR 留下了文件: %v", entries)
		}
		if entries, _ := os.ReadDir(app.CacheDir); len(entries) != 0 {
			t.Errorf("未登录上传在 CacheDir 留下了文件: %v", entries)
		}

		// (B) POST /api/login 只发头不发正文：由 guardRequestBody 在 nonUploadBodyReadTimeout (250ms) 到期后及时断开返回错误响应
		loginConn, err := net.DialTimeout("tcp", tcpAddr, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer loginConn.Close()
		_ = loginConn.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
		loginStart := time.Now()
		loginHdr := "POST /api/login HTTP/1.1\r\nHost: panel.example.com\r\nX-Forwarded-For: 203.0.113.88\r\nX-Forwarded-Proto: https\r\nOrigin: https://panel.example.com\r\nContent-Type: application/json\r\nContent-Length: 64\r\n\r\n"
		_, _ = loginConn.Write([]byte(loginHdr))
		loginResp, loginErr := http.ReadResponse(bufio.NewReader(loginConn), nil)
		loginElapsed := time.Since(loginStart)
		t.Logf("[T13] POST /api/login headers-only -> err=%v elapsed=%v", loginErr, loginElapsed)
		if loginErr == nil {
			loginResp.Body.Close()
		}
		if loginElapsed > time.Second {
			t.Errorf("T13 POST /api/login 慢请求体未在 nonUploadBodyReadTimeout 内释放: elapsed=%v", loginElapsed)
		}

		// (C) SSE 长连接存活核验：持续超过 2*nonUploadBodyReadTimeout (550ms) 仍不得被 guardRequestBody 误杀！
		_, sseCookie := sessions.Create("198.51.100.90", "AdminSSE/1.0", false)
		sseCtx, sseCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer sseCancel()
		sseReq, _ := http.NewRequestWithContext(sseCtx, "GET", "http://"+tcpAddr+"/api/instances/生存服/console", nil)
		sseReq.Host = "panel.example.com"
		sseReq.Header.Set("X-Forwarded-For", "198.51.100.90")
		sseReq.Header.Set("X-Forwarded-Proto", "https")
		sseReq.AddCookie(&http.Cookie{Name: sessionCookieHTTPS, Value: sseCookie, Secure: true})
		_ = localTok

		sseResp, err := (&http.Client{}).Do(sseReq)
		if err != nil {
			t.Fatalf("SSE 连接建立失败: %v", err)
		}
		defer sseResp.Body.Close()
		if sseResp.StatusCode != 200 {
			t.Fatalf("SSE HTTP %d", sseResp.StatusCode)
		}
		// 等待 550ms（超过 2 倍 nonUploadBodyReadTimeout=250ms），然后确认连接仍可读而非 EOF/timeout
		time.Sleep(550 * time.Millisecond)
		instObj, _ := e.mgr.Get("生存服")
		instObj.Console.Append("sse-alive-after-timeout")
		lineCh := make(chan string, 1)
		go func() {
			sc := bufio.NewScanner(sseResp.Body)
			for sc.Scan() {
				txt := sc.Text()
				if strings.Contains(txt, "sse-alive-after-timeout") {
					lineCh <- txt
					return
				}
			}
			close(lineCh)
		}()
		select {
		case gotLine := <-lineCh:
			if gotLine == "" {
				t.Errorf("SSE 长连接在超过 nonUploadBodyReadTimeout 后被意外关闭")
			} else {
				t.Logf("[T13-SSE] SSE stream alive past 2x body timeout, received event")
			}
		case <-time.After(time.Second):
			t.Errorf("SSE 长连接超过 1s 未收到推送行")
		}
	})
}

// TestAttack_T20_HostAndProxyHeaders 验证 public 与 lan 模式下的 Host / X-Forwarded-Host 不一致、
// 双头、逗号拼接、非法字符、未登记域名拦截与操作层零执行。
func TestAttack_T20_HostAndProxyHeaders(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e, _, _ := attackSeedEnv(t, app.ListenModePublic, []string{"127.0.0.1"}, []string{"panel.example.com"})
	opsCount := attackWrapOpsCounter(e.reg)

	cases := []struct {
		name string
		host string
		xfh  []string
		want []int
	}{
		{"EvilHost_NoXFH", "evil.example.com", nil, []int{403}},
		{"AllowedHost_EvilXFH_Mismatch", "panel.example.com", []string{"evil.example.com"}, []int{403}},
		{"EvilHost_AllowedXFH_Mismatch", "evil.example.com", []string{"panel.example.com"}, []int{403}},
		{"DualXFH_Headers", "panel.example.com", []string{"panel.example.com", "evil.example.com"}, []int{400}},
		{"CommaXFH_Header", "panel.example.com", []string{"panel.example.com, evil.example.com"}, []int{400}},
		{"TrailingDotHost", "panel.example.com.", nil, []int{403}},
		{"WrongPortHost", "panel.example.com:8443", nil, []int{403}},
		{"IPv6ZoneHost", "[fe80::1%25eth0]", nil, []int{403}},
		{"SlashInHost", "panel.example.com/evil", nil, []int{403, 400}},
		{"SpaceInHost", "panel.example.com evil", nil, []int{403, 400}},
	}

	for _, tc := range cases {
		req := httptest.NewRequest("GET", "/api/app", nil)
		req.Host = tc.host
		req.RemoteAddr = "127.0.0.1:45000"
		req.Header.Set("X-Forwarded-For", "198.51.100.25")
		req.Header.Set("X-Forwarded-Proto", "https")
		for _, h := range tc.xfh {
			req.Header.Add("X-Forwarded-Host", h)
		}
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		matched := false
		for _, w := range tc.want {
			if rec.Code == w {
				matched = true
			}
		}
		if !matched {
			t.Errorf("T20 %s 期望 %v，实际 %d body=%s", tc.name, tc.want, rec.Code, rec.Body.String())
		}
	}

	oldLookup := lookupLANHostIPs
	lookupLANHostIPs = func(_ context.Context, _ string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
	}
	t.Cleanup(func() { lookupLANHostIPs = oldLookup })
	_, _ = app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModeLAN
		c.TrustedProxies = nil
		c.AllowedHosts = nil
		return nil
	})
	lanReq := httptest.NewRequest("GET", "/api/app", nil)
	lanReq.Host = "rebind.attacker.example"
	lanReq.RemoteAddr = "192.168.1.33:45100"
	lanRec := httptest.NewRecorder()
	e.h.ServeHTTP(lanRec, lanReq)
	if lanRec.Code != http.StatusForbidden {
		t.Errorf("LAN 模式未登记公网解析域名应回 403，实际 %d", lanRec.Code)
	}

	if got := opsCount.Load(); got != 0 {
		t.Errorf("T20 非法 Host/XFH 探测期间操作层 Run 被执行了 %d 次，期望 0", got)
	}
}
