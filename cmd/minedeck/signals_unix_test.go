//go:build !windows

package main

import (
	"bufio"
	"os"
	"os/exec"
	"os/signal"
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
		name  string
		sig   syscall.Signal
		nohup bool
	}{
		{"SIGTERM", syscall.SIGTERM, false},
		{"SIGHUP", syscall.SIGHUP, false},
		{"SIGINT", syscall.SIGINT, false},
		{"nohup", syscall.SIGTERM, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.sig == syscall.SIGHUP && signal.Ignored(syscall.SIGHUP) {
				// 测试本身就是在忽略 SIGHUP 的环境里跑的（比如套在 nohup 里），辅助进程会继承这份忽略，
				// 造不出「没被忽略」的情形。被忽略时该怎样，由下面的 nohup 子用例盯着。
				t.Skip("这次测试继承了对 SIGHUP 的忽略，没法验证「没被忽略时走关服流程」")
			}
			cmd := exec.Command(exe)
			if tc.nohup {
				// 和 nohup 一样，在执行测试程序之前就忽略 SIGHUP。
				cmd = exec.Command("/bin/sh", "-c", `trap '' HUP; exec "$1"`, "sh", exe)
			}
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
			if tc.nohup {
				// 断开终端后仍应在等关服信号，直到下面的 SIGTERM 才退出。
				if err := cmd.Process.Signal(syscall.SIGHUP); err != nil {
					t.Fatalf("发送 SIGHUP 失败: %v", err)
				}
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
