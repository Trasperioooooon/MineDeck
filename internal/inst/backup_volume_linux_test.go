package inst

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestLinuxRestoreVolumes(t *testing.T) {
	dir := t.TempDir()
	colon := canSaveColonName(t, dir)
	for _, kind := range []uint32{unix.MSDOS_SUPER_MAGIC, unix.EXFAT_SUPER_MAGIC, unix.EXT4_SUPER_MAGIC, unix.FUSE_SUPER_MAGIC} {
		names, err := linuxRestoreNames(dir, kind)
		if err != nil {
			t.Fatal(err)
		}
		fat := kind == unix.MSDOS_SUPER_MAGIC || kind == unix.EXFAT_SUPER_MAGIC || (kind == unix.FUSE_SUPER_MAGIC && !colon)
		if (names.checkName("world/12:34.json") != nil) != fat {
			t.Fatalf("文件系统类型 %x 的冒号规则错误", kind)
		}
		if !fat {
			_, err := planWorldRestore(packFiles(t, map[string]string{"world/level.dat": "one", "world/Map": "two", "world/map": "three", "world/é": "four", "world/e\u0301": "five", "world/12:34.json": "six"}), "world", names)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := linuxRestoreNames(filepath.Join(dir, "absent"), unix.FUSE_SUPER_MAGIC); !os.IsNotExist(err) {
		t.Fatalf("不能把目录本身不存在当作冒号限制：%v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
		t.Fatalf("卷检查留下文件：%v %v", files, err)
	}
}
