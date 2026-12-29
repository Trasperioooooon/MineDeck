package main

import (
	"fmt"
	"os"
)

// uiURL 窗口打开的界面地址：本机的端口，带上启动令牌。界面在根地址 /。
// 窗口用不了、退回默认浏览器时，还有 Mac 版（用默认浏览器打开界面），也打开同一个地址。
// minedeck url 打出来的仍是 /next/ 的写法（cli_subcmd.go）：那一行是和 Windows 版云服务器约好的格式，
// /next/ 是同一套界面的另一个入口（internal/web/server.go）。
func uiURL(port int, token string) string {
	query := ""
	// 开关存在界面的本地存储里，窗口版的数据目录是固定的，所以关闭也要明说
	if v := os.Getenv("MINEDECK_I18N"); v == "1" || v == "0" {
		query = "?i18n=" + v
	}
	return fmt.Sprintf("http://127.0.0.1:%d/%s#token=%s", port, query, token)
}
