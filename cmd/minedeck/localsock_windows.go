//go:build windows

package main

import (
	"errors"
	"net/http"
	"time"
)

func startLocalSocketServer(_ http.Handler) (string, func(), error) {
	return "", func() {}, nil
}

func callLocalSocket(_, _ string, _ any, _ any) error {
	return errors.New("Windows 主程序正在运行，请直接在界面中修改设置或先退出后再运行命令行子命令")
}

func probeSingleWriter(dataDir string) (release func(), acquired bool, err error) {
	oldWait := singleInstanceWait
	singleInstanceWait = 50 * time.Millisecond
	defer func() { singleInstanceWait = oldWait }()
	return acquireSingleInstance(dataDir)
}
