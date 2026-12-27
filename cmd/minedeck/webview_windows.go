package main

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"strconv"
	"time"

	"minedeck/internal/hostdlg"

	webview2 "github.com/jchv/go-webview2"
)

// openWebView 尝试以原生窗口运行界面；窗口关闭或收到中断信号时返回。
func openWebView(url string, sig chan os.Signal, minimized bool) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	// Win32 窗口线程亲和：建窗与消息循环须固定在同一 OS 线程
	runtime.LockOSThread()
	// 建窗时只能按主屏的系统 DPI 给个大概的尺寸：建好以后按窗口实际所在显示器的 DPI 和工作区重摆（下面的 placeInitialWindow）
	scale := systemDPIScale()
	setWebViewBackground() // 页面画出来之前的底色取界面标题栏色，冷启动不白闪（须在创建 WebView2 之前）
	// NewWithOptions 建完窗口就显示、再花几百毫秒初始化 WebView2，这段时间窗口是白的（见 hiddenstart_windows.go）：
	// 挂钩子让窗口照常显示但先隐身，页面画出头两帧后再现身（下面的 ready）。随开机自启静默进托盘时，那次显示也不激活窗口。
	// 静默启动以前是干脆拦掉那次显示，可 WebView 在从没显示过的窗口里不出画面，之后从托盘恢复一直是白的（2026-11 实测）
	endHidden := beginHiddenCreate("webview", true, minimized)
	defer endHidden() // NewWithOptions 里 panic 被上面的 recover 接住时也撤掉钩子（end 可重复调用）
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  webviewDataDir(), // 固定数据目录，界面偏好不随 exe 改名丢失
		WindowOptions: webview2.WindowOptions{
			Title:  "MineDeck · MC 一键开服",
			Width:  uint(float64(designW) * scale),
			Height: uint(float64(designH) * scale),
			Center: true,
		},
	})
	endHidden() // 撤掉钩子：之后从托盘恢复照常显示
	if w == nil {
		runtime.UnlockOSThread() // WebView2 不可用，回退浏览器：释放线程绑定
		return false
	}
	defer w.Destroy()
	defer mainWebViewMessageGuard.Store(false)
	// Bind 的脚本也会注入框内。首次导航前在宿主收消息的位置核对发送页的源。
	if err := installWebViewMessageGuard(w, url); err != nil {
		log.Println("WebView2 宿主消息来源过滤安装失败，保留库的默认行为，绑定调用没有来源检查：", err)
	}
	hwnd := uintptr(w.Window())
	hostdlg.SetOwner(hwnd) // 「选择文件夹」挂在主窗口上：开着的时候主窗口点不动，也不会盖住它
	defer hostdlg.SetOwner(0)
	clearPickerDispatch := hostdlg.SetDispatcher(currentUIThreadID(), w.Dispatch)
	defer clearPickerDispatch()
	// 首次导航前接管整个窗口的下载。消息循环退出时先在界面线程收尾，再撤掉对话框派发器。
	if stopDownloads, err := installWebViewDownloads(w); err != nil {
		log.Println("订阅 WebView2 下载事件失败，保留默认下载行为：", err)
	} else {
		defer stopDownloads()
	}
	applyDarkTitleBar(hwnd) // DWM 边框深色化，匹配深色主题
	applyWindowIcon(hwnd)   // 任务栏 / Alt-Tab / 托盘图标
	// 屏幕放不下 1280×800 时整页缩小（见 pagezoom_windows.go）：要在子类化之前取好控制器，下面摆窗口引起的 WM_SIZE 就会跟着算缩放
	if err := setupPageZoom(w); err != nil {
		log.Println("页面缩放用不了，屏幕放不下 1280×800 时不会整页缩小:", err)
	}
	defer stopPageZoom()
	setupPageFocus(w) // 按过标题栏、边框以后把焦点还给页面（见 pagefocus_windows.go）
	defer stopPageFocus()
	setupTray(hwnd)          // 子类化窗口过程（含去标题栏、最小尺寸、页面缩放）+ 挂托盘图标（关窗最小化 / 右键菜单）
	placeInitialWindow(hwnd) // 默认窗口：客户区 1280×800，放不下时铺满工作区，在窗口所在显示器的工作区里居中（见 minsize_windows.go）
	// 随 MineDeck 启动有服务器没开成时的托盘气泡（见 autostart_notice_windows.go）：交给窗口线程弹，点气泡打开窗口
	setAutoStartNoticeSink(func(title, text string) { w.Dispatch(func() { showTrayBalloon(hwnd, title, text) }) })
	defer setAutoStartNoticeSink(nil)
	if minimized && !trayActive {
		// 静默启动却没登记上托盘图标（开机时外壳还没就绪最常见）：窗口一直藏着就再也找不回来，退到任务栏最小化；
		// 用 SHOWMINNOACTIVE，开机时不改动前台窗口（独立评审发现）
		pShowWindow.Call(hwnd, _SW_SHOWMINNOACTIVE)
	}
	applyFrameless(hwnd)      // 触发边框重算，让去标题栏立即生效（须在子类化之后）
	updatePageZoom(hwnd)      // 客户区定下来了，按它设一次页面缩放：要在打开页面之前；客户区没变时 WM_SIZE 不会来
	paintHostBackground(hwnd) // 整窗铺上启动画面的底色：现身时 WebView 还没上屏的那一两帧不露白
	// 无边框后原生标题栏没了，窗口拖动/最小化/最大化/关闭由前端标题栏经 Bind 桥接驱动
	w.Bind("hostWinDrag", func() { hostStartDrag(hwnd) })
	w.Bind("hostWinMin", func() { hostMinimize(hwnd) })
	w.Bind("hostWinMaxToggle", func() { hostMaximizeToggle(hwnd) })
	w.Bind("hostWinClose", func() { postWindowClose(hwnd) })
	w.Bind("hostWinIsMax", func() bool { return isZoomed(hwnd) })
	w.Bind("hostDblClickTime", func() int { return doubleClickTime() }) // 前端标题栏认双击用的系统双击间隔
	// 关窗确认（见 tray_windows.go 的 onClose、onTrayQuit）：界面报有没有离开就会中断的事、回应一声、收进托盘、停止服务器并退出
	w.Bind("hostPageHeld", func(on bool) { hostPageHeld(on) })
	w.Bind("hostCloseAck", func() { hostCloseAck() })
	w.Bind("hostWinHide", func() { hideToTray(hwnd) })
	w.Bind("hostWinQuit", func() { postTrayQuit(hwnd) })
	// 外部链接（EULA、申请 CurseForge Key、openfrp.net 等）交给系统默认浏览器，不再弹 WebView2 自带的简易窗口：
	// ui/js/core/host.js 的 handOffLinks 拦下点击和 window.open 后调它。页面里谁都能调宿主函数，地址由 openExternalURL 把关，
	// 只认 http / https（见 openurl_windows.go）；后台打开失败时回头叫页面弹报错提示
	w.Bind("hostOpenURL", func(raw string) error {
		return openExternalURL(raw, func(err error) { w.Dispatch(func() { w.Eval(openURLFailedJS(err)) }) })
	})
	// 「设置 → 存储位置」、首次引导的排除项那一页把 frpc 用的文件夹和程序本身加进 / 撤出 Windows 安全中心的排除项（见 defender_windows.go）。
	// 只有这里的页面调得到，没登记进操作层：AI 助手、MCP 碰不到。页面只给 add / remove，加入时后面可以跟着选的组（exe、frpc，
	// 不跟就是全部；参数个数不定，所以写成可变参数），路径由宿主自己定；UAC 等用户点完要一会儿，在后台做，
	// 马上回一句 started 或 busy（上一次还没做完），做完切回界面线程把结果交给页面（window.__mdDefenderDone）
	w.Bind("hostDefenderExclusion", func(action string, groups ...string) (string, error) {
		return startDefenderExclusion(action, groups, hwnd, func(r defenderResult) { w.Dispatch(func() { w.Eval(defenderDoneJS(r)) }) })
	})
	// 要加的那几处（frpc 的两个文件夹和程序本身）：设置页拿来写悬停、和记着的那一组比是不是同一组（或其中一部分），引导页拿来写路径。
	// 页面不自己拼，程序本身是正在跑的这个 exe
	w.Bind("hostDefenderTargets", func() ([]string, error) {
		targets, _, err := defenderTargets()
		return targets, err
	})
	// 鼠标停在链接上时窗口左下角冒出的那条网址（WebView2 的状态栏）关掉，用户的 Ctrl+滚轮、Ctrl+加减号缩放也关掉（作者 2026-11-30 定）：
	// 要在下面打开页面之前设（见 webviewstatusbar_windows.go）。关不掉只记一行日志，窗口照常打开
	applyHostSettings(w)
	// 主窗口导航兜底（A89）：页面绕开上面的外链拦截、让主窗口自己跳走时（脚本改 location、file:// 之类），在 NavigationStarting 里取消，
	// 外部 http/https 交给默认浏览器，别的协议只取消。挡的是主窗口换成别的页面，挡不住请求：取消以后那一笔 GET 照样发到了对方（实测），
	// 所以走到这里的外部地址会被请求两次。iframe 不归它管，新开的窗口也不归它管（读代码得出）；拖进来的文件管不管没验证过。
	if removeNavGuard, err := installWebViewNavGuard(w, url, func(err error) {
		w.Dispatch(func() { w.Eval(openURLFailedJS(err)) })
	}); err != nil {
		log.Println("安装 WebView2 主窗口导航拦截失败:", err)
	} else {
		defer removeNavGuard()
	}
	// 页面画出头两帧（index.html 调 hostReady）：正常启动就现身；静默启动先收进托盘、再撤掉隐身，
	// WebView 已经画过，之后从托盘恢复不白屏。托盘图标没登记上时窗口上面已经最小化到任务栏，不收。
	// 页面没调（加载失败、脚本出错）也不能一直隐身，3 秒兜底。只做一次：以后刷新页面也会调 hostReady。
	readyDone := false
	ready := func() {
		// 每次页面调 hostReady（冷启动、刷新）都按客户区重算一次页面缩放，以读回来的实际缩放为准（见 pagezoom_windows.go 开头）：
		// 这时页面已经画出来了，冷启动时窗口还藏着
		resyncPageZoom(hwnd)
		if readyDone {
			return
		}
		readyDone = true
		if minimized && trayActive {
			hideTrayWindow(hwnd)
		}
		revealWindow(hwnd)
	}
	w.Bind("hostReady", ready)
	go func() {
		time.Sleep(3 * time.Second)
		w.Dispatch(ready)
	}()
	askCloseUI = func(tray bool, running int, quit bool) { w.Eval(closeAskJS(tray, running, quit)) }
	// 退出信号（Ctrl-C / 「退出程序」按钮）线程安全地投递到窗口线程，避免跨线程 Terminate
	go func() {
		<-sig
		postTrayQuit(hwnd)
	}()
	// 本次启动的 ID：前端据此只在冷启动后的第一次页面加载播放启动画面（刷新、托盘恢复都不再播）
	w.Init("window.__MD_BOOT = " + strconv.Quote(bootID) + ";")
	// 今天有没有节日效果（seasonAt，见 season.go）：页面的 ui/js/shell/season.js 照它决定下不下雪。建窗口时算一次
	w.Init("window.__MD_SEASON = " + strconv.Quote(seasonAt(time.Now())) + ";")
	w.Navigate(url)
	w.Run()
	return true
}

// closeAskJS 请界面确认关窗或退出的那一句（ui/js/shell/close-ask.js 接），参数见 askCloseUI。
func closeAskJS(tray bool, running int, quit bool) string {
	return fmt.Sprintf("window.__mdCloseAsk && window.__mdCloseAsk({tray: %t, running: %d, quit: %t})", tray, running, quit)
}
