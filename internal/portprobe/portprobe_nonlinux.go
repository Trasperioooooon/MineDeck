//go:build !linux

package portprobe

func portTableFor(_ int, udp bool, fn func(port, pid int)) {
	portTable(udp, fn)
}
