package main

import (
	"slices"
	"testing"
	"time"

	"minedeck/internal/app"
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

// asked 一次请界面确认时交过去的。
type asked struct {
	tray    bool
	running int
	quit    bool
}

// fakeCloseUI 换掉关窗、托盘退出用到的几样全局状态，返回请界面确认的记录；running 是在运行的服务器台数，minToTray 是「最小化到托盘」开没开。
func fakeCloseUI(t *testing.T, running *int, minToTray bool) *[]asked {
	t.Helper()
	app.Base = t.TempDir() // config.json 落到临时目录
	if _, err := app.UpdateConfig(func(c *app.Config) error { c.MinimizeToTray = minToTray; return nil }); err != nil {
		t.Fatal(err)
	}
	oldRun, oldAsk, oldTray, oldState, oldHeld := runningServers, askCloseUI, trayActive, closeAsk, pageHeld
	t.Cleanup(func() {
		runningServers, askCloseUI, trayActive, closeAsk, pageHeld = oldRun, oldAsk, oldTray, oldState, oldHeld
	})
	var got []asked
	runningServers = func() int { return *running }
	askCloseUI = func(tray bool, n int, quit bool) { got = append(got, asked{tray, n, quit}) }
	trayActive, closeAsk, pageHeld = true, closeAsker{}, false
	return &got
}

// 没有服务器在运行、界面正在上传文件：关窗也先问；传完（界面报了没有）以后照旧立刻退出，不去问界面。
func TestOnCloseAsksWhilePageHeld(t *testing.T) {
	running := 0
	got := fakeCloseUI(t, &running, false)
	t0 := time.Now()
	if act := onClose(t0, true); act != closeDefault || len(*got) != 0 {
		t.Fatalf("没有服务器、没有在上传：应立刻退出、不问界面：act=%d %v", act, *got)
	}
	hostPageHeld(true)
	if act := onClose(t0, true); act != closeConfirm || !slices.Equal(*got, []asked{{true, 0, false}}) {
		t.Fatalf("正在上传：应先请界面问：act=%d %v", act, *got)
	}
	hostCloseAck()
	if act := onClose(t0.Add(time.Minute), true); act != closeConfirm || len(*got) != 2 { // 框还开着（或者选了继续上传），再关一次照样问
		t.Fatalf("界面回应过，再关应照常问：act=%d %v", act, *got)
	}
	hostCloseAck()
	if act := onClose(t0.Add(2*time.Minute), false); act != closeDefault || len(*got) != 2 {
		t.Fatalf("窗口藏着时来的关闭看不见框，照旧直接退出：act=%d %v", act, *got)
	}
	hostPageHeld(false)
	if act := onClose(t0.Add(3*time.Minute), true); act != closeDefault || len(*got) != 2 {
		t.Fatalf("传完以后：应立刻退出、不问界面：act=%d %v", act, *got)
	}
}

// 界面说过正在上传、来问时却没有回音（页面卡死、崩溃，那句「没有了」也不会再来）：超时以后下一次关窗或托盘退出直接退出，不把人困住。
func TestPageHeldFallsBackWhenPageIsGone(t *testing.T) {
	running := 0
	got := fakeCloseUI(t, &running, false)
	hostPageHeld(true)
	t0 := time.Now()
	late := t0.Add(closeAckTimeout + time.Second)
	if act := onClose(t0, true); act != closeConfirm {
		t.Fatalf("第一次应先问：act=%d", act)
	}
	if act := onClose(late, true); act != closeDefault {
		t.Fatalf("没有回音，下一次关窗应直接退出：act=%d", act)
	}
	if onTrayQuit(late, func() { t.Error("界面失联时不用再把窗口显示出来") }) {
		t.Fatal("关窗时问过、没有回音，托盘退出应直接退出")
	}
	if len(*got) != 1 {
		t.Fatalf("只该问过一次：%v", *got)
	}
	// 反过来：先从托盘退出问的
	closeAsk = closeAsker{}
	if !onTrayQuit(t0, func() {}) {
		t.Fatal("托盘退出第一次应先问")
	}
	if onTrayQuit(late, func() { t.Error("界面失联时不用再把窗口显示出来") }) {
		t.Fatal("没有回音，再点一次托盘退出应直接退出")
	}
	if act := onClose(late, true); act != closeDefault {
		t.Fatalf("托盘退出问过、没有回音，关窗也应直接退出：act=%d", act)
	}
}

// 开了「最小化到托盘」：正在上传时关窗照样只收进托盘，不问；托盘图标没登记上时藏不了，照没开的办。
func TestOnCloseToTrayWhilePageHeld(t *testing.T) {
	running := 0
	got := fakeCloseUI(t, &running, true)
	hostPageHeld(true)
	if act := onClose(time.Now(), true); act != closeToTray || len(*got) != 0 {
		t.Fatalf("应收进托盘、不问：act=%d %v", act, *got)
	}
	trayActive = false
	if act := onClose(time.Now(), true); act != closeConfirm || !slices.Equal(*got, []asked{{false, 0, false}}) {
		t.Fatalf("托盘图标不在，应先问：act=%d %v", act, *got)
	}
}

// 托盘菜单「全部停止并退出」：界面没有在上传时和以前一样直接退出，有没有服务器在运行都不问；正在上传时先把窗口显示出来、再问，
// 告诉界面是从托盘选的退出（答了离开就直接退，不再问关窗）。
func TestTrayQuitAsksWhilePageHeld(t *testing.T) {
	running := 2
	got := fakeCloseUI(t, &running, true) // 开着「最小化到托盘」也一样：选的是退出
	shown := 0
	show := func() {
		shown++
		if len(*got) != shown-1 {
			t.Errorf("应先把窗口显示出来再问：%v", *got)
		}
	}
	t0 := time.Now()
	if onTrayQuit(t0, show) || shown != 0 || len(*got) != 0 {
		t.Fatalf("没有在上传：应直接退出：shown=%d %v", shown, *got)
	}
	hostPageHeld(true)
	if !onTrayQuit(t0, show) || shown != 1 || !slices.Equal(*got, []asked{{true, 2, true}}) {
		t.Fatalf("正在上传：应显示窗口并先问：shown=%d %v", shown, *got)
	}
	hostCloseAck()
	if !onTrayQuit(t0.Add(time.Minute), show) || shown != 2 || len(*got) != 2 { // 框还开着时又点一次
		t.Fatalf("界面回应过，再点应照常问：shown=%d %v", shown, *got)
	}
	hostCloseAck()
	hostPageHeld(false)
	if onTrayQuit(t0.Add(2*time.Minute), show) || shown != 2 || len(*got) != 2 {
		t.Fatalf("传完以后：应直接退出：shown=%d %v", shown, *got)
	}
	hostPageHeld(true)
	askCloseUI = nil // WebView2 还没建好
	if onTrayQuit(t0.Add(3*time.Minute), show) {
		t.Fatal("界面还问不了：应直接退出")
	}
}

// 托盘菜单里选的那一项经窗口消息投给自己：「全部停止并退出」走得到上面这一问。主窗口上按 Esc、回车时系统发来的 WM_COMMAND
// （IDCANCEL 是 2、IDOK 是 1，消息循环里的 IsDialogMessage 引出来的）和菜单项编号相同，不能当成托盘菜单。
func TestTrayMenuCommandReachesTheAsk(t *testing.T) {
	running := 0
	got := fakeCloseUI(t, &running, false)
	old := origWndProc
	t.Cleanup(func() { origWndProc = old })
	origWndProc = user32t.NewProc("DefWindowProcW").Addr()
	hostPageHeld(true)
	const wmCommand = 0x0111
	for _, id := range []uintptr{1, 2} {
		if trayWndProc(0, wmCommand, id, 0); len(*got) != 0 {
			t.Fatalf("按键引出来的 WM_COMMAND %d 被当成了托盘菜单：%v", id, *got)
		}
	}
	if r := trayWndProc(0, _WM_TRAYCOMMAND, _idTrayQuit, 0); r != 0 || !slices.Equal(*got, []asked{{true, 0, true}}) {
		t.Fatalf("托盘退出没有走到询问：r=%d %v", r, *got)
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

// onClose 串起来：没开托盘、有服务器在跑 → 请界面确认并记下时间；界面没回应，超时后的下一次直接关。
func TestOnCloseAsksThenFallsBack(t *testing.T) {
	app.Base = t.TempDir() // config.json 落到临时目录；MinimizeToTray 默认关
	if _, err := app.UpdateConfig(func(c *app.Config) error { c.MinimizeToTray = false; return nil }); err != nil {
		t.Fatal(err)
	}
	oldRun, oldAsk, oldTray, oldState := runningServers, askCloseUI, trayActive, closeAsk
	defer func() { runningServers, askCloseUI, trayActive, closeAsk = oldRun, oldAsk, oldTray, oldState }()

	running, asked := 2, 0
	var gotTray bool
	var gotRunning int
	runningServers = func() int { return running }
	askCloseUI = func(tray bool, n int, quit bool) {
		asked++
		gotTray, gotRunning = tray, n
		if quit {
			t.Error("关窗不是从托盘选的退出")
		}
	}
	trayActive = true
	closeAsk = closeAsker{}

	t0 := time.Now()
	if act := onClose(t0, true); act != closeConfirm || asked != 1 || !gotTray || gotRunning != 2 {
		t.Fatalf("第一次关窗应请界面确认：act=%d asked=%d tray=%v running=%d", act, asked, gotTray, gotRunning)
	}
	if act := onClose(t0.Add(closeAckTimeout+time.Second), true); act != closeDefault || asked != 1 {
		t.Fatalf("界面超时没回应，下一次应直接关：act=%d asked=%d", act, asked)
	}

	closeAsk = closeAsker{}
	onClose(t0, true)
	hostCloseAck() // 界面回应了
	if act := onClose(t0.Add(time.Minute), true); act != closeConfirm || asked != 3 {
		t.Fatalf("界面回应过，之后关窗应照常确认：act=%d asked=%d", act, asked)
	}

	// 窗口藏着（静默启动、没开托盘开关）时收到关闭：用户看不见确认框，照旧直接退出
	if act := onClose(t0.Add(90*time.Second), false); act != closeDefault || asked != 3 {
		t.Fatalf("窗口藏着时应直接关：act=%d asked=%d", act, asked)
	}

	running = 0
	if act := onClose(t0.Add(2*time.Minute), true); act != closeDefault {
		t.Fatalf("没有服务器在跑应直接关：act=%d", act)
	}
}

// 评审发现的两种情况：页面没反应时用户每隔一两秒连点关闭，不能一直重新计时把窗口困住；
// 很久以前一次没回应的请求（页面还没加载完时的关窗）作废，之后正常关窗照常确认，不直接退出停服。
func TestCloseAskRapidAndStale(t *testing.T) {
	app.Base = t.TempDir()
	if _, err := app.UpdateConfig(func(c *app.Config) error { c.MinimizeToTray = false; return nil }); err != nil {
		t.Fatal(err)
	}
	oldRun, oldAsk, oldTray, oldState := runningServers, askCloseUI, trayActive, closeAsk
	defer func() { runningServers, askCloseUI, trayActive, closeAsk = oldRun, oldAsk, oldTray, oldState }()
	asked := 0
	runningServers = func() int { return 1 }
	askCloseUI = func(bool, int, bool) { asked++ }
	trayActive = true

	closeAsk = closeAsker{}
	t0 := time.Now()
	for _, d := range []time.Duration{0, 1500 * time.Millisecond, 2500 * time.Millisecond} { // 页面没回应，连点
		if act := onClose(t0.Add(d), true); act != closeConfirm {
			t.Fatalf("%v：还没等满超时应再请一次：act=%d", d, act)
		}
	}
	if act := onClose(t0.Add(3500*time.Millisecond), true); act != closeDefault {
		t.Fatalf("从第一次请求算起已过 3 秒没回应，应直接关（连点不重新计时）：act=%d", act)
	}

	closeAsk = closeAsker{}
	onClose(t0, true) // 页面还没加载完时的一次关窗，没人回应
	if act := onClose(t0.Add(2*time.Hour), true); act != closeConfirm {
		t.Fatalf("两小时前没回应的请求应作废，这次照常确认：act=%d", act)
	}
	if !closeAsk.askedAt.Equal(t0.Add(2 * time.Hour)) {
		t.Errorf("作废后应从这次重新计时：%v", closeAsk.askedAt)
	}
}
