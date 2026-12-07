//go:build !windows

package main

import (
	"os"
	"os/signal"
	"syscall"
)

// notifyShutdownSignals 在类 Unix 上监听 SIGINT、SIGTERM 与 SIGHUP，
// 让 systemd stop、kill 和终端断开都走完整的关隧道与 30 秒存盘关服流程。
func notifyShutdownSignals(sig chan<- os.Signal) {
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
}
