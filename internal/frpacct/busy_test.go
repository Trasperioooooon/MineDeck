package frpacct

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/tunnel"
)

// fakeLocal 包着真的隧道管理，能把某几条摆成「运行中」「正在启动」：测试里起不了真的 frpc。
// 走的是产品代码里同一个接口（localTunnels），产品代码没有只给测试走的分支。
type fakeLocal struct {
	*tunnel.Manager
	mu       sync.Mutex
	running  map[string]bool
	starting map[string]bool
}

func newFakeLocal(m *tunnel.Manager) *fakeLocal {
	return &fakeLocal{Manager: m, running: map[string]bool{}, starting: map[string]bool{}}
}

func (f *fakeLocal) List() []tunnel.Status {
	list := f.Manager.List()
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range list {
		if f.running[list[i].ID] {
			list[i].Running = true
		}
	}
	return list
}

func (f *fakeLocal) Starting(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.starting[id] || f.Manager.Starting(id)
}

func (f *fakeLocal) set(id, what string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if what == "running" {
		f.running[id] = true
	} else {
		f.starting[id] = true
	}
}

var busyCases = map[string]struct {
	what, want string
}{
	"运行中":  {"running", "请先停止隧道再删除"},
	"正在启动": {"starting", "正在启动"},
}

// 连平台一起删：一开始就在运行、正在启动（点了启动、frpc 还没起来）的，回 400，平台和本机都不动。
func TestDeleteRefusesBusyTunnel(t *testing.T) {
	needDPAPI(t)
	ctx := context.Background()
	for name, c := range busyCases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t).connected()
			a, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: OpenFrp, ProxyID: "204518"})
			if err != nil {
				t.Fatal(err)
			}
			fl := newFakeLocal(e.tun)
			e.svc.tun = fl
			fl.set(a.ID, c.what)
			_, err = e.svc.DeleteWithPlatform(ctx, a.ID)
			if err == nil || codeOf(err) != 400 || !strings.Contains(err.Error(), c.want) { // StatusCode(nil) 也是 400，先查 nil
				t.Fatalf("%v", err)
			}
			if n := e.hit("/frp/api/removeProxy"); n != 0 || len(e.tun.List()) != 1 {
				t.Fatalf("平台和本机都不该动：removeProxy %d 次，本机 %d 条", n, len(e.tun.List()))
			}
		})
	}
}

// 连平台一起删：列平台隧道的那一会儿里隧道被启动了（运行中、正在启动），发删除请求之前那道检查拦下，平台和本机都不动。
func TestDeleteRechecksBusyBeforePlatformDelete(t *testing.T) {
	needDPAPI(t)
	ctx := context.Background()
	for name, c := range busyCases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t).connected()
			a, err := e.svc.ImportTunnel(ctx, ImportRequest{Provider: OpenFrp, ProxyID: "204518"})
			if err != nil {
				t.Fatal(err)
			}
			fl := newFakeLocal(e.tun)
			e.svc.tun = fl
			release := e.hold("/frp/api/getUserProxies")
			errc := make(chan error, 1)
			go func() { _, err := e.svc.DeleteWithPlatform(ctx, a.ID); errc <- err }()
			e.waitArrived("/frp/api/getUserProxies")
			fl.set(a.ID, c.what) // 一开始那道检查已经过了
			release()
			if err := <-errc; err == nil || codeOf(err) != 400 || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("%v", err)
			}
			if n := e.hit("/frp/api/removeProxy"); n != 0 || len(e.tun.List()) != 1 {
				t.Fatalf("平台和本机都不该动：removeProxy %d 次，本机 %d 条", n, len(e.tun.List()))
			}
		})
	}
}

// 本机有一条编号带前导零的老记录：平台上那条算已导入，再导入回 409，不会出现两条指向同一条平台隧道的记录。
func TestOldProxyIDCountsAsImported(t *testing.T) {
	needDPAPI(t)
	e := newEnv(t).connected()
	ctx := context.Background()
	old := `{"seq":1,"tunnels":[{"id":"tun1","provider":"openfrp","name":"老隧道","credential":"plain-old-fake-token","proxyId":" 0204518","autoStart":false}]}`
	if err := os.WriteFile(filepath.Join(app.Base, "tunnels.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	e.svc.tun = tunnel.NewManager()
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
	if n := len(e.svc.tun.List()); n != 1 {
		t.Fatalf("本机应只有一条：%d", n)
	}
}
