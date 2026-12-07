package worldimport

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// 【探针，不合并】Linux 无界面版摸底用的最小实现，见 docs/计划/2026-12-07-Linux无界面版-摸底.md。
// 创建时间用 statx 的 btime；文件系统不给（老内核、部分网络盘）时那一段是 0，只剩设备号和 inode。
func dirIdentity(path string) (string, error) {
	var st unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_BASIC_STATS|unix.STATX_BTIME, &st); err != nil {
		return "", err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return "", fmt.Errorf("世界目录的类型已改变")
	}
	if st.Ino == 0 {
		return "", fmt.Errorf("磁盘没有提供可靠的目录编号")
	}
	return fmt.Sprintf("%x:%x:%016x:%x.%09d", st.Dev_major, st.Dev_minor, st.Ino, st.Btime.Sec, st.Btime.Nsec), nil
}
