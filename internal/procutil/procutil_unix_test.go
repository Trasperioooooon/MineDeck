//go:build !windows

package procutil

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestHideWindowSetsPgid(t *testing.T) {
	cmd := exec.Command("true")
	cmd.SysProcAttr = &syscall.SysProcAttr{Pgid: 0}
	HideWindow(cmd)
	if !cmd.SysProcAttr.Setpgid {
		t.Fatal("HideWindow 应设置 Setpgid=true")
	}
}

func TestKillProcessKillsProcessGroup(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), helperEnv+"=group-leader")
	HideWindow(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = KillProcess(cmd.Process)
		_ = cmd.Wait()
	})

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("读取辅助进程 PID 失败: %v", err)
	}
	var leaderPID, grandchildPID int
	if _, err := fmt.Sscanf(line, "%d %d", &leaderPID, &grandchildPID); err != nil {
		t.Fatalf("解析 PID 失败 %q: %v", line, err)
	}
	if leaderPID <= 0 || grandchildPID <= 0 {
		t.Fatalf("无效 PID: leader=%d grandchild=%d", leaderPID, grandchildPID)
	}
	t.Cleanup(func() { _ = syscall.Kill(grandchildPID, syscall.SIGKILL) })

	// 确认孙进程和组长同属一个进程组（pgid == leaderPID）。
	if pgid, err := syscall.Getpgid(grandchildPID); err != nil || pgid != leaderPID {
		t.Fatalf("孙进程 pgid=%d err=%v，期望与 leaderPID(%d) 一致", pgid, err, leaderPID)
	}

	if err := KillProcess(cmd.Process); err != nil {
		t.Fatalf("KillProcess 失败: %v", err)
	}
	_ = cmd.Wait()

	deadline := time.Now().Add(3 * time.Second)
	for {
		if err := syscall.Kill(grandchildPID, 0); err == syscall.ESRCH {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("KillProcess 后孙进程 %d 仍存活（进程组强杀未连带结束子孙进程）", grandchildPID)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestKillProcessFallbackWhenNoSeparatePgid(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// 不调用 HideWindow，因此子进程继承当前测试进程的 pgid（pgid != child.Pid），
	// syscall.Kill(-child.Pid, SIGKILL) 会返回 ESRCH，应退回 p.Kill()。
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), helperEnv+"=sleep")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close() })
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	if pgid, err := syscall.Getpgid(cmd.Process.Pid); err != nil || pgid == cmd.Process.Pid {
		t.Fatalf("未设 Setpgid 时应与测试进程同组：pgid=%d pid=%d err=%v", pgid, cmd.Process.Pid, err)
	}
	if err := KillProcess(cmd.Process); err != nil {
		t.Fatalf("KillProcess 退回 p.Kill() 失败: %v", err)
	}
	err = cmd.Wait()
	if err == nil {
		t.Fatal("子进程被强杀后不应退出码为 0")
	}
	if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); !ok || ws.Signal() != syscall.SIGKILL {
		t.Fatalf("期望子进程因 SIGKILL 退出，实际：%v", cmd.ProcessState)
	}
}
