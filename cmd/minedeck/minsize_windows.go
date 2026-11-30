package main

// 窗口大小（后端改动清单 B2-01，规格见 design-system/MASTER.md 第 4.1 节）。新界面只按 1280×800 设计，
// 这也是默认窗口和最小窗口的大小。说的是客户区，也就是网页铺满的那一块：frameless_windows.go 去掉了标题栏，
// 左、右、下三边的缩放边框还在（大半看不见），整个窗口矩形比客户区多出这三条边。
// 屏幕的工作区（任务栏以外）放不下 1280×800 时，最小客户区收到工作区那么大；页面仍按 1280×800 排，
// 由 pagezoom_windows.go 用 WebView2 的页面缩放整页等比缩小。这里只管「最小能拖到多小」，不锁宽高比。
//
// 三种像素别混：
//   - 物理像素：屏幕上实际的像素。进程声明了 Per-Monitor v2 的 DPI 感知（dpi_windows.go），Win32 接口给的、收的都是它。
//     这个文件里的函数，参数和返回值除了标明的以外都是物理像素。
//   - 逻辑像素：物理像素 × 96 ÷ 窗口所在显示器的 DPI，也就是 100% 缩放下的像素。1280×800 指的是逻辑像素。
//   - CSS 像素：网页里量到的像素，等于逻辑像素 ÷ 页面缩放（pagezoom_windows.go）。
//
// 几处接法：
//   - 子类化的窗口过程里接 WM_GETMINMAXINFO（tray_windows.go），先让 go-webview2 的原过程填默认值，再改 ptMinTrackSize。
//     系统每次改窗口大小以前都来问（用户拖动，程序 SetWindowPos 也一样），所以挪到 DPI 不同的屏幕上、工作区变了都跟着变。
//     没用 go-webview2 的 SetSize(…, HintMin)：它只在调用那一刻存一个固定的物理像素值，换屏幕后就不对了。
//   - 默认窗口：go-webview2 建窗时只能给个大小、在整块主屏（连任务栏在内）上居中，屏幕放不下时会压到任务栏上。
//     建好以后按窗口实际所在显示器的 DPI 和工作区重摆一次（placeInitialWindow），这时窗口还隐身着（hiddenstart_windows.go），看不见这一下。
//   - 工作区变了（换分辨率、接拔显示器、挪任务栏）：窗口大小不在「最小客户区到工作区」这个范围里了就收一次（refitWindow）。
//   - 换 DPI（挪到 DPI 不同的显示器上、改了显示器缩放）：照系统给的建议矩形挪窗口，逻辑大小不变（applyDPIChange）。

import "unsafe"

const (
	_WM_SIZE          = 0x0005
	_WM_SETTINGCHANGE = 0x001A
	_WM_GETMINMAXINFO = 0x0024
	_WM_DISPLAYCHANGE = 0x007E
	_WM_DPICHANGED    = 0x02E0

	_SPI_SETWORKAREA = 0x002F // WM_SETTINGCHANGE 的 wparam：工作区变了

	_SM_CXSIZEFRAME = 32 // _SM_CYSIZEFRAME、_SM_CXPADDEDBORDER 在 frameless_windows.go

	_MONITOR_DEFAULTTONEAREST = 2

	// 页面的设计尺寸，也是默认和最小的客户区（逻辑像素）。
	designW = 1280
	designH = 800
)

var (
	pMonitorFromWindow = user32t.NewProc("MonitorFromWindow")
	pGetMonitorInfo    = user32t.NewProc("GetMonitorInfoW")
	pGetWindowRect     = user32t.NewProc("GetWindowRect")
	pGetClientRect     = user32t.NewProc("GetClientRect")
)

// minMaxInfo 即 Win32 的 MINMAXINFO。
type minMaxInfo struct {
	Reserved     point
	MaxSize      point
	MaxPosition  point
	MinTrackSize point
	MaxTrackSize point
}

// monitorInfo 即 Win32 的 MONITORINFO。
type monitorInfo struct {
	CbSize  uint32
	Monitor nccRect
	Work    nccRect
	Flags   uint32
}

// frameInsets 没最大化时窗口矩形比客户区多出来的三条边：左、右、下各一条缩放边框，顶上没有（标题栏去掉了）。
type frameInsets struct{ Left, Right, Bottom int32 }

// logicalToPhysical 逻辑像素换成 dpi 下的物理像素，向上取整：换回逻辑像素时不会比原来小，
// 1280 宽的客户区不会因为舍入变成 1279.7、让页面缩小一丁点。dpi 取不到（0）按 96 算。
func logicalToPhysical(v int32, dpi uint32) int32 {
	if dpi == 0 {
		dpi = 96
	}
	return int32((int64(v)*int64(dpi) + 95) / 96)
}

// minClientSize 最小客户区，也是默认窗口的客户区：1280×800 按 dpi 换算，再收到工作区以内。
// workW、workH 取不到（≤0）就不收。
func minClientSize(dpi uint32, workW, workH int32) (w, h int32) {
	w, h = logicalToPhysical(designW, dpi), logicalToPhysical(designH, dpi)
	if workW > 0 {
		w = min(w, workW)
	}
	if workH > 0 {
		h = min(h, workH)
	}
	return w, h
}

// minTrackSize 最小可拖动的窗口大小。WM_GETMINMAXINFO 要的是整个窗口矩形，所以是最小客户区加上三条缩放边框。
// 工作区放不下时客户区刚好铺满工作区，三条边框伸到工作区外面：那几像素本来就看不见，最大化的窗口也是这样伸出去的。
func minTrackSize(dpi uint32, workW, workH int32, in frameInsets) (w, h int32) {
	w, h = minClientSize(dpi, workW, workH)
	return w + in.Left + in.Right, h + in.Bottom
}

// windowForClient 客户区左上角在 (x, y)、大小 w×h 时的窗口矩形。
func windowForClient(x, y, w, h int32, in frameInsets) nccRect {
	return nccRect{Left: x - in.Left, Top: y, Right: x + w + in.Right, Bottom: y + h + in.Bottom}
}

// defaultWindowRect 默认窗口：客户区和最小客户区一样大，在工作区里居中。
func defaultWindowRect(dpi uint32, work nccRect, in frameInsets) nccRect {
	workW, workH := work.Right-work.Left, work.Bottom-work.Top
	w, h := minClientSize(dpi, workW, workH)
	return windowForClient(work.Left+(workW-w)/2, work.Top+(workH-h)/2, w, h, in)
}

// fitWindowRect 工作区变了以后窗口该怎么摆：客户区比最小客户区小（工作区又变大了）就放大到最小客户区，
// 比工作区大就收到工作区那么大，大小改了再挪进工作区。大小本来就在范围里的不动，返回 false：用户自己摆的位置不去改。
func fitWindowRect(win nccRect, dpi uint32, work nccRect, in frameInsets) (nccRect, bool) {
	workW, workH := work.Right-work.Left, work.Bottom-work.Top
	if workW <= 0 || workH <= 0 {
		return win, false
	}
	x, y := win.Left+in.Left, win.Top
	w, h := win.Right-in.Right-x, win.Bottom-in.Bottom-y
	minW, minH := minClientSize(dpi, workW, workH) // 收过，不会比工作区大
	tw, th := min(max(w, minW), workW), min(max(h, minH), workH)
	if tw == w && th == h {
		return win, false
	}
	x = min(max(x, work.Left), work.Right-tw)
	y = min(max(y, work.Top), work.Bottom-th)
	return windowForClient(x, y, tw, th, in), true
}

// windowDPI 窗口所在显示器的 DPI（Win10 1607+）；取不到返回 0。
func windowDPI(hwnd uintptr) uint32 {
	if pGetDpiForWindow.Find() != nil {
		return 0
	}
	dpi, _, _ := pGetDpiForWindow.Call(hwnd)
	return uint32(dpi)
}

// monitorWorkArea 窗口所在显示器（和窗口重叠最多的那块）的工作区，去掉了任务栏，虚拟屏幕坐标；取不到时 ok 为 false。
func monitorWorkArea(hwnd uintptr) (work nccRect, ok bool) {
	mon, _, _ := pMonitorFromWindow.Call(hwnd, _MONITOR_DEFAULTTONEAREST)
	if mon == 0 {
		return nccRect{}, false
	}
	var mi monitorInfo
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	if r, _, _ := pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return nccRect{}, false
	}
	return mi.Work, mi.Work.Right > mi.Work.Left && mi.Work.Bottom > mi.Work.Top
}

// windowFrameInsets dpi 下的三条缩放边框：缩放边框加附加边框，默认过程处理 WM_NCCALCSIZE 时就按这两样收
// （TestFramelessNCCalcSize 在真窗口上核对）。最大化的窗口四边各伸出屏幕这么宽，maximizedTopInset 用的也是它。
func windowFrameInsets(dpi uint32) frameInsets {
	pad := sysMetric(_SM_CXPADDEDBORDER, dpi)
	x := sysMetric(_SM_CXSIZEFRAME, dpi) + pad
	return frameInsets{Left: x, Right: x, Bottom: sysMetric(_SM_CYSIZEFRAME, dpi) + pad}
}

// setWindowRect 把窗口挪到 r、改成 r 那么大，不激活、不调层次（开机静默启动时不抢焦点）。
// 坐标可以是负的：int32 转 uintptr 带符号扩展，系统按 int 读回来还是原来的数。
func setWindowRect(hwnd uintptr, r nccRect) {
	pSetWindowPos.Call(hwnd, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top),
		_SWP_NOZORDER|_SWP_NOACTIVATE)
}

// applyMinTrackSize 处理 WM_GETMINMAXINFO：原过程填完之后调用，把最小可拖动尺寸改成上面算出来的。
func applyMinTrackSize(hwnd, lparam uintptr) {
	if lparam == 0 {
		return
	}
	// lparam 由系统指向一个 MINMAXINFO，本次消息处理期间有效。经 &lparam 取指针，免得 go vet 报
	// 「possible misuse of unsafe.Pointer」（同 frameless_windows.go 里对 WM_NCCALCSIZE 的写法，缘由写在那里）。
	mmi := *(**minMaxInfo)(unsafe.Pointer(&lparam))
	work, _ := monitorWorkArea(hwnd) // 取不到是零值，就不收
	dpi := windowDPI(hwnd)
	w, h := minTrackSize(dpi, work.Right-work.Left, work.Bottom-work.Top, windowFrameInsets(dpi))
	mmi.MinTrackSize = point{X: w, Y: h}
}

// placeInitialWindow 建好窗口以后摆默认的大小和位置（见文件开头）。须在子类化（setupTray）之后调：
// 这次改大小经过的 WM_NCCALCSIZE、WM_GETMINMAXINFO 要走去标题栏和最小尺寸那两段。
func placeInitialWindow(hwnd uintptr) {
	work, ok := monitorWorkArea(hwnd)
	if !ok {
		return
	}
	dpi := windowDPI(hwnd)
	setWindowRect(hwnd, defaultWindowRect(dpi, work, windowFrameInsets(dpi)))
}

// refitWindow 工作区变了（WM_DISPLAYCHANGE、WM_SETTINGCHANGE 的 SPI_SETWORKAREA）以后调。
// 最大化的不管，由系统铺满新的工作区；最小化的也不管，这时取到的窗口矩形不是还原以后的大小。
func refitWindow(hwnd uintptr) {
	if isIconic(hwnd) || isZoomed(hwnd) {
		return
	}
	work, ok := monitorWorkArea(hwnd)
	if !ok {
		return
	}
	var win nccRect
	if r, _, _ := pGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&win))); r == 0 {
		return
	}
	dpi := windowDPI(hwnd)
	if r, changed := fitWindowRect(win, dpi, work, windowFrameInsets(dpi)); changed {
		setWindowRect(hwnd, r)
	}
}

// applyDPIChange 处理 WM_DPICHANGED：照 lparam 给的建议矩形（新 DPI 下、逻辑大小不变）挪窗口。
// 微软的文档要 Per-Monitor 感知的程序自己这样做；以前程序里和 go-webview2 里都没接这条消息，直接交给默认过程。
// 建议矩形按比例缩放，客户区要是因为舍入比新 DPI 下的最小客户区小一两像素：SetWindowPos 改大小要过默认过程的
// WM_WINDOWPOSCHANGING，它会再问一次 WM_GETMINMAXINFO，把大小拉回最小尺寸。最小化的窗口不动。
func applyDPIChange(hwnd, lparam uintptr) {
	if lparam == 0 || isIconic(hwnd) {
		return
	}
	// lparam 由系统指向一个 RECT，本次消息处理期间有效（经 &lparam 取指针的缘由同上）；先抄一份再用
	r := **(**nccRect)(unsafe.Pointer(&lparam))
	setWindowRect(hwnd, r)
}
