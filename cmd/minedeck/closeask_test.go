package main

import (
	"testing"
	"time"
)

// 关窗：开了「最小化到托盘」（且托盘图标在）就收进托盘；否则有服务器在运行、或者界面正在上传文件，界面又能问时先确认；其余直接关。
func TestDecideClose(t *testing.T) {
	cases := []struct {
		name            string
		minToTray, tray bool
		running         int
		held            bool // 界面有离开就会中断的事
		askable         bool
		want            closeAction
	}{
		{"开了托盘：收进托盘，不管有没有服务器", true, true, 2, false, true, closeToTray},
		{"开了托盘、正在上传：照样收进托盘，页面还在、接着传，不问", true, true, 0, true, true, closeToTray},
		{"开了托盘但图标登记失败：不藏（藏了没法恢复），有服务器就确认", true, false, 1, false, true, closeConfirm},
		{"开了托盘但图标登记失败、没服务器：直接关", true, false, 0, false, true, closeDefault},
		{"开了托盘但图标登记失败、没服务器、正在上传：先问", true, false, 0, true, true, closeConfirm},
		{"没开托盘、有服务器在跑：先确认", false, true, 1, false, true, closeConfirm},
		{"没开托盘、没服务器：照旧直接关", false, true, 0, false, true, closeDefault},
		{"没开托盘、没服务器、正在上传：先问", false, true, 0, true, true, closeConfirm},
		{"没开托盘、有服务器、正在上传：先问", false, true, 2, true, true, closeConfirm},
		{"没开托盘、有服务器，但界面失联：直接关，不困住窗口", false, true, 3, false, false, closeDefault},
		{"没开托盘、正在上传，但界面失联：直接关，不困住窗口", false, true, 0, true, false, closeDefault},
	}
	for _, c := range cases {
		if got := decideClose(c.minToTray, c.tray, c.running, c.held, c.askable); got != c.want {
			t.Errorf("%s：得到 %d，应为 %d", c.name, got, c.want)
		}
	}
}

func TestCloseAskJS(t *testing.T) {
	for _, c := range []struct {
		tray    bool
		running int
		quit    bool
		want    string
	}{
		{true, 2, false, "window.__mdCloseAsk && window.__mdCloseAsk({tray: true, running: 2, quit: false})"},
		{false, 0, true, "window.__mdCloseAsk && window.__mdCloseAsk({tray: false, running: 0, quit: true})"},
	} {
		if got := closeAskJS(c.tray, c.running, c.quit); got != c.want {
			t.Errorf("得到 %s，应为 %s", got, c.want)
		}
	}
}

// 界面失联的兜底：请过确认、超时还没回应，下一次关窗不再问；回应过就一直能问。
func TestCloseAskerUsable(t *testing.T) {
	t0 := time.Date(2026, 11, 2, 12, 0, 0, 0, time.Local)
	var a closeAsker
	if !a.usable(t0) {
		t.Error("没请过确认时应能问")
	}
	a.askedAt = t0
	if !a.usable(t0.Add(closeAckTimeout - time.Millisecond)) {
		t.Error("还没等满超时，应能再问（确认框可能正在弹）")
	}
	if a.usable(t0.Add(closeAckTimeout)) {
		t.Error("超时没回应：页面失联，应直接关")
	}
	if !a.usable(t0.Add(closeAskStale)) {
		t.Error("太久以前那次没回应的请求已经作废，应能再问")
	}
	a.acked = true
	if !a.usable(t0.Add(time.Hour)) {
		t.Error("回应过就应能问")
	}
}
