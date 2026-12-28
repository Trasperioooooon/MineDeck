package tunnel

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 隧道停下以后 lastError 还在不在。界面照它分「已停止」和「连接失败」，也照它定上次的公网地址还给不给：
// 停着、有报错的，首页、详情页页头和联机页都不给地址（ui/js/parts/inst-util.js 的 tunnelAddr）。

const (
	lineConnected = "2026-12-24 10:00:00.000 [I] [client/control.go:168] [3ddcacd3858a78fa] [mc] start proxy success"
	lineLocalDown = "2026-12-24 10:00:01.000 [E] [client/control.go:168] [3ddcacd3858a78fa] [mc] connect to local service [127.0.0.1:25565] error: refused"
	lineLostFrps  = "2026-12-24 10:00:02.000 [W] [client/service.go:298] [3ddcacd3858a78fa] connect to server error: dial tcp: refused"
	fakeFrpcAddr  = "frp.example.com:25566"
)

// runFakeFrpc 建一条绑着 S1、跟随启动的自建隧道，用这个测试程序冒充 frpc 走真的 Start：打出 lines 以后等着（见 fakeFrpcRun）。
// 上一次运行记下过公网地址。
func runFakeFrpc(t *testing.T, lines ...string) (*Manager, string) {
	t.Helper()
	tempBase(t)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(frpcDir("custom"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(frpcDir("custom"), "frpc.exe"), fakeFrpcExe(), 0o755); err != nil {
		t.Fatal(err)
	}
	oldStart, oldWait := startFrpc, stopWait
	startFrpc = func(cmd *exec.Cmd) error {
		cmd.Path, cmd.Args = self, []string{self}
		cmd.Env = append(cmd.Env, fakeFrpcRunEnv+"="+strings.Join(lines, "\n"))
		return cmd.Start()
	}
	stopWait = 10 * time.Second // 这里有真的协程去撤「运行中」的登记，等它撤完再看
	m := NewManager()
	t.Cleanup(func() { m.StopAll(); startFrpc, stopWait = oldStart, oldWait })
	tun, err := m.Add(Tunnel{Provider: "custom", Name: "MC", ServerAddr: "frp.example.com", ServerPort: 7000, RemotePort: 25566, LocalPort: 25565,
		Bound: "S1", AutoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	m.setPublicAddr(m.get(tun.ID), fakeFrpcAddr)
	if err := m.Start(tun.ID); err != nil {
		t.Fatal(err)
	}
	return m, tun.ID
}

// waitStatus 等到这条隧道的状态满足 ok。
func waitStatus(t *testing.T, m *Manager, what string, ok func(Status) bool) Status {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		st := m.List()[0]
		if ok(st) {
			return st
		}
		if time.Now().After(end) {
			t.Fatalf("没等到%s：%+v", what, st)
		}
	}
}

// 连着的时候停的：运行中记下的错（有人连进来时本机的游戏没开）在运行期间照旧看得到，停下以后不留，上次的地址还在。
// 原文仍在隧道的日志里。人停的和跟着服务器停的一样。
func TestStopWhileConnectedClearsLastError(t *testing.T) {
	for name, stop := range map[string]func(*Manager, string) error{
		"人停的":     (*Manager).Stop,
		"跟着服务器停的": func(m *Manager, _ string) error { m.stopBound("S1", nil); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			m, id := runFakeFrpc(t, lineConnected, lineLocalDown)
			waitStatus(t, m, "连着、又记下本机没开的错", func(st Status) bool { return st.Online && strings.Contains(st.LastError, "connect to local service") })
			if err := stop(m, id); err != nil {
				t.Fatal(err)
			}
			if st := m.List()[0]; st.Running || st.Online || st.LastError != "" || st.PublicAddr != fakeFrpcAddr {
				t.Fatalf("停下以后不该留着报错，地址要在：%+v", st)
			}
			if log := strings.Join(m.Console(id).Lines(), "\n"); !strings.Contains(log, "connect to local service") {
				t.Fatalf("日志里要还看得到原因：\n%s", log)
			}
		})
	}
}

// 没连上就停的：没连上的原因留着。绑着服务器的隧道在界面上没有日志入口，清掉就没有地方看了。
func TestStopBeforeConnectedKeepsLastError(t *testing.T) {
	for name, c := range map[string]struct {
		lines []string
		want  string
	}{
		"这次一直没连上":      {[]string{"[W] [client/service.go:298] login to server failed: i/o timeout"}, "login to server failed"},
		"连上过、断开后还没重连上": {[]string{lineConnected, lineLostFrps}, "connect to server error"},
	} {
		t.Run(name, func(t *testing.T) {
			m, id := runFakeFrpc(t, c.lines...)
			waitStatus(t, m, "没连上的原因", func(st Status) bool { return !st.Online && strings.Contains(st.LastError, c.want) })
			if err := m.Stop(id); err != nil {
				t.Fatal(err)
			}
			if st := m.List()[0]; st.Running || !strings.Contains(st.LastError, c.want) || st.PublicAddr != fakeFrpcAddr {
				t.Fatalf("停下以后原因要还在：%+v", st)
			}
		})
	}
}

// 意外退出的照旧留着报错：连着的时候记过错的留着那一句，没记过的写「意外退出」。
func TestUnexpectedExitKeepsLastError(t *testing.T) {
	for name, c := range map[string]struct {
		lines []string
		want  string
	}{
		"连着时记过错": {[]string{lineConnected, lineLocalDown, "exit"}, "connect to local service"},
		"一路正常":   {[]string{lineConnected, "exit"}, "frpc 意外退出"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := runFakeFrpc(t, c.lines...)
			st := waitStatus(t, m, "frpc 自己退出", func(st Status) bool { return !st.Running })
			if !strings.Contains(st.LastError, c.want) || st.PublicAddr != fakeFrpcAddr {
				t.Fatalf("意外退出以后报错要在：%+v", st)
			}
		})
	}
}
