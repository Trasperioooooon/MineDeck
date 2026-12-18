//go:build linux

package procutil

import (
	"errors"
	"syscall"
)

// setChildAttrs 在 Linux 下为子进程设置 Pdeathsig: syscall.SIGTERM：
// 当创建子进程的线程退出（包括 MineDeck 崩溃或被 kill -9 强杀）时，内核向子进程发停止信号，防 java/frpc 成孤儿占着端口。
//
// 对 Go 标准库（Go 1.27 syscall/exec_linux.go 与 runtime/proc.go）的核实结论：
// os/exec 与 syscall.forkAndExecInChild1 不会在设置 Pdeathsig 时自动绑定 OS 线程（见 syscall/exec_linux.go 对 issue #27505 的说明）。
// 在 Go 调度器中，未调用 runtime.LockOSThread 的普通 goroutine 运行在共享 M 池上，goroutine 结束不会销毁该 M，
// 因此子进程不会在启动协程返回后被误杀；只有 goroutine 锁定线程且未 UnlockOSThread 就退出时，runtime/proc.go (gdestroy/mexit)
// 才会销毁 OS 线程并提前触发 Pdeathsig。本仓库启动 java/frpc 的路径均运行在未锁线程的普通 goroutine 上。
func setChildAttrs(attr *syscall.SysProcAttr) {
	attr.Pdeathsig = syscall.SIGTERM
}

var errOpenFolderUnsupported = errors.New("Linux 无界面服务不支持在桌面打开文件夹")

// OpenFolder 在 Linux 无界面服务环境下直接返回明确错误，不调用桌面打开命令。
func OpenFolder(string) error {
	return errOpenFolderUnsupported
}
