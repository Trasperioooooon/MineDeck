package frpacct

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/tunnel"
)

func keysOf(t *testing.T, v any) []string {
	t.Helper()
	b, _ := json.Marshal(v)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// 概览只带账户块里显示的几样：邮箱、注册时间、用户编号、实名、用户密钥这些不透传。
func TestOverviewOnlyShownFields(t *testing.T) {
	e := newEnv(t).connected()
	ctx := context.Background()
	o, err := e.svc.Overview(ctx, OpenFrp, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(keysOf(t, o), ","); got != "account,group,name,provider,tier,trafficLeftMiB,tunnelLimit,tunnelsLocal,tunnelsOnPlatform" {
		t.Fatalf("OpenFrp 概览的字段：%s", got)
	}
	// 20480 总流量 − 1600 已用（照 api.markdown 的解释，见 openfrpUsage）；上限 10；本机 0 条，平台上 2 条
	if o.Name != "steve" || o.Group != "VIP" || o.Tier != "vip" || *o.TrafficLeftMiB != 18880 || o.TunnelLimit != 10 ||
		*o.TunnelsLocal != 0 || *o.TunnelsOnPlatform != 2 {
		t.Fatalf("OpenFrp 概览：%+v", o)
	}
	n, err := e.svc.Overview(ctx, NatFrp, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(keysOf(t, n), ","); got != "account,group,name,provider,sign,traffic,tunnelLimit,tunnelsLocal,tunnelsOnPlatform" {
		t.Fatalf("樱花概览的字段：%s", got)
	}
	if n.Group != "普通用户" || n.TunnelLimit != 2 || n.Traffic.Left != 5046586572 || !n.Sign.Enabled || n.Sign.Signed || n.Sign.Days != 12 || *n.TunnelsOnPlatform != 1 {
		t.Fatalf("樱花概览：%+v", n)
	}
	for _, v := range []any{o, n} {
		b, _ := json.Marshal(v)
		for _, leak := range []string{"example.invalid", fakeToken, fakeKey, "regTime", "realname", "2022-04-06"} {
			if strings.Contains(string(b), leak) {
				t.Fatalf("概览里带出了 %q：%s", leak, b)
			}
		}
	}
}

// 本机隧道列表读不出来时：概览里本机的条数、平台隧道列表里「已导入」那一项是 null，整个请求照常成功。
func TestLocalListUnreadableGivesNull(t *testing.T) {
	e := newEnv(t).connected()
	if err := os.WriteFile(filepath.Join(app.Base, "tunnels.json"), []byte(`{"seq":1,"tunnels":[`), 0o600); err != nil {
		t.Fatal(err)
	}
	e.svc.tun = tunnel.NewManager() // 读的是坏了的那份
	if e.svc.tun.LoadErr() == nil {
		t.Fatal("坏了的 tunnels.json 应读不出来")
	}
	o, err := e.svc.Overview(context.Background(), OpenFrp, false)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(o)
	if !strings.Contains(string(b), `"tunnelsLocal":null`) || o.TunnelsOnPlatform == nil {
		t.Fatalf("概览：%s", b)
	}
	ts, err := e.svc.PlatformTunnels(context.Background(), OpenFrp, false)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = json.Marshal(ts)
	if len(ts) != 2 || strings.Count(string(b), `"imported":null`) != 2 {
		t.Fatalf("平台隧道：%s", b)
	}
	// 读得出来时没导入的是空串
	e.svc.tun = e.tun
	ts, _ = e.svc.PlatformTunnels(context.Background(), OpenFrp, false)
	if ts[0].Imported == nil || *ts[0].Imported != "" {
		t.Fatalf("没导入的应是空串：%+v", ts[0])
	}
}

// 界面会轮询、用户会连点：同一样东西在时限里只向平台要一次，同时来的几个请求也只发一个；
// 带 refresh 的请求把时限缩到 5 秒，连点也打不到平台上去。
func TestCacheLimitsPlatformRequests(t *testing.T) {
	e := newEnv(t).connected()
	ctx := context.Background()
	release := e.hold("/frp/api/getUserInfo")
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = e.svc.Overview(ctx, OpenFrp, false) }()
	}
	e.waitArrived("/frp/api/getUserInfo")
	time.Sleep(20 * time.Millisecond)
	release()
	wg.Wait()
	for range 5 {
		if _, err := e.svc.Overview(ctx, OpenFrp, true); err != nil {
			t.Fatal(err)
		}
	}
	if n := e.hit("/frp/api/getUserInfo"); n != 1 {
		t.Fatalf("10 次取概览向平台要了 %d 次用户信息", n)
	}
	e.now.Add(6 * time.Second)
	_, _ = e.svc.Overview(ctx, OpenFrp, true)
	_, _ = e.svc.Overview(ctx, OpenFrp, false)
	if n := e.hit("/frp/api/getUserInfo"); n != 2 {
		t.Fatalf("过了 5 秒点刷新应当再要一次：%d", n)
	}
	e.now.Add(31 * time.Second)
	_, _ = e.svc.Overview(ctx, OpenFrp, false)
	if n := e.hit("/frp/api/getUserInfo"); n != 3 {
		t.Fatalf("过了 30 秒应当再要一次：%d", n)
	}
	// 概览里「平台上几条」用的隧道列表也走缓存
	if n := e.hit("/frp/api/getUserProxies"); n > 3 {
		t.Fatalf("隧道列表要了 %d 次", n)
	}
	// 断开以后缓存作废：重新连上要重新取
	_ = e.svc.Disconnect(OpenFrp)
	_ = e.keys.Set(keyOpenFrp, fakeAuth)
	_, _ = e.svc.Overview(ctx, OpenFrp, false)
	if n := e.hit("/frp/api/getUserInfo"); n != 4 {
		t.Fatalf("断开、重连以后应当重新取：%d", n)
	}
}

// 节点能不能用：只给一个原因，先后是离线、满载、没权限（用户组、实名、VIP 等级）。
func TestNodeBlocks(t *testing.T) {
	e := newEnv(t).connected()
	e.ofUser["group"], e.ofUser["realname"] = "normal", false
	ns, err := e.svc.Nodes(context.Background(), OpenFrp, false)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int]string{}
	for _, n := range ns {
		got[n.ID] = n.Block
	}
	// 2：只给 VIP 以上；9：普通用户能用但要实名；11：满载（也不是普通用户能用的，满载先说）；45：离线
	if got[2] != "tier" || got[9] != "realname" || got[11] != "full" || got[45] != "offline" {
		t.Fatalf("OpenFrp 节点：%v", got)
	}
	for _, n := range ns {
		if n.ID == 2 && (n.Tier != "vip" || !n.UDP || n.Region != 2 || !slices.Equal(n.PortRange, []int{30000, 30010})) {
			t.Fatalf("节点 2：%+v", n)
		}
		if n.ID == 9 && (n.Tier != "" || n.UDP || n.PortRange != nil) {
			t.Fatalf("节点 9：%+v", n)
		}
	}
	ns, err = e.svc.Nodes(context.Background(), NatFrp, false)
	if err != nil {
		t.Fatal(err)
	}
	got = map[int]string{}
	pub := map[int]bool{}
	for _, n := range ns {
		got[n.ID], pub[n.ID] = n.Block, n.PublicGame
	}
	if got[5] != "" || got[7] != "" || got[9] != "vip" || got[12] != "offline" || !pub[7] || pub[5] {
		t.Fatalf("樱花节点：%v %v", got, pub)
	}
	b, _ := json.Marshal(ns)
	if strings.Contains(string(b), "natfrp.cloud") {
		t.Fatal("节点地址不下发")
	}
}

// 没连上时三样读都回 409，不发请求。
func TestReadsNeedConnection(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for _, p := range []string{OpenFrp, NatFrp} {
		if _, err := e.svc.Overview(ctx, p, false); codeOf(err) != 409 {
			t.Errorf("%s 概览：%v", p, err)
		}
		if _, err := e.svc.Nodes(ctx, p, false); codeOf(err) != 409 {
			t.Errorf("%s 节点：%v", p, err)
		}
		if _, err := e.svc.PlatformTunnels(ctx, p, false); codeOf(err) != 409 {
			t.Errorf("%s 隧道：%v", p, err)
		}
	}
	if _, err := e.svc.Overview(ctx, "custom", false); codeOf(err) != 400 {
		t.Errorf("未知平台：%v", err)
	}
	if len(e.hits) != 0 {
		t.Fatalf("不该有请求：%v", e.hits)
	}
}

// 每个带平台名参数的导出入口，不认识的平台名都有确定的结果：看状态回未连接，别的报「未知的穿透平台」，不崩。
func TestUnknownProviderNoPanic(t *testing.T) {
	e := newEnv(t).connected()
	ctx := context.Background()
	if st := e.svc.PlatformStatus("bogus"); st != (PlatformStatus{State: "none"}) {
		t.Fatalf("看状态：%+v", st)
	}
	_, err1 := e.svc.Overview(ctx, "bogus", false)
	_, err2 := e.svc.Nodes(ctx, "bogus", true)
	_, err3 := e.svc.PlatformTunnels(ctx, "bogus", false)
	_, err4 := e.svc.CreateTunnel(ctx, CreateRequest{Provider: "bogus", Node: 1, LocalPort: 25565})
	_, err5 := e.svc.ImportTunnel(ctx, ImportRequest{Provider: "bogus", ProxyID: "1"})
	for i, err := range []error{err1, err2, err3, err4, err5, e.svc.Disconnect("bogus")} {
		if codeOf(err) != 400 || !strings.Contains(err.Error(), "未知的穿透平台") {
			t.Errorf("第 %d 个：%v", i+1, err)
		}
	}
}

// 局域网里看的那一份不带 lastError，state、reason 照给。
func TestStatusForLAN(t *testing.T) {
	st := Status{NatFrp: PlatformStatus{State: "none", Reason: ReasonExpired, LastError: "樱花穿透访问密钥无效或已重置，请重新连接"},
		OpenFrp: PlatformStatus{State: "none", Reason: ReasonAuthFailed, LastError: "OpenFrp 没有完成授权：平台的话"}}
	lan := st.ForLAN()
	if lan.NatFrp != (PlatformStatus{State: "none", Reason: ReasonExpired}) || lan.OpenFrp != (PlatformStatus{State: "none", Reason: ReasonAuthFailed}) {
		t.Fatalf("%+v", lan)
	}
	if st.NatFrp.LastError == "" {
		t.Fatal("本机那一份不该被改掉")
	}
}
