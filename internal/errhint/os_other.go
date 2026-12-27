//go:build !windows

package errhint

import (
	"errors"
	"runtime"
	"syscall"
)

func isFileBusy(err error) bool {
	var errno syscall.Errno
	return errors.As(err, &errno) && errno == syscall.ETXTBSY
}

func isDiskFull(err error) bool {
	var errno syscall.Errno
	return errors.As(err, &errno) && (errno == syscall.ENOSPC || errno == syscall.EDQUOT)
}

func isReadOnlyFS(err error) bool {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return false
	}
	var errno syscall.Errno
	return errors.Is(err, syscall.EROFS) || (errors.As(err, &errno) && errno == syscall.EROFS)
}
