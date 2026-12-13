package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
)

// 「仅本机要带令牌」（PR #20）和 AI 的模型列表（PR #19）、地图导入（PR #18）是分开写、分开审的，
// 2026-11-14 一起合进 main。后两个的仅本机接口写的时候，「本机」还只看连接地址。这里核对它们合到一起以后用的是新规则：
// 只带局域网 Cookie 的本机请求（经本机 frpc 转发进来的就是这样）在这几组接口上一律 403，带着令牌的本机请求能过这一关。
func TestCookieOnlyLoopbackIsNotLocalForWorldAndAI(t *testing.T) {
	e := newFullEnv(t) // 开着局域网访问、设了访问密码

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
	var lr struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &lr)
	send := func(method, path, body string, withToken bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host, req.RemoteAddr = "127.0.0.1", "127.0.0.1:52000"
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if withToken {
			req.Header.Set("X-Token", Token)
		} else {
			req.AddCookie(cookie)
			if lr.Data.CSRFToken != "" {
				req.Header.Set("X-CSRF-Token", lr.Data.CSRFToken)
			}
		}
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec
	}

	nope := `{"path":"` + strings.ReplaceAll(filepath.Join(app.Base, "nope"), `\`, `\\`) + `"}`
	cases := []struct {
		method, path, body string
		// withTokenToo 这条带上令牌再发一遍，确认 403 是「不算本机」造成的，不是这个接口本来就拒绝。
		// 只挑严格 LocalOnly（未对 RemoteAdmin 放开）且不会联网的路由。
		withTokenToo bool
	}{
		// 严格 LocalOnly：读本机文件夹的地图扫描、AI 读取本机文件权限、添加本机 Java、读取 MCP 配置
		{"POST", "/api/world/scan", nope, true},
		{"PUT", "/api/ai/read-files", `{"mode":"always"}`, true},
		{"POST", "/api/javas/add", `{"path":"` + strings.ReplaceAll(filepath.Join(app.Base, "no-java.exe"), `\`, `\\`) + `"}`, true},
		{"GET", "/api/mcp/config", "", true},
	}
	for _, c := range cases {
		if got := send(c.method, c.path, c.body, false); got.Code != http.StatusForbidden {
			t.Errorf("%s %s：只带 Cookie 的本机请求应当 403，得到 %d：%s", c.method, c.path, got.Code, got.Body)
		}
		if !c.withTokenToo {
			continue
		}
		if got := send(c.method, c.path, c.body, true); got.Code == http.StatusForbidden || got.Code == http.StatusUnauthorized {
			t.Errorf("%s %s：带令牌的本机请求不该被当成外人，得到 %d：%s", c.method, c.path, got.Code, got.Body)
		}
	}
	// 非 Linux 平台：普通密码会话未赋 RemoteAdmin，调 AI 设置应回 403；Linux（或测试模拟 Linux 远程管理员）放行至业务校验 400
	if !isRemoteAdminPlatformAllowed() {
		for _, c := range []struct{ method, path, body string }{
			{"POST", "/api/ai/models", `{}`},
			{"PUT", "/api/ai/provider", `{}`},
		} {
			if got := send(c.method, c.path, c.body, false); got.Code != http.StatusForbidden {
				t.Errorf("%s %s：非 Linux 未授 RemoteAdmin 的会话应当 403，得到 %d：%s", c.method, c.path, got.Code, got.Body)
			}
		}
		oldForce := testForceLinuxRemoteAdmin
		testForceLinuxRemoteAdmin = true
		t.Cleanup(func() { testForceLinuxRemoteAdmin = oldForce })
	}
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/ai/models", `{}`},
		{"PUT", "/api/ai/provider", `{}`},
	} {
		if got := send(c.method, c.path, c.body, false); got.Code != http.StatusBadRequest {
			t.Errorf("%s %s：已登录远程管理员会话应放行至业务校验 400，得到 %d：%s", c.method, c.path, got.Code, got.Body)
		}
	}
}
