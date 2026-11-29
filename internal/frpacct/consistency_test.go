package frpacct

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"minedeck/internal/tunnel"
)

type createResult struct {
	st  tunnel.Status
	err error
}

// waitCreate 等新建的结果。正确的写法不会去等那次扣住的旧读，马上就回；改坏了的会一直等着，这里等 3 秒放掉旧读再取结果。
func waitCreate(rc chan createResult, release func()) createResult {
	select {
	case r := <-rc:
		return r
	case <-time.After(3 * time.Second):
		release()
		return <-rc
	}
}

// 新建以后找回编号的那次列表，结果要来自新建以后才发出的请求：界面早先发出、还没回来的那次隧道列表（新建之前的样子）不算。
func TestCreateIgnoresStaleInFlightRead(t *testing.T) {
	needDPAPI(t)
	ctx := context.Background()
	for name, setup := range map[string]func(e *env){
		"平台说建成了":     func(*env) {},
		"结果不明、其实建成了": func(e *env) { e.drop["/frp/api/newProxy"] = true },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t).connected()
			setup(e)
			release := e.holdStale("/frp/api/getUserProxies")
			defer release()
			go func() { _, _ = e.svc.PlatformTunnels(ctx, OpenFrp, false) }() // 界面早先发出的一次读：按新建之前的样子回
			e.waitArrived("/frp/api/getUserProxies")
			rc := make(chan createResult, 1)
			go func() {
				st, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 25565})
				rc <- createResult{st, err}
			}()
			r := waitCreate(rc, release)
			if r.err != nil || r.st.ProxyID != "300001" {
				t.Fatalf("应从新建以后的列表里找回编号：%+v %v", r.st, r.err)
			}
		})
	}
}

// dialFail 某个路径的请求连接都没建起来（请求确定没发出去），别的照常交给 next。
type dialFail struct {
	next http.RoundTripper
	path string
}

func (d dialFail) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path == d.path {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("203.0.113.9"), Port: 443}, Err: errors.New("connection refused")}
	}
	return d.next.RoundTrip(r)
}

// 「结果不明」的界定：请求确定没发出去的照普通的连不上报、不去列；发出去了没等到回音的，列得出来却没有也按 maybe 报。
// 连平台一起删的结果不明不当成确定没删。
func TestUncertainOutcomeRules(t *testing.T) {
	needDPAPI(t)
	ctx := context.Background()
	t.Run("新建请求没发出去", func(t *testing.T) {
		e := newEnv(t).connected()
		e.svc.client = newClient(&http.Client{Transport: dialFail{next: e.client().Transport, path: "/frp/api/newProxy"}})
		_, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 25565})
		var op *OnPlatformError
		if errors.As(err, &op) || codeOf(err) != 502 || !strings.Contains(err.Error(), "连不上 OpenFrp") {
			t.Fatalf("应是普通的连不上：%v", err)
		}
		if n := e.hit("/frp/api/getUserProxies"); n != 0 {
			t.Fatalf("没发出去就不该去列：列了 %d 次", n)
		}
	})
	t.Run("发出去了，列得出来却没有", func(t *testing.T) {
		e := newEnv(t).connected()
		e.cut["/frp/api/newProxy"] = true // 平台收到就断了，没做
		_, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 25565})
		op := onPlatform(t, err)
		if op.Code != 504 || op.Kind != OnPlatformMaybe || op.ProxyID != "" || !strings.Contains(err.Error(), "稍后到「已有隧道」里查看") ||
			op.Hint() != hintMaybeOnPlatform || strings.Contains(err.Error()+op.Hint(), "重试") {
			t.Fatalf("%+v：%v", op, err)
		}
		if len(e.ofNewBodies) != 0 || e.hit("/frp/api/newProxy") != 1 {
			t.Fatal("结果不明时不该重发")
		}
	})
	t.Run("删除结果不明", func(t *testing.T) {
		e := newEnv(t).connected()
		a, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: OpenFrp, ProxyID: "204518"})
		if err != nil {
			t.Fatal(err)
		}
		e.drop["/frp/api/removeProxy"] = true // 平台删了，回音没回来
		_, err = e.svc.DeleteWithPlatform(ctx, a.ID)
		var fe *Error
		if codeOf(err) != 504 || !errors.As(err, &fe) || !strings.Contains(err.Error(), "可能已经删了") || fe.Hint() != hintMaybeDeleted {
			t.Fatalf("应报删掉没有说不准：%v", err)
		}
		if len(e.tun.List()) != 1 {
			t.Fatal("说不准时本机记录要留着")
		}
		delete(e.drop, "/frp/api/removeProxy")
		res, err := e.svc.DeleteWithPlatform(ctx, a.ID) // 再点一次：平台上已经没有了，只删本机
		if err != nil || res.Platform != "missing" || len(e.tun.List()) != 0 {
			t.Fatalf("再点一次：%+v %v", res, err)
		}
	})
}

// 几个调用方合用一次取：头一个调用方取消了，后面接上来的照样拿到结果（取数不用头一个调用方的上下文）。
func TestSharedFetchSurvivesFirstCancel(t *testing.T) {
	e := newEnv(t).connected()
	c, err := e.svc.credOf(OpenFrp)
	if err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	fetch := func(ctx context.Context) (any, error) {
		close(started)
		<-release
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return "平台的回答", nil
	}
	ctxA, cancelA := context.WithCancel(context.Background())
	errA := make(chan error, 1)
	go func() { _, err := e.svc.cached(ctxA, c, "probe", time.Minute, fetch); errA <- err }()
	<-started
	cancelA()
	type got struct {
		v   any
		err error
	}
	gb := make(chan got, 1)
	go func() {
		v, err := e.svc.cached(context.Background(), c, "probe", time.Minute, fetch)
		gb <- got{v, err}
	}()
	select {
	case err := <-errA:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("头一个调用方取消了应先回去：%v", err)
		}
	case <-time.After(3 * time.Second):
		// 改坏了的写法：头一个调用方要等取完才回
	}
	close(release)
	if b := <-gb; b.err != nil || b.v != "平台的回答" {
		t.Fatalf("后面的调用方：%v %v", b.v, b.err)
	}
}

// 樱花的节点列表取不到时，隧道列表、概览里的平台条数、导入、连平台一起删照样能用（节点名和连接地址留空）。
func TestNatFrpTunnelsWithoutNodes(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	e.status["/v4/nodes"] = 502
	ts, err := e.svc.PlatformTunnels(ctx, NatFrp, false)
	if err != nil || len(ts) != 1 || ts[0].ProxyID != "778899" || ts[0].NodeName != "" || ts[0].Address != "" {
		t.Fatalf("隧道列表：%+v %v", ts, err)
	}
	if o, err := e.svc.Overview(ctx, NatFrp, false); err != nil || o.TunnelsOnPlatform == nil || *o.TunnelsOnPlatform != 1 {
		t.Fatalf("概览：%+v %v", o, err)
	}
	st, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: NatFrp, ProxyID: "778899"})
	if err != nil || st.PublicAddr != "" {
		t.Fatalf("导入：%+v %v", st, err)
	}
	if res, err := e.svc.DeleteWithPlatform(ctx, st.ID); err != nil || res.Platform != "deleted" {
		t.Fatalf("连平台一起删：%+v %v", res, err)
	}
}

// 樱花回了节点，键却一个也认不出来：按看不懂的返回报，不悄悄给空列表。一个节点都没有的照常是空列表。
func TestNatFrpNodesUnrecognized(t *testing.T) {
	e := newEnv(t).connected()
	ctx := context.Background()
	e.nfNodes = map[string]any{"node-a": map[string]any{"name": "某节点", "flag": 4}}
	if _, err := e.svc.Nodes(ctx, NatFrp, true); codeOf(err) != 502 || !strings.Contains(err.Error(), "没有正常响应") {
		t.Fatalf("认不出来的键：%v", err)
	}
	e.nfNodes = map[string]any{}
	e.now.Add(time.Minute)
	if ns, err := e.svc.Nodes(ctx, NatFrp, true); err != nil || len(ns) != 0 {
		t.Fatalf("空的：%+v %v", ns, err)
	}
}

// 樱花该有内容的接口回 2xx、响应体却是空的：按没有正常响应处理，不当成空列表、不当成核对过了。
func TestNatFrpEmpty2xxIsBroken(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	a, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: NatFrp, ProxyID: "778899"})
	if err != nil {
		t.Fatal(err)
	}
	e.reply["/v4/tunnels"] = ""
	if _, err := e.svc.PlatformTunnels(ctx, NatFrp, true); codeOf(err) != 502 {
		t.Fatalf("空的隧道列表：%v", err)
	}
	if _, err := e.svc.DeleteWithPlatform(ctx, a.ID); err == nil || len(e.tun.List()) != 1 {
		t.Fatalf("列表是空响应时不该当成「平台上没有」只删本机：%v", err)
	}
	e.reply["/v4/user/info"] = ""
	if _, err := e.svc.ConnectNatFrp(ctx, fakeKey2, true); err == nil {
		t.Fatal("空响应不能当成核对过了")
	}
}

// 不跟跳转：凭据在请求头里，跟过去就可能带到别处。平台回 3xx 时按没有正常响应报。
func TestNoRedirectFollowed(t *testing.T) {
	e := newEnv(t).connected()
	ctx := context.Background()
	e.redirect["/frp/api/getUserInfo"] = "/frp/api/elsewhere"
	e.redirect["/v4/user/info"] = "/v4/elsewhere"
	if _, err := e.svc.Overview(ctx, OpenFrp, false); codeOf(err) != 502 || !strings.Contains(err.Error(), "HTTP 302") {
		t.Fatalf("OpenFrp：%v", err)
	}
	if _, err := e.svc.Overview(ctx, NatFrp, false); codeOf(err) != 502 || !strings.Contains(err.Error(), "HTTP 302") {
		t.Fatalf("樱花：%v", err)
	}
	if e.hit("/frp/api/elsewhere") != 0 || e.hit("/v4/elsewhere") != 0 {
		t.Fatal("跟着跳转过去了")
	}
}

// 同一平台同时只许一个新建、导入、连平台一起删：两个真的并发请求，后来的回 409、不动平台。
func TestOneWritePerPlatformConcurrent(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	a, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: NatFrp, ProxyID: "778899"})
	if err != nil {
		t.Fatal(err)
	}
	release := e.hold("/v4/user/info")
	rc := make(chan createResult, 1)
	go func() {
		st, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: NatFrp, Node: 7, LocalPort: 25565})
		rc <- createResult{st, err}
	}()
	e.waitArrived("/v4/user/info")
	_, err1 := e.svc.CreateTunnel(ctx, CreateRequest{Provider: NatFrp, Node: 7, LocalPort: 25566})
	_, err2 := e.svc.ImportTunnel(ctx, ImportRequest{Provider: NatFrp, ProxyID: "778899"})
	_, err3 := e.svc.DeleteWithPlatform(ctx, a.ID)
	release()
	if r := <-rc; r.err != nil {
		t.Fatalf("先来的那个：%v", r.err)
	}
	for i, err := range []error{err1, err2, err3} {
		if codeOf(err) != 409 || !strings.Contains(err.Error(), "正在处理另一条") {
			t.Errorf("第 %d 个应回 409：%v", i+1, err)
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.nfBodies) != 1 || e.hits["/v4/tunnel/delete"] != 0 {
		t.Fatalf("后来的不该动平台：新建 %d 次、删除 %d 次", len(e.nfBodies), e.hits["/v4/tunnel/delete"])
	}
}

// 发起授权的请求还在途时取消、断开、又发起一次：晚回来的那一次装不上（不进入等待、不开轮询）。
func TestAuthorizeInFlightSuperseded(t *testing.T) {
	ctx := context.Background()
	for name, act := range map[string]func(e *env){
		"取消":    func(e *env) { e.svc.CancelOpenFrpAuth() },
		"断开":    func(e *env) { _ = e.svc.Disconnect(OpenFrp) },
		"又发起一次": func(e *env) { _, _ = e.svc.AuthorizeOpenFrp(ctx) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			release := e.hold("/argoAccess/requestLogin")
			errc := make(chan error, 1)
			go func() { _, err := e.svc.AuthorizeOpenFrp(ctx); errc <- err }()
			e.waitArrived("/argoAccess/requestLogin")
			act(e)
			release()
			if err := <-errc; codeOf(err) != 409 || !strings.Contains(err.Error(), "已被取消") {
				t.Fatalf("晚回来的那一次应作废：%v", err)
			}
			want := "none"
			if name == "又发起一次" {
				want = "pending" // 等的是后发起的那一次
			}
			if st := e.svc.PlatformStatus(OpenFrp); st.State != want {
				t.Fatalf("状态：%+v（应为 %s）", st, want)
			}
		})
	}
}

// 带 +、/、=、空格、引号、& 这些字符的假凭据：平台把它转义以后回显（网址转义大小写、JSON、HTML），报错里一律遮掉。
func TestEscapedEchoesMasked(t *testing.T) {
	const ofCred = `fake+of/auth=1 "q" &x`
	const nfCred = `fake+nat/key=2"q"&y<z>`
	forms := func(v string) []string {
		j, _ := json.Marshal(v)
		js := string(j[1 : len(j)-1])
		return []string{v, url.QueryEscape(v), url.PathEscape(v), lowerHexEscapes(url.QueryEscape(v)), js,
			strings.ReplaceAll(js, "/", `\/`), html.EscapeString(v)}
	}
	e := newEnv(t)
	_ = e.keys.Set(keyOpenFrp, ofCred)
	_ = e.keys.Set(keyNatFrp, nfCred)
	e.ofAuth, e.nfKey = ofCred, nfCred
	ctx := context.Background()
	for _, f := range forms(ofCred) {
		b, _ := json.Marshal(map[string]any{"data": nil, "flag": false, "msg": "回显：" + f})
		e.reply["/frp/api/getUserInfo"] = string(b)
		_, err := e.svc.Overview(ctx, OpenFrp, false)
		if err == nil || strings.Contains(err.Error(), f) || !strings.Contains(err.Error(), "***") {
			t.Errorf("OpenFrp 回显 %q：%v", f, err)
		}
	}
	for _, f := range forms(nfCred) {
		e.mu.Lock()
		e.nfReject = map[string]any{"code": 403, "msg": "回显：" + f}
		e.mu.Unlock()
		_, err := e.svc.Overview(ctx, NatFrp, false)
		if err == nil || strings.Contains(err.Error(), f) || !strings.Contains(err.Error(), "***") {
			t.Errorf("樱花回显 %q：%v", f, err)
		}
	}
}

// 授权轮询遇到 429 放慢：每次等的时间翻倍（最多 30 秒）。
func TestPollSlowsDownOn429(t *testing.T) {
	e := newEnv(t)
	e.pollStatus, e.pollMsg = 429, "请求过多"
	var mu sync.Mutex
	var waits []time.Duration
	e.svc.hooks.pollWait = func(d time.Duration) {
		mu.Lock()
		waits = append(waits, d)
		mu.Unlock()
	}
	if _, err := e.svc.AuthorizeOpenFrp(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "轮询三次", func() bool { mu.Lock(); defer mu.Unlock(); return len(waits) >= 3 })
	e.svc.CancelOpenFrpAuth()
	mu.Lock()
	defer mu.Unlock()
	if waits[0] != 2*e.svc.pollEvery || waits[1] != 2*waits[0] || waits[2] != 2*waits[1] {
		t.Fatalf("429 以后每次等的：%v（轮询间隔 %v）", waits[:3], e.svc.pollEvery)
	}
	if st := e.svc.PlatformStatus(OpenFrp); st.Reason == ReasonAuthFailed {
		t.Fatal("429 不该当成授权失败")
	}
}
