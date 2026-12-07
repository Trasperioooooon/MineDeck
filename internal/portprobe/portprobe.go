// Package portprobe 读取本机正在监听或绑定的 TCP / UDP 端口以及对应进程名，供实例启动检查与端口排查操作共用。
package portprobe

import (
	"path/filepath"
	"strings"
)

// BaseExe 取路径里的程序名（兼容 Windows 反斜杠和 Unix 正斜杠）。
func BaseExe(p string) string {
	return filepath.Base(strings.ReplaceAll(p, `\`, "/"))
}

// ProcessName 进程的程序名（如 java / java.exe）；无效进程编号（<= 0）或查不到返回空串。
func ProcessName(pid int) string {
	if pid <= 0 {
		return ""
	}
	return processName(pid)
}

// PortOwners 查哪些进程在监听或绑定这个端口（TCP 只看监听的，UDP 看绑定的），IPv4 和 IPv6 都查。查不到返回空。
func PortOwners(port int, udp bool) []int {
	if port <= 0 || port > 65535 {
		return nil
	}
	seen := map[int]bool{}
	var out []int
	portTableFor(port, udp, func(p, pid int) {
		if p == port && pid > 0 && !seen[pid] {
			seen[pid] = true
			out = append(out, pid)
		}
	})
	return out
}

// TCPListeners 这台电脑上正在监听的 TCP 端口，端口 → 第一个查到的进程编号（IPv4 和 IPv6 都算）。
// 只读一次系统的监听表，不试绑端口，避免触发系统防火墙放行询问。查不了时返回空表。
// 在 Linux 上即使无权限读取其他用户进程的 /proc/<pid>/fd，也能从 /proc/net/tcp* 识别到被占端口（对应 PID 记为 0）。
func TCPListeners() map[int]int {
	out := map[int]int{}
	portTableFor(0, false, func(p, pid int) {
		if cur, ok := out[p]; !ok || (cur == 0 && pid > 0) {
			out[p] = pid
		}
	})
	return out
}
