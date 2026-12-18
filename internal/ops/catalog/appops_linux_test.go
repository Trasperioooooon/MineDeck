//go:build linux

package catalog

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/errhint"
	"minedeck/internal/errhint/hintcheck"
	"minedeck/internal/ops"
)

func TestAppConfigSetEROFSAppendsSandboxCommand(t *testing.T) {
	oldBase, oldServers, oldBackups := app.Base, app.ServersDir, app.BackupsDir
	oldMkdir := mkdirConfigDir
	t.Cleanup(func() {
		app.Base, app.ServersDir, app.BackupsDir = oldBase, oldServers, oldBackups
		mkdirConfigDir = oldMkdir
	})
	app.Base = t.TempDir()
	app.ServersDir = filepath.Join(app.Base, "servers")
	app.BackupsDir = filepath.Join(app.Base, "backups")

	mkdirConfigDir = func(path string, _ os.FileMode) error {
		return &os.PathError{Op: "mkdir", Path: path, Err: syscall.EROFS}
	}

	reg := New(Env{Port: 27333})
	caller := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	for _, field := range []string{"serversDir", "backupsDir"} {
		_, err := reg.Do(context.Background(), caller, "app.config.set", ops.ArgsOf(map[string]any{field: "/mnt/data/mc"}))
		if err == nil {
			t.Fatalf("%s 遇 EROFS 应返回错误", field)
		}
		if !strings.Contains(err.Error(), "sudo systemctl edit minedeck") || !strings.Contains(err.Error(), "ReadWritePaths=/你的目录") {
			t.Fatalf("%s 错误原文应包含完整 ReadWritePaths 可复制命令，实际：%v", field, err)
		}
		hint := errhint.FromError(err)
		if !strings.Contains(hint, "ReadWritePaths") {
			t.Fatalf("%s errhint.FromError 应返回 ReadWritePaths 提示，实际：%q", field, hint)
		}
		if herr := hintcheck.CheckUIHint(hint); herr != nil {
			t.Fatalf("%s hint 未通过界面过滤校验: %v", field, herr)
		}
	}
}
