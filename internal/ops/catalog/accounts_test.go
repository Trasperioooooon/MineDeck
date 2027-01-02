package catalog

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/frpacct"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
	"minedeck/internal/tunnel"
)

const (
	acctFakeKey  = "fake-sakura-access-key-cat1"
	acctFakeUUID = "0f0f0f0f-1111-2222-3333-444444444444"
)

// acctPlatform 假的平台：樱花的 /user/info 认 acctFakeKey；OpenFrp 的授权请求回官方样子的授权地址、轮询一直是 204。
// 别的地址一律报错（测试里不联网）。
type acctPlatform struct{}

func (acctPlatform) RoundTrip(r *http.Request) (*http.Response, error) {
	reply := func(code int, body string) (*http.Response, error) {
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	switch {
	case r.URL.Host == "api.natfrp.com" && r.URL.Path == "/v4/user/info":
		if r.Header.Get("Authorization") != "Bearer "+acctFakeKey {
			return reply(500, `{"code":401,"msg":"访问密钥无效"}`)
		}
		return reply(200, `{"name":"steve","tunnels":2,"group":{"name":"普通用户","level":0},"traffic":[0,1]}`)
	case r.URL.Host == "access.openfrp.net" && r.URL.Path == "/argoAccess/requestLogin":
		return reply(200, `{"code":200,"msg":"query ok","data":{"authorization_url":"https://console.openfrp.net/usercenter?argoaccess=`+acctFakeUUID+`","request_uuid":"`+acctFakeUUID+`"}}`)
	case r.URL.Host == "access.openfrp.net" && r.URL.Path == "/argoAccess/pollLogin":
		return reply(204, "")
	}
	return nil, errors.New("测试里不许联网：" + r.URL.Host)
}

type acctKeys struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *acctKeys) Get(n string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.m[n], nil
}
func (k *acctKeys) Set(n, v string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if v == "" {
		delete(k.m, n)
	} else {
		k.m[n] = v
	}
	return nil
}
func (k *acctKeys) State(n string) (bool, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.m[n] != "", false
}

func newAccountCatalog(t *testing.T) (*ops.Registry, *frpacct.Service) {
	t.Helper()
	newCatalog(t) // 临时程序目录
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	acc := frpacct.New(frpacct.Options{Keys: &acctKeys{m: map[string]string{}}, Tun: tun, WebPort: 27333, HTTP: &http.Client{Transport: acctPlatform{}}})
	t.Cleanup(acc.Close)
	return New(Env{Mgr: mgr, Tun: tun, Port: 27333, Accounts: acc}), acc
}

// 账户的操作只许人操作：应用内助手、MCP、游戏内 AI 一律 403，也不在它们的工具清单里；
// 局域网里只能看连接状态，别的回 403。
func TestAccountOpsHumanAndLocalOnly(t *testing.T) {
	reg, _ := newAccountCatalog(t)
	ctx := context.Background()
	names := []string{"account.status", "account.overview", "account.nodes", "account.tunnels", "account.openfrp.authorize", "account.openfrp.cancel",
		"account.natfrp.connect", "account.disconnect", "account.tunnel.create", "account.tunnel.import", "account.tunnel.delete", "account.tunnel.remote.delete"}
	args := ops.Args(`{"provider":"natfrp","accessKey":"` + acctFakeKey + `","node":1,"localPort":25565,"proxyId":"1","id":"tun1"}`)
	for _, src := range []ops.Source{ops.SrcAssistant, ops.SrcMCP, ops.SrcGameChat, ops.SrcCompanion} {
		c := ops.Caller{Source: src, Actor: "AI", Local: true}
		for _, op := range reg.Available(c) {
			if strings.HasPrefix(op.Name, "account.") {
				t.Errorf("%s 的工具清单里有 %s", src, op.Name)
			}
		}
		for _, n := range names {
			if _, err := reg.Do(ctx, c, n, args); ops.CodeOf(err) != 403 {
				t.Errorf("%s 调 %s 应回 403：%v", src, n, err)
			}
		}
	}
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.23"}
	for _, n := range names {
		_, err := reg.Do(ctx, lan, n, args)
		if n == "account.status" {
			if err != nil {
				t.Errorf("局域网里应能看连接状态：%v", err)
			}
			continue
		}
		if ops.CodeOf(err) != 403 || err.Error() != accountAccessMessage().Text {
			t.Errorf("局域网调 %s 应回 403：%v", n, err)
		}
	}
}

// 用途填错时报「未知的用途」（不是 schema 那句带空串的可选值），不联网。
func TestAccountTunnelPurposeError(t *testing.T) {
	reg, _ := newAccountCatalog(t)
	ui := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	for _, n := range []string{"account.tunnel.create", "account.tunnel.import"} {
		_, err := reg.Do(context.Background(), ui, n, ops.Args(`{"provider":"natfrp","node":1,"localPort":25565,"proxyId":"1","purpose":"music"}`))
		if ops.CodeOf(err) != 400 || !strings.Contains(err.Error(), "未知的用途") {
			t.Errorf("%s：%v", n, err)
		}
	}
}

// 操作记录里访问密钥写成 ***（实际去读操作记录，不只靠「应该会」）；报错原文里也没有它。
// OpenFrp 授权地址只回给调用方，不进操作记录。
func TestAccountOpLogMasksSecrets(t *testing.T) {
	reg, acc := newAccountCatalog(t)
	ctx := context.Background()
	ui := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	if _, err := reg.Do(ctx, ui, "account.natfrp.connect", ops.Args(`{"accessKey":"wrong-fake-key-0000","remember":true}`)); ops.CodeOf(err) != 400 {
		t.Fatalf("不认的密钥：%v", err)
	}
	if _, err := reg.Do(ctx, ui, "account.natfrp.connect", ops.Args(`{"accessKey":"`+acctFakeKey+`","remember":false}`)); err != nil {
		t.Fatal(err)
	}
	if st := acc.PlatformStatus(frpacct.NatFrp); st.State != "connected" || !st.Session {
		t.Fatalf("状态：%+v", st)
	}
	res, err := reg.Do(ctx, ui, "account.openfrp.authorize", nil)
	if err != nil {
		t.Fatal(err)
	}
	if s := res.(*frpacct.AuthStart); !strings.Contains(s.AuthorizationURL, acctFakeUUID) {
		t.Fatalf("授权地址应回给本机的调用方：%+v", s)
	}
	recs, _ := reg.Log.Query(ops.Query{Op: "account."})
	if len(recs) != 3 {
		t.Fatalf("应有 3 条操作记录（连接两次、发起授权一次）：%+v", recs)
	}
	for _, r := range recs {
		if r.Op == "account.natfrp.connect" && !strings.Contains(string(r.Args), `"accessKey":"***"`) {
			t.Errorf("操作记录里的访问密钥没遮掉：%s", r.Args)
		}
	}
	ents, _ := os.ReadDir(filepath.Join(app.Base, "logs", "ops"))
	if len(ents) == 0 {
		t.Fatal("没有操作记录文件")
	}
	for _, e := range ents {
		b, _ := os.ReadFile(filepath.Join(app.Base, "logs", "ops", e.Name()))
		for _, leak := range []string{acctFakeKey, "wrong-fake-key-0000", acctFakeUUID, "argoaccess"} {
			if strings.Contains(string(b), leak) {
				t.Errorf("操作记录文件里有 %q：%s", leak, b)
			}
		}
	}
	// 只读、会轮询的不写记录
	for _, n := range []string{"account.status", "account.overview"} {
		_, _ = reg.Do(ctx, ui, n, ops.Args(`{"provider":"natfrp"}`))
	}
	if recs, _ := reg.Log.Query(ops.Query{Op: "account."}); len(recs) != 3 {
		t.Fatalf("读的操作不该写记录：%d 条", len(recs))
	}
}

// expiringPlatform 假的樱花：/user/info 先认 acctFakeKey，reject 以后回「访问密钥无效」（HTTP 500、code 401，同实测）。
type expiringPlatform struct {
	mu     sync.Mutex
	reject bool
}

func (p *expiringPlatform) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "api.natfrp.com" || r.URL.Path != "/v4/user/info" {
		return nil, errors.New("测试里不许联网：" + r.URL.Host)
	}
	p.mu.Lock()
	reject := p.reject
	p.mu.Unlock()
	code, body := 200, `{"name":"steve","tunnels":2,"group":{"name":"普通用户","level":0},"traffic":[0,1]}`
	if reject || r.Header.Get("Authorization") != "Bearer "+acctFakeKey {
		code, body = 500, `{"code":401,"msg":"访问密钥无效"}`
	}
	return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

// 局域网里看连接状态不带 lastError（那句话里可能有平台说的原话），state、reason 照给；本机看照旧带。
func TestAccountStatusLANWithoutLastError(t *testing.T) {
	newCatalog(t)
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	plat := &expiringPlatform{}
	acc := frpacct.New(frpacct.Options{Keys: &acctKeys{m: map[string]string{}}, Tun: tun, WebPort: 27333, HTTP: &http.Client{Transport: plat}})
	t.Cleanup(acc.Close)
	reg := New(Env{Mgr: mgr, Tun: tun, Port: 27333, Accounts: acc})
	ctx := context.Background()
	ui := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	if _, err := reg.Do(ctx, ui, "account.natfrp.connect", ops.Args(`{"accessKey":"`+acctFakeKey+`"}`)); err != nil {
		t.Fatal(err)
	}
	plat.mu.Lock()
	plat.reject = true
	plat.mu.Unlock()
	if _, err := reg.Do(ctx, ui, "account.overview", ops.Args(`{"provider":"natfrp"}`)); ops.CodeOf(err) != 409 {
		t.Fatalf("凭据失效：%v", err)
	}
	local, err := reg.Do(ctx, ui, "account.status", nil)
	if err != nil {
		t.Fatal(err)
	}
	if st := local.(frpacct.Status).NatFrp; st.State != "none" || st.Reason != frpacct.ReasonExpired || st.LastError == "" {
		t.Fatalf("本机看：%+v", st)
	}
	lan, err := reg.Do(ctx, ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.23"}, "account.status", nil)
	if err != nil {
		t.Fatal(err)
	}
	if st := lan.(frpacct.Status).NatFrp; st.State != "none" || st.Reason != frpacct.ReasonExpired || st.LastError != "" {
		t.Fatalf("局域网里看：%+v", st)
	}
}
