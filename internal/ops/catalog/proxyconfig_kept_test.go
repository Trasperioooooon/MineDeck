package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
)

// 放备份的 .minedeck/config-backups 被换成指到服务器文件夹外面的目录联接时，清理旧 .kept~ 一份都不删。
// 平时 instance.config.write 的 plan 已经先拦下（realInside），这里直接调 keepBeforeUndo，看清理自己那一道。
func TestKeptCleanupSkipsBackupDirOutsideInstance(t *testing.T) {
	_, dirs := newProxyCatalog(t)
	velInst := &inst.Instance{Settings: inst.Settings{Name: "大厅", Core: mcsrc.CoreVelocity}, Dir: dirs["大厅"]}
	outside := t.TempDir()
	const n = 25
	for k := 1; k <= n; k++ {
		name := fmt.Sprintf("velocity.toml.kept~20261215-090000.%03d", k)
		if err := os.WriteFile(filepath.Join(outside, name), []byte("outside"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(velInst.Dir, ".minedeck"), 0o755); err != nil {
		t.Fatal(err)
	}
	junction(t, backupDir(velInst), outside)

	oldNow := configBackupNow
	t.Cleanup(func() { configBackupNow = oldNow })
	configBackupNow = func() time.Time { return time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC) }
	if _, err := keepBeforeUndo(velInst, "velocity.toml", []byte("now\n")); err != nil {
		t.Fatal(err)
	}
	for k := 1; k <= n; k++ {
		p := filepath.Join(outside, fmt.Sprintf("velocity.toml.kept~20261215-090000.%03d", k))
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("备份文件夹指到外面时不该删外面的文件：%s（%v）", filepath.Base(p), err)
		}
	}
}
