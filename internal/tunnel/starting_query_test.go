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

// Starting 只在「点了启动、frpc 还没起来」那一段为 true，点启动之前、启动结束以后都是 false
// （internal/frpacct 连平台一起删之前查它）。起 frpc 那一步的做法同 TestEditRefusedWhileStarting。
func TestStartingReportsWindow(t *testing.T) {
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
	old := startFrpc
	startFrpc = func(*exec.Cmd) error { close(entered); <-release; return errors.New("测试里不起 frpc") }
	t.Cleanup(func() { free(); startFrpc = old })

	m := NewManager()
	tun, err := m.Add(Tunnel{Provider: "custom", Name: "MC", ServerAddr: "frp.example.com", ServerPort: 7000, RemotePort: 30001, LocalPort: 25565})
	if err != nil {
		t.Fatal(err)
	}
	if m.Starting(tun.ID) {
		t.Fatal("还没点启动，不该是正在启动")
	}
	done := make(chan error, 1)
	go func() { done <- m.Start(tun.ID) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("启动没有走到起 frpc 那一步")
	}
	if !m.Starting(tun.ID) {
		t.Error("等 frpc 起来的这一段应是正在启动")
	}
	if m.Starting("no-such-tunnel") {
		t.Error("不存在的隧道不该是正在启动")
	}

	free()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("放行以后启动没有结束")
	}
	if m.Starting(tun.ID) {
		t.Error("启动结束以后不该还是正在启动")
	}
}
