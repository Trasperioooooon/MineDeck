//go:build windows

package main

import (
	"os"
	"os/signal"
)

// notifyShutdownSignals 在 Windows 上只监听控制台中断（os.Interrupt），
// 绝不监听 SIGTERM，避免 Go 运行时把系统注销/关机事件转成 SIGTERM 时被误当成普通退出。
// 注销和关机由 sessionend_windows.go 接窗口消息处理。
func notifyShutdownSignals(sig chan<- os.Signal) {
	signal.Notify(sig, os.Interrupt)
}
