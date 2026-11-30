package frpacct

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"minedeck/internal/tunnel"
)

// fakeLocal 包着真的隧道管理，能把某几条摆成「运行中」「正在启动」：测试里起不了真的 frpc。
// 走的是产品代码里同一个接口（localTunnels），产品代码没有只给测试走的分支。说法照 tunnel.Manager.Delete 的那两句
// （CheckDelete 本身在 internal/tunnel 的 starting_query_test.go 里测）。
type fakeLocal struct {
	*tunnel.Manager
	mu       sync.Mutex
	running  map[string]bool
	starting map[string]bool
}

func newFakeLocal(m *tunnel.Manager) *fakeLocal {
	return &fakeLocal{Manager: m, running: map[string]bool{}, starting: map[string]bool{}}
}

func (f *fakeLocal) CheckDelete(id string) error {
	f.mu.Lock()
	running, starting := f.running[id], f.starting[id]
	f.mu.Unlock()
	switch {
	case running:
		return errors.New("请先停止隧道再删除")
	case starting:
		return errors.New("这条隧道正在启动，等它起来或停掉以后再删")
	}
	return f.Manager.CheckDelete(id)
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

// 连平台一起删：一开始就在运行、正在启动（点了启动、frpc 还没起来）的，回 400，平台和本机都不动，
// 平台的隧道列表也根本不去要（拦下它的是一开始那道检查，不是发删除请求之前那道）。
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
			listed := e.hit("/frp/api/getUserProxies")
			_, err = e.svc.DeleteWithPlatform(ctx, a.ID)
			if err == nil || codeOf(err) != 400 || !strings.Contains(err.Error(), c.want) { // StatusCode(nil) 也是 400，先查 nil
				t.Fatalf("%v", err)
			}
			if n := e.hit("/frp/api/removeProxy"); n != 0 || len(e.tun.List()) != 1 {
				t.Fatalf("平台和本机都不该动：removeProxy %d 次，本机 %d 条", n, len(e.tun.List()))
			}
			if n := e.hit("/frp/api/getUserProxies"); n != listed {
				t.Fatalf("一开始就该拦下，不该去要平台的隧道列表：多要了 %d 次", n-listed)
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
			release := sync.OnceFunc(e.hold("/frp/api/getUserProxies"))
			t.Cleanup(release) // 中途失败退出时也放行挂着的请求（只放一次）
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
