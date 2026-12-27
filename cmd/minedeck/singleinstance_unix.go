//go:build !windows

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/unix"
)

const (
	singleInstanceLockFile = ".minedeck.lock"
	alreadyRunningMsg      = "这个数据目录里的 MineDeck 已经开着了（后台服务或另一个进程正在运行），请勿重复启动。"
)

var singleInstanceStderr = io.Writer(os.Stderr)
var singleInstanceAlert = macFatal // 无窗口的平台保留标准错误输出

func lockPermissionHint(err error) string {
	if errors.Is(err, os.ErrPermission) {
		return "。数据目录或其中的文件可能属于其他用户（例如曾以 root 身份运行过 MineDeck），请检查属主。"
	}
	return ""
}

// ensureSingleInstance 在数据目录 dir 内对锁文件使用非阻塞独占 flock，保证同一数据目录同时只开一份 MineDeck。
func ensureSingleInstance(dir string, quiet bool) (release func(), ok bool) {
	rel, acquired, err := acquireSingleInstance(dir)
	if err != nil {
		_, _ = fmt.Fprintf(singleInstanceStderr, "无法在数据目录（%s）加单实例锁，已停止启动：%v%s\n", dir, err, lockPermissionHint(err))
		return nil, false
	}
	if !acquired {
		_, _ = fmt.Fprintln(singleInstanceStderr, alreadyRunningMsg)
		// -nogui 和登录时静默启动不能等待用户关闭弹窗。
		if !quiet {
			singleInstanceAlert(alreadyRunningMsg)
		}
		return nil, false
	}
	return rel, true
}

func acquireSingleInstance(dir string) (func(), bool, error) {
	if dir == "" {
		return nil, false, errors.New("数据目录为空")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, false, err
	}
	lockPath := filepath.Join(dir, singleInstanceLockFile)
	fd, err := openLockFD(lockPath)
	if err != nil {
		// 若由服务用户以 0644 建了锁文件而另一用户手误重跑，只读探测一次是否正被持有锁，
		// 持有时仍明确提示「已经开着了」而不是只报权限不足。
		if errors.Is(err, os.ErrPermission) || err == unix.EACCES || err == unix.EPERM {
			if lockedByOther(lockPath) {
				return nil, false, nil
			}
		}
		return nil, false, err
	}
	acquired, err := flockExNB(fd)
	if err != nil || !acquired {
		_ = unix.Close(fd)
		return nil, false, err
	}
	// 保持锁文件节点直到进程退出（不删除锁文件），避免经典 flock unlink 竞态导致两份进程各自锁在不同 inode 上。
	f := os.NewFile(uintptr(fd), lockPath)
	var once sync.Once
	rel := func() {
		once.Do(func() {
			_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
			_ = f.Close()
		})
	}
	return rel, true, nil
}

func openLockFD(lockPath string) (int, error) {
	for {
		fd, err := unix.Open(lockPath, unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0o644)
		if err == unix.EINTR {
			continue
		}
		if err == unix.ELOOP {
			return -1, fmt.Errorf("锁文件不能是符号链接: %s", lockPath)
		}
		return fd, err
	}
}

func lockedByOther(lockPath string) bool {
	var fd int
	var err error
	for {
		fd, err = unix.Open(lockPath, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if err != unix.EINTR {
			break
		}
	}
	if err != nil {
		return false
	}
	defer func() { _ = unix.Close(fd) }()
	acquired, ferr := flockExNB(fd)
	if ferr == nil && acquired {
		_ = unix.Flock(fd, unix.LOCK_UN)
		return false
	}
	return ferr == nil && !acquired
}

func flockExNB(fd int) (bool, error) {
	for {
		err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return true, nil
		}
		if err == unix.EINTR {
			continue
		}
		if err == unix.EWOULDBLOCK || err == unix.EAGAIN {
			return false, nil
		}
		return false, err
	}
}
