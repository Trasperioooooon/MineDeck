//go:build !windows

package main

import (
	"bufio"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

func TestNotifyShutdownSignals(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		sig  syscall.Signal
	}{
		{"SIGTERM", syscall.SIGTERM},
		{"SIGHUP", syscall.SIGHUP},
		{"SIGINT", syscall.SIGINT},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(exe)
			cmd.Env = append(os.Environ(), cmdHelperEnv+"=sig-wait")
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			})

			r := bufio.NewReader(stdout)
			ready, err := r.ReadString('\n')
			if err != nil || strings.TrimSpace(ready) != "ready" {
				t.Fatalf("等待信号监听就绪失败: %q err=%v", ready, err)
			}
			if err := cmd.Process.Signal(tc.sig); err != nil {
				t.Fatalf("发送 %s 失败: %v", tc.name, err)
			}
			got, err := r.ReadString('\n')
			if err != nil {
				t.Fatalf("读取信号回显失败: %v", err)
			}
			if strings.TrimSpace(got) != "got:"+tc.sig.String() {
				t.Fatalf("收到信号结果 = %q, want %q", strings.TrimSpace(got), "got:"+tc.sig.String())
			}
			if err := cmd.Wait(); err != nil {
				t.Fatalf("进程收到 %s 后应正常退出: %v", tc.name, err)
			}
		})
	}
}
