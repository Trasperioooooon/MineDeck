//go:build darwin

package procutil

import (
	"os/exec"
	"path/filepath"
	"syscall"
)

// setChildAttrs macOS 无 PR_SET_PDEATHSIG，仅依赖 HideWindow 设置的 Setpgid: true。
func setChildAttrs(*syscall.SysProcAttr) {}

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
