package worldimport

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// moveFile 改名（Linux 版，对应 txn_windows.go / txn_darwin.go）。replace 为假时用 renameat2 的 RENAME_NOREPLACE：
// 目标已经在就原子失败，不会像 rename(2) 那样悄悄盖掉文件或空文件夹。rename 本来就不跨卷（跨卷报 EXDEV），
// 不会退化成「复制一半再删」。改完把两边的上级目录 fsync 一次（刷盘失败不算改名失败：改名已经做了）。
// replace 为真（只有记录文件）就是普通的 rename(2)，本来就要原样盖掉旧的。
func moveFile(from, to string, replace bool) error {
	rename := func() error { return ignoringEINTR(func() error { return unix.Rename(from, to) }) }
	var err error
	if replace {
		err = rename()
	} else {
		err = ignoringEINTR(func() error {
			return unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
		})
		if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOTSUP) {
			// 较老内核或部分网络/FUSE 文件系统不支持 RENAME_NOREPLACE：先用 present 确认目标在不在
			// （看不清目标在不在就原样返回，不冒险盖掉），再走普通改名。
			if there, perr := present(to); perr != nil {
				return perr
			} else if there {
				err = unix.EEXIST
			} else {
				err = rename()
			}
		}
	}
	if err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	syncDir(filepath.Dir(to))
	if d := filepath.Dir(from); d != filepath.Dir(to) {
		syncDir(d)
	}
	return nil
}

// ignoringEINTR 系统调用被信号打断（EINTR）就重做，直到不是 EINTR 为止。
func ignoringEINTR(fn func() error) error {
	for {
		if err := fn(); !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}

func syncDir(dir string) {
	if f, err := os.Open(dir); err == nil {
		_ = f.Sync() // Linux 上对目录 fd 调 fsync，确保目录项落盘
		f.Close()
	}
}

// 改名、写盘失败的几类原因（见 explainMove、diskErr）。

// busyErr 有程序占着（Linux 上开着的文件不挡改名，常见的是挂载点等返回 EBUSY）。
func busyErr(err error) bool { return errors.Is(err, unix.EBUSY) }

// crossDeviceErr 不在同一个卷上。
func crossDeviceErr(err error) bool { return errors.Is(err, unix.EXDEV) }

// diskFullErr 磁盘满了（或者超了配额）。
func diskFullErr(err error) bool { return errors.Is(err, unix.ENOSPC) || errors.Is(err, unix.EDQUOT) }

// diskFullErrno 同 diskFullErr，给已经取出来的错误码用。
func diskFullErrno(errno syscall.Errno) bool {
	return errno == syscall.ENOSPC || errno == syscall.EDQUOT
}
