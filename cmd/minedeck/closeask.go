package main

import (
	"fmt"
	"time"
)

type closeAction int

const (
	closeDefault closeAction = iota // 交给原窗口过程：销毁窗口 → 程序退出（停掉服务器）
	closeToTray                     // 隐藏到托盘，服务器继续运行
	closeConfirm                    // 先请界面弹确认框
)

// closeAckTimeout 请界面确认后等它回应的时长：页面失联（没加载完、脚本出错）时，超时后的下一次关窗直接退出，不把窗口困住
const closeAckTimeout = 3 * time.Second

// closeAsker 记着上一次请界面确认的情况，关窗和托盘退出共用。只在窗口线程上读写（WM_CLOSE、托盘菜单与 Bind 回调都在这个线程）。
type closeAsker struct {
	askedAt time.Time // 上一次请界面确认的时间（零值 = 还没请过）
	acked   bool      // 界面回应了（确认框弹出来了）
}

// closeAskStale 一次没得到回应的请求过了这么久就作废：那多半是页面还没加载完时的一次关窗，
// 不能让几小时后正常点 × 也被当成「页面失联」直接退出、停掉服务器
const closeAskStale = 30 * time.Second

// usable 界面现在能不能接确认请求：没请过、上次回应了、上次请求还没等满超时，或者那次请求已经作废，都算能。
// 只有「请求发出 3～30 秒内还没回应」时不能：用户正在连着点关闭（或托盘退出），而页面没反应，这次直接退出。
func (a *closeAsker) usable(now time.Time) bool {
	if a.askedAt.IsZero() || a.acked {
		return true
	}
	el := now.Sub(a.askedAt)
	return el < closeAckTimeout || el >= closeAskStale
}

// decideClose 决定一次关窗请求怎么处理。minToTray：设置里开了「最小化到托盘」；trayOK：托盘图标登记成功；
// running：在运行的服务器台数；held：界面有离开就会中断的事（正在上传）；askable：界面能弹确认框。
// 托盘图标登记失败时不隐藏，免得窗口藏起来却没有图标可恢复。
func decideClose(minToTray, trayOK bool, running int, held, askable bool) closeAction {
	if minToTray && trayOK {
		return closeToTray
	}
	if (running > 0 || held) && askable {
		return closeConfirm
	}
	return closeDefault
}

// closeAskJS 请界面确认关窗或退出的那一句（ui/js/shell/close-ask.js 接），参数见 askCloseUI。
func closeAskJS(tray bool, running int, quit bool) string {
	return fmt.Sprintf("window.__mdCloseAsk && window.__mdCloseAsk({tray: %t, running: %d, quit: %t})", tray, running, quit)
}
