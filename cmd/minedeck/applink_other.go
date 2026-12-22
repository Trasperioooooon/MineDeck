//go:build !windows

package main

import "minedeck/internal/mcp"

// appLinks Windows 以外没有宿主窗口代为打开链接，界面退回复制配置。
func appLinks() mcp.Links { return mcp.Links{} }
