//go:build !windows && !darwin && !linux

package portprobe

// ProcessName 非 Windows/macOS/Linux 平台默认不解析进程名。
func ProcessName(int) string { return "" }
