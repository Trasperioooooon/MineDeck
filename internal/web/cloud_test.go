package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"minedeck/internal/app"
	"minedeck/internal/cloudconn"
	"minedeck/internal/cloudssh/sshtest"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/secret"
)

// 「云服务器」列表的网页层：四个路由走通本机调用，局域网调用方被拒，校验失败 400、找不到 404。
// 权限和校验的规矩本身在 internal/app 和 internal/ops/catalog 的用例里。

// newCloudWebServer 临时程序目录，路由和 main 一样拼起来（不带实例和隧道，云服务器用不到它们）。
func newCloudWebServer(t *testing.T) http.Handler {
	t.Helper()
	return cloudWebWithManager(t, nil)
}

func cloudWebWithManager(t *testing.T, cloud *cloudconn.Manager) http.Handler {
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
	env := catalog.Env{AI: aiSvc, Port: 27333, Cloud: cloud}
	env.InitCloud()
	t.Cleanup(env.Cloud.Close)
	reg := catalog.New(env)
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
	if !strings.Contains(msg, "未找到该云服务器") {
		t.Fatalf("改不存在的应当回 404 找不到，实际 %q", msg)
	}
	msg = cloudErrMsg(t, cloudReq(t, h, "DELETE", "/api/cloud/servers/00000000", "", false), 404)
	if !strings.Contains(msg, "未找到该云服务器") {
		t.Fatalf("删不存在的应当回 404 找不到，实际 %q", msg)
	}
}

// 局域网登录进来的设备调列表和连接路由都 403：云服务器仅支持在开服电脑的 MineDeck 窗口中管理。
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
		{"GET", "/api/cloud/conn", ""},
		{"POST", "/api/cloud/servers/00000000/connect", ""},
		{"POST", "/api/cloud/servers/00000000/cert", `{"fingerprint":"x"}`},
		{"POST", "/api/cloud/servers/00000000/hostkey", `{"hostKey":"x"}`},
		{"POST", "/api/cloud/servers/00000000/token", `{"line":"x"}`},
		{"POST", "/api/cloud/servers/00000000/entry", ""},
		{"POST", "/api/cloud/servers/00000000/leave", ""},
		{"POST", "/api/cloud/servers/00000000/disconnect", ""},
	} {
		msg := cloudErrMsg(t, do(c.method, c.path, c.body), 403)
		if !strings.Contains(msg, "云服务器仅支持在开服电脑的 MineDeck 窗口中管理") {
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

type cloudTestStore map[string]string

func (s cloudTestStore) Get(k string) (string, error) { return s[k], nil }

func (s cloudTestStore) Set(k, v string) error {
	if v == "" {
		delete(s, k)
	} else {
		s[k] = v
	}
	return nil
}

func TestCloudConnectionRoutes(t *testing.T) {
	store := cloudTestStore{}
	cloud := cloudconn.New(cloudconn.Options{KnownHosts: new(string), Port: 27333, FrameOK: func() bool { return true }, Secrets: store})
	h := cloudWebWithManager(t, cloud)
	serve := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/probe":
			io.WriteString(w, `{"ok":true,"data":{"needLogin":true}}`)
		case "/api/login":
			http.SetCookie(w, &http.Cookie{Name: "amh_session", Value: "web-test-cookie", Path: "/", HttpOnly: true})
		default:
			w.WriteHeader(404)
		}
	})
	remote := httptest.NewTLSServer(serve)
	defer remote.Close()
	other := httptest.NewServer(serve)
	defer other.Close()
	const servers = "/api/cloud/servers"
	status := func() []any {
		return cloudData(t, cloudReq(t, h, "GET", "/api/cloud/conn", "", false))["states"].([]any)
	}
	if len(status()) != 0 {
		t.Fatal("未添加时状态列表应为空")
	}
	create := `{"name":"甲","method":"url","url":"` + remote.URL + `"}`
	id := cloudData(t, cloudReq(t, h, "POST", servers, create, false))["server"].(map[string]any)["id"].(string)
	base := servers + "/" + id
	post := func(action, body string) map[string]any {
		return cloudData(t, cloudReq(t, h, "POST", base+"/"+action, body, false))
	}
	if status()[0].(map[string]any)["state"] != "idle" {
		t.Fatal("新加的服务器应未连接")
	}
	s := post("connect", `{"id":"other","password":"web-test-input","remember":true}`)
	if s["state"] != "certUnknown" || s["id"] != id {
		t.Fatal("应按路径编号连接并等待确认指纹")
	}
	cloudErrMsg(t, cloudReq(t, h, "POST", base+"/cert", `{"fingerprint":"wrong"}`, false), 400)
	s = post("cert", `{"fingerprint":"`+s["seenFingerprint"].(string)+`"}`)
	if s["state"] != "connected" || len(s) != 4 {
		t.Fatal("确认后应只返回连接状态")
	}
	resp := cloudReq(t, h, "POST", base+"/entry", "", false)
	var result struct{ Data struct{ URL string } }
	if resp.Code != 200 || resp.Header().Get("Cache-Control") != "no-store" ||
		json.Unmarshal(resp.Body.Bytes(), &result) != nil || !strings.HasPrefix(result.Data.URL, "http://127.0.0.1:") {
		t.Fatal("入口或缓存策略错误")
	}
	if post("leave", "")["ok"] != true || status()[0].(map[string]any)["state"] != "connected" {
		t.Fatal("切回本机应保留连接")
	}
	if post("disconnect", "")["ok"] != true || status()[0].(map[string]any)["state"] != "idle" {
		t.Fatal("应立即断开")
	}
	cloudErrMsg(t, cloudReq(t, h, "POST", base+"/entry", "", false), 400)
	if post("connect", "")["state"] != "connected" {
		t.Fatal("会话未恢复")
	}
	pw, sess := "cloud."+id+".password", "cloud."+id+".session"
	cloudData(t, cloudReq(t, h, "PUT", base, strings.Replace(create, "甲", "乙", 1), false))
	if store[pw] == "" || store[sess] == "" || status()[0].(map[string]any)["state"] != "connected" {
		t.Fatal("改名不应断开或丢失凭据")
	}
	// 网址或连法变了，会话和记住的密码一起作废：记住的密码不能不经再输一次就发到新地址（主控 12-19 改）
	cloudData(t, cloudReq(t, h, "PUT", base, strings.Replace(create, remote.URL, other.URL, 1), false))
	if store[pw] != "" || store[sess] != "" || status()[0].(map[string]any)["state"] != "idle" {
		t.Fatal("改网址应断开并清除会话和记住的密码")
	}
	if post("connect", "")["state"] != "needPassword" {
		t.Fatal("改网址后不应拿旧密码去连新地址")
	}
	if post("connect", `{"password":"web-test-input"}`)["state"] != "connected" || store[pw] == "" || store[sess] == "" {
		t.Fatal("改网址后重新输入密码应能连上并存好两项凭据")
	}
	ssh := `{"name":"甲","method":"ssh","sshHost":"127.0.0.1","sshUser":"root","sshAuth":"password"}`
	cloudData(t, cloudReq(t, h, "PUT", base, ssh, false))
	if store[pw] != "" || store[sess] != "" || status()[0].(map[string]any)["state"] != "idle" {
		t.Fatal("换连法应断开并清除会话和记住的密码")
	}
	if post("connect", "")["state"] != "needSSHPassword" {
		t.Fatal("换成 SSH 后应要求输入 SSH 密码")
	}
	cloudData(t, cloudReq(t, h, "PUT", base, strings.Replace(create, remote.URL, other.URL, 1), false))
	if post("connect", `{"password":"web-test-input"}`)["state"] != "connected" || len(store) != 2 {
		t.Fatal("未存好两项凭据")
	}
	cloudData(t, cloudReq(t, h, "DELETE", base, "", false))
	if len(store) != 0 || len(status()) != 0 {
		t.Fatal("删除后残留凭据或状态")
	}
	for _, action := range []string{"connect", "cert", "hostkey", "token", "entry", "leave", "disconnect"} {
		cloudErrMsg(t, cloudReq(t, h, "POST", base+"/"+action, `{"fingerprint":"x","hostKey":"x","line":"x"}`, false), 404)
	}
}

func TestCloudSSHRoutes(t *testing.T) {
	token := strings.Repeat("a7", 32)
	remote := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/auth/me" || r.Header.Get("X-Token") != token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		io.WriteString(w, `{"ok":true,"data":{"local":true}}`)
	}))
	t.Cleanup(remote.Close)
	line := remote.URL + "/next/#token=" + token
	const phrase = "web-fixture-phrase"
	key, signer := sshtest.MakeKey(t, ssh.KeyAlgoED25519)
	peer := sshtest.New(t, sshtest.Options{
		Password: sshtest.TestPassword, Key: signer.PublicKey(), Target: remote.Listener.Addr().String(),
		Exec: func() sshtest.ExecResult { return sshtest.ExecResult{Code: 1, Stderr: "sudo unavailable"} },
	})
	store := cloudTestStore{}
	m := cloudconn.New(cloudconn.Options{Port: 27333, KnownHosts: new(string), Secrets: store})
	h := cloudWebWithManager(t, m)
	const servers = "/api/cloud/servers"
	in := map[string]any{
		"name": "甲", "method": "ssh", "sshHost": "127.0.0.1", "sshPort": peer.Port(), "sshUser": "ops", "sshAuth": "password",
	}
	body, _ := json.Marshal(in)
	id := cloudData(t, cloudReq(t, h, "POST", servers, string(body), false))["server"].(map[string]any)["id"].(string)
	base := servers + "/" + id
	post := func(path string, args map[string]any, code int) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(args)
		rec := cloudReq(t, h, "POST", path, string(raw), false)
		if rec.Code != code || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s 的响应状态或缓存策略不符，HTTP %d", path, rec.Code)
		}
		for _, secret := range []string{sshtest.TestPassword, phrase, token, line, "/__entry/"} {
			if strings.Contains(rec.Body.String(), secret) {
				t.Fatal("连接响应或错误回显了凭据")
			}
		}
		if code == http.StatusOK {
			return cloudData(t, rec)
		}
		return nil
	}
	post(base+"/connect", map[string]any{"password": ""}, 400)
	login := map[string]any{"id": "other", "sshPassword": sshtest.TestPassword, "remember": false}
	s := post(base+"/connect", login, 200)
	if s["id"] != id || s["state"] != "hostKeyUnknown" || s["seenHostKey"] != peer.HostKey() || peer.Auths.Load() != 0 {
		t.Fatal("SSH 连接应按路径 id 等待核对主机密钥")
	}
	post(base+"/hostkey", map[string]any{"hostKey": "wrong"}, 400)
	s = post(base+"/hostkey", map[string]any{"hostKey": s["seenHostKey"]}, 200)
	if s["state"] != "needToken" || s["command"] != "sudo -u minedeck minedeck url" {
		t.Fatal("确认后读不到令牌应提示贴本机地址")
	}
	post(base+"/token", map[string]any{"line": line + "-invalid"}, 400)
	s = post(base+"/token", map[string]any{"line": line}, 200)
	if s["state"] != "connected" || len(s) != 4 || store["cloud."+id+".token"] != line || store["cloud."+id+".sshpw"] != "" {
		t.Fatal("应保存手贴的地址、遵守记住开关，并只返回状态")
	}
	post(base+"/token", map[string]any{"line": line}, 400)
	if post(base+"/connect", login, 200)["state"] != "connected" || peer.Execs.Load() != 1 {
		t.Fatal("再次连接应复用已保存的手贴令牌")
	}

	urlID := cloudData(t, cloudReq(t, h, "POST", servers, `{"name":"乙","method":"url","url":"`+remote.URL+`"}`, false))["server"].(map[string]any)["id"].(string)
	for _, field := range []string{"sshPassword", "keyPassphrase"} {
		post(servers+"/"+urlID+"/connect", map[string]any{field: ""}, 400)
	}
	if m.Status()[0].State != cloudconn.Connected {
		t.Fatal("连法与参数不匹配不应断开当前连接")
	}
	in["sshAuth"], in["sshKeyPath"] = "key", sshtest.KeyFile(t, key, phrase)
	body, _ = json.Marshal(in)
	cloudData(t, cloudReq(t, h, "PUT", base, string(body), false))
	if post(base+"/connect", map[string]any{}, 200)["state"] != "needKeyPassphrase" {
		t.Fatal("加密私钥应要求口令")
	}
	s = post(base+"/connect", map[string]any{"keyPassphrase": phrase, "remember": true}, 200)
	if s["state"] != "needToken" || store["cloud."+id+".keypass"] != phrase || store["cloud."+id+".token"] != "" {
		t.Fatal("私钥口令应传到连接管理，变更认证方式须清除原令牌")
	}
}
