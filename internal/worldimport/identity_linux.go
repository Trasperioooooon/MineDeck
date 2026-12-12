package worldimport

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

// dirIdentity 已经确认是普通文件夹的 path 的身份：优先用 statx 取设备号、inode 号和创建时间（btime），
// 防止文件夹被删除后 inode 复用；内核或文件系统不支持 btime（未置 STATX_BTIME 或返回 ENOSYS/EOPNOTSUPP/EINVAL）时
// 退回 Lstat 的 Dev+Ino。
func dirIdentity(path string) (string, error) {
	var stx unix.Statx_t
	err := ignoringEINTR(func() error {
		return unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_BASIC_STATS|unix.STATX_BTIME, &stx)
	})
	if err == nil {
		if stx.Mask&unix.STATX_TYPE != 0 && stx.Mode&unix.S_IFMT != unix.S_IFDIR {
			return "", fmt.Errorf("世界目录的类型已改变")
		}
		if stx.Mask&unix.STATX_INO != 0 && stx.Ino == 0 {
			return "", fmt.Errorf("磁盘没有提供可靠的目录编号")
		}
		if stx.Mask&(unix.STATX_TYPE|unix.STATX_INO|unix.STATX_BTIME) == (unix.STATX_TYPE | unix.STATX_INO | unix.STATX_BTIME) {
			return fmt.Sprintf("%x:%x:%016x:%x.%09d", stx.Dev_major, stx.Dev_minor, stx.Ino, stx.Btime.Sec, stx.Btime.Nsec), nil
		}
	} else if !errors.Is(err, unix.ENOSYS) && !errors.Is(err, unix.EOPNOTSUPP) && !errors.Is(err, unix.EINVAL) {
		return "", err
	}

	var st unix.Stat_t
	if err := ignoringEINTR(func() error { return unix.Lstat(path, &st) }); err != nil {
		return "", err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return "", fmt.Errorf("世界目录的类型已改变")
	}
	if st.Ino == 0 {
		return "", fmt.Errorf("磁盘没有提供可靠的目录编号")
	}
	return fmt.Sprintf("%016x:%016x", uint64(st.Dev), st.Ino), nil
}
