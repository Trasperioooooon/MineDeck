package main

import (
	"os/exec"

	"minedeck/internal/machost"
)

func schemeRegistered(scheme string) bool { return machost.HandlesScheme(scheme) }

// launchURL 已在后台调用，等待 open 退出以取得真实的启动错误。
func shellOpenURL(target string) error { return exec.Command("/usr/bin/open", target).Run() }
