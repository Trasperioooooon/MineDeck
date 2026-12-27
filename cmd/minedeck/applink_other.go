//go:build !windows && !darwin

package main

import "minedeck/internal/mcp"

// appLinks 无界面版没有宿主窗口代为打开链接，界面退回复制配置。
func appLinks() mcp.Links { return mcp.Links{} }
