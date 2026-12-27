package inst

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// 比较挂载根目录的文件身份，也覆盖通过符号链接和 firmlink 访问同一卷的情形。
func isMountPoint(dir string) bool {
	if dir == "" {
		return false
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(dir, &fs); err != nil {
		return true
	}
	return volumeRoot(dir, unix.ByteSliceToString(fs.Mntonname[:]))
}

func volumeRoot(dir, root string) bool {
	if filepath.Clean(dir) == "/" {
		return true
	}
	st, err := os.Stat(dir)
	if err != nil {
		return true
	}
	volume, err := os.Stat(root)
	return err != nil || os.SameFile(st, volume)
}

func hasNestedMountPoint(dir string) bool {
	if dir == "" {
		return false
	}
	// 不触发网络卷同步。读取期间挂载数发生变化时留出余量，结果被截断则拒绝操作。
	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil || n < 1 {
		return true
	}
	volumes := make([]unix.Statfs_t, n+8)
	n, err = unix.Getfsstat(volumes, unix.MNT_NOWAIT)
	if err != nil || n < 1 || n >= len(volumes) {
		return true
	}
	for _, fs := range volumes[:n] {
		mount := unix.ByteSliceToString(fs.Mntonname[:])
		if mount != dir && InsideReal(dir, mount) {
			return true
		}
	}
	return false
}
