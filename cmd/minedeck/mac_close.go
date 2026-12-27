package main

import (
	"encoding/json"
	"log"
	"time"
)

// 只有原生主线程的委托会读写 held 和 ask，信号直接进入幂等的收尾流程。
type macCloseState struct {
	running func() int
	held    bool
	ask     closeAsker
}

func (w *macWindow) requestQuit(now time.Time) {
	count := w.running()
	if decideClose(false, false, count, w.held, w.ask.usable(now)) == closeConfirm {
		if w.ask.acked || w.ask.askedAt.IsZero() || now.Sub(w.ask.askedAt) >= closeAskStale {
			w.ask = closeAsker{askedAt: now}
		}
		// 从程序坞发起退出时，先恢复隐藏或最小化的窗口。
		w.shell.Post("ask", closeAskJS(false, count, false))
		return
	}
	w.quit()
}

func (w *macWindow) setPageHeld(args []json.RawMessage) bool {
	var value *bool
	if len(args) != 1 || json.Unmarshal(args[0], &value) != nil || value == nil {
		return false
	}
	w.held = *value
	return true
}

func (w *macWindow) systemQuit(reason string) bool {
	// AERegistry.h 对 kAEQuitReason 列出四个值。其中批量退出仍由用户确认。
	// 打开注销或重启对话框的事件本身不能作为跳过确认的理由。
	switch reason {
	case "rlgo", "rest", "shut":
		log.Printf("系统请求退出，kAEQuitReason=%q", reason)
		w.quit()
		return true
	}
	return false
}

func (w *macWindow) updateActivity(on *bool) {
	running := w.running() != 0
	if running == *on {
		return
	}
	*on = running
	if running {
		w.shell.Post("active", "")
	} else {
		w.shell.Post("idle", "")
	}
}
