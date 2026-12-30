package inst

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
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

// 用户态驱动没有统一的错误码，目录本身不可写则不能继续。
func TestLinuxRestoreFUSENameErrors(t *testing.T) {
	dir := t.TempDir()
	for _, e := range []error{unix.EINVAL, unix.ENOENT, unix.EPERM, unix.EILSEQ, unix.EACCES} {
		restricted, err := rejectsColon(dir, func(d, pattern string) (string, error) {
			if strings.Contains(pattern, ":") {
				return "", e
			}
			return os.MkdirTemp(d, pattern)
		})
		if err != nil || !restricted {
			t.Fatalf("冒号错误 %v 未识别：%v", e, err)
		}
	}
	if _, err := rejectsColon(dir, func(string, string) (string, error) { return "", unix.EPERM }); !errors.Is(err, unix.EPERM) {
		t.Fatalf("不能把不可写目录识别成 FAT：%v", err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("探测后应清理：%v %v", files, err)
	}
}
