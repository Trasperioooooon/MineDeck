package frpacct

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/secret"
	"minedeck/internal/tunnel"
)

// storedCred 本机隧道列表里这条隧道存的凭据（tunnels.json 里是 DPAPI 密文，这里解开来核对）。
func storedCred(t *testing.T, id string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(app.Base, "tunnels.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Tunnels []tunnel.Tunnel `json:"tunnels"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	for _, tt := range f.Tunnels {
		if tt.ID == id {
			if !secret.IsSealed(tt.Credential) {
				t.Fatalf("凭据没加密：%q", tt.Credential)
			}
			v, err := secret.Unseal(tt.Credential)
			if err != nil {
				t.Fatal(err)
			}
			return v
		}
	}
	t.Fatalf("tunnels.json 里没有 %s", id)
	return ""
}

var reName = regexp.MustCompile(`^survival_25565_[a-z2-9]{4}$`)

// 在 OpenFrp 上新建：按官方文档的字段发 newProxy（其余高级设置一律关），建完列一次找回编号和连接地址；
// 落进本机列表：存的凭据是用户密钥、跟随服务器启动关着、平台上的名字和节点记下来、公网地址预先填好。
func TestCreateOpenFrp(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	st, err := e.svc.CreateTunnel(context.Background(), CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 25565, Bound: "生存服 · 朋友", NameHint: "Survival 服"})
	if err != nil {
		t.Fatal(err)
	}
	if len(e.ofNewBodies) != 1 {
		t.Fatalf("newProxy 发了 %d 次", len(e.ofNewBodies))
	}
	b := e.ofNewBodies[0]
	rp, _ := b["remote_port"].(float64)
	if b["type"] != "tcp" || b["node_id"] != float64(2) || b["local_addr"] != "127.0.0.1" || b["local_port"] != float64(25565) ||
		rp < 30000 || rp > 30010 || b["autoTls"] != "false" || b["dataEncrypt"] != false || b["dataGzip"] != false ||
		b["forceHttps"] != false || b["proxyProtocolVersion"] != false || b["domain_bind"] != "" || b["custom"] != "" {
		t.Fatalf("newProxy 的请求体：%v", b)
	}
	if !reName.MatchString(st.Name) || st.PlatformName != st.Name || b["name"] != st.Name {
		t.Fatalf("隧道名：%q / %q / %v", st.Name, st.PlatformName, b["name"])
	}
	if st.Provider != OpenFrp || st.ProxyID != "300001" || st.AutoStart || st.Bound != "生存服 · 朋友" || st.Purpose != tunnel.PurposeGame ||
		st.NodeID != 2 || st.NodeName != "香港-2" || !strings.HasPrefix(st.PublicAddr, "frp-hk.openfrp.net:300") || !st.HasCredential || st.Credential != "" {
		t.Fatalf("本机的这条：%+v", st)
	}
	if got := storedCred(t, st.ID); got != fakeToken {
		t.Fatalf("存的凭据应是用户密钥：%q", got)
	}
	// 语音隧道：UDP；节点 9 不支持 UDP
	if _, err := e.svc.CreateTunnel(context.Background(), CreateRequest{Provider: OpenFrp, Node: 9, LocalPort: 24454, Purpose: "voice"}); codeOf(err) != 400 {
		t.Fatalf("不支持 UDP 的节点建语音隧道：%v", err)
	}
	v, err := e.svc.CreateTunnel(context.Background(), CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 24454, Purpose: "voice", NameHint: "survival"})
	if err != nil || v.Purpose != tunnel.PurposeVoice || e.ofNewBodies[1]["type"] != "udp" || !strings.HasPrefix(v.Name, "sur_voice_24454_") || len(v.Name) > 20 {
		t.Fatalf("语音隧道：%+v %v", v, err)
	}
}

// 在樱花上新建：POST /tunnels（201），不传 remote；存的凭据是访问密钥；公开招人只能用公开游戏节点。
func TestCreateNatFrp(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	if _, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: NatFrp, Node: 5, LocalPort: 25565, PublicGame: true}); codeOf(err) != 400 {
		t.Fatalf("公开招人用普通节点：%v", err)
	}
	if _, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: NatFrp, Node: 9, LocalPort: 25565}); codeOf(err) != 400 {
		t.Fatalf("VIP 等级不够：%v", err)
	}
	if len(e.nfBodies) != 0 {
		t.Fatal("被拦下的不该发到平台")
	}
	st, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: NatFrp, Node: 7, LocalPort: 25565, PublicGame: true})
	if err != nil {
		t.Fatal(err)
	}
	b := e.nfBodies[0]
	if _, has := b["remote"]; has || b["type"] != "tcp" || b["node"] != float64(7) || b["local_ip"] != "127.0.0.1" || b["local_port"] != float64(25565) {
		t.Fatalf("POST /tunnels 的请求体：%v", b)
	}
	if st.ProxyID != "700001" || st.PublicAddr != "sk-7.natfrp.cloud:40001" || st.NodeName != "江苏镇江多线PLUS-扩容1" || st.AutoStart || storedCred(t, st.ID) != fakeKey {
		t.Fatalf("本机的这条：%+v", st)
	}
	if !strings.HasPrefix(st.Name, "mc_25565_") {
		t.Fatalf("没给名字提示时：%q", st.Name)
	}
}

// 新建之前就拦下的，一律不动平台：本机隧道列表读不出来（503）、本地端口是网页端口、节点不能用、没连上、同一平台已有一个在建。
func TestCreateRejectedBeforePlatform(t *testing.T) {
	e := newEnv(t).connected()
	ctx := context.Background()
	if _, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 27333}); codeOf(err) != 400 {
		t.Fatalf("网页端口：%v", err)
	}
	if _, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: OpenFrp, Node: 11, LocalPort: 25565}); codeOf(err) != 400 || !strings.Contains(err.Error(), "满载") {
		t.Fatalf("满载的节点：%v", err)
	}
	if _, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: OpenFrp, Node: 999, LocalPort: 25565}); codeOf(err) != 400 {
		t.Fatalf("没有的节点：%v", err)
	}
	e.svc.busy[OpenFrp] = true
	if _, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 25565}); codeOf(err) != 409 {
		t.Fatalf("同一平台已有一个在建：%v", err)
	}
	delete(e.svc.busy, OpenFrp)
	if err := os.WriteFile(filepath.Join(app.Base, "tunnels.json"), []byte(`{"seq":1,"tunnels":[`), 0o600); err != nil {
		t.Fatal(err)
	}
	e.svc.tun = tunnel.NewManager()
	if _, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 25565}); codeOf(err) != 503 {
		t.Fatalf("列表读不出来：%v", err)
	}
	if _, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: OpenFrp, ProxyID: "204518"}); codeOf(err) != 503 {
		t.Fatalf("列表读不出来时导入：%v", err)
	}
	if len(e.ofNewBodies) != 0 {
		t.Fatalf("被拦下的不该发到平台：%v", e.ofNewBodies)
	}
	_ = e.svc.Disconnect(NatFrp)
	e.svc.tun = e.tun
	if _, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: NatFrp, Node: 5, LocalPort: 25565}); codeOf(err) != 409 {
		t.Fatalf("没连上：%v", err)
	}
}

func onPlatform(t *testing.T, err error) *OnPlatformError {
	t.Helper()
	var op *OnPlatformError
	if !errors.As(err, &op) {
		t.Fatalf("应当报「平台上已经有了」：%v", err)
	}
	return op
}

// 平台上建好了、本机存不进去（tunnels.json 只读）：报 created、500，带编号；平台上的那条留着，界面去「已有隧道」里选。
func TestCreateSavedFailIsOnPlatform(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	p := filepath.Join(app.Base, "tunnels.json")
	if err := os.WriteFile(p, []byte(`{"seq":0,"tunnels":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o644) })
	e.svc.tun = tunnel.NewManager()
	_, err := e.svc.CreateTunnel(context.Background(), CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 25565})
	op := onPlatform(t, err)
	if op.Code != 500 || op.Kind != OnPlatformCreated || op.ProxyID != "300001" || codeOf(err) != 500 {
		t.Fatalf("%+v", op)
	}
	if f := op.ErrorFields()["alreadyOnPlatform"].(map[string]any); f["kind"] != "created" || f["proxyId"] != "300001" {
		t.Fatalf("附加字段：%v", f)
	}
	if strings.Contains(err.Error(), fakeToken) || strings.Contains(err.Error(), fakeAuth) {
		t.Fatalf("报错里带出了凭据：%v", err)
	}
}

// 新建的请求在途时用户断开了账户：平台上建好了，本机不存（不把刚断开的凭据又存回去），报 created、409。
func TestCreateAccountSwitchedIsOnPlatform(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	release := e.hold("/frp/api/newProxy")
	errc := make(chan error, 1)
	go func() {
		_, err := e.svc.CreateTunnel(context.Background(), CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 25565})
		errc <- err
	}()
	e.waitArrived("/frp/api/newProxy")
	_ = e.svc.Disconnect(OpenFrp)
	release()
	op := onPlatform(t, <-errc)
	if op.Code != 409 || op.Kind != OnPlatformCreated || op.ProxyID == "" {
		t.Fatalf("%+v", op)
	}
	if len(e.tun.List()) != 0 || e.keys.get(keyOpenFrp) != "" {
		t.Fatal("断开以后不该存进本机")
	}
}

// 两种说不准的结果：平台说建好了却取不回编号（createdNoId、502）；新建的请求没有确定的回音、回头也列不出来（maybe、504）。
// 没有确定回音、但回头列出来了的，照常存进本机。
func TestCreateUncertainOutcomes(t *testing.T) {
	needDPAPI(t)
	ctx := context.Background()
	t.Run("建好了取不回编号", func(t *testing.T) {
		e := newEnv(t).connected()
		e.svc.Nodes(ctx, OpenFrp, false) // 界面先看过节点（新建时还会重新取）
		e.status["/frp/api/getUserProxies"] = 502
		_, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 25565})
		op := onPlatform(t, err)
		if op.Code != 502 || op.Kind != OnPlatformCreatedNoID || op.ProxyID != "" || op.Name == "" {
			t.Fatalf("%+v", op)
		}
	})
	t.Run("结果不明又列不出来", func(t *testing.T) {
		e := newEnv(t).connected()
		e.drop["/frp/api/newProxy"] = true
		e.status["/frp/api/getUserProxies"] = 502
		_, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 25565})
		op := onPlatform(t, err)
		if op.Code != 504 || op.Kind != OnPlatformMaybe || op.Hint() != hintMaybeOnPlatform || strings.Contains(err.Error(), "重试") {
			t.Fatalf("%+v", op)
		}
	})
	t.Run("结果不明但列出来了", func(t *testing.T) {
		e := newEnv(t).connected()
		e.drop["/frp/api/newProxy"] = true
		st, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 25565})
		if err != nil || st.ProxyID != "300001" {
			t.Fatalf("%+v %v", st, err)
		}
		if len(e.ofNewBodies) != 1 {
			t.Fatal("结果不明时不该自动重发")
		}
	})
	t.Run("樱花结果不明又列不出来", func(t *testing.T) {
		e := newEnv(t).connected()
		e.svc.Nodes(ctx, NatFrp, false)
		e.drop["/v4/tunnels"] = true // 新建和列表是同一个路径：两个都掐掉
		_, err := e.svc.CreateTunnel(ctx, CreateRequest{Provider: NatFrp, Node: 5, LocalPort: 25565})
		if op := onPlatform(t, err); op.Code != 504 || op.Kind != OnPlatformMaybe || strings.Contains(err.Error(), "重试") {
			t.Fatalf("%+v", op)
		}
	})
}

// 平台以端口被占拒绝时换一个端口重试（最多 3 次）；别的拒绝不重发。
func TestCreateRetriesOnPortTaken(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	e.ofRejectNew = []string{"远程端口已被占用"}
	if _, err := e.svc.CreateTunnel(context.Background(), CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 25565}); err != nil {
		t.Fatal(err)
	}
	if len(e.ofNewBodies) != 2 {
		t.Fatalf("newProxy 发了 %d 次", len(e.ofNewBodies))
	}
	e.ofRejectNew = []string{"隧道数量已达上限"}
	_, err := e.svc.CreateTunnel(context.Background(), CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 25566})
	if codeOf(err) != 502 || !strings.Contains(err.Error(), "隧道数量已达上限") || len(e.ofNewBodies) != 3 {
		t.Fatalf("别的拒绝：%v（发了 %d 次）", err, len(e.ofNewBodies))
	}
}

// 导入：核对在当前账户下、类型和用途、本地端口、网页端口、没导入过；公网地址、平台上的名字和节点记下来，跟随启动关着。
func TestImportTunnel(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	cases := []struct {
		r    ImportRequest
		code int
	}{
		{ImportRequest{Provider: OpenFrp, ProxyID: "abc"}, 400},
		{ImportRequest{Provider: OpenFrp, ProxyID: "999"}, 404},
		{ImportRequest{Provider: OpenFrp, ProxyID: "204519"}, 400},                   // UDP 隧道当游戏隧道
		{ImportRequest{Provider: OpenFrp, ProxyID: "204518", Purpose: "voice"}, 400}, // TCP 隧道当语音隧道
		{ImportRequest{Provider: OpenFrp, ProxyID: "204518", LocalPort: 25565}, 400}, // 本地端口是 25566
	}
	for _, c := range cases {
		if _, err := e.svc.ImportTunnel(ctx, c.r); codeOf(err) != c.code {
			t.Errorf("%+v：%v（应为 %d）", c.r, err, c.code)
		}
	}
	st, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: OpenFrp, ProxyID: "204518", LocalPort: 25566, Bound: "测试服"})
	if err != nil {
		t.Fatal(err)
	}
	if st.Name != "old_server" || st.PlatformName != "old_server" || st.NodeID != 2 || st.NodeName != "香港-4" || st.ProxyID != "204518" ||
		st.PublicAddr != "frp-hk.openfrp.net:30512" || st.AutoStart || st.Bound != "测试服" || storedCred(t, st.ID) != fakeToken {
		t.Fatalf("导入的这条：%+v", st)
	}
	if _, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: OpenFrp, ProxyID: "204518"}); codeOf(err) != 409 {
		t.Fatalf("导入过的再导入：%v", err)
	}
	ts, _ := e.svc.PlatformTunnels(ctx, OpenFrp, false)
	if ts[0].Imported == nil || *ts[0].Imported != st.ID {
		t.Fatalf("已导入的标记：%+v", ts[0])
	}
	v, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: OpenFrp, ProxyID: "204519", Purpose: "voice"})
	if err != nil || v.Purpose != tunnel.PurposeVoice {
		t.Fatalf("语音隧道：%+v %v", v, err)
	}
	// 平台上的本地端口是 MineDeck 的网页端口
	e.mu.Lock()
	e.nfTunnels[0]["local_port"] = 27333
	e.mu.Unlock()
	if _, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: NatFrp, ProxyID: "778899"}); codeOf(err) != 400 || !strings.Contains(err.Error(), "网页端口") {
		t.Fatalf("网页端口：%v", err)
	}
	e.mu.Lock()
	e.nfTunnels[0]["local_port"] = 25565
	e.nfTunnels = append(e.nfTunnels, map[string]any{"id": 778900, "name": "banned", "type": "tcp", "node": 5, "local_port": 25565, "remote": "1", "status": 2, "status_reason": "违规"})
	e.mu.Unlock()
	if _, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: NatFrp, ProxyID: "778900"}); codeOf(err) != 400 || !strings.Contains(err.Error(), "封禁") {
		t.Fatalf("被封禁的：%v", err)
	}
	n, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: NatFrp, ProxyID: "778899"})
	if err != nil || n.PublicAddr != "sk-5.natfrp.cloud:41522" || n.NodeName != "浙江移动PLUS1" || storedCred(t, n.ID) != fakeKey {
		t.Fatalf("樱花：%+v %v", n, err)
	}
}

// 本机有一条编号带前导零和空白的记录：平台上那条算已导入，再导入回 409，不会出现两条指向同一条平台隧道的记录。
func TestPaddedProxyIDCountsAsImported(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	old := `{"seq":1,"tunnels":[{"id":"tun1","provider":"openfrp","name":"老隧道","credential":"plain-old-fake-token","proxyId":" 0204518","autoStart":false}]}`
	if err := os.WriteFile(filepath.Join(app.Base, "tunnels.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	e.tun = tunnel.NewManager() // 重新读一遍 tunnels.json；e.tun 和 e.svc.tun 一起换，指向同一个
	e.svc.tun = e.tun
	ts, err := e.svc.PlatformTunnels(ctx, OpenFrp, true)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, pt := range ts {
		if pt.ProxyID != "204518" {
			continue
		}
		found = true
		if pt.Imported == nil || *pt.Imported != "tun1" {
			got := "<nil>"
			if pt.Imported != nil {
				got = `"` + *pt.Imported + `"`
			}
			t.Fatalf("204518 应标成已导入（tun1），实际 imported=%s", got)
		}
	}
	if !found {
		t.Fatal("平台隧道列表里没有 204518")
	}
	if _, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: OpenFrp, ProxyID: "204518"}); err == nil || codeOf(err) != 409 || !strings.Contains(err.Error(), "已经导入过了") {
		t.Fatalf("再导入一次应回 409：%v", err)
	}
	if n := len(e.tun.List()); n != 1 {
		t.Fatalf("本机应只有一条：%d", n)
	}
}

// 连平台一起删：在当前账户下的先删平台上的、再删本机；不在的只删本机（missing）；没连上 409；自建 frps 400；断开账户不动已导入的隧道。
func TestDeleteWithPlatform(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	a, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: OpenFrp, ProxyID: "204518"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: NatFrp, ProxyID: "778899"})
	if err != nil {
		t.Fatal(err)
	}
	custom, err := e.tun.Add(tunnel.Tunnel{Provider: "custom", Name: "自建", ServerAddr: "frp.example.com", ServerPort: 7000, RemotePort: 25570, LocalPort: 25565})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.DeleteWithPlatform(ctx, custom.ID); codeOf(err) != 400 {
		t.Fatalf("自建 frps：%v", err)
	}
	if _, err := e.svc.DeleteWithPlatform(ctx, "tun999"); codeOf(err) != 404 {
		t.Fatalf("不存在：%v", err)
	}
	res, err := e.svc.DeleteWithPlatform(ctx, a.ID)
	if err != nil || res.Platform != "deleted" {
		t.Fatalf("%+v %v", res, err)
	}
	for _, p := range e.ofProxies {
		if num(p["id"]) == 204518 {
			t.Fatal("平台上的那条没删")
		}
	}
	// 断开樱花：已导入的那条留着；断开时连平台一起删回 409
	_ = e.svc.Disconnect(NatFrp)
	if _, err := e.svc.DeleteWithPlatform(ctx, b.ID); codeOf(err) != 409 {
		t.Fatalf("没连上：%v", err)
	}
	found := false
	for _, st := range e.tun.List() {
		found = found || st.ID == b.ID
	}
	if !found || storedCred(t, b.ID) != fakeKey {
		t.Fatal("断开账户不该动已导入的隧道和它存的凭据")
	}
	// 平台上已经没有这条（在别的地方删了）：只删本机记录
	_ = e.keys.Set(keyNatFrp, fakeKey)
	e.mu.Lock()
	e.nfTunnels = nil
	e.mu.Unlock()
	res, err = e.svc.DeleteWithPlatform(ctx, b.ID)
	if err != nil || res.Platform != "missing" || len(e.tun.List()) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
}

// 平台上删了、本机却没删掉（tunnels.json 这时写不进去）：报 platformDeleted。
func TestDeletePartial(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	a, err := e.svc.ImportTunnel(context.Background(), ImportRequest{Provider: OpenFrp, ProxyID: "204518"})
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(app.Base, "tunnels.json")
	if err := os.Chmod(p, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o644) })
	_, err = e.svc.DeleteWithPlatform(context.Background(), a.ID)
	var pd *PartialDeleteError
	if !errors.As(err, &pd) || pd.Code != 500 || pd.ErrorFields()["platformDeleted"] != true {
		t.Fatalf("%v", err)
	}
}

func TestNonLocalImportAndCreatePortGuard(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	allow25566 := func(port int) error {
		if port != 25566 {
			return errors.New("端口未对应任何已登记实例")
		}
		return nil
	}

	// NonLocal CreateTunnel: 禁止 22、网页端口、未对应实例端口（3306）
	for _, badPort := range []int{22, 27333, 3306} {
		if _, err := e.svc.CreateTunnel(ctx, CreateRequest{
			Provider: OpenFrp, Node: 2, LocalPort: badPort, NonLocal: true, CheckAllowedPort: allow25566,
		}); codeOf(err) != 403 {
			t.Errorf("NonLocal CreateTunnel(%d) code=%d (%v), want 403", badPort, codeOf(err), err)
		}
	}

	// OpenFrp ImportTunnel: localIp 非 127.0.0.1 / localPort 不在白名单 -> 403
	e.mu.Lock()
	e.ofProxies[0]["localIp"] = "192.168.1.50"
	e.mu.Unlock()
	if _, err := e.svc.ImportTunnel(ctx, ImportRequest{
		Provider: OpenFrp, ProxyID: "204518", NonLocal: true, CheckAllowedPort: allow25566,
	}); codeOf(err) != 403 {
		t.Fatalf("非 127.0.0.1 localIp 应被拦为 403，实际：%v", err)
	}

	// OpenFrp 恢复 localIp=127.0.0.1 但端口改为 3306 -> 403
	e.mu.Lock()
	e.ofProxies[0]["localIp"] = "127.0.0.1"
	e.ofProxies[0]["localPort"] = 3306
	e.mu.Unlock()
	if _, err := e.svc.ImportTunnel(ctx, ImportRequest{
		Provider: OpenFrp, ProxyID: "204518", NonLocal: true, CheckAllowedPort: allow25566,
	}); codeOf(err) != 403 {
		t.Fatalf("未绑定实例端口 3306 应被拦为 403，实际：%v", err)
	}

	// NatFrp 特权端口 22 与内网 local_ip -> 403
	e.mu.Lock()
	e.nfTunnels[0]["local_port"] = 22
	e.nfTunnels[0]["local_ip"] = "127.0.0.1"
	e.mu.Unlock()
	if _, err := e.svc.ImportTunnel(ctx, ImportRequest{
		Provider: NatFrp, ProxyID: "778899", NonLocal: true, CheckAllowedPort: allow25566,
	}); codeOf(err) != 403 {
		t.Fatalf("NatFrp 特权端口 22 应被拦为 403，实际：%v", err)
	}
	e.mu.Lock()
	e.nfTunnels[0]["local_port"] = 25566
	e.nfTunnels[0]["local_ip"] = "10.0.0.8"
	e.mu.Unlock()
	if _, err := e.svc.ImportTunnel(ctx, ImportRequest{
		Provider: NatFrp, ProxyID: "778899", NonLocal: true, CheckAllowedPort: allow25566,
	}); codeOf(err) != 403 {
		t.Fatalf("NatFrp 内网 local_ip 应被拦为 403，实际：%v", err)
	}

	// 合规 127.0.0.1 + 25566 成功导入
	e.mu.Lock()
	e.ofProxies[0]["localPort"] = 25566
	e.mu.Unlock()
	if _, err := e.svc.ImportTunnel(ctx, ImportRequest{
		Provider: OpenFrp, ProxyID: "204518", NonLocal: true, CheckAllowedPort: allow25566,
	}); err != nil {
		t.Fatalf("合规 NonLocal ImportTunnel 失败：%v", err)
	}
}
