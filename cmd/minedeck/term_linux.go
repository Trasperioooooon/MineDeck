//go:build linux

package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

func readPasswordNoEcho(prompt string) (string, error) {
	fd := int(os.Stdin.Fd())
	oldState, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return "", fmt.Errorf("当前终端不支持无回显输入，请改用 --password-stdin：%w", err)
	}
	fmt.Print(prompt)
	newState := *oldState
	newState.Lflag &^= unix.ECHO
	newState.Lflag |= unix.ICANON | unix.ISIG
	newState.Iflag |= unix.ICRNL
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &newState); err != nil {
		return "", err
	}
	defer func() {
		_ = unix.IoctlSetTermios(fd, unix.TCSETS, oldState)
		fmt.Println()
	}()
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func checkTLSKeyPerm(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("私钥路径不是普通文件: %s", path)
	}
	if st.Mode().Perm()&0o007 != 0 {
		return fmt.Errorf("TLS 私钥权限过宽（%04o），请收紧为 0600 或 0640（非全局可读）", st.Mode().Perm())
	}
	return nil
}

func currentEUid() int { return os.Geteuid() }
