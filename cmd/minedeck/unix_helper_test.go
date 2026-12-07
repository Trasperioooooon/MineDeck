//go:build !windows

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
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
	case "sleep":
		_, _ = io.ReadAll(os.Stdin)
		os.Exit(0)
	case "sig-wait":
		runSigWaitHelper()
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
	child.Env = append(os.Environ(), cmdHelperEnv+"=sleep")
	in, err := child.StdinPipe()
	if err != nil {
		os.Exit(3)
	}
	if err := child.Start(); err != nil {
		os.Exit(4)
	}
	defer func() {
		_ = in.Close()
		_ = child.Process.Kill()
		_ = child.Wait()
	}()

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
	notifyShutdownSignals(sig)
	fmt.Println("ready")
	select {
	case s := <-sig:
		fmt.Printf("got:%s\n", s.String())
		os.Exit(0)
	case <-time.After(5 * time.Second):
		fmt.Println("timeout")
		os.Exit(2)
	}
}
