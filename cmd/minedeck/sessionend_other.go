//go:build !windows && !darwin

package main

// startSessionEndGuard 只有 Windows 用得上：类 Unix 上关机和注销发的是信号，由 signals_unix.go 接，走正常退出。
func startSessionEndGuard(_ func() int, _, _ func()) {}
