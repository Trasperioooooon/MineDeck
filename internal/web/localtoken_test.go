package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"minedeck/internal/ai"
	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/inst"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/tunnel"
)

// 「仅本机」不能只看连接来自 127.0.0.1：经本机 frpc 转发进来的请求也是。局域网登录的人带着 Cookie 从隧道进来，
// 连接地址是本机、请求头随便填，也不能算本机；只有带着这次启动的令牌（X-Token 或 ?token=）的本机请求才算。
func TestLocalNeedsTokenNotJustLoopback(t *testing.T) {
	e := newFullEnv(t) // 开着局域网访问、设了访问密码

	// 从本机地址登录（就像经隧道进来的那样）：拿到的是局域网会话 Cookie
	rec := e.call(t, "POST", "/api/login", `{"password":"`+lanPass+`"}`, 200, noToken)
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "amh_session" {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("登录后没有发局域网会话 Cookie")
	}
	var loginResp struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &loginResp)
	withCookie := func(r *http.Request) { r.AddCookie(cookie) }
	withCookieCSRF := func(r *http.Request) {
		r.AddCookie(cookie)
		r.Header.Set("X-CSRF-Token", loginResp.Data.CSRFToken)
	}
	wrongToken := func(r *http.Request) { r.Header.Set("X-Token", strings.Repeat("0", len(Token))) }
	tunnelHost := func(r *http.Request) { r.Host = "frp.example.com:30001" }

	local := func(opts ...reqOpt) bool {
		t.Helper()
		var v struct {
			Data struct {
				Local bool `json:"local"`
			} `json:"data"`
		}
		if err := json.Unmarshal(e.call(t, "GET", "/api/app", "", 200, opts...).Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v.Data.Local
	}
	// 打开一个不存在的文件夹：算本机时过了「仅本机」这一关，报 400「文件夹不存在」；不算本机时 403
	nope := `{"path":"` + strings.ReplaceAll(filepath.Join(app.Base, "nope"), `\`, `\\`) + `"}`

	cases := []struct {
		name  string
		opts  []reqOpt
		local bool
	}{
		{"本机 + 只带 Cookie", []reqOpt{noToken, withCookieCSRF}, false},
		{"本机 + Cookie + 界面的请求头", []reqOpt{noToken, withCookieCSRF, fromUI}, false},
		{"本机 + Cookie + 错的令牌", []reqOpt{withCookieCSRF, wrongToken}, false},
		{"本机 + 令牌（请求头）", nil, true},
		{"本机 + 令牌（请求头）+ Cookie", []reqOpt{withCookieCSRF}, true},
	}
	for _, c := range cases {
		if got := local(c.opts...); got != c.local {
			t.Errorf("%s：/api/app 的 local 是 %v，应为 %v", c.name, got, c.local)
		}
		want, msg := 403, unsupportedOnLinux("仅支持在本机操作", "打开文件夹")
		if c.local {
			want = 400
			if runtime.GOOS == "linux" {
				msg = "Linux 无界面服务端模式不支持「打开文件夹」"
			} else {
				msg = "文件夹不存在"
			}
		}
		body := e.call(t, "POST", "/api/openpath", nope, want, c.opts...).Body.String()
		if !strings.Contains(body, msg) {
			t.Errorf("%s：打开文件夹应报「%s」：%s", c.name, msg, body)
		}
		var reply map[string]any
		if err := json.Unmarshal([]byte(body), &reply); err != nil {
			t.Fatal(err)
		}
		_, marked := reply["dirMissing"]
		if c.local && runtime.GOOS != "linux" {
			if reply["dirMissing"] != true {
				t.Errorf("%s：文件夹不存在应有标志：%s", c.name, body)
			}
		} else if marked {
			t.Errorf("%s：未访问文件夹时不应附带标志：%s", c.name, body)
		}
	}
	// lan 模式禁止外部未登记域名作为 Host（防 DNS Rebinding）
	e.call(t, "GET", "/api/app", "", 403, noToken, withCookie, tunnelHost)
	// 非本机 IP 带本机 X-Token 绝不能通过认证或授予本机身份（直接发裸请求验证不被测试辅助替换）
	rawReq := httptest.NewRequest("GET", "/api/app", nil)
	rawReq.Host = "192.168.1.10:27333"
	rawReq.RemoteAddr = "192.168.1.23:52000"
	rawReq.Header.Set("X-Token", Token)
	rawRec := httptest.NewRecorder()
	e.h.ServeHTTP(rawRec, rawReq)
	if rawRec.Code != http.StatusUnauthorized {
		t.Errorf("非本机 IP 仅凭本机 X-Token 应被 401 拒绝，实际 %d: %s", rawRec.Code, rawRec.Body.String())
	}

	// 全面废除 ?token=：?token= 不再被认证、也不再赋予 Local
	e.call(t, "POST", "/api/openpath?token="+Token, nope, 401, noToken)
	if body := e.call(t, "POST", "/api/openpath?token="+Token, nope, 403, noToken, withCookieCSRF).Body.String(); !strings.Contains(body, unsupportedOnLinux("仅支持在本机操作", "打开文件夹")) {
		t.Errorf("?token= 加 Cookie 也不算本机：%s", body)
	}

	// 直连本机带 X-Token 访问时签发按端口隔离的 amh_local_media_<port> 辅助 Cookie，专供白名单只读流（含 SSE）使用
	appRec := e.call(t, "GET", "/api/app", "", 200)
	wantMediaCookieName := localMediaCookieName + "_80"
	var mediaCookie *http.Cookie
	for _, c := range appRec.Result().Cookies() {
		if c.Name == wantMediaCookieName {
			mediaCookie = c
		}
	}
	if mediaCookie == nil || !mediaCookie.HttpOnly || mediaCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("直连本机携有效 X-Token 应下发 HttpOnly+SameSite=Lax 的 %s：%v", wantMediaCookieName, mediaCookie)
	}
	withMedia := func(r *http.Request) { r.AddCookie(mediaCookie) }

	// amh_local_media 绝不能用于普通 API 或写接口
	e.call(t, "GET", "/api/app", "", 401, noToken, withMedia)
	e.call(t, "POST", "/api/openpath", nope, 401, noToken, withMedia)

	// 不走操作层、自己看 callerOfStream 的 SSE：外部 AI 的提案事件流只给本机。
	// 只带会话 Cookie 仍被拒；?token= 已被废除也回 401；直连本机凭 amh_local_media（且 Sec-Fetch-Site 非跨站）可连通
	sse := func(path string, opts ...reqOpt) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		req.Host, req.RemoteAddr = "127.0.0.1", "127.0.0.1:52000"
		for _, o := range opts {
			o(req)
		}
		ctx, cancel := context.WithCancel(req.Context())
		cancel() // 推完第一份就返回
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req.WithContext(ctx))
		return rec
	}
	if rec := sse("/api/mcp/events", withCookie, fromUI); rec.Code != 403 || !strings.Contains(rec.Body.String(), "只能在运行 MineDeck 的那台电脑上处理") {
		t.Errorf("只带会话 Cookie 的本机请求不该连上 MCP 提案事件流：HTTP %d %s", rec.Code, rec.Body)
	}
	if rec := sse("/api/mcp/events?token=" + Token); rec.Code != 401 {
		t.Errorf("?token= 已被废除，仅带 ?token= 的 SSE 应回 401：HTTP %d %s", rec.Code, rec.Body)
	}
	if rec := sse("/api/mcp/events", withMedia, fromUI); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"type":"pending"`) {
		t.Errorf("带 amh_local_media 的本机 EventSource 应能连上 MCP 提案事件流：HTTP %d %s", rec.Code, rec.Body)
	}
	for _, badSite := range []string{"cross-site", "same-site"} {
		if rec := sse("/api/mcp/events", withMedia, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", badSite) }); rec.Code != 403 {
			t.Errorf("Sec-Fetch-Site=%s 跨站请求 MCP SSE 应被 403 拒绝：HTTP %d", badSite, rec.Code)
		}
	}

	// 凭会话 Cookie + X-CSRF-Token 的本机请求照样能用局域网接口，操作记录记作局域网
	e.call(t, "PUT", "/api/config", `{"backupKeep":7}`, 200, noToken, withCookieCSRF, fromUI)
	var logs struct {
		Data []struct {
			Op    string `json:"op"`
			Src   string `json:"src"`
			Actor string `json:"actor"`
		} `json:"data"`
	}
	if err := json.Unmarshal(e.call(t, "GET", "/api/ops/log?op=app.config.set&limit=1", "", 200).Body.Bytes(), &logs); err != nil {
		t.Fatal(err)
	}
	if len(logs.Data) != 1 || logs.Data[0].Src != "lan" || logs.Data[0].Actor != "127.0.0.1" {
		t.Errorf("只带 Cookie 的本机请求应记作局域网（127.0.0.1）：%+v", logs.Data)
	}
}

// 普通隧道（自定义 frps）的本地端口不能是 MineDeck 自己的网页端口：新增、修改都拒绝。启动时的检查见 tunnel 包的测试。
func TestTunnelRejectsWebPort(t *testing.T) {
	e := newFullEnv(t) // 网页端口 27333
	custom := func(port string) string {
		return `{"provider":"custom","name":"自建","serverAddr":"frp.example.com","serverPort":7000,"remotePort":30001,"localPort":` + port + `}`
	}
	if body := e.call(t, "POST", "/api/tunnels", custom("27333"), 400).Body.String(); !strings.Contains(body, "MineDeck 自己的网页端口") {
		t.Errorf("新增指向网页端口的隧道应被拒绝：%s", body)
	}
	var added struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(e.call(t, "POST", "/api/tunnels", custom("25565"), 200).Body.Bytes(), &added); err != nil || added.Data.ID == "" {
		t.Fatalf("新增指向 MC 端口的隧道应成功：%v %+v", err, added)
	}
	if body := e.call(t, "PUT", "/api/tunnels/"+added.Data.ID, custom("27333"), 400).Body.String(); !strings.Contains(body, "MineDeck 自己的网页端口") {
		t.Errorf("把隧道改成指向网页端口应被拒绝：%s", body)
	}
	for _, st := range e.tunnels(t) {
		if st.ID == added.Data.ID && st.LocalPort != 25565 {
			t.Errorf("被拒绝的修改不该存下来：本地端口成了 %d", st.LocalPort)
		}
	}
}

type tunnelRow struct {
	ID        string `json:"id"`
	LocalPort int    `json:"localPort"`
}

func (e *fullEnv) tunnels(t *testing.T) []tunnelRow {
	t.Helper()
	var v struct {
		Data []tunnelRow `json:"data"`
	}
	if err := json.Unmarshal(e.call(t, "GET", "/api/tunnels", "", 200).Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v.Data
}

// GET /api/instances 走统一的 s.do：未登录的局域网请求被鉴权拦下（401），既不返回 data 也不泄露 duplicates。
func TestListInstancesUnauthorizedOmitsDuplicates(t *testing.T) {
	e := newFullEnv(t)
	adoptedDir := filepath.Join(t.TempDir(), "adopted-dup")
	if err := os.MkdirAll(adoptedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sBytes, _ := json.Marshal(inst.Settings{
		Name: "生存服", Core: "paper", MC: "1.21.4", JavaMajor: 21, JavaPath: filepath.Join(app.Base, "no-java.exe"),
		XmxMB: 4096, XmsMB: 1024, LaunchTarget: "jar:server.jar", Adopted: true,
	})
	if err := os.WriteFile(filepath.Join(adoptedDir, "instance.json"), sBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	app.RememberInstanceDir(adoptedDir)

	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mgr.ShutdownAll(time.Second) })
	if len(mgr.SkippedDuplicates()) == 0 {
		t.Fatal("前置条件：mgr 应有重名跳过记录")
	}
	tun := tunnel.NewManager()
	aiSvc := ai.NewService(ai.Options{Dir: filepath.Join(app.Base, "data", "ai-unauth"), Keys: app.Secrets(), HTTP: e.dials.client(), Mirrors: dl.PriceMirrors})
	reg := catalog.New(catalog.Env{Mgr: mgr, Tun: tun, AI: aiSvc, Port: 27333})
	e.h = New(mgr, tun, reg, catalog.NewAssistant(reg, aiSvc, Token))
	e.mgr = mgr

	rec := e.call(t, "GET", "/api/instances", "", 401, noToken, fromLAN)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if _, hasData := body["data"]; hasData {
		t.Fatalf("未鉴权请求不应返回 data：%s", rec.Body.String())
	}
	if _, hasDups := body["duplicates"]; hasDups {
		t.Fatalf("未鉴权请求不应返回 duplicates：%s", rec.Body.String())
	}
}

// 直接调 Server.do（绕过外层 secure 中间件）：局域网调用方请求仅本机操作时，s.ops.Check 拒回 403，且成功后追加顶层字段的回调不被调用。
func TestServerDoPermissionDeniedSkipsExtraCallback(t *testing.T) {
	e := newFullEnv(t)
	tun := tunnel.NewManager()
	reg := catalog.New(catalog.Env{Mgr: e.mgr, Tun: tun, Port: 27333})
	s := &Server{mgr: e.mgr, tun: tun, ops: reg}

	req := httptest.NewRequest(http.MethodPost, "/api/openpath", strings.NewReader(`{"path":"."}`))
	req.Host = "192.168.1.10:27333"
	req.RemoteAddr = "192.168.1.50:52000"
	rec := httptest.NewRecorder()

	called := false
	s.do(rec, req, "host.openpath", nil, func(body map[string]any) {
		called = true
		body["duplicates"] = []string{"leaked"}
	})

	if rec.Code != http.StatusForbidden {
		t.Fatalf("局域网调用仅本机操作应回 403，实际 HTTP %d：%s", rec.Code, rec.Body.String())
	}
	if called {
		t.Fatal("权限校验失败时不应调用 extra 回调")
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["duplicates"]; ok {
		t.Fatalf("403 响应里不应带有 extra 回调写入的字段：%s", rec.Body.String())
	}
}
