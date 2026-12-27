package main

// 系统托盘 + 关窗处理：子类化 go-webview2 的窗口过程拦截 WM_CLOSE（最小化到托盘，或有服务器在运行时先确认），
// 挂 Shell_NotifyIcon 托盘图标与右键菜单。所有 Win32 调用均在创建窗口的 UI 线程（消息循环线程）上执行。

import (
	"syscall"
	"time"
	"unsafe"

	"minedeck/internal/app"

	"golang.org/x/sys/windows"
)

const (
	_GWLP_WNDPROC = -4

	_WM_CLOSE   = 0x0010
	_WM_DESTROY = 0x0002
	_WM_APP     = 0x8000

	_WM_LBUTTONUP     = 0x0202
	_WM_LBUTTONDBLCLK = 0x0203
	_WM_RBUTTONUP     = 0x0205

	// 自定义消息
	_WM_TRAYCALLBACK = _WM_APP + 1 // 托盘图标鼠标事件回调
	_WM_APP_QUIT     = _WM_APP + 2 // 线程安全地请求真正退出（供 shutdown、界面问完以后用），不再问
	// 托盘菜单里选中的那一项，wparam 是 _idTray…。不用 WM_COMMAND：go-webview2 的消息循环对每条消息都调 IsDialogMessage，
	// 主窗口拿着焦点时按 Esc、回车，系统会发来编号 2、1 的 WM_COMMAND，正好和下面两项的编号相同，按 Esc 就成了退出
	_WM_TRAYCOMMAND = _WM_APP + 3

	_SW_HIDE    = 0
	_SW_SHOW    = 5
	_SW_RESTORE = 9

	_NIM_ADD     = 0x0
	_NIM_MODIFY  = 0x1
	_NIM_DELETE  = 0x2
	_NIF_MESSAGE = 0x1
	_NIF_ICON    = 0x2
	_NIF_TIP     = 0x4
	_NIF_INFO    = 0x10 // 气泡提示（Windows 10 起显示成系统通知）
	_NIIF_INFO   = 0x1  // 气泡里的图标：信息

	_NIN_BALLOONUSERCLICK = 0x0405 // 用户点了气泡（WM_USER + 5）：打开窗口（随 MineDeck 启动没开成时的那个气泡说「点击查看原因」）

	_MF_STRING       = 0x0
	_TPM_RIGHTBUTTON = 0x2
	_TPM_RETURNCMD   = 0x100

	_IDI_APPLICATION = 32512

	_idTrayOpen = 1
	_idTrayQuit = 2
	_trayUID    = 1
)

var (
	user32t = windows.NewLazySystemDLL("user32.dll")
	shell32 = windows.NewLazySystemDLL("shell32.dll")

	pSetWindowLongPtr      = user32t.NewProc("SetWindowLongPtrW")
	pCallWindowProc        = user32t.NewProc("CallWindowProcW")
	pShowWindow            = user32t.NewProc("ShowWindow")
	pIsWindowVisible       = user32t.NewProc("IsWindowVisible")
	pIsIconic              = user32t.NewProc("IsIconic")
	pSetForegroundWin      = user32t.NewProc("SetForegroundWindow")
	pDestroyWindow         = user32t.NewProc("DestroyWindow")
	pPostMessage           = user32t.NewProc("PostMessageW")
	pLoadIcon              = user32t.NewProc("LoadIconW")
	pCreatePopupMenu       = user32t.NewProc("CreatePopupMenu")
	pAppendMenu            = user32t.NewProc("AppendMenuW")
	pTrackPopupMenu        = user32t.NewProc("TrackPopupMenu")
	pDestroyMenu           = user32t.NewProc("DestroyMenu")
	pGetCursorPos          = user32t.NewProc("GetCursorPos")
	pRegisterWindowMessage = user32t.NewProc("RegisterWindowMessageW")
	pShellNotifyIcon       = shell32.NewProc("Shell_NotifyIconW")

	origWndProc       uintptr
	trayHWND          uintptr
	trayHIcon         uintptr
	trayActive        bool    // 托盘图标是否登记成功（NIM_ADD 返回真）
	taskbarCreatedMsg uintptr // Explorer 重启后广播的消息，用于重新登记图标
	trayCallback      = syscall.NewCallback(trayWndProc)
)

// NOTIFYICONDATAW（Vista+ 完整布局）；cbSize 取本结构体大小，Windows 据此识别版本。
type notifyIconData struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     uintptr
}

type point struct{ X, Y int32 }

// setupTray 子类化 webview 窗口过程并挂上托盘图标。须在创建窗口的 UI 线程调用。
func setupTray(hwnd uintptr) {
	trayHWND = hwnd
	trayHIcon = loadAppIcon(16) // 品牌图标（16px 适配托盘）
	if trayHIcon == 0 {
		trayHIcon, _, _ = pLoadIcon.Call(0, _IDI_APPLICATION) // 兜底：通用应用图标
	}
	idx := _GWLP_WNDPROC // int(-4)；uintptr(idx) 在 64 位上正确符号扩展
	origWndProc, _, _ = pSetWindowLongPtr.Call(hwnd, uintptr(idx), trayCallback)
	if origWndProc == 0 {
		// 子类化失败（返回 0 即未替换成功）：放弃托盘功能，避免后续 CallWindowProc(0) 破坏窗口
		trayHWND = 0
		return
	}
	if p, err := syscall.UTF16PtrFromString("TaskbarCreated"); err == nil {
		taskbarCreatedMsg, _, _ = pRegisterWindowMessage.Call(uintptr(unsafe.Pointer(p)))
	}
	addTrayIcon(hwnd)
}

// trayWndProc 子类化后的窗口过程：拦截关窗/托盘事件/退出请求，其余转交原过程。
func trayWndProc(hwnd, msg, wparam, lparam uintptr) (ret uintptr) {
	// 防御：回调经由 C 边界调入，Go panic 跨边界会直接杀进程且无法被 openWebView 的 recover 捕获
	defer func() { _ = recover() }()
	// Explorer 重启后需重新登记托盘图标（TaskbarCreated 为运行期注册的消息号，故用 if 而非 case）
	if taskbarCreatedMsg != 0 && msg == taskbarCreatedMsg {
		addTrayIcon(hwnd)
	}
	switch msg {
	case _WM_NCCALCSIZE:
		if ret, handled := framelessNCCalcSize(hwnd, wparam, lparam); handled {
			return ret // 去掉标题栏；未接管（wparam==0）则落到默认过程
		}
	case _WM_GETMINMAXINFO: // 最小窗口：客户区 1280×800，屏幕放不下时收到工作区那么大（见 minsize_windows.go）。先让原过程填默认值，再改最小可拖动尺寸
		r, _, _ := pCallWindowProc.Call(origWndProc, hwnd, msg, wparam, lparam)
		applyMinTrackSize(hwnd, lparam)
		return r
	case _WM_SIZE: // 客户区变了（拖大拖小、最大化和还原、换 DPI 以后挪窗口）：原过程让 WebView 铺满新的客户区，最大/最小化还原时按需收进当前工作区，再跟着改页面缩放
		r, _, _ := pCallWindowProc.Call(origWndProc, hwnd, msg, wparam, lparam)
		onWindowSize(hwnd, wparam)
		updatePageZoom(hwnd)
		return r
	case _WM_DPICHANGED: // 挪到 DPI 不同的显示器上、改了显示器缩放：照建议矩形挪窗口、收进那块屏的工作区（最大化的交给系统）；物理大小没变时 WM_SIZE 不来，这里补算一次缩放
		pCallWindowProc.Call(origWndProc, hwnd, msg, wparam, lparam)
		applyDPIChange(hwnd, wparam, lparam)
		updatePageZoom(hwnd)
		return 0
	case _WM_NCLBUTTONDOWN: // 按下标题栏、边框：原过程先把焦点拿到宿主窗口，拖动、拖边都做完才返回，这时把焦点还给页面（见 pagefocus_windows.go）
		r, _, _ := pCallWindowProc.Call(origWndProc, hwnd, msg, wparam, lparam)
		returnPageFocus(hwnd)
		return r
	case _WM_EXITSIZEMOVE: // 拖动、拖边结束：按窗口现在所在显示器的工作区收一次（见 minsize_windows.go 的 fitAfterMoveSize）
		r, _, _ := pCallWindowProc.Call(origWndProc, hwnd, msg, wparam, lparam)
		fitAfterMoveSize(hwnd)
		return r
	case _WM_DISPLAYCHANGE, _WM_SETTINGCHANGE: // 换分辨率、接拔显示器、挪任务栏：窗口大小不在范围里了就收一次（见 minsize_windows.go 的 refitWindow）
		r, _, _ := pCallWindowProc.Call(origWndProc, hwnd, msg, wparam, lparam)
		if msg == _WM_DISPLAYCHANGE || wparam == _SPI_SETWORKAREA {
			refitWindow(hwnd)
		}
		return r
	case _WM_CLOSE: // 窗口的 ×（前端经 hostWinClose 投递）、Alt+F4、任务栏「关闭窗口」都到这里
		switch onClose(time.Now(), isWindowVisible(hwnd)) {
		case closeToTray:
			pShowWindow.Call(hwnd, _SW_HIDE)
			// 第一次这样缩到托盘：弹一条系统通知说程序还开着
			trayHintOnce(hwnd)
			return 0 // 吞掉关闭：仅隐藏到托盘，服务器继续运行
		case closeConfirm:
			if isIconic(hwnd) { // 在任务栏上关一个最小化着的窗口：先还原并置前，确认框才看得见
				restoreWindow(hwnd)
			}
			return 0 // 吞掉关闭：界面弹确认框，用户选了再经 hostWinHide / hostWinQuit 回来
		}
		// closeDefault → 落到原过程（销毁窗口 → 退出）
	case _WM_TRAYCOMMAND:
		onTrayCommand(hwnd, wparam)
		return 0
	case _WM_TRAYCALLBACK:
		switch lparam {
		case _WM_LBUTTONUP, _WM_LBUTTONDBLCLK, _NIN_BALLOONUSERCLICK:
			restoreWindow(hwnd)
		case _WM_RBUTTONUP:
			showTrayMenu(hwnd)
		}
		return 0
	case _WM_APP_QUIT:
		removeTrayIcon()
		pDestroyWindow.Call(hwnd) // → WM_DESTROY → webview.Terminate() → Run 退出
		return 0
	case _WM_DESTROY:
		removeTrayIcon() // 兜底：无论何路径退出都清掉托盘图标
	}
	r, _, _ := pCallWindowProc.Call(origWndProc, hwnd, msg, wparam, lparam)
	return r
}

// ---- 关窗确认 ----
// 没开「最小化到托盘」时点 × 会退出程序、停掉所有服务器。有服务器在运行时先请界面问一声
// （最小化到托盘 / 停止服务器并退出 / 取消），没有服务器在跑就照旧直接关。
// 界面正在上传文件时，关窗、托盘菜单的「全部停止并退出」都会断掉它，这时不管有没有服务器在跑，也先请界面问（文件正在上传）。

type closeAction int

const (
	closeDefault closeAction = iota // 交给原窗口过程：销毁窗口 → 程序退出（停掉服务器）
	closeToTray                     // 隐藏到托盘，服务器继续运行
	closeConfirm                    // 先请界面弹确认框
)

// closeAckTimeout 请界面确认后等它回应的时长：页面失联（没加载完、脚本出错）时，超时后的下一次关窗直接退出，不把窗口困住
const closeAckTimeout = 3 * time.Second

var (
	runningServers func() int // 正在运行（含启动中、停止中）的服务器台数，由 main 注入
	// askCloseUI 请界面弹确认框，由 openWebView 注入（WebView2 建好之后才有）。quit：从托盘菜单选的「全部停止并退出」，界面问完上传就直接退，不再问关窗
	askCloseUI func(tray bool, running int, quit bool)
	closeAsk   closeAsker
	// pageHeld 界面说有离开就会中断的事（文件管理正在上传，见 hostPageHeld）。只在窗口线程上读写（同 closeAsk）
	pageHeld bool
)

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

// onClose 处理一次 WM_CLOSE：要确认时顺带把请求发给界面。visible：窗口当前显示着（含最小化）。
// 窗口藏着时（-minimized 静默启动后没开托盘开关）收到的关闭多半来自别的程序（taskkill、安装程序），
// 用户看不见确认框，照旧直接退出（会先停掉服务器）。
func onClose(now time.Time, visible bool) closeAction {
	minToTray := app.GetConfig().MinimizeToTray
	running := 0
	if !(minToTray && trayActive) {
		running = countRunning()
	}
	act := decideClose(minToTray, trayActive, running, pageHeld, askCloseUI != nil && visible && closeAsk.usable(now))
	if act == closeConfirm {
		requestClose(now, running, false)
	}
	return act
}

// onTrayQuit 处理托盘菜单的「全部停止并退出」，返回 true 时先不退、已经请界面去问了。只有界面正在上传文件时才问，
// 问之前先用 show 把窗口显示出来（收在托盘里、最小化着时看不见框）；没有在上传、界面问不了、上一次问了没有回音，都照旧直接退出。
func onTrayQuit(now time.Time, show func()) bool {
	if !pageHeld || askCloseUI == nil || !closeAsk.usable(now) {
		return false
	}
	show()
	requestClose(now, countRunning(), true)
	return true
}

// requestClose 请界面确认，记下是什么时候请的。
func requestClose(now time.Time, running int, quit bool) {
	// 还在等上一次回应时连点关闭不重新计时：页面失联时要让超时走得到，不把窗口困住
	if closeAsk.askedAt.IsZero() || closeAsk.acked || now.Sub(closeAsk.askedAt) >= closeAskStale {
		closeAsk.askedAt = now
	}
	closeAsk.acked = false
	askCloseUI(trayActive, running, quit)
}

func countRunning() int {
	if runningServers == nil {
		return 0
	}
	return runningServers()
}

func isWindowVisible(hwnd uintptr) bool { r, _, _ := pIsWindowVisible.Call(hwnd); return r != 0 }
func isIconic(hwnd uintptr) bool        { r, _, _ := pIsIconic.Call(hwnd); return r != 0 }

// hostCloseAck 界面收到确认请求后回一声（前端 __mdCloseAsk 里调）。
func hostCloseAck() { closeAsk.acked = true }

// hostPageHeld 界面告诉宿主有没有离开就会中断的事（ui/js/core/host.js 的 reportHeld）：从没有变成有、从有变回没有时各报一次，
// 每次加载页面先报一次没有。页面崩溃、卡死来不及报「没有」的，由上面的回执超时兜底，不会一直关不掉。
func hostPageHeld(on bool) { pageHeld = on }

// hideToTray 确认框里选了「最小化到托盘」：托盘图标在就收进托盘，不在就退一步最小化到任务栏。
func hideToTray(hwnd uintptr) {
	if trayActive {
		pShowWindow.Call(hwnd, _SW_HIDE)
		trayHintOnce(hwnd)
	} else {
		pShowWindow.Call(hwnd, _SW_MINIMIZE)
	}
}

// 第一次点关闭按钮把窗口缩到托盘时的系统通知（可用性走查 R17）：以前窗口一下就没了，窗口里、系统里都不说程序还开着。
// 只提醒一次，记在配置里（app.TrayHintOnce）；静默启动（-minimized）直接进托盘不算，不走这里。
const (
	trayHintTitle = "MineDeck 还在运行"
	trayHintText  = "窗口收到了托盘里，服务器照常运行。点托盘图标打开窗口；要退出，右键托盘图标选「全部停止并退出」，或者点窗口左下角的「退出」。"
)

// trayHintOnce 第一次缩到托盘时弹一条系统通知（托盘图标的气泡，Windows 10 起显示成通知）。
func trayHintOnce(hwnd uintptr) {
	app.TrayHintOnce(func() bool { return showTrayBalloon(hwnd, trayHintTitle, trayHintText) })
}

// showTrayBalloon 在托盘图标上弹气泡提示，返回弹没弹出来（托盘图标不在时为假）。
func showTrayBalloon(hwnd uintptr, title, text string) bool {
	if !trayActive {
		return false
	}
	nid := &notifyIconData{HWnd: hwnd, UID: _trayUID, UFlags: _NIF_INFO, DwInfoFlags: _NIIF_INFO}
	nid.CbSize = uint32(unsafe.Sizeof(*nid))
	t, err1 := syscall.UTF16FromString(title)
	m, err2 := syscall.UTF16FromString(text)
	if err1 != nil || err2 != nil {
		return false
	}
	copy(nid.SzInfoTitle[:len(nid.SzInfoTitle)-1], t)
	copy(nid.SzInfo[:len(nid.SzInfo)-1], m)
	r, _, _ := pShellNotifyIcon.Call(_NIM_MODIFY, uintptr(unsafe.Pointer(nid)))
	return r != 0
}

// restoreWindow 从托盘/最小化恢复窗口并置前。
func restoreWindow(hwnd uintptr) {
	pShowWindow.Call(hwnd, _SW_SHOW)
	pShowWindow.Call(hwnd, _SW_RESTORE)
	pSetForegroundWin.Call(hwnd)
}

// showForAsk 要在界面里弹框：收在托盘里、最小化着的先恢复；已经开着的只置前，不动大小（最大化着的时候 SW_RESTORE 会把它缩回去）。
func showForAsk(hwnd uintptr) {
	if !isWindowVisible(hwnd) || isIconic(hwnd) {
		restoreWindow(hwnd)
		return
	}
	pSetForegroundWin.Call(hwnd)
}

// showTrayMenu 在光标处弹出托盘右键菜单。
func showTrayMenu(hwnd uintptr) {
	menu, _, _ := pCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer pDestroyMenu.Call(menu)
	appendItem := func(id uintptr, text string) {
		p, err := syscall.UTF16PtrFromString(text)
		if err != nil {
			return
		}
		pAppendMenu.Call(menu, _MF_STRING, id, uintptr(unsafe.Pointer(p)))
	}
	appendItem(_idTrayOpen, "打开 MineDeck")
	appendItem(_idTrayQuit, "全部停止并退出")

	var pt point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWin.Call(hwnd) // MSDN 要求：否则菜单在点击别处时不会消失
	cmd, _, _ := pTrackPopupMenu.Call(menu, _TPM_RIGHTBUTTON|_TPM_RETURNCMD,
		uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	if cmd != 0 { // 0 是没选（点了别处）。选中的那一项投给窗口，等菜单收掉再办
		pPostMessage.Call(hwnd, _WM_TRAYCOMMAND, cmd, 0)
	}
}

// onTrayCommand 办托盘菜单里选中的那一项。
func onTrayCommand(hwnd, id uintptr) {
	switch id {
	case _idTrayOpen:
		restoreWindow(hwnd)
	case _idTrayQuit:
		if onTrayQuit(time.Now(), func() { showForAsk(hwnd) }) {
			return
		}
		removeTrayIcon()
		pDestroyWindow.Call(hwnd)
	}
}

func newNID(hwnd uintptr) *notifyIconData {
	nid := &notifyIconData{
		HWnd:             hwnd,
		UID:              _trayUID,
		UFlags:           _NIF_MESSAGE | _NIF_ICON | _NIF_TIP,
		UCallbackMessage: _WM_TRAYCALLBACK,
		HIcon:            trayHIcon,
	}
	nid.CbSize = uint32(unsafe.Sizeof(*nid))
	tip, err := syscall.UTF16FromString("MineDeck · MC 一键开服")
	if err == nil {
		copy(nid.SzTip[:len(nid.SzTip)-1], tip)
	}
	return nid
}

func addTrayIcon(hwnd uintptr) {
	nid := newNID(hwnd)
	r, _, _ := pShellNotifyIcon.Call(_NIM_ADD, uintptr(unsafe.Pointer(nid)))
	if r == 0 { // 别的程序广播了 TaskbarCreated、图标其实还在：重复 ADD 会失败，改成 MODIFY 再确认一次
		r, _, _ = pShellNotifyIcon.Call(_NIM_MODIFY, uintptr(unsafe.Pointer(nid)))
	}
	trayActive = r != 0 // 登记失败时（外壳未就绪等）关窗最小化会退化为正常退出，不困住窗口
}

func removeTrayIcon() {
	if trayHWND == 0 {
		return
	}
	nid := &notifyIconData{HWnd: trayHWND, UID: _trayUID}
	nid.CbSize = uint32(unsafe.Sizeof(*nid))
	pShellNotifyIcon.Call(_NIM_DELETE, uintptr(unsafe.Pointer(nid)))
}

// hideTrayWindow 隐藏窗口（-minimized 随开机自启静默启动时用）。
func hideTrayWindow(hwnd uintptr) { pShowWindow.Call(hwnd, _SW_HIDE) }

// postTrayQuit 线程安全地请求 GUI 退出（PostMessageW 投递到窗口所属线程）。
func postTrayQuit(hwnd uintptr) { pPostMessage.Call(hwnd, _WM_APP_QUIT, 0, 0) }
