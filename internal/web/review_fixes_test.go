package web

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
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
	t.Cleanup(app.SetLinuxHeadlessForTest(true))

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
		restoreLinux := app.SetLinuxHeadlessForTest(true)
		recLinux := e.call(t, "GET", "/api/app", "", 403, fromLAN, func(r *http.Request) {
			r.Host = badHost
		})
		restoreLinux()
		bodyLinux := recLinux.Body.String()
		if strings.Contains(bodyLinux, "forbidden host") {
			t.Fatalf("Host %q 被拒不应再返回英文 forbidden host：%s", badHost, bodyLinux)
		}
		if !strings.Contains(bodyLinux, "minedeck config --add-allowed-host") || !strings.Contains(bodyLinux, "局域网 IP") {
			t.Fatalf("Linux API Host 403 应返回 --add-allowed-host 中文指引 JSON，实际：%s", bodyLinux)
		}

		restoreNonLinux := app.SetLinuxHeadlessForTest(false)
		recNonLinux := e.call(t, "GET", "/api/app", "", 403, fromLAN, func(r *http.Request) {
			r.Host = badHost
		})
		restoreNonLinux()
		bodyNonLinux := recNonLinux.Body.String()
		if strings.Contains(bodyNonLinux, "minedeck config") || !strings.Contains(bodyNonLinux, "IP 地址") {
			t.Fatalf("非 Linux API Host 403 不应提及 minedeck config 且应引导改用 IP，实际：%s", bodyNonLinux)
		}
	}

	// 浏览器页面请求被拒时返回 UTF-8 中文 HTML 说明页（且做 HTML 转义）
	restoreLinuxPage := app.SetLinuxHeadlessForTest(true)
	pageReq := httptest.NewRequest(http.MethodGet, "/", nil)
	pageReq.RemoteAddr = "192.168.1.23:52000"
	pageReq.Host = "evil<script>.example.com:27333"
	pageRec := httptest.NewRecorder()
	e.h.ServeHTTP(pageRec, pageReq)
	restoreLinuxPage()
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
	if !strings.Contains(htmlBody, "minedeck config --add-allowed-host") || !strings.Contains(htmlBody, "局域网 IP") {
		t.Fatalf("Linux HTML 403 应含中文提示与 --add-allowed-host 命令：%s", htmlBody)
	}

	restoreWinPage := app.SetLinuxHeadlessForTest(false)
	winPageRec := httptest.NewRecorder()
	e.h.ServeHTTP(winPageRec, pageReq)
	restoreWinPage()
	if strings.Contains(winPageRec.Body.String(), "minedeck config") || !strings.Contains(winPageRec.Body.String(), "IP 地址") {
		t.Fatalf("非 Linux HTML 403 不应提及 minedeck config，实际：%s", winPageRec.Body.String())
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
	if len(evs) > 3*authAuditPoolMax {
		t.Fatalf("审计日志总行数超过上限：%d > %d", len(evs), 3*authAuditPoolMax)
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

	// HTTPS 响应（无论直连 TLS 还是可信反代 X-Forwarded-Proto: https）：保留基础安全头，绝不下发 Strict-Transport-Security（建议改 #5）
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
		"X-Frame-Options":        "DENY",
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "no-referrer",
	} {
		if got := httpsRec.Header().Get(k); got != want {
			t.Errorf("HTTPS 响应缺少安全头 %s=%q，实际 %q", k, want, got)
		}
	}
	if hsts := httpsRec.Header().Get("Strict-Transport-Security"); hsts != "" {
		t.Errorf("HTTPS 响应不应再下发 Strict-Transport-Security，实际 %q", hsts)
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

func TestAppAndViewContractsWithProxySwitchLock(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	oldRTMode := app.RuntimeListenMode
	t.Cleanup(func() { app.RuntimeListenMode = oldRTMode })

	e := newFullEnv(t)
	certPath := filepath.Join(app.DataDir(), SelfSignedCertFilename)
	keyPath := filepath.Join(app.DataDir(), SelfSignedKeyFilename)
	_, _ = app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModePublic
		c.ListenLAN = true
		c.TrustedProxies = []string{"127.0.0.1/32"}
		c.AllowedHosts = []string{"mc.example.com"}
		c.TLSCertFile = certPath
		c.TLSKeyFile = keyPath
		return nil
	})
	app.RuntimeListenMode = app.ListenModePublic

	// 经受信任反代以公网会话登录
	loginReq := httptest.NewRequest(http.MethodPost, "https://mc.example.com/api/login", strings.NewReader(`{"password":"`+lanPass+`"}`))
	loginReq.RemoteAddr = "127.0.0.1:41000"
	loginReq.Host = "mc.example.com"
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.Header.Set("Origin", "https://mc.example.com")
	loginReq.Header.Set("X-Forwarded-For", "198.51.100.77")
	loginReq.Header.Set("X-Forwarded-Proto", "https")
	loginRec := httptest.NewRecorder()
	e.h.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("proxy login failed: code=%d body=%s", loginRec.Code, loginRec.Body.String())
	}
	var loginParsed struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(loginRec.Body.Bytes(), &loginParsed); err != nil {
		t.Fatal(err)
	}
	var sessCookie *http.Cookie
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == sessionCookieHTTPS {
			sessCookie = c
			break
		}
	}
	if sessCookie == nil {
		t.Fatal("expected HTTPS session cookie")
	}

	proxyReq := func(method, path, body string) *httptest.ResponseRecorder {
		var rdr *strings.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		} else {
			rdr = strings.NewReader("")
		}
		req := httptest.NewRequest(method, "https://mc.example.com"+path, rdr)
		req.RemoteAddr = "127.0.0.1:41001"
		req.Host = "mc.example.com"
		req.Header.Set("X-Forwarded-For", "198.51.100.77")
		req.Header.Set("X-Forwarded-Proto", "https")
		req.AddCookie(sessCookie)
		if method != http.MethodGet {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "https://mc.example.com")
			req.Header.Set("X-CSRF-Token", loginParsed.Data.CSRFToken)
		}
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec
	}

	// 1. /api/app 顶层与 data 均包含 local, remoteAdmin, canManage, remoteSwitchLocked, tlsSelfSigned
	appRec := proxyReq(http.MethodGet, "/api/app", "")
	if appRec.Code != http.StatusOK {
		t.Fatalf("/api/app failed: code=%d body=%s", appRec.Code, appRec.Body.String())
	}
	var appMap map[string]any
	if err := json.Unmarshal(appRec.Body.Bytes(), &appMap); err != nil {
		t.Fatal(err)
	}
	dataMap, _ := appMap["data"].(map[string]any)
	checkBool := func(src map[string]any, key string, want bool) {
		t.Helper()
		v, ok := src[key].(bool)
		if !ok || v != want {
			t.Fatalf("field %q = %v (present=%v), want %v (obj=%v)", key, src[key], ok, want, src)
		}
	}
	for _, holder := range []map[string]any{appMap, dataMap} {
		checkBool(holder, "local", false)
		checkBool(holder, "remoteAdmin", true)
		checkBool(holder, "canManage", true)
		checkBool(holder, "remoteSwitchLocked", true)
		checkBool(holder, "tlsSelfSigned", true)
	}

	// 自定义证书路径时 tlsSelfSigned 应为 false
	_, _ = app.UpdateConfig(func(c *app.Config) error {
		c.TLSCertFile = filepath.Join(app.DataDir(), "custom.crt")
		c.TLSKeyFile = filepath.Join(app.DataDir(), "custom.key")
		return nil
	})
	var appCustom map[string]any
	if err := json.Unmarshal(proxyReq(http.MethodGet, "/api/app", "").Body.Bytes(), &appCustom); err != nil {
		t.Fatal(err)
	}
	checkBool(appCustom, "tlsSelfSigned", false)
	checkBool(appCustom["data"].(map[string]any), "tlsSelfSigned", false)

	// 2. ai / gamechat / voice 视图同步返回 canManage
	for _, path := range []string{
		"/api/ai/settings",
		"/api/instances/%E7%94%9F%E5%AD%98%E6%9C%8D/gameai",
		"/api/instances/%E7%94%9F%E5%AD%98%E6%9C%8D/voice",
	} {
		rec := proxyReq(http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s code=%d body=%s", path, rec.Code, rec.Body.String())
		}
		var vm struct {
			Data struct {
				Local     bool `json:"local"`
				CanManage bool `json:"canManage"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &vm); err != nil {
			t.Fatal(err)
		}
		if vm.Data.Local || !vm.Data.CanManage {
			t.Fatalf("GET %s expected local=false canManage=true, got %+v", path, vm.Data)
		}
	}

	// 3. 反代+公网模式下，网页切 listenLan=false/true 均回 403，既不改配置也不断当前公网反代会话
	for _, payload := range []string{
		`{"listenLan":false,"currentPassword":"` + lanPass + `"}`,
		`{"listenLan":true,"currentPassword":"` + lanPass + `"}`,
	} {
		rec := proxyReq(http.MethodPut, "/api/config", payload)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("PUT /api/config %s expected 403, got %d body=%s", payload, rec.Code, rec.Body.String())
		}
	}
	if cfg := app.GetConfig(); cfg.ListenMode != app.ListenModePublic || !cfg.ListenLAN {
		t.Fatalf("config mutated after rejected listenLan toggle: %+v", cfg)
	}
	if check := proxyReq(http.MethodGet, "/api/app", ""); check.Code != http.StatusOK {
		t.Fatalf("proxy session must stay alive after rejected switch, got %d", check.Code)
	}
}

func resetLANHostDNSCacheForTest() {
	resetLANHostDNSCache()
}

func TestNonLinuxVirtualLANAndPublicAccessWithPersistedLANMode(t *testing.T) {
	e := newFullEnv(t)
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModeLAN
		c.ListenLAN = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name       string
		remoteAddr string
		host       string
	}{
		{"Radmin 26.x", "26.18.4.99:51000", "26.18.4.77:27333"},
		{"Hamachi 25.x", "25.10.1.8:51000", "25.10.1.2:27333"},
		{"Public IP/Forward", "198.51.100.9:51000", "203.0.113.5:27333"},
	}

	// 1. 非 Linux 下即使 config.json 已落盘 listenMode="lan"，Radmin/Hamachi/公网端口映射均正常访问与登录 (200)
	restoreNonLinux := app.SetLinuxHeadlessForTest(false)
	for _, tc := range cases {
		probeReq := httptest.NewRequest(http.MethodGet, "http://"+tc.host+"/api/auth/probe", nil)
		probeReq.RemoteAddr = tc.remoteAddr
		probeReq.Host = tc.host
		probeRec := httptest.NewRecorder()
		e.h.ServeHTTP(probeRec, probeReq)
		if probeRec.Code != http.StatusOK {
			restoreNonLinux()
			t.Fatalf("[%s] non-Linux probe expected 200, got %d body=%s", tc.name, probeRec.Code, probeRec.Body.String())
		}

		loginReq := httptest.NewRequest(http.MethodPost, "http://"+tc.host+"/api/login", strings.NewReader(`{"password":"`+lanPass+`"}`))
		loginReq.RemoteAddr = tc.remoteAddr
		loginReq.Host = tc.host
		loginReq.Header.Set("Content-Type", "application/json")
		loginReq.Header.Set("Origin", "http://"+tc.host)
		loginRec := httptest.NewRecorder()
		e.h.ServeHTTP(loginRec, loginReq)
		if loginRec.Code != http.StatusOK {
			restoreNonLinux()
			t.Fatalf("[%s] non-Linux login expected 200, got %d body=%s", tc.name, loginRec.Code, loginRec.Body.String())
		}
	}
	restoreNonLinux()

	// 2. 切到 Linux 模式后，三者均被 403 拦截
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "http://"+tc.host+"/api/auth/probe", nil)
		req.RemoteAddr = tc.remoteAddr
		req.Host = tc.host
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("[%s] Linux mode expected 403, got %d body=%s", tc.name, rec.Code, rec.Body.String())
		}
	}
}

func TestLinuxUntrustedForwardingHeadersAndLocalModeFromTrustedProxy(t *testing.T) {
	e := newFullEnv(t)

	// 1. Linux 下未登记反代携带 X-Forwarded-For / Forwarded 一律 403 并提示 --trusted-proxies
	restoreLinux := app.SetLinuxHeadlessForTest(true)
	req := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:27333/api/auth/probe", nil)
	req.RemoteAddr = "192.168.1.40:51111"
	req.Host = "192.168.1.10:27333"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	restoreLinux()
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "--trusted-proxies") {
		t.Fatalf("Linux untrusted forwarding header expected 403 with --trusted-proxies hint, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 2. 小毛病 #1：local 模式下即使配置了别的 TrustedProxies，来自未信任来源的伪造转发头仍必须 403（FromTrustedProxy=false）
	restoreNonLinux := app.SetLinuxHeadlessForTest(false)
	defer restoreNonLinux()
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.ListenMode = app.ListenModeLocal
		c.ListenLAN = false
		c.TrustedProxies = []string{"10.99.0.1/32"}
		c.AllowedHosts = []string{"panel.example.com"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	spoofReq := httptest.NewRequest(http.MethodGet, "http://panel.example.com/api/app", nil)
	spoofReq.RemoteAddr = "192.168.1.77:51112"
	spoofReq.Host = "panel.example.com"
	spoofReq.Header.Set("X-Forwarded-For", "192.168.1.77")
	spoofRec := httptest.NewRecorder()
	e.h.ServeHTTP(spoofRec, spoofReq)
	if spoofRec.Code != http.StatusForbidden {
		t.Fatalf("ListenModeLocal must reject untrusted forwarded request even when TrustedProxies is non-empty, got %d body=%s", spoofRec.Code, spoofRec.Body.String())
	}
}

func TestDualStackLANDNSCacheAndUnderscoreHostname(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e := newFullEnv(t)

	oldIfFn := interfaceAddrsFn
	oldLookup := lookupLANHostIPs
	resetLocalInterfaceIPsCacheForTest()
	resetLANHostDNSCacheForTest()
	t.Cleanup(func() {
		interfaceAddrsFn = oldIfFn
		lookupLANHostIPs = oldLookup
		resetLocalInterfaceIPsCacheForTest()
		resetLANHostDNSCacheForTest()
	})

	interfaceAddrsFn = func() ([]net.Addr, error) {
		return []net.Addr{
			&net.IPNet{IP: net.ParseIP("192.168.1.10"), Mask: net.CIDRMask(24, 32)},
			&net.IPNet{IP: net.ParseIP("2408:8210::10"), Mask: net.CIDRMask(64, 128)},
		}, nil
	}
	var lookups atomic.Int32
	lookupLANHostIPs = func(_ context.Context, host string) ([]netip.Addr, error) {
		lookups.Add(1)
		switch host {
		case "my-pc.lan", "my_pc_1.lan":
			return []netip.Addr{
				netip.MustParseAddr("192.168.1.10"),
				netip.MustParseAddr("2408:8210::10"),
			}, nil
		default:
			return nil, fmt.Errorf("unknown: %s", host)
		}
	}

	// 双栈回包（内网 IPv4 + 本机公网 IPv6）与下划线主机名均放行 200，且 1 分钟 DNS 缓存避免重复查询
	for i := 0; i < 3; i++ {
		e.call(t, "GET", "/api/app", "", 200, fromLAN, func(r *http.Request) {
			r.Host = "my-pc.lan:27333"
		})
	}
	e.call(t, "GET", "/api/app", "", 200, fromLAN, func(r *http.Request) {
		r.Host = "my_pc_1.lan:27333"
	})
	if got := lookups.Load(); got != 2 {
		t.Fatalf("DNS cache expected 2 total lookups (one per distinct host), got %d", got)
	}
	resetLANHostDNSCacheForTest()
	e.call(t, "GET", "/api/app", "", 200, fromLAN, func(r *http.Request) {
		r.Host = "my-pc.lan:27333"
	})
	if got := lookups.Load(); got != 3 {
		t.Fatalf("after cache reset expected lookup count 3, got %d", got)
	}
}

func TestNonUploadBodyReadTimeoutAndSSERegisterRevokedCancel(t *testing.T) {
	e := newFullEnv(t)
	oldTimeout := nonUploadBodyReadTimeout
	nonUploadBodyReadTimeout = 120 * time.Millisecond
	t.Cleanup(func() { nonUploadBodyReadTimeout = oldTimeout })

	ts := httptest.NewServer(e.h)
	defer ts.Close()
	addr := ts.Listener.Addr().String()

	// 1. 未登录 POST 带 Content-Length 但迟迟不发正文 -> 立即吐出 401 并关闭连接（不阻塞到超时）
	conn1, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn1.Close()
	_ = conn1.SetDeadline(time.Now().Add(time.Second))
	_, _ = fmt.Fprintf(conn1, "POST /api/instances/s1/start HTTP/1.1\r\nHost: 127.0.0.1:27333\r\nContent-Type: application/json\r\nContent-Length: 64\r\n\r\n")
	start1 := time.Now()
	resp1, err := http.ReadResponse(bufio.NewReader(conn1), nil)
	elapsed1 := time.Since(start1)
	if err != nil {
		t.Fatalf("unauthenticated POST with pending body should receive immediate 401, got err=%v", err)
	}
	resp1.Body.Close()
	if resp1.StatusCode != http.StatusUnauthorized || elapsed1 > 500*time.Millisecond {
		t.Fatalf("unauthenticated POST expected fast 401 (<500ms), got status=%d elapsed=%v", resp1.StatusCode, elapsed1)
	}

	// 2. /api/login 发半截正文 -> 到达读期限即断开或返回错误，绝不永久悬挂
	conn2, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.Close()
	_ = conn2.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = fmt.Fprintf(conn2, "POST /api/login HTTP/1.1\r\nHost: 127.0.0.1:27333\r\nContent-Type: application/json\r\nOrigin: http://127.0.0.1:27333\r\nContent-Length: 64\r\n\r\n{\"pa")
	buf2 := make([]byte, 512)
	_, err2 := conn2.Read(buf2)
	if err2 != nil && err2 != io.EOF {
		// 若服务端直接关闭或先回 400 后断均可；唯独不能拖到 2s deadline
		if ne, ok := err2.(net.Error); ok && ne.Timeout() {
			t.Fatalf("half-sent /api/login must fail/close at body read deadline (~120ms), hit outer 2s deadline")
		}
	}

	// 3. 无请求体的 GET / SSE 长连接不受读期限影响（超过 120ms 仍保持打开）
	reqSSE, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/instances/%E7%94%9F%E5%AD%98%E6%9C%8D/console", nil)
	reqSSE.Header.Set("X-Token", Token)
	respSSE, err := (&http.Client{Timeout: time.Second}).Do(reqSSE)
	if err != nil {
		t.Fatalf("GET console SSE failed: %v", err)
	}
	defer respSSE.Body.Close()
	if respSSE.StatusCode != http.StatusOK {
		t.Fatalf("GET console SSE status=%d", respSSE.StatusCode)
	}
	time.Sleep(180 * time.Millisecond)

	// 4. 小毛病 #3：会话刚被吊销时 RegisterSSE 必须立即触发取消并不残留登记
	rec, _ := sessions.Create("192.168.1.50", "UA", false)
	sessions.Revoke(rec.ID, "127.0.0.1", "CLI", "session_revoked", "revoked")
	var cancelled atomic.Bool
	unreg := sessions.RegisterSSE(rec.ID, false, func() { cancelled.Store(true) })
	defer unreg()
	if !cancelled.Load() {
		t.Fatal("RegisterSSE on revoked session must cancel immediately")
	}
	sessions.sseMu.Lock()
	rem := len(sessions.sseByID[rec.ID])
	sessions.sseMu.Unlock()
	if rem != 0 {
		t.Fatalf("RegisterSSE on revoked session must not leave entry in sseByID, got %d", rem)
	}
}

func TestSessionPasswordHashDigestInvalidatesOfflineResetAndWebChangeRace(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	e := newFullEnv(t)

	// 1. 必须修 #10：登录后 sessions.json 携带 passwordHashDigest；离线改密码重启后旧 Cookie 必得 401
	loginRec := e.call(t, "POST", "/api/login", `{"password":"`+lanPass+`"}`, 200, fromLAN, noToken)
	var oldCookie *http.Cookie
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == sessionCookieHTTP {
			oldCookie = c
			break
		}
	}
	if oldCookie == nil {
		t.Fatal("missing session cookie")
	}
	e.call(t, "GET", "/api/instances", "", 200, noToken, func(r *http.Request) {
		r.RemoteAddr = "192.168.1.23:52000"
		r.Host = "192.168.1.10:27333"
		r.AddCookie(oldCookie)
	})

	// 离线更换 config.json 密码哈希并模拟服务重启重建 sessionManager
	newHash, err := app.HashAccessPassword("OfflineNew!Pass2026")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.AccessPasswordHash = newHash
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sessions = newSessionManager()
	e.call(t, "GET", "/api/instances", "", 401, noToken, func(r *http.Request) {
		r.RemoteAddr = "192.168.1.23:52000"
		r.Host = "192.168.1.10:27333"
		r.AddCookie(oldCookie)
	})

	// 2. 建议改 #7：网页改密期间并发大量轮询请求，绝不能把自己踢下线，同时其他会话下线
	pw := "OfflineNew!Pass2026"
	loginAdmin := e.call(t, "POST", "/api/login", `{"password":"`+pw+`"}`, 200, fromLAN, noToken)
	var adminParsed struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(loginAdmin.Body.Bytes(), &adminParsed); err != nil {
		t.Fatal(err)
	}
	var adminCookie *http.Cookie
	for _, c := range loginAdmin.Result().Cookies() {
		if c.Name == sessionCookieHTTP {
			adminCookie = c
			break
		}
	}

	_, otherTok := sessions.Create("192.168.1.88", "OtherDevice", false)
	otherCookie := &http.Cookie{Name: sessionCookieHTTP, Value: otherTok}

	stopPoll := make(chan struct{})
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stopPoll:
					return
				default:
					req := httptest.NewRequest(http.MethodGet, "http://192.168.1.10:27333/api/instances", nil)
					req.RemoteAddr = "192.168.1.88:52000"
					req.Host = "192.168.1.10:27333"
					req.AddCookie(otherCookie)
					rec := httptest.NewRecorder()
					e.h.ServeHTTP(rec, req)
				}
			}
		}()
	}

	csrf := adminParsed.Data.CSRFToken
	curCookie := adminCookie
	for round := 0; round < 3; round++ {
		nextPW := fmt.Sprintf("NextWeb!Pass2026_%d", round)
		body := fmt.Sprintf(`{"lanPassword":%q,"currentPassword":%q}`, nextPW, pw)
		req := httptest.NewRequest(http.MethodPut, "http://192.168.1.10:27333/api/config", strings.NewReader(body))
		req.RemoteAddr = "192.168.1.23:52000"
		req.Host = "192.168.1.10:27333"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://192.168.1.10:27333")
		req.Header.Set("X-CSRF-Token", csrf)
		req.AddCookie(curCookie)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			close(stopPoll)
			wg.Wait()
			t.Fatalf("round %d PUT /api/config password change expected 200, got %d body=%s", round, rec.Code, rec.Body.String())
		}
		var chg struct {
			CSRFToken string `json:"csrfToken"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &chg); err != nil || chg.CSRFToken == "" {
			close(stopPoll)
			wg.Wait()
			t.Fatalf("round %d expected rotated csrfToken, got %s", round, rec.Body.String())
		}
		var nextCookie *http.Cookie
		for _, c := range rec.Result().Cookies() {
			if c.Name == sessionCookieHTTP && c.Value != "" {
				nextCookie = c
				break
			}
		}
		if nextCookie == nil {
			close(stopPoll)
			wg.Wait()
			t.Fatalf("round %d missing rotated session cookie", round)
		}
		curCookie = nextCookie
		csrf = chg.CSRFToken
		pw = nextPW
	}
	close(stopPoll)
	wg.Wait()

	// 改密管理员新 Cookie 依然有效 (200)，其他设备已被踢掉 (401)
	e.call(t, "GET", "/api/instances", "", 200, noToken, func(r *http.Request) {
		r.RemoteAddr = "192.168.1.23:52000"
		r.Host = "192.168.1.10:27333"
		r.AddCookie(curCookie)
	})
	e.call(t, "GET", "/api/instances", "", 401, noToken, func(r *http.Request) {
		r.RemoteAddr = "192.168.1.88:52000"
		r.Host = "192.168.1.10:27333"
		r.AddCookie(otherCookie)
	})
}

func TestAuthAuditThreePoolsHighFreqBansPreserveIdentityEvents(t *testing.T) {
	_ = newSecurityEnv(t)
	clearUnseenAlerts()

	base := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	appendAuthAudit(AuthAuditEvent{TS: base, Event: "login_success", IP: "198.51.100.1", Device: "Windows"})
	appendAuthAudit(AuthAuditEvent{TS: base.Add(time.Minute), Event: "password_reset", IP: "127.0.0.1", Device: "CLI"})
	appendAuthAudit(AuthAuditEvent{TS: base.Add(2 * time.Minute), Event: "session_kicked", IP: "198.51.100.2", Device: "Chrome"})

	// 拨快时钟跨越多天持续触发高频封禁与摘要 (280 条封禁事件 + 280 条失败事件)
	clk := base.Add(10 * time.Minute)
	for i := 0; i < 280; i++ {
		clk = clk.Add(15 * time.Minute)
		evType := "ban_suppressed_summary"
		if i%5 == 0 {
			evType = "ban_triggered"
		}
		appendAuthAudit(AuthAuditEvent{TS: clk, Event: evType, IP: fmt.Sprintf("203.0.113.%d", (i%200)+1), Device: "bot"})
		appendAuthAudit(AuthAuditEvent{TS: clk.Add(time.Second), Event: "login_failed", IP: fmt.Sprintf("198.51.100.%d", (i%200)+1), Device: "bot"})
	}

	evs := readAuthAuditEvents()
	counts := map[string]int{}
	var idCount, banCount, failCount int
	for i, ev := range evs {
		counts[ev.Event]++
		if i > 0 && ev.TS.After(evs[i-1].TS) {
			t.Fatalf("audit events not sorted newest-first at idx %d: %v > %v", i, ev.TS, evs[i-1].TS)
		}
		switch ev.Event {
		case "login_success", "logout", "password_reset", "session_kicked", "session_revoked":
			idCount++
		case "ban_triggered", "ban_suppressed_summary":
			banCount++
		default:
			failCount++
		}
	}
	if banCount != authAuditPoolMax || failCount != authAuditPoolMax {
		t.Fatalf("banPool=%d failPool=%d, expected %d each", banCount, failCount, authAuditPoolMax)
	}
	for _, must := range []string{"login_success", "password_reset", "session_kicked"} {
		if counts[must] != 1 {
			t.Fatalf("identity event %q count=%d, want 1 (must not be evicted by ban/fail floods); counts=%v", must, counts[must], counts)
		}
	}
	if idCount != 3 {
		t.Fatalf("idPool count=%d, want 3", idCount)
	}
}
