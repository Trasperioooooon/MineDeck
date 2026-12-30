package inst

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// 用同卷上的独立目录判断，系统列出的名字能不能删掉刚写入的文件。
// 部分 exFAT 卷能按列出的名字读文件，但按这个名字删除会报文件不存在。
func TestRestoreExistingWorldNames(t *testing.T) {
	for _, name := range []string{"\u1fb4", "café.dat", "cafe\u0301.dat", "が", "가", "地图"} {
		t.Run(name, func(t *testing.T) {
			m, dir := tempInstance(t)
			probe := filepath.Join(dir, "probe")
			writeTree(t, probe, map[string]string{name: "probe"})
			defer os.Remove(filepath.Join(probe, name))
			probeErr := os.RemoveAll(probe)
			if probeErr != nil && !errors.Is(probeErr, syscall.ENOTEMPTY) {
				t.Fatal(probeErr)
			}
			old := filepath.Join(dir, "world_nether", "data", name)
			writeTree(t, filepath.Dir(old), map[string]string{name: "previous"})
			defer os.Remove(old)
			file := putBackup(t, map[string]string{"world/level.dat": "saved"})
			err := m.RestoreBackup("s", file)
			if probeErr == nil {
				if err != nil || readLevel(t, dir) != "saved" {
					t.Fatalf("可按目录项删除的名称应正常还原：%v", err)
				}
				return
			}
			if !errors.Is(err, ErrRealPath) || len(backupFiles(t, m)) != 1 || readLevel(t, dir) != "current" || mustRead(t, old) != "previous" {
				t.Fatalf("应在自动备份和清理主世界之前中止：%v", err)
			}
		})
	}
}
