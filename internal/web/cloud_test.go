package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/secret"
)

// 「云服务器」列表的网页层：四个路由走通本机调用，局域网调用方被拒，校验失败 400、找不到 404。
// 权限和校验的规矩本身在 internal/app 和 internal/ops/catalog 的用例里。

// newCloudWebServer 临时程序目录，路由和 main 一样拼起来（不带实例和隧道，云服务器用不到它们）。
func newCloudWebServer(t *testing.T) http.Handler {
	t.Helper()
	t.Cleanup(app.SetLinuxHeadlessForTest(false))
	oldBase, oldKeyDir := app.Base, secret.KeyDir()
	t.Cleanup(func() {
		app.Base = oldBase
		secret.SetKeyDir(oldKeyDir)
	})
	app.Base = t.TempDir()
	secret.SetKeyDir(app.Base)
	if _, err := app.UpdateConfig(func(c *app.Config) error { *c = app.Config{Source: "auto"}; return nil }); err != nil {
		t.Fatal(err)
	}
	aiSvc := catalog.NewAI()
	reg := catalog.New(catalog.Env{AI: aiSvc, Port: 27333})
	return New(nil, nil, reg, catalog.NewAssistant(reg, aiSvc, Token))
}

// cloudReq 发一个请求：默认本机、带令牌；lan 为 true 时换成局域网地址、不带令牌（未登录的局域网设备）。
func cloudReq(t *testing.T, h http.Handler, method, path, body string, lan bool) *httptest.ResponseRecorder {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Host = "127.0.0.1"
	req.RemoteAddr = "127.0.0.1:52000"
	req.Header.Set("X-Token", Token)
	if lan {
		req.RemoteAddr = "192.168.1.23:52000"
		req.Header.Del("X-Token")
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// cloudData 成功响应里的 data 字段；状态码不是 200 就直接失败。
func cloudData(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	if rec.Code != 200 {
		t.Fatalf("HTTP %d，应为 200：%s", rec.Code, rec.Body)
	}
	var resp struct {
		OK   bool           `json:"ok"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || !resp.OK {
		t.Fatalf("响应格式不对：%s", rec.Body)
	}
	return resp.Data
}

// cloudErrMsg 失败响应里的 error 字段，顺便检查状态码。
func cloudErrMsg(t *testing.T, rec *httptest.ResponseRecorder, wantCode int) string {
	t.Helper()
	if rec.Code != wantCode {
		t.Fatalf("HTTP %d，应为 %d：%s", rec.Code, wantCode, rec.Body)
	}
	var resp struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("错误响应不是 JSON：%s", rec.Body)
	}
	return resp.Error
}

// 四个路由走通一遍：列（空）、加、列（一台）、改、删、列（又空）。
func TestCloudRoutesCRUD(t *testing.T) {
	h := newCloudWebServer(t)

	// GET 列：一开始是空数组（不是 null）
	data := cloudData(t, cloudReq(t, h, "GET", "/api/cloud/servers", "", false))
	if s, ok := data["servers"].([]any); !ok || len(s) != 0 {
		t.Fatalf("空列表应当回 servers: []，实际 %v", data)
	}

	// POST 加一台：地址规范化、记住密码默认 true
	data = cloudData(t, cloudReq(t, h, "POST", "/api/cloud/servers",
		`{"name":"VPS 东京","method":"url","url":"https://Example.COM:443/"}`, false))
	server, ok := data["server"].(map[string]any)
	if !ok {
		t.Fatalf("添加应当回 server 对象，实际 %v", data)
	}
	id, _ := server["id"].(string)
	if id == "" || server["url"] != "https://example.com" || server["rememberPassword"] != true || server["method"] != "url" || server["name"] != "VPS 东京" {
		t.Fatalf("添加返回的那条不对：%v", server)
	}

	// GET 列：有一台了
	data = cloudData(t, cloudReq(t, h, "GET", "/api/cloud/servers", "", false))
	if s := data["servers"].([]any); len(s) != 1 {
		t.Fatalf("列表应当有 1 台，实际 %v", data)
	}

	// PUT 改它：路径里的 id 生效，id 不变
	data = cloudData(t, cloudReq(t, h, "PUT", "/api/cloud/servers/"+id,
		`{"name":"VPS 大阪","method":"url","url":"https://example.com:27333"}`, false))
	server = data["server"].(map[string]any)
	if server["id"] != id || server["name"] != "VPS 大阪" || server["url"] != "https://example.com:27333" {
		t.Fatalf("修改返回的那条不对：%v", server)
	}

	// DELETE 删掉：回 ok: true
	data = cloudData(t, cloudReq(t, h, "DELETE", "/api/cloud/servers/"+id, "", false))
	if data["ok"] != true {
		t.Fatalf("删除应当回 ok: true，实际 %v", data)
	}

	// GET 列：又空了
	data = cloudData(t, cloudReq(t, h, "GET", "/api/cloud/servers", "", false))
	if s := data["servers"].([]any); len(s) != 0 {
		t.Fatalf("删完列表应当是空的，实际 %v", data)
	}
}

// 校验失败回 400（带中文说明），改、删不存在的 id 回 404。
func TestCloudRoutesErrors(t *testing.T) {
	h := newCloudWebServer(t)

	msg := cloudErrMsg(t, cloudReq(t, h, "POST", "/api/cloud/servers",
		`{"name":"x","method":"url","url":"ftp://example.com"}`, false), 400)
	if !strings.Contains(msg, "http") {
		t.Fatalf("网址只收 http/https 的报错应当说清楚，实际 %q", msg)
	}
	msg = cloudErrMsg(t, cloudReq(t, h, "POST", "/api/cloud/servers",
		`{"name":"x","method":"ssh","sshHost":"192.0.2.10","sshUser":"root","sshAuth":"key","sshKeyPath":"relative/key"}`, false), 400)
	if !strings.Contains(msg, "绝对路径") {
		t.Fatalf("私钥路径不是绝对路径的报错应当说清楚，实际 %q", msg)
	}
	msg = cloudErrMsg(t, cloudReq(t, h, "PUT", "/api/cloud/servers/00000000",
		`{"name":"x","method":"url","url":"https://example.com"}`, false), 404)
	if !strings.Contains(msg, "没有这台云服务器") {
		t.Fatalf("改不存在的应当回 404 找不到，实际 %q", msg)
	}
	msg = cloudErrMsg(t, cloudReq(t, h, "DELETE", "/api/cloud/servers/00000000", "", false), 404)
	if !strings.Contains(msg, "没有这台云服务器") {
		t.Fatalf("删不存在的应当回 404 找不到，实际 %q", msg)
	}
}

// 局域网登录进来的设备调四个路由都 403：云服务器只能在开服电脑的 MineDeck 窗口里管理。
// 先设上访问密码并允许局域网访问、让局域网设备登录拿到会话，不然会在网关层就被挡住、测不到操作层的提示。
func TestCloudRoutesRefuseLAN(t *testing.T) {
	h := newCloudWebServer(t)
	const lanPW = "cloud-test-pw-9c1d"
	cloudData(t, cloudReq(t, h, "PUT", "/api/config", `{"lanPassword":"`+lanPW+`","listenLan":true}`, false))

	// 局域网设备登录，拿会话 Cookie 和 CSRF 令牌
	rec := cloudReq(t, h, "POST", "/api/login", `{"password":"`+lanPW+`"}`, true)
	if rec.Code != 200 {
		t.Fatalf("局域网登录应当成功：HTTP %d %s", rec.Code, rec.Body)
	}
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieHTTP || c.Name == sessionCookieHTTPS {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("登录响应里没有会话 Cookie")
	}
	var lr struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &lr); err != nil {
		t.Fatal(err)
	}

	// 带着会话从局域网地址调：请求到得了操作层，被「仅本机」挡下
	do := func(method, path, body string) *httptest.ResponseRecorder {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rdr)
		req.Host = "127.0.0.1"
		req.RemoteAddr = "192.168.1.23:52000"
		req.AddCookie(cookie)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if method != "GET" {
			req.Header.Set("X-CSRF-Token", lr.Data.CSRFToken)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/api/cloud/servers", ""},
		{"POST", "/api/cloud/servers", `{"name":"x","method":"url","url":"https://example.com"}`},
		{"PUT", "/api/cloud/servers/00000000", `{"name":"x","method":"url","url":"https://example.com"}`},
		{"DELETE", "/api/cloud/servers/00000000", ""},
	} {
		msg := cloudErrMsg(t, do(c.method, c.path, c.body), 403)
		if !strings.Contains(msg, "云服务器只能在开服电脑的 MineDeck 窗口里管理") {
			t.Errorf("%s %s 局域网调用应当回仅本机的提示，实际 %q", c.method, c.path, msg)
		}
	}
	if n := len(app.ListCloudServers()); n != 0 {
		t.Fatalf("被拒的调用不应当改到列表，实际有 %d 台", n)
	}

	// 本机添一台网址服（带空 sshAuth，模拟直接序列化 CloudServerInput）并修改，已登录的局域网会话查 /api/ops/log 不能看到云服务器信息
	addData := cloudData(t, cloudReq(t, h, "POST", "/api/cloud/servers",
		`{"name":"东京","method":"url","url":"https://vps.example.com:27333","sshAuth":""}`, false))
	addedID := addData["server"].(map[string]any)["id"].(string)
	cloudData(t, cloudReq(t, h, "PUT", "/api/cloud/servers/"+addedID,
		`{"name":"东京2","method":"url","url":"https://vps2.example.com:27333","sshAuth":""}`, false))
	logRec := do("GET", "/api/ops/log?op=cloud.servers.", "")
	if logRec.Code != 200 {
		t.Fatalf("局域网查操作记录应当 200，实际 HTTP %d %s", logRec.Code, logRec.Body)
	}
	var logResp struct {
		OK   bool             `json:"ok"`
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(logRec.Body.Bytes(), &logResp); err != nil || !logResp.OK {
		t.Fatalf("操作记录响应格式不对：%s", logRec.Body)
	}
	if len(logResp.Data) != 0 {
		t.Fatalf("局域网查操作记录不应当读到云服务器信息，实际 %d 条：%s", len(logResp.Data), logRec.Body)
	}
}
