//go:build !windows

package procutil

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// ---------- 子进程托管（Linux / macOS） ----------
//
// Windows 上 InitJob 把 Java、frpc 放进一个 Job Object，MineDeck 被强行结束时系统连带结束它们。
// Linux 下靠 HideWindow 设置 Pdeathsig: syscall.SIGTERM（见 procutil_linux.go），MineDeck 被 kill -9 或崩溃时
// 内核会向直接子进程发送停止信号；macOS 没有对应的内核机制。这里两个全局 Job 函数在类 Unix 上为空实现。

func InitJob() {}

func AssignToJob(*os.Process) {}

// HideWindow 类 Unix 上没有控制台窗口要藏。子进程放进自己的进程组：在终端里按 Ctrl-C 结束 MineDeck 时，
// 终端发的 SIGINT 不会同时打到 Java 上，关服仍由 MineDeck 按顺序发 stop（和 Windows 上的行为一致）；
// Linux 下同时设置 Pdeathsig（见 setChildAttrs）。
func HideWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	setChildAttrs(cmd.SysProcAttr)
}

// KillProcess 强杀子进程及其整个进程组。
// HideWindow 为子进程设置了 Setpgid: true（pgid == pid），先向 -p.Pid 发 SIGKILL 连同子孙进程一并结束；
// 若目标未单独成组或进程组已不存在（返回 ESRCH），再退回 p.Kill()。
func KillProcess(p *os.Process) error {
	if p == nil {
		return os.ErrInvalid
	}
	if p.Pid <= 0 {
		return p.Kill()
	}
	// 先确认该 Process 句柄尚未被 Wait/Release（避免回收后 PID 复用时误杀同名进程组；
	// 尚未 Wait 的僵尸进程此处仍返回 nil，可继续清理同组子孙进程）。
	if err := p.Signal(syscall.Signal(0)); err != nil {
		return err
	}
	err := killProcessGroup(p.Pid)
	if errors.Is(err, syscall.ESRCH) {
		return p.Kill()
	}
	return err
}

func killProcessGroup(pid int) error {
	for {
		err := syscall.Kill(-pid, syscall.SIGKILL)
		if err != syscall.EINTR {
			return err
		}
	}
}

// ProcessRAMMB 返回指定进程的物理常驻内存大小（MB）；进程不存在或查询失败时返回 0。
func ProcessRAMMB(pid int) int {
	if pid <= 0 {
		return 0
	}
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0
	}
	kb, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || kb <= 0 {
		return 0
	}
	return kb / 1024
}
