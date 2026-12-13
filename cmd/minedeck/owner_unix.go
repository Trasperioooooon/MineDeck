//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/user"
	"strconv"
	"syscall"
)

func defaultCLIEUid() int {
	return os.Geteuid()
}

func defaultCLIStatOwner(dir string) (uid int, exists bool, err error) {
	st, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, false, nil
		}
		return 0, false, err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || sys == nil {
		return 0, true, nil
	}
	return int(sys.Uid), true, nil
}

func defaultCLILookupUser(uid int) string {
	if u, err := user.LookupId(strconv.Itoa(uid)); err == nil && u != nil && u.Username != "" {
		return u.Username
	}
	return fmt.Sprintf("#%d", uid)
}
