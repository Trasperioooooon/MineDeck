package inst

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"minedeck/internal/app"
)

// app.Init 会重设整个进程的数据目录及配置，单独用测试子进程重演两次启动。
func TestKeepAllBackupsWhenConfigUnreadable(t *testing.T) {
	const env = "MINEDECK_TEST_BACKUP_CONFIG"
	if os.Getenv(env) == "" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(exe, "-test.run=^TestKeepAllBackupsWhenConfigUnreadable$")
		cmd.Dir = t.TempDir()
		cmd.Env = append(os.Environ(), env+"=1")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		return
	}
	m, dir := tempInstance(t)
	tickingBackupClock(t)
	app.SetDataDir(app.Base)
	if err := os.WriteFile(app.ConfigFile(), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := app.Init(); err != nil {
		t.Fatal(err)
	}
	// 首次引导或保存其他设置可能会重写配置。直到下次成功读取前仍然不应清理。
	setConfig(t, func(c *app.Config) { c.BackupKeep = 1; c.ScheduledBackupKeep = 1 })
	for _, file := range []string{"20200101-000000.zip", "20200102-000000-定时.zip"} {
		zipWorld(t, dir, "old", filepath.Join(backupDirOf("s"), file))
	}
	if _, err := m.CreateBackup("s", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := m.createScheduledBackup("s"); err != nil {
		t.Fatal(err)
	}
	if got := backupFiles(t, m); len(got) != 4 {
		t.Fatalf("原手动和定时备份都应保留：%v", got)
	}
	if err := app.Init(); err != nil {
		t.Fatal(err)
	}
	m.pruneBackups("s")
	if got := backupFiles(t, m); len(got) != 2 {
		t.Fatalf("成功读取配置后应恢复清理：%v", got)
	}
}
