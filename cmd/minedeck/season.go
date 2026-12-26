package main

import "time"

// seasonAt 这一天窗口里有没有节日效果，有的话是哪一种；没有回空串。现在只有下雪，按本机的日期算，首尾都含：
//
//	"snow"        12 月 24 日到 1 月 3 日，两个半球都下
//	"snow-north"  1 月 4 日到 2 月 3 日，只有北半球下
//	"snow-south"  6 月 24 日到 8 月 3 日，只有南半球下
//
// 本机在哪个半球由页面按系统时区判断（ui/js/shell/season.js）：Windows 上 time.Local 没有 IANA 时区名，这里判断不了。
// 宿主在建窗口时算一次，注入页面的 window.__MD_SEASON（见 webview_windows.go）。
// 日期放在宿主这边定：只有窗口版下雪，局域网的浏览器和手机不下；界面测试里的假宿主不给这个值，用例不随日期变。
func seasonAt(t time.Time) string {
	switch md := int(t.Month())*100 + t.Day(); {
	case md >= 1224 || md <= 103:
		return "snow"
	case md <= 203:
		return "snow-north"
	case md >= 624 && md <= 803:
		return "snow-south"
	}
	return ""
}
