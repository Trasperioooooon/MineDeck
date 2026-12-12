//go:build !windows

package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"testing"
	"time"
)

const (
	cmdHelperEnv    = "MINEDECK_CMD_TEST_HELPER"
	cmdHelperDirEnv = "MINEDECK_CMD_TEST_DIR"
)

func TestMain(m *testing.M) {
	switch os.Getenv(cmdHelperEnv) {
	case "flock-hold":
		runFlockHoldHelper()
	case "flock-hold-with-child":
		runFlockHoldWithChildHelper()
	case "flock-try":
		runFlockTryHelper()
	case "sleep-independent":
		// 仅回显就绪后独立休眠，不读 os.Stdin，避免父进程被强杀后管道写端关闭触发 EOF 自行退出。
		_, _ = os.Stdout.WriteString("ready\n")
		time.Sleep(30 * time.Second)
		os.Exit(0)
	case "sig-wait":
		runSigWaitHelper()
	case "mcp-bridge":
		main()
	}
	os.Exit(m.Run())
}

func runFlockHoldHelper() {
	dir := os.Getenv(cmdHelperDirEnv)
	rel, ok := ensureSingleInstance(dir, true)
	if !ok {
		os.Exit(2)
	}
	defer rel()
	fmt.Println("locked")
	_, _ = io.ReadAll(os.Stdin)
}

func runFlockHoldWithChildHelper() {
	dir := os.Getenv(cmdHelperDirEnv)
	rel, ok := ensureSingleInstance(dir, true)
	if !ok {
		os.Exit(2)
	}
	defer rel()

	child := exec.Command(os.Args[0])
	child.Env = append(os.Environ(), cmdHelperEnv+"=sleep-independent")
	out, err := child.StdoutPipe()
	if err != nil {
		os.Exit(3)
	}
	if err := child.Start(); err != nil {
		os.Exit(4)
	}
	defer func() {
		_ = child.Process.Kill()
		_ = child.Wait()
	}()
	ready, err := bufio.NewReader(out).ReadString('\n')
	if err != nil || ready != "ready\n" {
		os.Exit(5)
	}
	_ = out.Close()

	fmt.Printf("locked %d\n", child.Process.Pid)
	_, _ = io.ReadAll(os.Stdin)
}

func runFlockTryHelper() {
	dir := os.Getenv(cmdHelperDirEnv)
	rel, ok := ensureSingleInstance(dir, true)
	if !ok {
		os.Exit(1)
	}
	rel()
	os.Exit(0)
}

func runSigWaitHelper() {
	sig := make(chan os.Signal, 2)
	ignored := signal.Ignored(syscall.SIGHUP)
	notifyShutdownSignals(sig)
	fmt.Println("ready")
	select {
	case s := <-sig:
		// 两个信号可能紧挨着到，即使先读到 SIGTERM，也要确认没有撤销继承来的忽略。
		if ignored && !signal.Ignored(syscall.SIGHUP) {
			fmt.Println("SIGHUP 不再被忽略")
			os.Exit(2)
		}
		fmt.Printf("got:%s\n", s.String())
		os.Exit(0)
	case <-time.After(5 * time.Second):
		fmt.Println("timeout")
		os.Exit(2)
	}
}
