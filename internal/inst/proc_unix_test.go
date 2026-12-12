//go:build !windows

package inst

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"minedeck/internal/mcsrc"
)

// TestKillKillsProcessGroup 验证类 Unix 下 Manager.Kill 通过 procutil.KillProcess 按进程组强杀，
// 能连同服务端启动器派生出的子孙进程一并结束，避免留下孤儿进程。
func TestKillKillsProcessGroup(t *testing.T) {
	t.Setenv(fakeServerEnv, "1")

	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")
	script := filepath.Join(dir, "fake-java.sh")
	body := fmt.Sprintf(`#!/bin/sh
sleep 30 >/dev/null 2>&1 &
echo "$!" > %q
echo '[12:00:00] [Server thread/INFO]: Done (1.0s)! For help, type "help"'
wait
`, pidFile)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte(fmt.Sprintf("server-port=%d\n", port)), 0o644); err != nil {
		t.Fatal(err)
	}

	i := &Instance{
		Settings: Settings{
			Name:         "组强杀测试",
			Core:         mcsrc.CoreVanilla,
			JavaPath:     script,
			XmxMB:        64,
			XmsMB:        64,
			LaunchTarget: "jar:server.jar",
		},
		Dir:     dir,
		Console: newConsole(),
	}
	m := &Manager{insts: map[string]*Instance{i.Name: i}, creating: map[string]bool{}}
	if err := m.Start(i.Name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Kill(i.Name) })
	waitStatus(t, i, "running")

	var grandPID int
	deadline := time.Now().Add(3 * time.Second)
	for {
		if b, rerr := os.ReadFile(pidFile); rerr == nil {
			if p, perr := strconv.Atoi(strings.TrimSpace(string(b))); perr == nil && p > 0 {
				grandPID = p
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("未读取到孙进程 PID（%s）", pidFile)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Cleanup(func() { _ = syscall.Kill(grandPID, syscall.SIGKILL) })

	if err := m.Kill(i.Name); err != nil {
		t.Fatalf("Manager.Kill 失败: %v", err)
	}
	waitStatus(t, i, "stopped")

	killDeadline := time.Now().Add(3 * time.Second)
	for {
		if err := syscall.Kill(grandPID, 0); err == syscall.ESRCH {
			break
		}
		if time.Now().After(killDeadline) {
			t.Fatalf("Manager.Kill 后孙进程 %d 仍存活", grandPID)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
