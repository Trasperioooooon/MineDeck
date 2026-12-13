package web

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"runtime"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/mcp"
)

func TestRemoteAdminGatedToLinuxPlatform(t *testing.T) {
	if runtime.GOOS == "linux" {
		t.Skip("非 Linux 平台门禁测试仅在非 Linux 上验证默认 RemoteAdmin=false")
	}
	e := newFullEnv(t)

	// 默认非 Linux：会话存在，但 RemoteAdmin 必须为 false
	recMe := e.call(t, "GET", "/api/auth/me", "", 200, fromLAN)
	if !strings.Contains(recMe.Body.String(), `"remoteAdmin":false`) || !strings.Contains(recMe.Body.String(), `"local":false`) {
		t.Fatalf("非 Linux 下 /api/auth/me 应返回 local=false, remoteAdmin=false：%s", recMe.Body.String())
	}
	e.call(t, "GET", "/api/creating-leftovers", "", 403, fromLAN)
	e.call(t, "PUT", "/api/ai/assistant", `{"lan":true}`, 403, fromLAN)
	ip := "/api/instances/%E7%94%9F%E5%AD%98%E6%9C%8D"
	e.call(t, "PUT", ip+"/gameai", `{"enabled":true}`, 403, fromLAN)
	e.call(t, "POST", ip+"/gameai/whitelist", `{"players":["Steve"]}`, 403, fromLAN)
	e.call(t, "POST", ip+"/import-pending", `{"items":[{"id":"p1","act":"skip"}]}`, 403, fromLAN)

	// 模拟 Linux 平台开关开启后，RemoteAdmin 放行
	oldForce := testForceLinuxRemoteAdmin
	testForceLinuxRemoteAdmin = true
	t.Cleanup(func() { testForceLinuxRemoteAdmin = oldForce })

	recMeLinux := e.call(t, "GET", "/api/auth/me", "", 200, fromLAN)
	if !strings.Contains(recMeLinux.Body.String(), `"remoteAdmin":true`) {
		t.Fatalf("模拟 Linux 下 /api/auth/me 应返回 remoteAdmin=true：%s", recMeLinux.Body.String())
	}
	e.call(t, "GET", "/api/creating-leftovers", "", 200, fromLAN)
	e.call(t, "PUT", "/api/ai/assistant", `{"lan":true}`, 200, fromLAN)
	e.call(t, "PUT", ip+"/gameai", `{"enabled":true}`, 200, fromLAN)
	e.call(t, "POST", ip+"/gameai/whitelist", `{"players":["Steve"]}`, 200, fromLAN)
	if rec := e.call(t, "POST", ip+"/import-pending", `{"items":[{"id":"p1","act":"local","path":"C:\\a.jar"}]}`, 403, fromLAN); !strings.Contains(rec.Body.String(), "禁止传入主机本地路径") {
		t.Fatalf("Linux RemoteAdmin 传主机本地路径应拦截：%s", rec.Body)
	}
	if rec := e.call(t, "POST", ip+"/import-pending", `{"items":[{"id":"p1","act":"skip"}]}`, 400, fromLAN); !strings.Contains(rec.Body.String(), "没有整合包里没装上的文件") {
		t.Fatalf("Linux RemoteAdmin skip 分支应进入业务校验：%s", rec.Body)
	}
}

func TestLANHostCheckAndChinese403Responses(t *testing.T) {
	e := newFullEnv(t)

	oldIfFn := interfaceAddrsFn
	oldLookup := lookupLANHostIPs
	resetLocalInterfaceIPsCacheForTest()
	t.Cleanup(func() {
		interfaceAddrsFn = oldIfFn
		lookupLANHostIPs = oldLookup
		resetLocalInterfaceIPsCacheForTest()
	})
	interfaceAddrsFn = func() ([]net.Addr, error) {
		return []net.Addr{
			&net.IPNet{IP: net.ParseIP("192.168.1.10"), Mask: net.CIDRMask(24, 32)},
			&net.IPNet{IP: net.ParseIP("100.64.5.8"), Mask: net.CIDRMask(10, 32)},
		}, nil
	}
	lookupLANHostIPs = func(_ context.Context, host string) ([]netip.Addr, error) {
		switch host {
		case "my-pc.lan":
			return []netip.Addr{netip.MustParseAddr("192.168.1.10")}, nil
		case "mypc.tailnet.ts.net":
			return []netip.Addr{netip.MustParseAddr("100.64.5.8")}, nil
		case "dual-public.lan":
			return []netip.Addr{netip.MustParseAddr("192.168.1.10"), netip.MustParseAddr("203.0.113.9")}, nil
		case "other-host.lan":
			return []netip.Addr{netip.MustParseAddr("192.168.1.99")}, nil
		case "evil.example.com":
			return []netip.Addr{netip.MustParseAddr("203.0.113.9")}, nil
		default:
			return nil, fmt.Errorf("no such host: %s", host)
		}
	}

	for _, okHost := range []string{"my-pc:27333", "server01", "my-pc.lan:27333", "mypc.tailnet.ts.net", "my-nas.local:27333", "192.168.1.10:27333"} {
		e.call(t, "GET", "/api/app", "", 200, fromLAN, func(r *http.Request) {
			r.Host = okHost
		})
	}
	for _, badHost := range []string{"evil.example.com:27333", "dual-public.lan:27333", "other-host.lan", "2130706433", "0x7f000001"} {
		rec := e.call(t, "GET", "/api/app", "", 403, fromLAN, func(r *http.Request) {
			r.Host = badHost
		})
		body := rec.Body.String()
		if strings.Contains(body, "forbidden host") {
			t.Fatalf("Host %q 被拒不应再返回英文 forbidden host：%s", badHost, body)
		}
		if !strings.Contains(body, "minedeck config --allowed-hosts") || !strings.Contains(body, "局域网 IP") {
			t.Fatalf("API Host 403 应返回中文指引 JSON，实际：%s", body)
		}
	}

	// 浏览器页面请求被拒时返回 UTF-8 中文 HTML 说明页（且做 HTML 转义）
	pageReq := httptest.NewRequest(http.MethodGet, "/", nil)
	pageReq.RemoteAddr = "192.168.1.23:52000"
	pageReq.Host = "evil<script>.example.com:27333"
	pageRec := httptest.NewRecorder()
	e.h.ServeHTTP(pageRec, pageReq)
	if pageRec.Code != http.StatusForbidden {
		t.Fatalf("浏览器坏 Host 应回 403，实际 %d", pageRec.Code)
	}
	ct := pageRec.Header().Get("Content-Type")
	if !strings.Contains(ct, "text/html") || !strings.Contains(ct, "utf-8") {
		t.Fatalf("浏览器 Host 403 Content-Type 应为 UTF-8 HTML，实际 %q", ct)
	}
	htmlBody := pageRec.Body.String()
	if strings.Contains(htmlBody, "forbidden host") || strings.Contains(htmlBody, "<script>") {
		t.Fatalf("HTML 403 不应包含 forbidden host 或未转义脚本：%s", htmlBody)
	}
	if !strings.Contains(htmlBody, "minedeck config --allowed-hosts") || !strings.Contains(htmlBody, "局域网 IP") {
		t.Fatalf("HTML 403 应含中文提示与 config 命令：%s", htmlBody)
	}
}

func TestTrustedProxiesRejectZeroPrefix(t *testing.T) {
	e := newSecurityEnv(t)
	tok, err := LoadOrCreateLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	setLocalToken(tok)

	// ParseTrustedProxies 过滤 /0 全网段与 IPv4-mapped IPv6 <= /96 等效全网段，仅保留安全项并正确归一化
	parsed := ParseTrustedProxies([]string{
		"0.0.0.0/0", "::/0",
		"::ffff:0.0.0.0/0", "::ffff:0.0.0.0/1", "::ffff:0.0.0.0/16",
		"::ffff:0.0.0.0/64", "::ffff:0.0.0.0/95", "::ffff:0.0.0.0/96",
		"127.0.0.1", "::ffff:127.0.0.1/128",
	})
	if len(parsed) != 2 ||
		!parsed[0].IsValid() || parsed[0] != netip.MustParsePrefix("127.0.0.1/32") ||
		!parsed[1].IsValid() || parsed[1] != netip.MustParsePrefix("127.0.0.1/32") {
		t.Fatalf("ParseTrustedProxies 必须忽略全网段且保留合法 IPv4-mapped 窄前缀，实际：%v", parsed)
	}

	// 合法的 IPv4-mapped IPv6 窄前缀（> /96）应通过校验并归一化为对应 IPv4 前缀
	narrow, err := app.ParseAndValidateTrustedProxies([]string{"::ffff:127.0.0.1/128", "::ffff:10.0.0.0/104"})
	if err != nil || len(narrow) != 2 ||
		!narrow[0].IsValid() || narrow[0] != netip.MustParsePrefix("127.0.0.1/32") ||
		!narrow[1].IsValid() || narrow[1] != netip.MustParsePrefix("10.0.0.0/8") {
		t.Fatalf("合法 IPv4-mapped 窄前缀应归一化为 IPv4 前缀，实际 narrow=%v err=%v", narrow, err)
	}

	badLists := [][]string{
		{"0.0.0.0/0"},
		{"::/0"},
		{"::ffff:0.0.0.0/0"},
		{"::ffff:0.0.0.0/1"},
		{"::ffff:0.0.0.0/16"},
		{"::ffff:0.0.0.0/64"},
		{"::ffff:0.0.0.0/95"},
		{"::ffff:0.0.0.0/96"},
		{"127.0.0.1", "0.0.0.0/0"},
		{"127.0.0.1", "::/0"},
	}
	for _, badList := range badLists {
		if err := ValidateTrustedProxies(badList); err == nil || !strings.Contains(err.Error(), "全网段") {
			t.Errorf("ValidateTrustedProxies(%v) 应明确报错解释原因，实际：%v", badList, err)
		}
		if _, err := app.UpdateConfig(func(c *app.Config) error {
			c.TrustedProxies = append([]string(nil), badList...)
			return nil
		}); err == nil {
			t.Errorf("app.UpdateConfig 不应允许设置 %v", badList)
		}

		quoted := make([]string, len(badList))
		for i, item := range badList {
			quoted[i] = fmt.Sprintf("%q", item)
		}
		req := httptest.NewRequest(http.MethodPost, "http://localhost/_local/config", strings.NewReader(fmt.Sprintf(`{"trustedProxies":[%s]}`, strings.Join(quoted, ","))))
		req = req.WithContext(mcp.WithLocalSocket(req.Context()))
		req.RemoteAddr = "@"
		req.Host = "localhost"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Token", tok)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "全网段") {
			t.Errorf("/_local/config 提交 %v 应回 400 并说明原因，实际 %d: %s", badList, rec.Code, rec.Body.String())
		}
	}
}

func TestAuthAuditRingProtectsCriticalEventsAndAlertRules(t *testing.T) {
	_ = newSecurityEnv(t)
	clearUnseenAlerts()

	appendAuthAudit(AuthAuditEvent{Event: "login_success", IP: "198.51.100.1", Device: "Windows", Detail: ""})
	appendAuthAudit(AuthAuditEvent{Event: "login_success", IP: "198.51.100.2", Device: "Windows", Detail: "新地址登录成功"})
	if got := getUnseenAlertCount(); got != 0 {
		t.Fatalf("正常新地址登录成功不应触发异常安全警报，unseenAuthAlerts=%d", got)
	}
	appendAuthAudit(AuthAuditEvent{Event: "ban_triggered", IP: "203.0.113.5", Device: "bot", Detail: "触发临时封禁"})
	appendAuthAudit(AuthAuditEvent{Event: "session_revoked", IP: "198.51.100.2", Device: "Windows", Detail: "撤销"})
	appendAuthAudit(AuthAuditEvent{Event: "password_reset", IP: "127.0.0.1", Device: "MineDeck CLI", Detail: "重置"})
	if got := getUnseenAlertCount(); got < 2 {
		t.Fatalf("ban_triggered / session_revoked 应计入异常安全警报，实际 unseenAuthAlerts=%d", got)
	}

	// 从不同 IPv6 /64 洪泛 600 次 login_failed
	for i := 0; i < 600; i++ {
		ip := fmt.Sprintf("2001:db8:%x::1", i+1)
		appendAuthAudit(AuthAuditEvent{Event: "login_failed", IP: ip, Device: "bot"})
	}

	evs := readAuthAuditEvents()
	if len(evs) > authAuditMaxLines {
		t.Fatalf("审计日志总行数超过上限：%d > %d", len(evs), authAuditMaxLines)
	}
	seen := map[string]int{}
	for _, ev := range evs {
		seen[ev.Event]++
	}
	for _, mustKeep := range []string{"login_success", "ban_triggered", "session_revoked", "password_reset"} {
		if seen[mustKeep] == 0 {
			t.Fatalf("600 条失败登录洪泛后关键事件 %q 被顶掉了！counts=%v", mustKeep, seen)
		}
	}
}

func TestAuthAuditGetDoesNotClearAlerts(t *testing.T) {
	e := newFullEnv(t)
	clearUnseenAlerts()
	appendAuthAudit(AuthAuditEvent{Event: "ban_triggered", IP: "203.0.113.9", Device: "bot", Detail: "触发临时封禁"})
	if got := getUnseenAlertCount(); got != 1 {
		t.Fatalf("前置条件异常：unseenAlerts 应为 1，实际=%d", got)
	}

	// GET /api/auth/audit 必须严格只读，即使传了 markSeen=1 也不能清零未读计数
	recGet := e.call(t, "GET", "/api/auth/audit?markSeen=1", "", 200)
	if !strings.Contains(recGet.Body.String(), `"unseenAlerts":1`) {
		t.Fatalf("GET /api/auth/audit?markSeen=1 不应清空未读警报：%s", recGet.Body.String())
	}
	if got := getUnseenAlertCount(); got != 1 {
		t.Fatalf("GET /api/auth/audit?markSeen=1 后 unseenAlerts 应仍为 1，实际=%d", got)
	}

	// 只有 POST /api/auth/audit/seen 才会显式标为已读
	recPost := e.call(t, "POST", "/api/auth/audit/seen", "", 200)
	if !strings.Contains(recPost.Body.String(), `"unseenAlerts":0`) {
		t.Fatalf("POST /api/auth/audit/seen 应清零 unseenAlerts：%s", recPost.Body.String())
	}
	if got := getUnseenAlertCount(); got != 0 {
		t.Fatalf("POST /api/auth/audit/seen 后 unseenAlerts 应为 0，实际=%d", got)
	}
}

func TestLocalMediaCookieIsolatedByPort(t *testing.T) {
	e := newFullEnv(t)

	getCookieOnPort := func(port string) *http.Cookie {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/app", nil)
		req.Host = "127.0.0.1:" + port
		req.RemoteAddr = "127.0.0.1:52000"
		req.Header.Set("X-Token", Token)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("port %s GET /api/app code=%d", port, rec.Code)
		}
		wantName := localMediaCookieName + "_" + port
		for _, c := range rec.Result().Cookies() {
			if c.Name == wantName {
				return c
			}
		}
		t.Fatalf("port %s 应下发 %s，实际 cookies=%v", port, wantName, rec.Result().Cookies())
		return nil
	}

	c1 := getCookieOnPort("27333")
	c2 := getCookieOnPort("27334")
	if c1.Name == c2.Name {
		t.Fatalf("不同端口的媒体 Cookie 名必须隔离：%s vs %s", c1.Name, c2.Name)
	}

	// 带着 27333 的 Cookie 访问 27333 的壁纸流应放行，访问 27334 的壁纸/SSE 均因 Cookie 名不匹配而未鉴权（401），而 27334 自己的 Cookie 可放行 27334
	okReq := httptest.NewRequest(http.MethodGet, "/bg/x.png", nil)
	okReq.Host = "127.0.0.1:27333"
	okReq.RemoteAddr = "127.0.0.1:52000"
	okReq.Header.Set("Sec-Fetch-Site", "same-origin")
	okReq.AddCookie(c1)
	okRec := httptest.NewRecorder()
	e.h.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("对应端口的媒体 Cookie 应放行，实际 %d", okRec.Code)
	}

	ok2Req := httptest.NewRequest(http.MethodGet, "/bg/x.png", nil)
	ok2Req.Host = "127.0.0.1:27334"
	ok2Req.RemoteAddr = "127.0.0.1:52000"
	ok2Req.Header.Set("Sec-Fetch-Site", "same-origin")
	ok2Req.AddCookie(c2)
	ok2Rec := httptest.NewRecorder()
	e.h.ServeHTTP(ok2Rec, ok2Req)
	if ok2Rec.Code != http.StatusOK {
		t.Fatalf("27334 端口自己的媒体 Cookie 应放行，实际 %d", ok2Rec.Code)
	}

	for _, path := range []string{"/bg/x.png", "/api/mcp/events"} {
		wrongPortReq := httptest.NewRequest(http.MethodGet, path, nil)
		wrongPortReq.Host = "127.0.0.1:27334"
		wrongPortReq.RemoteAddr = "127.0.0.1:52000"
		wrongPortReq.Header.Set("Sec-Fetch-Site", "same-origin")
		wrongPortReq.AddCookie(c1)
		wrongPortRec := httptest.NewRecorder()
		e.h.ServeHTTP(wrongPortRec, wrongPortReq)
		if wrongPortRec.Code != http.StatusUnauthorized {
			t.Fatalf("跨端口携带另一端口的媒体 Cookie 访问 %s 应回 401，实际 %d", path, wrongPortRec.Code)
		}
	}
}

func TestSecurityResponseHeadersAndHSTS(t *testing.T) {
	e := newFullEnv(t)

	// 明文 HTTP 响应：包含三项基础安全头，绝不带 Strict-Transport-Security
	httpReq := httptest.NewRequest(http.MethodGet, "/api/app", nil)
	httpReq.Host = "127.0.0.1:27333"
	httpReq.RemoteAddr = "127.0.0.1:52000"
	httpReq.Header.Set("X-Token", Token)
	httpRec := httptest.NewRecorder()
	e.h.ServeHTTP(httpRec, httpReq)
	for k, want := range map[string]string{
		"X-Frame-Options":        "DENY",
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "no-referrer",
	} {
		if got := httpRec.Header().Get(k); got != want {
			t.Errorf("HTTP 响应缺少安全头 %s=%q，实际 %q", k, want, got)
		}
	}
	if hsts := httpRec.Header().Get("Strict-Transport-Security"); hsts != "" {
		t.Errorf("明文 HTTP 不应下发 Strict-Transport-Security，实际 %q", hsts)
	}

	// HTTPS 响应（无论直连 TLS 还是可信反代 X-Forwarded-Proto: https）：同时带 HSTS
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.TrustedProxies = []string{"127.0.0.1"}
		c.AllowedHosts = []string{"panel.example.com"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	httpsReq := httptest.NewRequest(http.MethodGet, "https://panel.example.com/api/app", nil)
	httpsReq.RemoteAddr = "127.0.0.1:4567"
	httpsReq.Host = "panel.example.com"
	httpsReq.Header.Set("X-Forwarded-For", "192.168.1.50")
	httpsReq.Header.Set("X-Forwarded-Proto", "https")
	httpsRec := httptest.NewRecorder()
	e.h.ServeHTTP(httpsRec, httpsReq)
	for k, want := range map[string]string{
		"X-Frame-Options":           "DENY",
		"X-Content-Type-Options":    "nosniff",
		"Referrer-Policy":           "no-referrer",
		"Strict-Transport-Security": "max-age=31536000",
	} {
		if got := httpsRec.Header().Get(k); got != want {
			t.Errorf("HTTPS 响应缺少安全头 %s=%q，实际 %q", k, want, got)
		}
	}
}

func TestSessionIdle7dAndAbsolute30dExpiryWithClock(t *testing.T) {
	_ = newSecurityEnv(t)
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	sm := newSessionManager()
	sm.nowFn = func() time.Time { return now }

	// 1. 7 天不活动过期
	rec, tok := sm.Create("192.168.1.20", "Chrome", false)
	now = now.Add(7*24*time.Hour - time.Minute)
	if got, ok := sm.Authenticate(tok, "192.168.1.20"); !ok || got.ID != rec.ID {
		t.Fatalf("未满 7 天时会话应保持有效且刷新 LastActiveAt")
	}
	// 上一步已刷新 LastActiveAt，此时即使距 CreatedAt 已超过 7 天仍应有效
	now = now.Add(6 * 24 * time.Hour)
	if _, ok := sm.Authenticate(tok, "192.168.1.20"); !ok {
		t.Fatalf("活跃续期后距首次创建超 7 天但未闲置超 7 天应仍有效")
	}
	// 闲置超过 7 天：立即过期
	now = now.Add(7*24*time.Hour + time.Second)
	if _, ok := sm.Authenticate(tok, "192.168.1.20"); ok {
		t.Fatalf("闲置超过 7 天后会话必须过期失效")
	}

	// 2. 30 天绝对寿命过期（即使持续活跃也必过期）
	rec2, tok2 := sm.Create("192.168.1.21", "Chrome", false)
	createdAt := now
	for day := 1; day < 30; day += 3 {
		now = createdAt.Add(time.Duration(day) * 24 * time.Hour)
		if got, ok := sm.Authenticate(tok2, "192.168.1.21"); !ok || got.ID != rec2.ID {
			t.Fatalf("第 %d 天持续活跃的会话应仍有效", day)
		}
	}
	now = createdAt.Add(30*24*time.Hour + time.Second)
	if _, ok := sm.Authenticate(tok2, "192.168.1.21"); ok {
		t.Fatalf("超过 30 天绝对寿命上限后，即使刚活跃过也必须过期失效")
	}
}

func TestPublicLoopbackHTTPLoginSessionAndFailJitter(t *testing.T) {
	env := newSecurityEnv(t)
	hash, err := app.HashAccessPassword(testStrongPass)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModePublic
		c.ListenLAN = true
		c.TrustedProxies = []string{"127.0.0.1"}
		c.AllowedHosts = []string{"panel.example.com", "127.0.0.1:27334"}
		c.AccessPasswordHash = hash
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	app.RuntimeListenMode = app.ListenModePublic

	// public 模式下在回环明文 HTTP 登录应签发 amh_session，后续同源回环请求正常携带通过
	loginReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:27334/api/login", strings.NewReader(`{"password":"`+testStrongPass+`"}`))
	loginReq = loginReq.WithContext(WithLocalPort(loginReq.Context()))
	loginReq.RemoteAddr = "127.0.0.1:50011"
	loginReq.Host = "127.0.0.1:27334"
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.Header.Set("Origin", "http://127.0.0.1:27334")
	loginRec := httptest.NewRecorder()
	env.h.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("public loopback HTTP login status=%d body=%s", loginRec.Code, loginRec.Body.String())
	}
	var httpSess *http.Cookie
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == sessionCookieHTTP {
			httpSess = c
		}
	}
	if httpSess == nil {
		t.Fatal("public loopback HTTP login should issue amh_session")
	}

	nextReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:27334/api/app", nil)
	nextReq = nextReq.WithContext(WithLocalPort(nextReq.Context()))
	nextReq.RemoteAddr = "127.0.0.1:50011"
	nextReq.Host = "127.0.0.1:27334"
	nextReq.AddCookie(httpSess)
	nextRec := httptest.NewRecorder()
	env.h.ServeHTTP(nextRec, nextReq)
	if nextRec.Code != http.StatusOK {
		t.Fatalf("public loopback HTTP next request with amh_session should return 200, got %d body=%s", nextRec.Code, nextRec.Body.String())
	}

	// 小毛病 4：第 1、2、3、4 次密码输错都应带有 500-800ms 随机抖动目标
	lim := newLoginRateLimiter()
	addr := netip.MustParseAddr("198.51.100.88")
	for attempt := 1; attempt <= 4; attempt++ {
		jitter, banned, _ := lim.RecordFailure(addr, "UA")
		if banned {
			t.Fatalf("attempt %d should not trigger 15m ban", attempt)
		}
		if jitter < 500*time.Millisecond || jitter > 800*time.Millisecond {
			t.Errorf("attempt %d jitter=%v, want [500ms, 800ms]", attempt, jitter)
		}
	}
}
