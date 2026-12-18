//go:build !windows

package instfiles

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"syscall"
)

// renameNoReplace 把 from 改名成 to，to 已经有东西时失败、不覆盖。先看一眼再改名，中间有极短的空档
// （没有用 renameat2 的 RENAME_NOREPLACE：Mac 上没有，外置盘的文件系统也不一定支持）。只差大小写的改名照样能做。
func renameNoReplace(from, to string) error {
	if st, err := os.Lstat(to); err == nil {
		if fs0, e := os.Lstat(from); e == nil && os.SameFile(st, fs0) && strings.EqualFold(from, to) {
			return os.Rename(from, to) // 不分大小写的盘上只改大小写
		}
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: fs.ErrExist}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(from, to)
}

// isBusy 文件被别的程序占着。
func isBusy(err error) bool { return errors.Is(err, syscall.EBUSY) || errors.Is(err, syscall.ETXTBSY) }

// isCrossDevice 改名跨了盘（服务器文件夹里挂着别的盘）。
func isCrossDevice(err error) bool { return errors.Is(err, syscall.EXDEV) }
