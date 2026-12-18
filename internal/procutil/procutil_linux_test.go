//go:build linux

package procutil

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestHideWindowLinuxSetsPdeathsig(t *testing.T) {
	cmd := exec.Command("true")
	HideWindow(cmd)
	if cmd.SysProcAttr == nil {
		t.Fatal("HideWindow 未初始化 SysProcAttr")
	}
	if !cmd.SysProcAttr.Setpgid {
		t.Fatal("HideWindow 未设置 Setpgid")
	}
	if cmd.SysProcAttr.Pdeathsig != syscall.SIGTERM {
		t.Fatalf("HideWindow Pdeathsig = %v, want SIGTERM", cmd.SysProcAttr.Pdeathsig)
	}
}

func TestOpenFolderLinux(t *testing.T) {
	err := OpenFolder(t.TempDir())
	if err == nil {
		t.Fatal("Linux 无界面下 OpenFolder 应返回错误")
	}
	if !strings.Contains(err.Error(), "无界面") {
		t.Fatalf("错误信息应明确说明无界面服务不支持：%v", err)
	}
}

func TestLinuxPdeathsigOnParentSIGKILL(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(t.TempDir(), "pdeath.txt")

	parent := exec.Command(exe)
	parent.Env = append(os.Environ(), helperEnv+"=pdeath-parent", helperReportEnv+"="+report)
	stdout, err := parent.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = parent.Process.Kill()
		_ = parent.Wait()
	})

	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("读取子进程 PID 失败: %v", err)
	}
	childPID, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || childPID <= 0 {
		t.Fatalf("子进程 PID 无效 %q: %v", line, err)
	}
	t.Cleanup(func() { _ = syscall.Kill(childPID, syscall.SIGKILL) })

	// 父进程仍存活、启动协程已经返回且经历过调度和 GC：子进程不得提前收到 Pdeathsig。
	time.Sleep(250 * time.Millisecond)
	if _, err := os.Stat(report); !os.IsNotExist(err) {
		b, _ := os.ReadFile(report)
		t.Fatalf("父进程仍在运行，启动协程退出不应误触发 Pdeathsig：%q", string(b))
	}
	if err := syscall.Kill(childPID, 0); err != nil {
		t.Fatalf("父进程仍在运行，子进程 %d 不应提前退出: %v", childPID, err)
	}

	// 用 kill -9（SIGKILL）强杀父进程：内核必须向子进程送达 SIGTERM。
	if err := parent.Process.Kill(); err != nil {
		t.Fatalf("SIGKILL 父进程失败: %v", err)
	}
	_ = parent.Wait()

	deadline := time.Now().Add(3 * time.Second)
	for {
		b, rerr := os.ReadFile(report)
		if rerr == nil && strings.Contains(string(b), syscall.SIGTERM.String()) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("父进程被 SIGKILL 后子进程未在超时内收到 SIGTERM（report=%q err=%v）", string(b), rerr)
		}
		time.Sleep(20 * time.Millisecond)
	}

	for {
		if err := syscall.Kill(childPID, 0); err == syscall.ESRCH {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("收到 Pdeathsig 后子进程 %d 未退出", childPID)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
