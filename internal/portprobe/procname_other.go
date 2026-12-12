//go:build !windows && !darwin && !linux

package portprobe

// processName 非 Windows/macOS/Linux 平台默认不解析进程名。
func processName(int) string { return "" }
