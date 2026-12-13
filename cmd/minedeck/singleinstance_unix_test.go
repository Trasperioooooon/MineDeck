//go:build !windows

package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestLockPermissionHint(t *testing.T) {
	for _, err := range []error{syscall.EACCES, &os.PathError{Op: "flock", Path: singleInstanceLockFile, Err: syscall.EPERM}} {
		got := lockPermissionHint(err)
		if !strings.Contains(got, "root") || !strings.Contains(got, "检查属主") {
			t.Errorf("%v 的提示缺少属主说明：%q", err, got)
		}
	}
	if got := lockPermissionHint(syscall.ELOOP); got != "" {
		t.Errorf("非权限错误不应提示检查属主：%q", got)
	}
}

func TestSingleInstanceFlockSameDirAndDifferentDir(t *testing.T) {
	oldStderr := singleInstanceStderr
	var errBuf bytes.Buffer
	singleInstanceStderr = &errBuf
	t.Cleanup(func() { singleInstanceStderr = oldStderr })

	dirA := filepath.Join(t.TempDir(), "data-a")
	dirB := filepath.Join(t.TempDir(), "data-b")

	relA1, ok := ensureSingleInstance(dirA, true)
	if !ok {
		t.Fatalf("首个实例加锁失败: %s", errBuf.String())
	}
	t.Cleanup(relA1)

	lockFile := filepath.Join(dirA, singleInstanceLockFile)
	if _, err := os.Stat(lockFile); err != nil {
		t.Fatalf("锁文件应落在数据目录内（%s）: %v", lockFile, err)
	}

	// 同数据目录第二份应被拦下并写中文提示。
	relA2, ok := ensureSingleInstance(dirA, true)
	if ok {
		relA2()
		t.Fatal("同数据目录第二份不应加锁成功")
	}
	if !strings.Contains(errBuf.String(), alreadyRunningMsg) {
		t.Fatalf("第二份标准错误提示不对：%q", errBuf.String())
	}

	// 不同数据目录可同时运行。
	errBuf.Reset()
	relB, ok := ensureSingleInstance(dirB, true)
	if !ok {
		t.Fatalf("不同数据目录应可同时加锁: %s", errBuf.String())
	}
	relB()

	// 释放后（含重复调用幂等）同数据目录可再次加锁。
	relA1()
	relA1()
	errBuf.Reset()
	relA3, ok := ensureSingleInstance(dirA, true)
	if !ok {
		t.Fatalf("释放锁后同数据目录应可重新加锁: %s", errBuf.String())
	}
	relA3()
}

func TestSingleInstanceFlockCrossProcessAndCloexec(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dirA := filepath.Join(t.TempDir(), "cross-proc")

	// 1. 子进程 1 占住数据目录锁，同时派生一个孙子进程，用来验证 O_CLOEXEC 不会把锁句柄遗传给孙进程。
	p1 := exec.Command(exe)
	p1.Env = append(os.Environ(), cmdHelperEnv+"=flock-hold-with-child", cmdHelperDirEnv+"="+dirA)
	in1, err := p1.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out1, err := p1.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := p1.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = in1.Close()
		_ = p1.Process.Kill()
		_ = p1.Wait()
	})

	line, err := bufio.NewReader(out1).ReadString('\n')
	if err != nil {
		t.Fatalf("等待子进程 1 加锁失败: %v", err)
	}
	var childPID int
	if _, err := fmt.Sscanf(line, "locked %d", &childPID); err != nil || childPID <= 0 {
		t.Fatalf("解析子进程 1 输出失败 %q: %v", line, err)
	}
	t.Cleanup(func() { _ = syscall.Kill(childPID, syscall.SIGKILL) })

	// 2. 子进程 2 尝试同数据目录启动，必须失败且标准错误含中文提示。
	p2 := exec.Command(exe)
	p2.Env = append(os.Environ(), cmdHelperEnv+"=flock-try", cmdHelperDirEnv+"="+dirA)
	var p2Err bytes.Buffer
	p2.Stderr = &p2Err
	if err := p2.Run(); err == nil {
		t.Fatalf("子进程 1 持锁期间，同目录子进程 2 不应启动成功")
	}
	if !strings.Contains(p2Err.String(), alreadyRunningMsg) {
		t.Fatalf("子进程 2 被拦提示不对：%q", p2Err.String())
	}

	// 3. 强杀子进程 1（即使子进程 1 派生出的孙进程仍活着），因设了 O_CLOEXEC，锁应立刻释放、子进程 3 可立即拿到。
	if err := p1.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = p1.Wait()
	if err := syscall.Kill(childPID, 0); err != nil {
		t.Fatalf("测试前提失效，孙进程 %d 应仍存活以检验 O_CLOEXEC: %v", childPID, err)
	}

	var p3Err bytes.Buffer
	p3 := exec.Command(exe)
	p3.Env = append(os.Environ(), cmdHelperEnv+"=flock-try", cmdHelperDirEnv+"="+dirA)
	p3.Stderr = &p3Err
	if err := p3.Run(); err != nil {
		t.Fatalf("子进程 1 退出后（孙进程仍在），O_CLOEXEC 应保证新进程立刻拿到锁: %v (%s)", err, p3Err.String())
	}
	if err := syscall.Kill(childPID, 0); err != nil {
		t.Fatalf("子进程 3 拿锁成功后孙进程 %d 已提前退出，未能确认孙进程全程存活: %v", childPID, err)
	}
}

func TestSingleInstanceFlockRejectsInvalidTargets(t *testing.T) {
	oldStderr := singleInstanceStderr
	var errBuf bytes.Buffer
	singleInstanceStderr = &errBuf
	t.Cleanup(func() { singleInstanceStderr = oldStderr })

	// 锁文件位置是符号链接：O_NOFOLLOW 应拒绝。
	dirSym := t.TempDir()
	realTarget := filepath.Join(t.TempDir(), "target")
	_ = os.WriteFile(realTarget, nil, 0o644)
	if err := os.Symlink(realTarget, filepath.Join(dirSym, singleInstanceLockFile)); err != nil {
		t.Fatal(err)
	}
	if rel, ok := ensureSingleInstance(dirSym, true); ok {
		rel()
		t.Fatal("锁文件为符号链接时不应放行")
	}

	// 数据目录位置是个普通文件：应拒绝。
	filePath := filepath.Join(t.TempDir(), "not-dir")
	_ = os.WriteFile(filePath, []byte("x"), 0o644)
	if rel, ok := ensureSingleInstance(filePath, true); ok {
		rel()
		t.Fatal("数据目录为普通文件时不应放行")
	}

	// 若尚未存在嵌套数据目录，应能自动建目录并持锁，待测完无残余超时进程。
	nested := filepath.Join(t.TempDir(), "nested", "data")
	rel, ok := ensureSingleInstance(nested, true)
	if !ok {
		t.Fatalf("自动创建嵌套数据目录并加锁失败: %s", errBuf.String())
	}
	time.Sleep(10 * time.Millisecond)
	rel()
}
