package main

import (
	"os"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// schemeRegistered 有没有程序认领这个协议。没装的先认出来：不认领的协议交给系统，会弹「需要新应用以打开此链接」。
func schemeRegistered(scheme string) bool {
	k, err := registry.OpenKey(registry.CLASSES_ROOT, scheme, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	if _, _, err = k.GetStringValue("URL Protocol"); err != nil {
		return false
	}
	cmd, err := registry.OpenKey(k, `shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer cmd.Close()
	line, _, err := cmd.GetStringValue("")
	if err != nil {
		return false
	}
	// 卸载以后登记常常还留着，所以再看一眼程序在不在
	argv, err := windows.DecomposeCommandLine(line)
	if err != nil || len(argv) == 0 {
		return false
	}
	st, err := os.Stat(argv[0])
	return err == nil && !st.IsDir()
}
