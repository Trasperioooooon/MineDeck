//go:build !windows

package web

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func openTokenFileChecked(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		f.Close()
		return nil, err
	}
	if uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG {
		f.Close()
		return nil, errors.New("令牌文件不是普通文件")
	}
	if uint32(st.Mode)&0o077 != 0 {
		f.Close()
		return nil, fmt.Errorf("令牌文件权限过宽（%04o），拒绝使用", uint32(st.Mode)&0o777)
	}
	if int(st.Uid) != os.Geteuid() {
		f.Close()
		return nil, fmt.Errorf("令牌文件属主与当前服务用户不一致（uid=%d）", st.Uid)
	}
	_, _ = unix.FcntlInt(uintptr(fd), unix.F_SETFL, 0)
	return f, nil
}
