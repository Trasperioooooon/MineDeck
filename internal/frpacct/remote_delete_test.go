package frpacct

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/tunnel"
)

// 两家平台各自的隧道列表、删除接口的路径，和一条本机没有使用的隧道。
var remoteCases = []struct{ provider, id, list, remove string }{
	{OpenFrp, "204518", "/frp/api/getUserProxies", "/frp/api/removeProxy"},
	{NatFrp, "778899", "/v4/tunnels", "/v4/tunnel/delete"},
}

func (e *env) platformList(t *testing.T, p string) *PlatformList {
	t.Helper()
	l, err := e.svc.PlatformList(context.Background(), p, false)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// loadTunnels 换成按这份 tunnels.json 读进来的隧道管理（e.tun 和 e.svc.tun 指向同一个）。
func (e *env) loadTunnels(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(app.Base, "tunnels.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	e.tun = tunnel.NewManager()
	e.svc.tun = e.tun
}

// 只删平台上的一条：在就删掉，缓存跟着作废；已经没有时返回 missing，不再发删除请求；本机的列表一直不动。
func TestDeleteOnPlatform(t *testing.T) {
	needDPAPI(t)
	for _, c := range remoteCases {
		t.Run(c.provider, func(t *testing.T) {
			e := newEnv(t).connected()
			ctx := context.Background()
			if _, err := e.tun.Add(tunnel.Tunnel{Provider: "custom", Name: "自建", ServerAddr: "frp.example.com", ServerPort: 7000, RemotePort: 25570, LocalPort: 25565}); err != nil {
				t.Fatal(err)
			}
			if !hasProxy(e.platformList(t, c.provider).Tunnels, c.id) { // 顺便放进缓存
				t.Fatalf("假平台上应有 %s", c.id)
			}
			res, err := e.svc.DeleteOnPlatform(ctx, c.provider, " 0"+c.id, "") // 前导零、空白照样认
			if err != nil || res.Platform != "deleted" {
				t.Fatalf("%+v %v", res, err)
			}
			if hasProxy(e.platformList(t, c.provider).Tunnels, c.id) {
				t.Fatal("删掉以后不该再列出来（缓存要作废）")
			}
			res, err = e.svc.DeleteOnPlatform(ctx, c.provider, c.id, "")
			if err != nil || res.Platform != "missing" {
				t.Fatalf("再删一次：%+v %v", res, err)
			}
			if n := e.hit(c.remove); n != 1 {
				t.Fatalf("删除请求应只发一次，发了 %d 次", n)
			}
			if ls := e.tun.List(); len(ls) != 1 || ls[0].Name != "自建" {
				t.Fatalf("本机的列表不该动：%+v", ls)
			}
		})
	}
}

// 本机有记录指向它的拒绝，不向平台发任何请求。老记录的编号带前导零也认得出。
func TestDeleteOnPlatformRefusesInUse(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	e.loadTunnels(t, `{"seq":1,"tunnels":[{"id":"tun1","provider":"openfrp","name":"老隧道","credential":"plain-old-fake-token","proxyId":" 0204518"}]}`)
	_, err := e.svc.DeleteOnPlatform(context.Background(), OpenFrp, "204518", "")
	if codeOf(err) != 409 || !strings.Contains(err.Error(), "老隧道") {
		t.Fatalf("本机在用的应回 409：%v", err)
	}
	if e.hit("/frp/api/getUserProxies") != 0 || e.hit("/frp/api/removeProxy") != 0 {
		t.Fatal("拒绝时不该去动平台")
	}
	// 同一个编号在另一家平台上是另一条隧道，不受影响
	if res, err := e.svc.DeleteOnPlatform(context.Background(), NatFrp, "204518", ""); err != nil || res.Platform != "missing" {
		t.Fatalf("%+v %v", res, err)
	}
}

// 平台的列表回来以前，本机加了一条指向它的、账户被断开、账户被换掉、调用方取消：都不发删除请求。
func TestDeleteOnPlatformRechecksBeforeRemoving(t *testing.T) {
	needDPAPI(t)
	for _, tc := range []struct {
		name string
		do   func(t *testing.T, e *env, cancel context.CancelFunc)
		ok   func(err error) bool
	}{
		{"本机刚加了一条指向它的", func(t *testing.T, e *env, _ context.CancelFunc) {
			if _, err := e.tun.Add(tunnel.Tunnel{Provider: NatFrp, Name: "手动加的", ProxyID: "778899", Credential: fakeKey}); err != nil {
				t.Skip("删除从头到尾都占着这个编号，中途加不进来，也对")
			}
		}, func(err error) bool { return codeOf(err) == 409 && strings.Contains(err.Error(), "手动加的") }},
		{"账户被断开", func(t *testing.T, e *env, _ context.CancelFunc) { _ = e.svc.Disconnect(NatFrp) },
			func(err error) bool { return codeOf(err) == 409 }},
		{"账户被换掉", func(t *testing.T, e *env, _ context.CancelFunc) {
			e.mu.Lock()
			e.nfKey = fakeKey2
			e.mu.Unlock()
			if _, err := e.svc.ConnectNatFrp(context.Background(), fakeKey2, true); err != nil {
				t.Fatal(err)
			}
		}, func(err error) bool { return codeOf(err) == 409 }},
		{"调用方取消", func(_ *testing.T, _ *env, cancel context.CancelFunc) { cancel() },
			func(err error) bool { return errors.Is(err, context.Canceled) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t).connected()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			release := e.holdStale("/v4/tunnels") // 按发出时的样子回：那条还在
			defer release()
			errc := make(chan error, 1)
			go func() {
				_, err := e.svc.DeleteOnPlatform(ctx, NatFrp, "778899", "")
				errc <- err
			}()
			e.waitArrived("/v4/tunnels")
			tc.do(t, e, cancel)
			release()
			if err := <-errc; !tc.ok(err) {
				t.Fatalf("%v", err)
			}
			if n := e.hit("/v4/tunnel/delete"); n != 0 {
				t.Fatalf("不该发删除请求，发了 %d 次", n)
			}
		})
	}
}

// 删除请求在途的时候，本机不能新增、也不能改出一条指向它的记录：不然平台上删掉了，本机却留下一条刚存好的。
// 别的编号、别家平台的不受影响；删完就放开。
func TestDeleteOnPlatformBlocksLocalReference(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	other, err := e.tun.Add(tunnel.Tunnel{Provider: OpenFrp, Name: "另一条", ProxyID: "204519", Credential: fakeToken})
	if err != nil {
		t.Fatal(err)
	}
	release := e.hold("/frp/api/removeProxy")
	errc := make(chan error, 1)
	go func() {
		_, err := e.svc.DeleteOnPlatform(context.Background(), OpenFrp, "204518", "")
		errc <- err
	}()
	e.waitArrived("/frp/api/removeProxy")
	_, addErr := e.tun.Add(tunnel.Tunnel{Provider: OpenFrp, Name: "撞上的", ProxyID: "0204518", Credential: fakeToken})
	id := "204518"
	patchErr := e.tun.PatchOpt(other.ID, tunnel.Patch{ProxyID: &id}, tunnel.UpdateOpts{})
	_, freeErr := e.tun.Add(tunnel.Tunnel{Provider: NatFrp, Name: "别家的", ProxyID: "204518", Credential: fakeKey})
	name := "改个名字"
	renameErr := e.tun.PatchOpt(other.ID, tunnel.Patch{Name: &name}, tunnel.UpdateOpts{})
	release()
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	if addErr == nil || patchErr == nil {
		t.Errorf("正在从平台删的编号，本机不该存得进去：新增 %v，修改 %v", addErr, patchErr)
	}
	if freeErr != nil || renameErr != nil {
		t.Errorf("别的不受影响：别家平台 %v，改名 %v", freeErr, renameErr)
	}
	for _, st := range e.tun.List() {
		if n, ok := tunnel.ParseProxyID(st.ProxyID); ok && n == 204518 && st.Provider == OpenFrp {
			t.Errorf("本机留下了一条平台上已经没有的：%+v", st)
		}
	}
	if _, err := e.tun.Add(tunnel.Tunnel{Provider: OpenFrp, Name: "删完以后", ProxyID: "204518", Credential: fakeToken}); err != nil {
		t.Errorf("删完要放开：%v", err)
	}
}

// 没删成（平台拒绝、结果不明、账户不对）以后也要放开，不能一直占着。
func TestDeleteOnPlatformReleasesAfterFailure(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	e.reply["/v4/tunnel/delete"] = `{"deleted":[],"failed":[]}`
	if _, err := e.svc.DeleteOnPlatform(context.Background(), NatFrp, "778899", ""); codeOf(err) != 502 {
		t.Fatalf("平台没删成：%v", err)
	}
	if !hasProxy(e.platformList(t, NatFrp).Tunnels, "778899") {
		t.Fatal("没删成的应还在")
	}
	if _, err := e.svc.ImportTunnel(context.Background(), ImportRequest{Provider: NatFrp, ProxyID: "778899"}); err != nil {
		t.Fatalf("没删成以后应能导入：%v", err)
	}
}

// 填错的、没连上的、本机列表读不出来的：都不动平台。
func TestDeleteOnPlatformRejectedEarly(t *testing.T) {
	needDPAPI(t)
	ctx := context.Background()
	e := newEnv(t).connected()
	for _, id := range []string{"", "abc", "-5", "+5", "0", "8,9"} {
		if _, err := e.svc.DeleteOnPlatform(ctx, OpenFrp, id, ""); codeOf(err) != 400 {
			t.Errorf("编号 %q 应回 400：%v", id, err)
		}
	}
	if _, err := e.svc.DeleteOnPlatform(ctx, "custom", "1", ""); codeOf(err) != 400 {
		t.Errorf("自建 frps：%v", err)
	}
	if _, err := newEnv(t).svc.DeleteOnPlatform(ctx, NatFrp, "778899", ""); codeOf(err) != 409 {
		t.Errorf("没连上：%v", err)
	}
	e2 := newEnv(t).connected()
	e2.loadTunnels(t, "{坏了")
	if _, err := e2.svc.DeleteOnPlatform(ctx, OpenFrp, "204518", ""); codeOf(err) != 503 {
		t.Errorf("本机列表读不出来，无从判断在不在用：%v", err)
	}
	if e.hit("/frp/api/removeProxy")+e2.hit("/frp/api/removeProxy")+e2.hit("/frp/api/getUserProxies") != 0 {
		t.Error("不该去动平台")
	}
	if l := e2.platformList(t, OpenFrp); l.Missing != nil || len(l.Tunnels) == 0 {
		t.Errorf("本机列表读不出来时 missing 为 null，平台上的照样给：%+v", l)
	}
}

// 删除的请求发出去了、没有确定的回音：回 504，不说成没删；再点一次时平台上已经没有了。
func TestDeleteOnPlatformUncertain(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	e.drop["/frp/api/removeProxy"] = true // 平台删了，回音没回来
	_, err := e.svc.DeleteOnPlatform(context.Background(), OpenFrp, "204518", "")
	var fe *Error
	if codeOf(err) != 504 || !errors.As(err, &fe) || !strings.Contains(err.Error(), "没能确认") || !strings.Contains(fe.Hint(), "可能已经删了") {
		t.Fatalf("%v", err)
	}
	if strings.Contains(err.Error()+fe.Hint(), "记录还在") {
		t.Fatalf("本机没有记录，不该这样说：%v / %s", err, fe.Hint())
	}
	if res, err := e.svc.DeleteOnPlatform(context.Background(), OpenFrp, "204518", ""); err != nil || res.Platform != "missing" {
		t.Fatalf("再点一次：%+v %v", res, err)
	}
}

// 和新建、导入、连平台一起删共用「同一家平台同时只许一个」：正在删的时候去导入、去删另一条都被拒。
func TestDeleteOnPlatformOneAtATime(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	release := e.hold("/frp/api/removeProxy")
	errc := make(chan error, 1)
	go func() {
		_, err := e.svc.DeleteOnPlatform(context.Background(), OpenFrp, "204518", "")
		errc <- err
	}()
	e.waitArrived("/frp/api/removeProxy")
	_, err := e.svc.ImportTunnel(context.Background(), ImportRequest{Provider: OpenFrp, ProxyID: "204518"})
	_, err2 := e.svc.DeleteOnPlatform(context.Background(), OpenFrp, "204519", "")
	release()
	if codeOf(err) != 409 || codeOf(err2) != 409 || len(e.tun.List()) != 0 {
		t.Fatalf("导入 %v，再删一条 %v，本机 %d 条", err, err2, len(e.tun.List()))
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
}

// 账户标记：概览和平台隧道里给的一样，同一次连接不变；断开再连、换了密钥以后就不同。里面看不出凭据。
func TestAccountMark(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	mark := func() string {
		t.Helper()
		l := e.platformList(t, NatFrp)
		o, err := e.svc.Overview(ctx, NatFrp, false)
		if err != nil {
			t.Fatal(err)
		}
		if l.Account == "" || l.Account != o.Account {
			t.Fatalf("两处给的标记应相同、不为空：%q %q", l.Account, o.Account)
		}
		if strings.Contains(l.Account, fakeKey) || strings.Contains(l.Account, fakeKey2) {
			t.Fatalf("标记里不能有凭据：%q", l.Account)
		}
		return l.Account
	}
	a := mark()
	if b := mark(); b != a {
		t.Fatalf("同一次连接应不变：%q → %q", a, b)
	}
	if o, err := e.svc.Overview(ctx, OpenFrp, false); err != nil || o.Account == "" || o.Account == a {
		t.Fatalf("两家各有各的：%+v %v", o, err)
	}
	_ = e.svc.Disconnect(NatFrp)
	if _, err := e.svc.ConnectNatFrp(ctx, fakeKey, true); err != nil {
		t.Fatal(err)
	}
	b := mark()
	e.mu.Lock()
	e.nfKey = fakeKey2
	e.mu.Unlock()
	if _, err := e.svc.ConnectNatFrp(ctx, fakeKey2, true); err != nil {
		t.Fatal(err)
	}
	if c := mark(); a == b || b == c || a == c {
		t.Fatalf("断开再连、换了密钥以后应不同：%q %q %q", a, b, c)
	}
}

// 带着标记的删除、导入：不是现在这个账户的回 409，什么都不做；对得上的、不带标记的照做。
func TestAccountMarkGuardsWrites(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	old := e.platformList(t, NatFrp).Account
	_ = e.svc.Disconnect(NatFrp)
	if _, err := e.svc.ConnectNatFrp(ctx, fakeKey, true); err != nil { // 同一个编号在新账户下也有
		t.Fatal(err)
	}
	if _, err := e.svc.DeleteOnPlatform(ctx, NatFrp, "778899", old); codeOf(err) != 409 || !strings.Contains(err.Error(), "更换") {
		t.Fatalf("旧账户的标记去删应回 409：%v", err)
	}
	if _, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: NatFrp, ProxyID: "778899", Account: old}); codeOf(err) != 409 || len(e.tun.List()) != 0 {
		t.Fatalf("旧账户的标记去导入应回 409：%v", err)
	}
	if n := e.hit("/v4/tunnel/delete"); n != 0 {
		t.Fatalf("不该发删除请求，发了 %d 次", n)
	}
	now := e.platformList(t, NatFrp).Account
	if res, err := e.svc.DeleteOnPlatform(ctx, NatFrp, "778899", now); err != nil || res.Platform != "deleted" {
		t.Fatalf("对得上的照做：%+v %v", res, err)
	}
	if _, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: OpenFrp, ProxyID: "204518", Account: e.platformList(t, OpenFrp).Account}); err != nil {
		t.Fatalf("对得上的照做：%v", err)
	}
}

// 本机有记录、平台上查不到的：只报这一家的，编号写法不同也对得上，不是数字的老记录不算；一条都没有时是空列表，不是 null。
func TestPlatformListMissing(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	e.loadTunnels(t, `{"seq":9,"tunnels":[
		{"id":"tun1","provider":"openfrp","name":"在","credential":"x-old-fake-1","proxyId":" 0204518"},
		{"id":"tun2","provider":"openfrp","name":"官网删了","credential":"x-old-fake-2","proxyId":"999001"},
		{"id":"tun3","provider":"openfrp","name":"同一条又记了一遍","credential":"x-old-fake-3","proxyId":"0999001"},
		{"id":"tun4","provider":"openfrp","name":"老编号","credential":"x-old-fake-4","proxyId":"8,9"},
		{"id":"tun5","provider":"natfrp","name":"另一家的","credential":"x-old-fake-5","proxyId":"999001"},
		{"id":"tun6","provider":"custom","name":"自建","serverAddr":"frp.example.com","serverPort":7000,"remotePort":25570,"localPort":25565}]}`)
	if got := e.platformList(t, OpenFrp); got.Provider != OpenFrp || !slices.Equal(got.Missing, []string{"tun2", "tun3"}) {
		t.Errorf("OpenFrp：%+v", got)
	}
	if got := e.platformList(t, NatFrp).Missing; !slices.Equal(got, []string{"tun5"}) {
		t.Errorf("樱花：%v", got)
	}
	for _, id := range []string{"tun2", "tun3"} {
		if err := e.tun.Delete(id); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := json.Marshal(e.platformList(t, OpenFrp))
	if !strings.Contains(string(b), `"missing":[]`) || !strings.Contains(string(b), `"account":"`) {
		t.Errorf("一条都没有时应是空列表：%s", b)
	}
}

// 列表还在路上的时候本机新建、导入了一条：拿旧列表一比它就「查不到」，不能这样报。
func TestPlatformListMissingIgnoresNewerLocal(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	release := e.holdStale("/v4/tunnels") // 早先发出的一次读：按新建之前的样子回
	defer release()
	type result struct {
		l   *PlatformList
		err error
	}
	rc := make(chan result, 1)
	go func() {
		l, err := e.svc.PlatformList(ctx, NatFrp, true)
		rc <- result{l, err}
	}()
	e.waitArrived("/v4/tunnels")
	st, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: NatFrp, Node: 7, LocalPort: 25565})
	if err != nil {
		t.Fatal(err)
	}
	release()
	r := <-rc
	if r.err != nil {
		t.Fatal(r.err)
	}
	if slices.Contains(r.l.Missing, st.ID) {
		t.Fatalf("刚建好的 %s 不该报成查不到：%v", st.ID, r.l.Missing)
	}
	if l := e.platformList(t, NatFrp); len(l.Missing) != 0 || !hasProxy(l.Tunnels, st.ProxyID) {
		t.Fatalf("再取一次应看得到它：%+v", l)
	}
}
