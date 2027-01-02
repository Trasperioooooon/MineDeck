package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"minedeck/internal/ai"
	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/errhint"
	"minedeck/internal/frpacct"
	"minedeck/internal/inst"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/secret"
	"minedeck/internal/tunnel"
)

const acctKey = "fake-sakura-access-key-web1"

// acctPlatform 假的樱花：/user/info、/nodes、新建隧道（201）。别的地址一律报错（测试里不联网）。
type acctPlatform struct {
	mu   sync.Mutex
	made int
	fail error // 不为 nil 时每个请求都以它失败，摆出连不上平台的情形
}

func (p *acctPlatform) RoundTrip(r *http.Request) (*http.Response, error) {
	reply := func(code int, body string) (*http.Response, error) {
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	if r.URL.Host != "api.natfrp.com" {
		return nil, errors.New("测试里不许联网：" + r.URL.Host)
	}
	if p.fail != nil {
		return nil, p.fail
	}
	if r.Header.Get("Authorization") != "Bearer "+acctKey {
		return reply(500, `{"code":401,"msg":"访问密钥无效"}`)
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /v4/user/info":
		return reply(200, `{"name":"steve","token":"`+acctKey+`","tunnels":2,"group":{"name":"普通用户","level":0},"traffic":[0,1]}`)
	case "GET /v4/nodes":
		return reply(200, `{"5":{"name":"浙江移动PLUS1","host":"sk-5.natfrp.cloud","description":"","vip":0,"flag":44}}`)
	case "GET /v4/tunnels":
		return reply(200, `[]`)
	case "POST /v4/tunnels":
		p.mu.Lock()
		p.made++
		p.mu.Unlock()
		return reply(201, `{"id":700001,"name":"mc_25565_abcd","remote":"40001"}`)
	}
	return reply(404, `{"code":404,"msg":"没有"}`)
}

type acctEnv struct {
	h    http.Handler
	plat *acctPlatform
}

func newAcctEnv(t *testing.T) *acctEnv {
	t.Helper()
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("当前平台暂不支持密钥加密存储")
	}
	old := []string{app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir}
	oldKeyDir := secret.KeyDir()
	t.Cleanup(func() {
		app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir = old[0], old[1], old[2], old[3], old[4]
		secret.SetKeyDir(oldKeyDir)
	})
	app.Base = t.TempDir()
	secret.SetKeyDir(app.Base)
	app.ServersDir = filepath.Join(app.Base, "servers")
	app.BackupsDir = filepath.Join(app.Base, "backups")
	app.CacheDir = filepath.Join(app.Base, "cache")
	app.RuntimesDir = filepath.Join(app.Base, "runtimes")
	if _, err := app.UpdateConfig(func(c *app.Config) error { *c = app.Config{Source: "auto"}; return nil }); err != nil {
		t.Fatal(err)
	}
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	plat := &acctPlatform{}
	acc := frpacct.New(frpacct.Options{Keys: app.Secrets(), Tun: tun, WebPort: 27333, HTTP: &http.Client{Transport: plat}})
	t.Cleanup(acc.Close)
	nd := &noDial{}
	aiSvc := ai.NewService(ai.Options{Dir: filepath.Join(app.Base, "data", "ai"), Keys: app.Secrets(), HTTP: nd.client(), Mirrors: dl.PriceMirrors})
	reg := catalog.New(catalog.Env{Mgr: mgr, Tun: tun, AI: aiSvc, Port: 27333, Accounts: acc})
	e := &acctEnv{h: New(mgr, tun, reg, catalog.NewAssistant(reg, aiSvc, Token)), plat: plat}
	e.call(t, "PUT", "/api/config", `{"lanPassword":"`+lanPass+`","listenLan":true}`, 200)
	return e
}

func (e *acctEnv) call(t *testing.T, method, path, body string, want int, opts ...reqOpt) *httptest.ResponseRecorder {
	t.Helper()
	return (&fullEnv{h: e.h}).call(t, method, path, body, want, opts...)
}

// 账户的接口：未登录回 401；已登录远程管理员按设计 6.2 节第一组放开全部 10 个接口（且不泄露密钥）；本机照常，没连上时回 409。
func TestAccountRoutesLocalOnly(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))

	e := newAcctEnv(t)
	login := e.call(t, "POST", "/api/login", `{"password":"`+lanPass+`"}`, 200, fromLAN, noToken)
	cookie := login.Result().Cookies()
	if len(cookie) == 0 {
		t.Fatal("登录没有下发 Cookie")
	}
	var lr struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	_ = json.Unmarshal(login.Body.Bytes(), &lr)
	lan := []reqOpt{fromLAN, noToken, func(r *http.Request) {
		r.AddCookie(cookie[0])
		if lr.Data.CSRFToken != "" {
			r.Header.Set("X-CSRF-Token", lr.Data.CSRFToken)
		}
	}}
	rec := e.call(t, "GET", "/api/accounts", "", 200, lan...)
	if !strings.Contains(rec.Body.String(), `"natfrp":{"state":"none"}`) {
		t.Fatalf("局域网里看连接状态：%s", rec.Body)
	}
	for _, c := range []struct {
		method, path, body string
		remoteCode         int
	}{
		{"GET", "/api/accounts/natfrp/overview", "", 409},
		{"GET", "/api/accounts/openfrp/nodes", "", 409},
		{"GET", "/api/accounts/natfrp/tunnels?refresh=1", "", 409},
		{"POST", "/api/accounts/openfrp/authorize", "", 502},
		{"POST", "/api/accounts/openfrp/authorize/cancel", "", 200},
		{"PUT", "/api/accounts/natfrp/key", `{"accessKey":"` + acctKey + `"}`, 200},
		{"DELETE", "/api/accounts/natfrp", "", 200},
		{"POST", "/api/accounts/natfrp/tunnels", `{"accessKey":"` + acctKey + `"}`, 400},
		{"POST", "/api/accounts/natfrp/tunnels/import", `{"accessKey":"` + acctKey + `"}`, 400},
		{"DELETE", "/api/accounts/natfrp/tunnels/778899", "", 409},
		{"DELETE", "/api/tunnels/tun1/with-platform", "", 404},
	} {
		e.call(t, c.method, c.path, c.body, 401, fromLAN, noToken)
		rec := e.call(t, c.method, c.path, c.body, c.remoteCode, lan...)
		if strings.Contains(rec.Body.String(), acctKey) {
			t.Errorf("%s %s 响应泄露密钥：%s", c.method, c.path, rec.Body)
		}
	}
	e.call(t, "GET", "/api/accounts/natfrp/overview", "", 409)
	e.call(t, "GET", "/api/accounts/bogus/overview", "", 400)
	e.call(t, "DELETE", "/api/accounts/natfrp", "", 200)
	e.plat.mu.Lock()
	defer e.plat.mu.Unlock()
	if e.plat.made != 0 {
		t.Fatal("未传合法建隧道参数时不应在平台上新建隧道")
	}
}

// 平台上建好了、本机存不进去：响应里带 alreadyOnPlatform（kind、编号），界面分得出「平台上已经有了」；
// 连接、状态、报错里都没有访问密钥。
func TestAccountCreateAlreadyOnPlatform(t *testing.T) {
	e := newAcctEnv(t)
	e.call(t, "PUT", "/api/accounts/natfrp/key", `{"accessKey":"`+acctKey+`"}`, 200, fromUI)
	if rec := e.call(t, "GET", "/api/accounts", "", 200); strings.Contains(rec.Body.String(), acctKey) || !strings.Contains(rec.Body.String(), `"natfrp":{"state":"connected"}`) {
		t.Fatalf("状态：%s", rec.Body)
	}
	p := filepath.Join(app.Base, "tunnels.json")
	if err := os.WriteFile(p, []byte(`{"seq":0,"tunnels":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if err := os.Chmod(p, 0o444); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(p, 0o644) })
	} else {
		if os.Geteuid() == 0 {
			t.Skip("root 用户忽略目录只读权限")
		}
		if err := os.Chmod(app.Base, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(app.Base, 0o755) })
	}
	rec := e.call(t, "POST", "/api/accounts/natfrp/tunnels", `{"node":5,"localPort":25565}`, 500, fromUI)
	var body struct {
		OK                bool           `json:"ok"`
		Error             string         `json:"error"`
		Hint              string         `json:"hint"`
		AlreadyOnPlatform map[string]any `json:"alreadyOnPlatform"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	a := body.AlreadyOnPlatform
	if body.OK || a["kind"] != "created" || a["proxyId"] != "700001" || a["provider"] != "natfrp" || body.Hint == "" || !strings.Contains(body.Error, "没能存进 MineDeck") {
		t.Fatalf("响应：%s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), acctKey) {
		t.Fatalf("响应里有访问密钥：%s", rec.Body)
	}
}

type fieldsErr struct{ fields map[string]any }

func (fieldsErr) Error() string                 { return "平台上已经建好了" }
func (e fieldsErr) ErrorFields() map[string]any { return e.fields }
func (fieldsErr) Hint() string                  { return "可在「已有隧道」里选用" }

// writeErr：附加字段不能覆盖原文、提示、摘要标志和请求结果。
func TestWriteErrFields(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{errors.New("隧道不存在"), `{"error":"隧道不存在","ok":false,"safeSummary":true}` + "\n"},
		{errhint.Wrap(errors.New("dial tcp: i/o timeout"), "请检查网络后重试"), `{"error":"dial tcp: i/o timeout","hint":"请检查网络后重试","ok":false,"safeSummary":true}` + "\n"},
		{fmt.Errorf("外层：%w", fieldsErr{map[string]any{"alreadyOnPlatform": map[string]any{"kind": "created"}, "ok": true, "error": "盖掉", "hint": "盖掉", "safeSummary": false}}),
			`{"alreadyOnPlatform":{"kind":"created"},"error":"外层：平台上已经建好了","hint":"可在「已有隧道」里选用","ok":false,"safeSummary":true}` + "\n"},
	} {
		rec := httptest.NewRecorder()
		writeErr(rec, 500, c.err)
		if rec.Code != 500 || rec.Body.String() != c.want || rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
			t.Errorf("%v → %d %q", c.err, rec.Code, rec.Body.String())
		}
	}
}
