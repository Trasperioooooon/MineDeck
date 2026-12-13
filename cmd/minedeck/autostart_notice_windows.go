package main

import (
	"log"
	"sync"

	"minedeck/internal/inst"
)

// 随 MineDeck 启动有服务器没开成时弹托盘气泡。自动开服在后台协程里跑，窗口和托盘图标可能还没建好（开机自启时尤其慢），
// 也可能永远没有（-nogui）：先排着，openWebView 登记好托盘图标以后交一个弹气泡的函数进来（setAutoStartNoticeSink），排着的马上弹。
// 托盘图标没登记上时 showTrayBalloon 弹不出来，只有日志（没开成的原因照样在卡片的「上次没能启动」里）。
var (
	autoNoticeMu      sync.Mutex
	autoNoticeShow    func(title, text string)
	autoNoticePending []string // [title, text]；只留最后一次（一次启动只跑一遍自动开服）
)

func notifyAutoStartFailed(fails []inst.AutoStartFailure) {
	title, text := autoStartNoticeTitle, autoStartNoticeText(fails)
	log.Println(title + "：" + text)
	autoNoticeMu.Lock()
	show := autoNoticeShow
	if show == nil {
		autoNoticePending = []string{title, text}
	}
	autoNoticeMu.Unlock()
	if show != nil {
		show(title, text)
	}
}

// setAutoStartNoticeSink 窗口线程登记（或撤掉，传 nil）弹气泡的办法；有排着的马上弹。
func setAutoStartNoticeSink(show func(title, text string)) {
	autoNoticeMu.Lock()
	autoNoticeShow = show
	p := autoNoticePending
	if show != nil {
		autoNoticePending = nil
	}
	autoNoticeMu.Unlock()
	if show != nil && p != nil {
		show(p[0], p[1])
	}
}
