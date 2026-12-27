//go:build darwin

package procutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"minedeck/internal/macpath"
)

// setChildAttrs macOS 无 PR_SET_PDEATHSIG，仅依赖 HideWindow 设置的 Setpgid: true。
func setChildAttrs(*syscall.SysProcAttr) {}

// OpenFolder 在访达（Finder）里打开一个文件夹。open 把请求交给系统就退出，这里另起一个 goroutine 等它退出：
// 不等的话每点一次就留下一个僵尸进程，一直到 MineDeck 退出（Gemini 4 Argon 复审 PR #32）。
func OpenFolder(dir string) error {
	cmd := finderCommand(dir)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func finderCommand(dir string) *exec.Cmd {
	dir = filepath.Clean(dir)
	if !strings.EqualFold(filepath.Ext(dir), ".app") && !strings.EqualFold(filepath.Ext(macpath.RealPath(dir)), ".app") {
		return exec.Command("/usr/bin/open", dir)
	}
	// open 会尝试启动应用包。让访达定位包内的一项即可看到内容，空包则定位包本身。
	if f, err := os.Open(dir); err == nil {
		defer f.Close()
		if names, _ := f.Readdirnames(1); len(names) != 0 {
			dir = filepath.Join(dir, names[0])
		}
	}
	return exec.Command("/usr/bin/open", "-R", dir)
}
