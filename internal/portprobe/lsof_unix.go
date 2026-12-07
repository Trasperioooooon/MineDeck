//go:build !windows

package portprobe

import (
	"bufio"
	"bytes"
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// runLsof 运行指定的 lsof 命令列出 TCP 监听（udp 为真时是 UDP 绑定），解析后逐条交给 fn(端口, 进程编号)。
// targetPort > 0 时仅查询该端口；为 0 时列出全部端口。
func runLsof(bin string, udp bool, targetPort int, fn func(port, pid int)) {
	proto := "-iTCP"
	if udp {
		proto = "-iUDP"
	}
	if targetPort > 0 {
		proto += ":" + strconv.Itoa(targetPort)
	}
	args := []string{"-nP", proto, "-sTCP:LISTEN", "-Fpn"}
	if udp {
		args = []string{"-nP", proto, "-Fpn"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, args...).Output()
	if err != nil && len(out) == 0 { // 一个都没有时 lsof 的退出码也是 1
		return
	}
	parseLsof(out, fn)
}

func parseLsof(out []byte, fn func(port, pid int)) {
	pid := 0
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "p"):
			pid, _ = strconv.Atoi(line[1:])
		case strings.HasPrefix(line, "n") && pid > 0:
			addr := line[1:]
			if k := strings.Index(addr, "->"); k >= 0 { // UDP 已连接的套接字带着对端地址
				addr = addr[:k]
			}
			if i := strings.LastIndexByte(addr, ':'); i >= 0 {
				if p, err := strconv.Atoi(addr[i+1:]); err == nil && p > 0 && p <= 65535 {
					fn(p, pid)
				}
			}
		}
	}
}
