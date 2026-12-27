//go:build windows || darwin

package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"minedeck/internal/mcp"
)

// appLinks 把别家 AI 工具的 MCP 安装链接交给系统（「设置 → AI → 外部 AI 工具」的「添加」）。
func appLinks() mcp.Links { return mcp.Links{Ready: schemeRegistered, Open: openAppLink} }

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
