package main

import (
	"strconv"
	"strings"

	"minedeck/internal/inst"
)

// 随 MineDeck 启动（#47）有服务器没开成时的托盘气泡。气泡的标题最多 63 个字、正文最多 255 个字（NOTIFYICONDATAW），
// 服务器名最多写三台，多了写「等 N 台」。点气泡打开窗口（tray_windows.go 的 _NIN_BALLOONUSERCLICK）。
const autoStartNoticeTitle = "有服务器未能自动启动"

// autoStartNoticeText 气泡正文：「「生存服」「创造服」未能随 MineDeck 启动，点击查看原因。」
func autoStartNoticeText(fails []inst.AutoStartFailure) string {
	var b strings.Builder
	for k, f := range fails {
		if k == 3 {
			break
		}
		name := []rune(f.Name)
		if len(name) > 40 { // 服务器名最长 40 个字（新建时的限制），接管、手改的可能更长
			name = append(name[:39], '…')
		}
		b.WriteString("「" + string(name) + "」")
	}
	if len(fails) > 3 {
		b.WriteString("等 " + strconv.Itoa(len(fails)) + " 台服务器")
	}
	b.WriteString("未能随 MineDeck 启动，点击查看原因。")
	return b.String()
}
