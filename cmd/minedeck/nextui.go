package main

import "fmt"

// 开发时打开新界面（后端改动清单 B2-11）。v3.3.0 的新界面放在 internal/web/ui/next/、地址 /next/，
// 和旧界面并存到全部页面做完（design-system/前端结构.md 第一节）。带上 -next 启动时窗口打开 /next/，不带照旧打开 /；
// 窗口用不了、退回默认浏览器时，还有 Mac 版（用默认浏览器打开界面），也打开同一个地址。
// 切换到新界面以后删掉：main.go 里登记 -next 的那一行、uiURL 的 next 参数和这里的 nextUIUsage。

const nextUIUsage = "开发用：窗口打开新界面 /next/ 而不是 /（v3.3.0 切换到新界面以后删掉这个参数）"

// uiURL 窗口打开的界面地址：本机的端口，带上启动令牌；next 为真时是新界面。
func uiURL(port int, token string, next bool) string {
	path := "/"
	if next {
		path = "/next/"
	}
	return fmt.Sprintf("http://127.0.0.1:%d%s?token=%s", port, path, token)
}
