package procutil

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
)

const (
	helperEnv       = "MINEDECK_PROCUTIL_TEST_HELPER"
	helperReportEnv = "MINEDECK_PROCUTIL_TEST_REPORT"
)

func TestMain(m *testing.M) {
	switch os.Getenv(helperEnv) {
	case "sleep":
		done := make(chan struct{})
		go func() {
			_, _ = io.ReadAll(os.Stdin)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
		}
		os.Exit(0)
	case "sleep-independent":
		// 仅回显就绪后独立休眠，不读 os.Stdin，避免父进程被仅杀父进程导致管道写端关闭时读到 EOF 自行退出。
		_, _ = os.Stdout.WriteString("ready\n")
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "group-leader":
		runGroupLeaderHelper()
	case "pdeath-parent":
		runPdeathParentHelper()
	case "pdeath-child":
		runPdeathChildHelper()
	}
	os.Exit(m.Run())
}

func runGroupLeaderHelper() {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), helperEnv+"=sleep-independent")
	out, err := cmd.StdoutPipe()
	if err != nil {
		os.Exit(2)
	}
	if err := cmd.Start(); err != nil {
		os.Exit(3)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	ready, err := bufio.NewReader(out).ReadString('\n')
	if err != nil || ready != "ready\n" {
		os.Exit(4)
	}
	_ = out.Close()
	fmt.Printf("%d %d\n", os.Getpid(), cmd.Process.Pid)
	time.Sleep(30 * time.Second)
}

func runPdeathParentHelper() {
	report := os.Getenv(helperReportEnv)
	type started struct {
		pid int
		cmd *exec.Cmd
		in  io.WriteCloser
		err error
	}
	ch := make(chan started, 1)
	// 在未锁线程（未调用 runtime.LockOSThread）的短命协程里启动子进程：
	// 协程返回后，Go 运行时将对应的 OS 线程归还线程池而不销毁，因此不应提前触发 Pdeathsig。
	go func() {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), helperEnv+"=pdeath-child", helperReportEnv+"="+report)
		HideWindow(cmd)
		in, err := cmd.StdinPipe()
		if err != nil {
			ch <- started{err: err}
			return
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			_ = in.Close()
			ch <- started{err: err}
			return
		}
		if err := cmd.Start(); err != nil {
			_ = in.Close()
			ch <- started{err: err}
			return
		}
		buf := make([]byte, 16)
		n, rerr := out.Read(buf)
		if rerr != nil || n == 0 {
			_ = in.Close()
			_ = KillProcess(cmd.Process)
			_ = cmd.Wait()
			ch <- started{err: fmt.Errorf("child ready read failed: n=%d err=%v", n, rerr)}
			return
		}
		ch <- started{pid: cmd.Process.Pid, cmd: cmd, in: in}
	}()

	res := <-ch
	if res.err != nil {
		fmt.Fprintln(os.Stderr, res.err)
		os.Exit(4)
	}
	// 触发调度与 GC，确保启动协程彻底结束。
	for range 4 {
		done := make(chan struct{})
		go func() { close(done) }()
		<-done
	}
	runtime.GC()

	fmt.Printf("%d\n", res.pid)
	time.Sleep(15 * time.Second)
	_ = res.in.Close()
	_ = KillProcess(res.cmd.Process)
	_ = res.cmd.Wait()
}

func runPdeathChildHelper() {
	report := os.Getenv(helperReportEnv)
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGTERM)

	_, _ = os.Stdout.WriteString("ready\n")
	select {
	case s := <-sigCh:
		if report != "" {
			_ = os.WriteFile(report, []byte(s.String()), 0o644)
		}
	case <-time.After(15 * time.Second):
	}
	os.Exit(0)
}

func TestJavaEnvForOS(t *testing.T) {
	const utf8 = "LC_ALL=C.UTF-8"
	for _, tc := range []struct {
		name string
		env  []string
		want []string
	}{
		{"空环境", nil, []string{utf8}},
		{"C", []string{"LANG=C"}, []string{"LANG=C", utf8}},
		{"中文", []string{"LANG=zh_CN.UTF-8"}, []string{"LANG=zh_CN.UTF-8"}},
		{"LC_ALL 优先", []string{"LC_ALL=C", "LANG=en_US.UTF-8"}, []string{"LANG=en_US.UTF-8", utf8}},
		{"已是 utf8", []string{"LC_ALL=en_US.utf8"}, []string{"LC_ALL=en_US.utf8"}},
		{"LC_CTYPE 优先", []string{"LANG=zh_CN.UTF-8", "LC_CTYPE=C"}, []string{"LANG=zh_CN.UTF-8", "LC_CTYPE=C", utf8}},
		{"跳过空值", []string{"LC_ALL=", "LC_CTYPE=C.uTf-8", "LANG=C"}, []string{"LC_ALL=", "LC_CTYPE=C.uTf-8", "LANG=C"}},
		{"全部为空", []string{"LC_ALL=", "LC_CTYPE=", "LANG="}, []string{"LC_CTYPE=", "LANG=", utf8}},
		{"不留重复项", []string{"LC_ALL=C", "A=B=C", "LC_ALL=POSIX"}, []string{"A=B=C", utf8}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := slices.Clone(tc.env)
			for _, goos := range []string{"linux", "windows", "darwin"} {
				want := before
				if goos == "linux" {
					want = tc.want
				}
				got := javaEnvForOS(goos, tc.env)
				if !slices.Equal(got, want) {
					t.Errorf("%s 子进程环境 = %q，期望 %q", goos, got, want)
				}
				if !slices.Equal(tc.env, before) {
					t.Fatalf("%s 改写了传入的环境", goos)
				}
			}
		})
	}
}

func TestJavaEnv(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	t.Setenv("JAVA_TOOL_OPTIONS", "test")
	got := JavaEnv()
	if runtime.GOOS == "linux" {
		if !slices.Contains(got, "LC_ALL=C.UTF-8") || slices.Contains(got, "LC_ALL=C") {
			t.Error("Linux 应替换原有的 LC_ALL=C")
		}
	} else if !slices.Equal(got, CleanEnv()) {
		t.Error("非 Linux 上 Java 子进程的环境应与 CleanEnv 逐项相同")
	}
	if slices.Contains(got, "JAVA_TOOL_OPTIONS=test") || os.Getenv("LC_ALL") != "C" {
		t.Error("应保留环境净化，且不改写父进程的区域设置")
	}
}

func TestKillProcessNil(t *testing.T) {
	if err := KillProcess(nil); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("KillProcess(nil) = %v, want os.ErrInvalid", err)
	}
}

func TestKillProcessLiveAndAfterWait(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), helperEnv+"=sleep")
	HideWindow(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close() })
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if err := KillProcess(cmd.Process); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("KillProcess 失败: %v", err)
	}
	_ = cmd.Wait()

	// Wait 之后进程已回收，不得再去信号（尤其是类 Unix 不能拿已复用 PID 发信号）。
	if err := KillProcess(cmd.Process); err == nil {
		t.Fatal("Wait 之后再次 KillProcess 应返回错误")
	}
}

func TestKillProcessAfterRelease(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), helperEnv+"=sleep")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		_ = in.Close()
		t.Fatal(err)
	}
	proc := cmd.Process
	// 先关管道让子进程自己退出，再 Release，防止遗留后台进程；
	// 类 Unix 上 Release 会把 Pid 置为 -1，KillProcess 绝不能对 -(-1)=1 发 SIGKILL。
	_ = in.Close()
	if err := proc.Release(); err != nil {
		t.Fatal(err)
	}
	if err := KillProcess(proc); err == nil {
		t.Fatal("Release 之后 KillProcess 应返回错误")
	}
}

func TestProcessRAMMB(t *testing.T) {
	if mb := ProcessRAMMB(os.Getpid()); mb <= 0 {
		t.Fatalf("ProcessRAMMB(self) = %d, want > 0", mb)
	}
	if mb := ProcessRAMMB(0); mb != 0 {
		t.Fatalf("ProcessRAMMB(0) = %d, want 0", mb)
	}
}
