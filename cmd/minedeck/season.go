package main

import "time"

// seasonAt 这一天窗口里有没有节日效果，有的话是哪一种；没有回空串。
// 现在只有一种：12 月 24 日到 1 月 3 日（含）下雪，回 "snow"。按本机的日期算。
// 宿主在建窗口时算一次，注入页面的 window.__MD_SEASON（见 webview_windows.go），页面的 ui/js/shell/season.js 照它决定下不下。
// 放在宿主这边定：只有窗口版下雪，局域网的浏览器和手机不下；界面测试里的假宿主不给这个值，用例不随日期变。
func seasonAt(t time.Time) string {
	m, d := t.Month(), t.Day()
	if (m == time.December && d >= 24) || (m == time.January && d <= 3) {
		return "snow"
	}
	return ""
}
