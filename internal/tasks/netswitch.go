package tasks

import (
	"net/url"
	"time"
)

// LineSwitch 下载中原线路持续过慢、换到了更快的线路（B5-40）。任务页照「慢」那一行写「已切换至 Host（原线路速度过慢）」。
// 和 NetRetry 不一样，它不跟着下一格进度消失：换过去以后下载马上就动起来了，这一行要留 switchShowFor 让人看得到。
type LineSwitch struct {
	Host string `json:"host"`           // 换到的下载站（只到主机名）
	From string `json:"from,omitempty"` // 原来的下载站
	Ago  int    `json:"ago"`            // 几秒前换的
}

// switchShowFor 换线路以后，快照里这一项留多久。
var switchShowFor = 10 * time.Second

// NetSwitch 记一次换线路：from、to 是原来和换到的地址（可以带路径，只留主机名）。
func (t *Task) NetSwitch(from, to string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.switchFrom, t.switchTo, t.switchAt = hostOnly(from), hostOnly(to), time.Now()
}

func hostOnly(s string) string {
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		return u.Host
	}
	return s
}

// lineSwitchLocked 快照里的换线路：任务没结束、这一步里换过、还没过 switchShowFor 才有。调用方持有 t.mu。
func (t *Task) lineSwitchLocked() *LineSwitch {
	if t.ended || t.switchAt.IsZero() {
		return nil
	}
	ago := time.Since(t.switchAt)
	if ago >= switchShowFor {
		return nil
	}
	return &LineSwitch{Host: t.switchTo, From: t.switchFrom, Ago: int(ago.Seconds())}
}
