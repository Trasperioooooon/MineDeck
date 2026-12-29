package inst

import (
	"os"

	"golang.org/x/sys/unix"
)

func volumeNames(dir string) (restoreNames, error) {
	var fs unix.Statfs_t
	if err := ignoringEINTR(func() error { return unix.Statfs(dir, &fs) }); err != nil {
		return restoreNames{}, err
	}
	return linuxRestoreNames(dir, uint32(fs.Type))
}

func linuxRestoreNames(dir string, kind uint32) (restoreNames, error) {
	fat := restoreNames{fat: true, fold: true, probeDir: dir}
	switch kind {
	case unix.MSDOS_SUPER_MAGIC, unix.EXFAT_SUPER_MAGIC:
		return fat, nil
	case unix.FUSE_SUPER_MAGIC:
		// FUSE 驱动遇到不支持的字符时错误码各异。带冒号失败需要用普通名字
		// 再试一次，区分名称限制与目录不可写、挂载失效等错误。
		restricted, err := rejectsColon(dir, os.MkdirTemp)
		if err != nil {
			return restoreNames{}, err
		}
		if restricted {
			return fat, nil
		}
	}
	return restoreNames{}, nil
}

func rejectsColon(dir string, mkdirTemp func(string, string) (string, error)) (bool, error) {
	probe, err := mkdirTemp(dir, ".minedeck-restore-*:test")
	restricted := err != nil
	if restricted {
		probe, err = mkdirTemp(dir, ".minedeck-restore-*")
	}
	if err != nil {
		return false, err
	}
	return restricted, os.Remove(probe)
}
