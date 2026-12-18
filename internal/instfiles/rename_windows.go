package instfiles

import (
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// renameNoReplace 把 from 改名成 to，to 已经有东西（文件或文件夹）时失败、不覆盖。
// os.Rename 在 Windows 上带 MOVEFILE_REPLACE_EXISTING，会盖掉同名的文件；这里不带。只差大小写的改名照样能做。
func renameNoReplace(from, to string) error {
	f, err := windows.UTF16PtrFromString(longPath(from))
	if err != nil {
		return err
	}
	t, err := windows.UTF16PtrFromString(longPath(to))
	if err != nil {
		return err
	}
	return windows.MoveFileEx(f, t, 0)
}

// longPath 很长的绝对路径加上 \\?\ 前缀（同 atomicfile、inst 里的做法）。
func longPath(p string) string {
	if len(p) < 248 || strings.HasPrefix(p, `\\?\`) {
		return p
	}
	p = filepath.Clean(p)
	if strings.HasPrefix(p, `\\`) {
		return `\\?\UNC\` + p[2:]
	}
	if filepath.IsAbs(p) {
		return `\\?\` + p
	}
	return p
}

// isBusy 文件被别的程序占着（开着的服务器、杀毒软件）。
func isBusy(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

// isCrossDevice 改名跨了盘（服务器文件夹里挂着别的盘）。
func isCrossDevice(err error) bool { return errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) }
