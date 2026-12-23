package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"minedeck/internal/mcp"
)

// appLinks 把别家 AI 工具的 MCP 安装链接交给系统（「设置 → AI → 外部 AI 工具」的「添加」）。
func appLinks() mcp.Links { return mcp.Links{Ready: schemeRegistered, Open: openAppLink} }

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

// openAppLink 只打开清单里那几种协议：别的协议可能直接运行本机程序，不能什么链接都交出去。
func openAppLink(link string) error {
	scheme, _, ok := strings.Cut(link, ":")
	if !ok || !slices.Contains(mcp.LinkSchemes(), scheme) {
		return errors.New("不支持的链接")
	}
	if err := launchURL(link); err != nil {
		return fmt.Errorf("没能打开这个 AI 工具：%w", err)
	}
	return nil
}
