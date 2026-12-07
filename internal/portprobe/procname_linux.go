//go:build linux

package portprobe

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// processName 取 Linux 进程的程序名（如 java）；查不到返回空串。
// 先读 /proc/<pid>/exe 拿完整程序路径的基名（不受 comm 15 字节截断限制，也能匹配长名字的可执行文件），
// 读不到（内核线程或其他用户进程无权限读 exe）时退回读 /proc/<pid>/comm。
func processName(pid int) string {
	return linuxProcessName("/proc", pid)
}

func linuxProcessName(procRoot string, pid int) string {
	if pid <= 0 {
		return ""
	}
	pidDir := filepath.Join(procRoot, strconv.Itoa(pid))
	if exe, err := os.Readlink(filepath.Join(pidDir, "exe")); err == nil {
		exe = strings.TrimSuffix(exe, " (deleted)")
		if exe != "" {
			return BaseExe(exe)
		}
	}
	if b, err := os.ReadFile(filepath.Join(pidDir, "comm")); err == nil {
		if name := strings.TrimSpace(string(b)); name != "" {
			return name
		}
	}
	return ""
}
