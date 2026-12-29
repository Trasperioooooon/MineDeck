package inst

import (
	"errors"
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
	fat := restoreNames{fat: true, fold: caseUpper, probeDir: dir}
	switch kind {
	case unix.MSDOS_SUPER_MAGIC, unix.EXFAT_SUPER_MAGIC:
		return fat, nil
	case unix.FUSE_SUPER_MAGIC:
		// exfat-fuse 和允许冒号的用户态文件系统有相同的类型编号。
		// exfat-fuse 对冒号返回 ENOENT。用不含冒号的同类名称确认目录确实可写，
		// 避免把目录已消失或挂载失效当作文件名限制。只移除本次创建的空目录。
		probe, err := os.MkdirTemp(dir, ".minedeck-restore-*:test")
		invalid := errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOENT)
		if invalid {
			probe, err = os.MkdirTemp(dir, ".minedeck-restore-*")
		}
		if err != nil {
			return restoreNames{}, err
		}
		if err = os.Remove(probe); err != nil {
			return restoreNames{}, err
		}
		if invalid {
			return fat, nil
		}
	}
	return restoreNames{}, nil
}
