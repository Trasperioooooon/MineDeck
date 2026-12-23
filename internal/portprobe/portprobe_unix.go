//go:build !windows && !linux

package portprobe

// portTable 用系统自带的 lsof 列出的 TCP 监听（udp 为真时是 UDP 绑定），逐行交给 fn(端口, 进程编号)。
// lsof 只看得到当前用户的进程；查不到（没有 lsof 或无权限）时不报错、由调用方退回试绑判断。
func portTable(udp bool, fn func(port, pid int)) {
	runLsof("/usr/sbin/lsof", udp, 0, fn)
}
