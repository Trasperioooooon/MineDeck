//go:build windows || darwin

package main

import (
	"crypto/rand"
	"encoding/hex"
)

// bootID 每次进程启动生成一次，经 窗口宿主 的文档创建脚本注入为 window.__MD_BOOT。
// 前端用它和 sessionStorage 比对：只在本次启动后第一次加载页面时播放启动画面，刷新页面不再播。
var bootID = func() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}()
