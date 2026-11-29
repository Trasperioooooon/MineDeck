package frpacct

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/tunnel"
)

// 连平台一起删：等平台列表回来的这段时间里账户被断开了，就停下回 409，平台和本机都不动。
// 隧道在原账户下（不能拿着刚断开的凭据去删）、不在原账户下（「平台上没有」说明不了新账户下有没有）两种都要停。
func TestDeleteStopsWhenAccountChanged(t *testing.T) {
	needDPAPI(t)
	ctx := context.Background()
	for name, onPlatform := range map[string]bool{"平台上有这条": true, "平台上没有这条": false} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t).connected()
			a, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: OpenFrp, ProxyID: "204518"})
			if err != nil {
				t.Fatal(err)
			}
			if !onPlatform {
				e.mu.Lock()
				e.ofProxies = e.ofProxies[:0]
				e.mu.Unlock()
			}
			release := e.hold("/frp/api/getUserProxies")
			errc := make(chan error, 1)
			go func() { _, err := e.svc.DeleteWithPlatform(ctx, a.ID); errc <- err }()
			e.waitArrived("/frp/api/getUserProxies")
			if err := e.svc.Disconnect(OpenFrp); err != nil {
				t.Fatal(err)
			}
			release()
			err = <-errc
			if codeOf(err) != 409 || !strings.Contains(err.Error(), "断开或更换") {
				t.Fatalf("账户变了应回 409：%v", err)
			}
			if n := e.hit("/frp/api/removeProxy"); n != 0 || len(e.tun.List()) != 1 {
				t.Fatalf("平台和本机都不该动：removeProxy %d 次，本机 %d 条", n, len(e.tun.List()))
			}
		})
	}
}

// 连平台一起删：本机记录里老版本留下的编号带前导零，按解析出来的数字比，照样找得到、删得掉平台上那条。
func TestDeleteMatchesNormalizedProxyID(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	old := `{"seq":1,"tunnels":[{"id":"tun1","provider":"openfrp","name":"老隧道","credential":"plain-old-fake-token","proxyId":"0204518","autoStart":false}]}`
	if err := os.WriteFile(filepath.Join(app.Base, "tunnels.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	e.svc.tun = tunnel.NewManager()
	res, err := e.svc.DeleteWithPlatform(context.Background(), "tun1")
	if err != nil || res.Platform != "deleted" || e.hit("/frp/api/removeProxy") != 1 {
		t.Fatalf("%+v %v（removeProxy %d 次）", res, err, e.hit("/frp/api/removeProxy"))
	}
}

// 老版本键名下的凭据：断开时先删旧的那份，删不掉就整个不算断开、现在的凭据不动；
// 存储好了以后再断开，旧的、现在的都删掉，之后也不会被挪回来。
func TestDisconnectDropsLegacyFirst(t *testing.T) {
	k := newMemKeys()
	k.m[keyNatFrp], k.m[oldNatFrpKey] = fakeKey, fakeKey2
	k.failSet[oldNatFrpKey] = 2 // 启动时挪的那一次、第一次断开，都删不掉旧的
	s, _ := newSvcWith(t, k)
	if err := s.Disconnect(NatFrp); err == nil {
		t.Fatal("旧的删不掉时断开应报错")
	}
	if k.get(keyNatFrp) != fakeKey || s.PlatformStatus(NatFrp).State != "connected" {
		t.Fatalf("断开没成时现在的凭据不该动：%v %+v", k.m, s.PlatformStatus(NatFrp))
	}
	if err := s.Disconnect(NatFrp); err != nil {
		t.Fatal(err)
	}
	if st := s.PlatformStatus(NatFrp); st.State != "none" || k.get(keyNatFrp) != "" || k.get(oldNatFrpKey) != "" {
		t.Fatalf("断开以后：%+v %v", st, k.m)
	}
}

// 这次运行里账户变过（这里是平台认定失效）以后，老版本键名下还留着的那份只删、不再挪过来、也不拿它顶上。
func TestLegacyOnlyDroppedAfterAccountChanged(t *testing.T) {
	k := newMemKeys()
	k.m[keyNatFrp], k.m[oldNatFrpKey] = fakeKey, fakeKey2
	k.failSet[oldNatFrpKey] = 1000 // 存储一时出故障：启动时挪、认定失效时一起删，都删不掉旧的
	s, f := newSvcWith(t, k)
	f.mu.Lock()
	f.nfKey = "fake-sakura-access-key-other" // 平台不再认现在的这把
	f.mu.Unlock()
	if _, err := s.Overview(context.Background(), NatFrp, false); codeOf(err) != 409 {
		t.Fatalf("认定失效：%v", err)
	}
	k.mu.Lock()
	k.failSet[oldNatFrpKey] = 0 // 存储好了
	k.mu.Unlock()
	if st := s.PlatformStatus(NatFrp); st.State != "none" || st.Reason != ReasonExpired || k.get(keyNatFrp) != "" {
		t.Fatalf("认定失效以后不该又连回旧的那份：%+v %v", st, k.m)
	}
	if _, ok := k.m[oldNatFrpKey]; ok {
		t.Fatalf("旧的那份应已删掉：%v", k.m)
	}
}

// 新建：平台说建成了、回头去列却连不上：报「建好了、没取回编号」，不叫人重试。
func TestCreatedNoIDNoRetryWording(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	e.svc.client = newClient(&http.Client{Transport: dialFail{next: e.client().Transport, path: "/frp/api/getUserProxies"}})
	_, err := e.svc.CreateTunnel(context.Background(), CreateRequest{Provider: OpenFrp, Node: 2, LocalPort: 25565})
	op := onPlatform(t, err)
	if op.Kind != OnPlatformCreatedNoID || op.Code != 502 || strings.Contains(err.Error()+op.Hint(), "重试") || op.Hint() != hintOnPlatform {
		t.Fatalf("%+v：%v", op, err)
	}
}

// 读缓存：进来时调用方已经取消了，直接返回，不换缓存里的条目、不发请求。
func TestCachedCanceledCallerReturnsAtOnce(t *testing.T) {
	e := newEnv(t).connected()
	c, err := e.svc.credOf(OpenFrp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.cached(context.Background(), c, "probe", 0, func(context.Context) (any, error) { return "旧的", nil }); err != nil {
		t.Fatal(err)
	}
	e.svc.mu.Lock()
	before := e.svc.cache[OpenFrp+"/probe"]
	e.svc.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	if _, err := e.svc.cached(ctx, c, "probe", 0, func(context.Context) (any, error) { called = true; return "新的", nil }); !errors.Is(err, context.Canceled) {
		t.Fatalf("应直接回取消：%v", err)
	}
	e.svc.mu.Lock()
	after := e.svc.cache[OpenFrp+"/probe"]
	e.svc.mu.Unlock()
	if called || after != before {
		t.Fatal("已取消的调用方不该换掉缓存里的条目、不该去取")
	}
}
