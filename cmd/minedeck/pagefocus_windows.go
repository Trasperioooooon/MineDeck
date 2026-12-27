package main

// 按过标题栏、边框以后把键盘焦点还给页面。
//
// go-webview2 的窗口过程收到 WM_NCLBUTTONDOWN 时把焦点设给宿主窗口，拖动、拖边做完也不还回去，只点一下没有拖也一样。
// 窗口明明还在最前面，页面却当自己失去了焦点：首页的飘雪停住（ui/js/shell/season.js），F5、Esc 这些键也到不了页面，
// 要点一下页面才恢复。切走再切回来的不用管：窗口重新激活时（WM_ACTIVATE）库自己会把焦点给页面。

import (
	"log"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
)

var pGetForegroundWindow = user32t.NewProc("GetForegroundWindow")

// focusTarget 窗口里的页面。只在窗口线程上读写；nil：没取到，不还焦点。
var focusTarget *edge.Chromium

// setupPageFocus 记下窗口里的页面。取不到只记一行日志：按过标题栏以后要点一下页面，别的不受影响。
func setupPageFocus(w webview2.WebView) {
	c, err := webviewChromium(w) // webviewstatusbar_windows.go
	if err != nil {
		log.Println("取不到窗口里的页面，按过标题栏以后不把焦点还给它:", err)
	}
	focusTarget = c
}

// stopPageFocus 窗口关了以后不再碰页面。
func stopPageFocus() { focusTarget = nil }

// returnPageFocus 按下标题栏、边框引起的事都做完以后调（见 tray_windows.go）。这中间切到别的程序去了的不动，切回来时库会给。
func returnPageFocus(hwnd uintptr) {
	if focusTarget == nil {
		return
	}
	if fg, _, _ := pGetForegroundWindow.Call(); fg == hwnd {
		focusTarget.Focus()
	}
}
