//go:build !windows

package procutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// ---------- 子进程托管（Mac / 其他类 Unix） ----------
//
// Windows 上 InitJob 把 Java、frpc 放进一个 Job Object，MineDeck 被强行结束时系统连带结束它们。
// macOS 没有对应的机制（没有 Linux 的 PR_SET_PDEATHSIG）：MineDeck 正常退出时照常先停服务器和隧道
// （main 里的 ShutdownAll），被强退、崩溃时子进程会留下来。要补的话得另起一个看门进程或用 kqueue 盯父进程，
// 是 Mac 版后面阶段的事。这里两个函数什么都不做。

func InitJob() {}

func AssignToJob(*os.Process) {}

// HideWindow 类 Unix 上没有控制台窗口要藏。子进程放进自己的进程组：在终端里按 Ctrl-C 结束 MineDeck 时，
// 终端发的 SIGINT 不会同时打到 Java 上，关服仍由 MineDeck 按顺序发 stop（和 Windows 上的行为一致）。
func HideWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// OpenFolder 在访达（Finder）里打开一个文件夹。open 把请求交给系统就退出，这里另起一个 goroutine 等它退出：
// 不等的话每点一次就留下一个僵尸进程，一直到 MineDeck 退出（Gemini 4 Argon 复审 PR #32）。
func OpenFolder(dir string) error {
	cmd := exec.Command("open", filepath.Clean(dir))
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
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
