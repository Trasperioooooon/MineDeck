//go:build !windows

package portprobe

// ParentPID 只有 Windows 上需要：别的系统上 PATH 里的 java 是符号链接，进程编号不变。
func ParentPID(int) int { return 0 }
