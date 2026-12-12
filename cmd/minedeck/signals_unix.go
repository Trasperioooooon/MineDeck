//go:build !windows

package main

import (
	"os"
	"os/signal"
	"syscall"
)

// notifyShutdownSignals 让 SIGINT、SIGTERM 和通常的终端断开都走完整的关服流程。
func notifyShutdownSignals(sig chan<- os.Signal) {
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	// nohup 启动时继承了对 SIGHUP 的忽略，订阅它会撤销这项设置。
	if !signal.Ignored(syscall.SIGHUP) {
		signals = append(signals, syscall.SIGHUP)
	}
	signal.Notify(sig, signals...)
}
