package catalog

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/frpacct"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
	"minedeck/internal/tunnel"
)

// 仅替换平台响应和 frpc，操作分发、账户服务、试连和落盘都走实际实现。
type switchFixture struct {
	*cat
	platform *fakeSecNatFrp
	original string
}

func newSwitchFixture(t *testing.T, fromCustom bool) *switchFixture {
	t.Helper()
	_, mgr := newCatalogMgr(t)
	tun := tunnel.NewManager()
	plat := &fakeSecNatFrp{}
	account := frpacct.New(frpacct.Options{Keys: &acctKeys{m: map[string]string{}}, Tun: tun, HTTP: &http.Client{Transport: plat}, WebPort: 27333})
	t.Cleanup(account.Close)
	f := &switchFixture{cat: &cat{Env: Env{Mgr: mgr, Tun: tun, Accounts: account, Port: 27333}}, platform: plat}
	f.reg = New(f.Env)
	if _, err := f.reg.Do(t.Context(), ops.Caller{Source: ops.SrcUI, Local: true}, "account.natfrp.connect", ops.ArgsOf(map[string]string{"accessKey": acctFakeKey})); err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.FrpsAddr, c.FrpsPort = "frps.example.com", 7000
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	old := tunnel.Tunnel{Provider: "custom", Name: "old", Bound: "生存服", AutoStart: true, LocalPort: 25565, RemotePort: 30001}
	if !fromCustom {
		old = tunnel.Tunnel{Provider: "natfrp", Name: "old", Bound: "生存服", AutoStart: true, ProxyID: "61", Credential: acctFakeKey}
	}
	added, err := tun.Add(old)
	if err != nil {
		t.Fatal(err)
	}
	f.original = added.ID
	t.Cleanup(tun.StopAll)
	return f
}

func switchFrpc(t *testing.T, provider, output string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(tunnel.FrpcFolders()[0], provider)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	name := "test-frpc"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.Link(self, filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINEDECK_SWITCH_FRPC", output)
}

func (f *switchFixture) submit(t *testing.T, caller ops.Caller, target switchArgs) *tasks.Task {
	t.Helper()
	target.ID, target.Inst = f.original, "生存服"
	res, err := f.reg.Do(t.Context(), caller, "tunnel.switch", ops.ArgsOf(target))
	if err != nil {
		t.Fatal(err)
	}
	return f.Mgr.Tasks.Get(res.(map[string]any)["taskId"].(string))
}

func (f *switchFixture) requireForbidden(t *testing.T, caller ops.Caller, target switchArgs) {
	t.Helper()
	target.ID, target.Inst = f.original, "生存服"
	v, err := f.reg.Do(t.Context(), caller, "tunnel.switch", ops.ArgsOf(target))
	if err == nil {
		waitTaskEnded(t, f.Mgr.Tasks, v.(map[string]any)["taskId"].(string))
		t.Fatal("应在创建任务前返回 403，实际已创建任务")
	}
	if ops.CodeOf(err) != 403 {
		t.Errorf("应返回 403，实际 %d：%v", ops.CodeOf(err), err)
	}
}

func TestSwitchLANAccess(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(false))
	lan := ops.Caller{Source: ops.SrcLAN}
	for _, port := range []string{"25565", "443"} {
		t.Run("切到自建"+port, func(t *testing.T) {
			f := newSwitchFixture(t, false)
			// 桌面版允许使用自选的游戏端口，Linux 远程管理另有限制。
			if err := os.WriteFile(filepath.Join(app.ServersDir, "s1", "server.properties"), []byte("server-port="+port+"\n"), 0644); err != nil {
				t.Fatal(err)
			}
			switchFrpc(t, "custom", "[client/control.go:168] [mc] start proxy success")
			task := f.submit(t, lan, switchArgs{Provider: "custom", RemotePort: 30003})
			snap := waitTaskEnded(t, f.Mgr.Tasks, task.ID())
			list := f.Tun.List()
			if snap.Err != "" || len(list) != 2 || list[0].Bound != "" || !list[1].Online || list[1].Bound != "生存服" {
				t.Fatalf("局域网切到自建失败：%s，记录 %v", snap.Err, list)
			}
		})
	}
	t.Run("切到平台", func(t *testing.T) {
		f := newSwitchFixture(t, true)
		f.requireForbidden(t, lan, switchArgs{Provider: "natfrp", Node: 5})
	})
	t.Run("复用其他主机的自建记录", func(t *testing.T) {
		f := newSwitchFixture(t, false)
		next, err := f.Tun.Add(tunnel.Tunnel{Provider: "custom", Name: "other", Bound: "生存服", LocalPort: 25565, LocalIP: net.IPv4(192, 0, 2, 1).String(), RemotePort: 30002})
		if err != nil {
			t.Fatal(err)
		}
		f.requireForbidden(t, lan, switchArgs{Provider: "custom", RemotePort: 30003, TargetID: next.ID})
		if f.Tun.List()[1].RemotePort != 30002 {
			t.Error("不应修改其他主机的端口")
		}
	})
}

func TestSwitchHumanOnly(t *testing.T) {
	reg, _ := newCatalog(t)
	for _, src := range []ops.Source{ops.SrcAssistant, ops.SrcMCP, ops.SrcGameChat, ops.SrcCompanion, ops.SrcSchedule} {
		caller := ops.Caller{Source: src, Local: true, RemoteAdmin: true}
		_, err := reg.Do(t.Context(), caller, "tunnel.switch", ops.ArgsOf(switchArgs{ID: "old", Inst: "生存服", Provider: "custom", RemotePort: 30001}))
		if ops.CodeOf(err) != 403 {
			t.Errorf("%s 不应能调用切换：%v", src, err)
		}
		for _, op := range reg.Available(caller) {
			if op.Name == "tunnel.switch" {
				t.Errorf("%s 不应列出切换", src)
			}
		}
	}
}

func (f *switchFixture) existing(ip string, port int) {
	f.platform.tunnels = []map[string]any{{"id": 700001, "name": "existing", "type": "tcp", "node": 5, "local_ip": ip, "local_port": port, "remote": "42000", "status": 0}}
}

func TestSwitchRemoteTargetChecks(t *testing.T) {
	forceLinuxPlatform(t)
	admin := ops.Caller{Source: ops.SrcLAN, RemoteAdmin: true}
	for _, provider := range []string{"custom", "natfrp"} {
		t.Run("提交前检查服务器端口"+provider, func(t *testing.T) {
			f := newSwitchFixture(t, provider != "custom")
			if err := os.WriteFile(filepath.Join(app.ServersDir, "s1", "server.properties"), []byte("server-port=22\n"), 0644); err != nil {
				t.Fatal(err)
			}
			target := switchArgs{Provider: provider, RemotePort: 30003}
			if provider != "custom" {
				target.Node, target.RemotePort = 5, 0
			}
			f.requireForbidden(t, admin, target)
		})
	}
	for _, mode := range []string{"新建", "导入"} {
		t.Run(mode+"复核登记端口", func(t *testing.T) {
			f := newSwitchFixture(t, true)
			p := &switchPlan{switchArgs: switchArgs{Provider: "natfrp", Inst: "生存服", Node: 5}, port: 25566}
			if mode == "导入" {
				f.existing("", p.port)
				p.Node, p.ProxyID = 0, "700001"
			}
			_, err := f.switchTarget(t.Context(), admin, p)
			if err == nil || !strings.Contains(err.Error(), "25566") || len(f.Tun.List()) != 1 || f.platform.nextID != 0 {
				t.Errorf("未登记的端口不应新建或导入：%v", err)
			}
		})
	}
	t.Run("导入核对平台地址", func(t *testing.T) {
		f := newSwitchFixture(t, true)
		f.existing(net.IPv4(192, 0, 2, 1).String(), 25565)
		task := f.submit(t, admin, switchArgs{Provider: "natfrp", ProxyID: "700001"})
		snap := waitTaskEnded(t, f.Mgr.Tasks, task.ID())
		if !strings.Contains(snap.Err, "非本机请求") || len(f.Tun.List()) != 1 {
			t.Errorf("不应导入其他主机的记录：%s", snap.Err)
		}
	})
	t.Run("重试前复核平台端口", func(t *testing.T) {
		f := newSwitchFixture(t, true)
		f.existing("", 25565)
		target, err := f.Accounts.ImportTunnel(t.Context(), frpacct.ImportRequest{Provider: "natfrp", ProxyID: "700001", LocalPort: 25565})
		if err != nil {
			t.Fatal(err)
		}
		trial, err := f.Tun.PrepareSwitch("retry", f.Tun.List()[:1], target, 25565, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := trial.Abort(); err != nil {
			t.Fatal(err)
		}
		f.existing("", 3306)
		task := f.submit(t, admin, switchArgs{Provider: "natfrp", TargetID: target.ID})
		snap := waitTaskEnded(t, f.Mgr.Tasks, task.ID())
		if !strings.Contains(snap.Err, "3306") || f.Tun.List()[1].SwitchFrom != f.original {
			t.Errorf("重试前应拦截变化的目标，并保留重试关系：%s", snap.Err)
		}
	})
}

func TestSwitchCancelCleanup(t *testing.T) {
	for _, mode := range []string{"创建中", "新建试连中", "导入试连中", "平台清理失败"} {
		t.Run(mode, func(t *testing.T) {
			f := newSwitchFixture(t, true)
			target := switchArgs{Provider: "natfrp", Node: 5}
			keep := mode == "导入试连中"
			if keep {
				f.existing("", 25565)
				target.Node, target.ProxyID = 0, "700001"
			}
			fail := mode == "平台清理失败"
			f.platform.failDelete = fail
			created, release := make(chan struct{}), make(chan struct{})
			if mode == "创建中" {
				f.platform.afterCreate = func() { close(created); <-release }
			} else {
				switchFrpc(t, "natfrp", "waiting")
			}
			task := f.submit(t, ops.Caller{Source: ops.SrcUI, Local: true}, target)
			if mode == "创建中" {
				select {
				case <-created:
				case <-time.After(5 * time.Second):
					close(release)
					t.Fatal("没有创建请求")
				}
			} else {
				waitFor(t, "试连进程", 5*time.Second, func() bool {
					list := f.Tun.List()
					return len(list) == 2 && list[1].Running && list[1].SwitchTask == task.ID()
				})
			}
			ok := f.Mgr.Tasks.Cancel(task.ID())
			close(release)
			snap := waitTaskEnded(t, f.Mgr.Tasks, task.ID())
			if !ok || snap.Cancelled == fail || snap.CleanupFailed != fail {
				t.Errorf("取消=%v 清理失败=%v 错误=%s", snap.Cancelled, snap.CleanupFailed, snap.Err)
			}
			for _, list := range [][]tunnel.Status{f.Tun.List(), tunnel.NewManager().List()} {
				if len(list) != 1 || list[0].ID != f.original || list[0].Bound != "生存服" || !list[0].AutoStart {
					t.Errorf("取消后本机应只保留原绑定，实际 %d 条", len(list))
				}
			}
			if (len(f.platform.tunnels) > 0) != (keep || fail) || f.platform.deleteCalled == keep {
				t.Errorf("平台剩余 %d 条，调用删除=%v", len(f.platform.tunnels), f.platform.deleteCalled)
			}
		})
	}
}

func TestSwitchCancelCustom(t *testing.T) {
	for _, mode := range []string{"新建", "复用"} {
		t.Run(mode, func(t *testing.T) {
			f := newSwitchFixture(t, false)
			target := switchArgs{Provider: "custom", RemotePort: 30003}
			if mode == "复用" {
				next, err := f.Tun.Add(tunnel.Tunnel{Provider: "custom", Name: "reused", Bound: "生存服", LocalPort: 25565, RemotePort: 30002})
				if err != nil {
					t.Fatal(err)
				}
				target.TargetID = next.ID
			}
			switchFrpc(t, "custom", "waiting")
			task := f.submit(t, ops.Caller{Source: ops.SrcLAN}, target)
			waitFor(t, "试连自建隧道", 5*time.Second, func() bool {
				list := f.Tun.List()
				return len(list) == 2 && list[1].Running && list[1].SwitchTask == task.ID()
			})
			if !f.Mgr.Tasks.Cancel(task.ID()) {
				t.Fatal("取消未受理")
			}
			snap := waitTaskEnded(t, f.Mgr.Tasks, task.ID())
			if !snap.Cancelled || snap.CleanupFailed || f.platform.deleteCalled {
				t.Errorf("自建取消结果异常：%s", snap.Err)
			}
			list := tunnel.NewManager().List()
			if mode == "新建" {
				if len(list) != 1 {
					t.Errorf("本次新建的自建记录未删除")
				}
			} else if len(list) != 2 || list[1].ID != target.TargetID || list[1].RemotePort != 30002 || list[1].Bound != "生存服" {
				t.Error("应保留复用记录并恢复原端口")
			}
		})
	}
}

// 第一次下载 frpc 失败后，重试时取消不能删掉上次已经创建的隧道。
func TestSwitchRetryKeepsPreviousTarget(t *testing.T) {
	f := newSwitchFixture(t, true)
	ui := ops.Caller{Source: ops.SrcUI, Local: true}
	job := f.submit(t, ui, switchArgs{Provider: "natfrp", Node: 5})
	snap := waitTaskEnded(t, f.Mgr.Tasks, job.ID())
	list := f.Tun.List()
	if snap.Err == "" || snap.Cancelled || snap.ErrHint == "" || len(list) != 2 || list[1].SwitchFrom != f.original || len(f.platform.tunnels) != 1 {
		t.Fatalf("下载失败后应保留原因及重试目标，提示=%q，错误=%s", snap.ErrHint, snap.Err)
	}
	id := list[1].ID
	switchFrpc(t, "natfrp", "waiting")
	retry := f.submit(t, ui, switchArgs{Provider: "natfrp", TargetID: id})
	waitFor(t, "重试试连", 5*time.Second, func() bool {
		st, ok := findTunnelStatus(f.Tun.List(), id)
		return ok && st.Running && st.SwitchTask == retry.ID()
	})
	f.Mgr.Tasks.Cancel(retry.ID())
	snap = waitTaskEnded(t, f.Mgr.Tasks, retry.ID())
	next, ok := findTunnelStatus(tunnel.NewManager().List(), id)
	if !snap.Cancelled || !ok || next.SwitchFrom != f.original || f.platform.deleteCalled || len(f.platform.tunnels) != 1 {
		t.Error("取消重试不应删除上次的记录")
	}
}
