package tunnel

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// CheckDelete 在「点了启动、frpc 还没起来」那一段回和 Delete 一样的「正在启动」那句，点启动之前、启动结束以后都是 nil
// （internal/frpacct 连平台一起删之前查它）。起 frpc 那一步的做法同 TestEditRefusedWhileStarting。
func TestCheckDeleteWhileStarting(t *testing.T) {
	tempBase(t)
	dir := frpcDir("custom")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "frpc.exe"), fakeFrpcExe(), 0o755); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	free := sync.OnceFunc(func() { close(release) })
	exited := make(chan struct{}) // 后台的 Start 退出了：清理时先放行、等它退出，再把 startFrpc 换回去，两边不抢
	started := false
	old := startFrpc
	startFrpc = func(*exec.Cmd) error { close(entered); <-release; return errors.New("测试里不起 frpc") }
	t.Cleanup(func() {
		free()
		if started {
			select {
			case <-exited:
			case <-time.After(5 * time.Second):
				t.Error("放行以后启动一直没有退出")
			}
		}
		startFrpc = old
	})

	m := NewManager()
	tun, err := m.Add(Tunnel{Provider: "custom", Name: "MC", ServerAddr: "frp.example.com", ServerPort: 7000, RemotePort: 30001, LocalPort: 25565})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.CheckDelete(tun.ID); err != nil {
		t.Fatalf("还没点启动，应能删：%v", err)
	}
	done := make(chan error, 1)
	started = true
	go func() { done <- m.Start(tun.ID); close(exited) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("启动没有走到起 frpc 那一步")
	}
	if err := m.CheckDelete(tun.ID); err == nil || err.Error() != "这条隧道正在启动，等它起来或停掉以后再删" {
		t.Errorf("等 frpc 起来的这一段应回「正在启动」那句（同 Delete）：%v", err)
	}
	if err := m.CheckDelete("no-such-tunnel"); err != nil {
		t.Errorf("不存在的隧道不归它管：%v", err)
	}

	free()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("放行以后启动没有结束")
	}
	if err := m.CheckDelete(tun.ID); err != nil {
		t.Errorf("启动结束以后应能删：%v", err)
	}
}

// 运行中：CheckDelete 和 Delete 回同一句「请先停止隧道再删除」，被拒绝的删除不动列表。
// 不起真的 frpc，直接在 m.running 里摆一条（同一个包里的测试才能这样），测完拿掉。
func TestCheckDeleteWhileRunning(t *testing.T) {
	tempBase(t)
	m := NewManager()
	tun, err := m.Add(Tunnel{Provider: "custom", Name: "MC", ServerAddr: "frp.example.com", ServerPort: 7000, RemotePort: 30001, LocalPort: 25565})
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.running[tun.ID] = &runState{}
	m.mu.Unlock()
	t.Cleanup(func() { m.mu.Lock(); delete(m.running, tun.ID); m.mu.Unlock() })

	const want = "请先停止隧道再删除"
	if err := m.CheckDelete(tun.ID); err == nil || err.Error() != want {
		t.Errorf("CheckDelete：%v", err)
	}
	if err := m.Delete(tun.ID); err == nil || err.Error() != want {
		t.Errorf("Delete：%v", err)
	}
	if l := m.List(); len(l) != 1 || !l[0].Running {
		t.Errorf("被拒绝的删除不该动列表：%+v", l)
	}
}
