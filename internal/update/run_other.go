//go:build !windows && !linux

package update

import "minedeck/internal/app"

// startSwap 换程序：Windows 使用 update.bat（run_windows.go），Linux 原地原子替换（run_linux.go），其余平台在入口处拦截。
func startSwap(string, string, string, int) error { return errNoSelfUpdate }

// ExitCode 非 Linux 平台始终返回 0。
func ExitCode() int { return 0 }

func resetPlatformState() {}

func linuxUpdateDir() string { return app.Base }

func applyLinuxArchive(string) error { return errNoSelfUpdate }
