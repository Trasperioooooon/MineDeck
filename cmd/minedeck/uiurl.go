package main

import "fmt"

// uiURL 窗口打开的界面地址：本机的端口，带上启动令牌。窗口打开新界面 /next/；
// 旧界面 / 留给局域网里的手机，等新界面的窄屏版做出来（design-system/前端结构.md 第一节）。
// 窗口用不了、退回默认浏览器时，还有 Mac 版（用默认浏览器打开界面），也打开同一个地址。
func uiURL(port int, token string) string {
	return fmt.Sprintf("http://127.0.0.1:%d/next/?token=%s", port, token)
}
