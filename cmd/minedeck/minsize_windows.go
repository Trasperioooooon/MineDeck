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
//   - 换 DPI（挪到 DPI 不同的显示器上、改了显示器缩放）：照系统给的建议矩形挪窗口，逻辑大小不变，但大小收进建议矩形所在那块
//     显示器的工作区（applyDPIChange）。外接屏 100%、笔记本 150% 最常见：1280×800 逻辑像素在笔记本上是 1920×1200 物理像素，
//     比它的工作区还高，照搬的话底下两百多像素伸到任务栏后面。用户正拖着窗口时只改大小、不改位置，免得和拖动打架。
//     最大化的窗口不照建议矩形摆，交给系统铺满，只按新 DPI 重算一次顶边的缩进。
//   - 拖动、拖边结束（WM_EXITSIZEMOVE）：按窗口现在所在显示器的工作区把大小收进范围；大小改了，或者这一路换过 DPI，
//     再把位置挪进工作区（fitAfterMoveSize）。DPI 相同、大小不同的两块屏之间拖也靠这一步：拖到小屏上收小、整页缩小，拖回大屏放回 1280×800。
//   - 最大化或最小化以后还原（WM_SIZE 的 SIZE_RESTORED）：期间如果换过 DPI、工作区变过，或换了显示器（如 Win+Shift+方向键），
//     还原时把大小和位置一并收进当前显示器的工作区（onWindowSize）；用户拖标题栏拉出最大化时推迟到拖完（WM_EXITSIZEMOVE）再收。

import "unsafe"

const (
	_WM_SIZE          = 0x0005
	_WM_SETTINGCHANGE = 0x001A
	_WM_GETMINMAXINFO = 0x0024
	_WM_DISPLAYCHANGE = 0x007E
	_WM_EXITSIZEMOVE  = 0x0232
	_WM_DPICHANGED    = 0x02E0

	_SIZE_RESTORED  = 0
	_SIZE_MINIMIZED = 1
	_SIZE_MAXIMIZED = 2

	_SPI_SETWORKAREA = 0x002F // WM_SETTINGCHANGE 的 wparam：工作区变了

	_SM_CXSIZEFRAME = 32 // _SM_CYSIZEFRAME、_SM_CXPADDEDBORDER 在 frameless_windows.go

	_MONITOR_DEFAULTTONEAREST = 2

	_GUI_INMOVESIZE = 0x0002 // GUITHREADINFO.flags：线程的活动窗口正在移动或改大小的循环里

	// 页面的设计尺寸，也是默认和最小的客户区（逻辑像素）。
	designW = 1280
	designH = 800
)

var (
	pMonitorFromWindow = user32t.NewProc("MonitorFromWindow")
	pMonitorFromRect   = user32t.NewProc("MonitorFromRect")
	pGetMonitorInfo    = user32t.NewProc("GetMonitorInfoW")
	pGetWindowRect     = user32t.NewProc("GetWindowRect")
	pGetClientRect     = user32t.NewProc("GetClientRect")
	pGetGUIThreadInfo  = user32t.NewProc("GetGUIThreadInfo")

	// 只在窗口线程上读写。
	dpiChangedInMove bool           // 这一次拖动的路上换过 DPI：拖完要把位置也挪进工作区
	zoomedOrIconic   bool           // 窗口正处在最大化或最小化里
	zoomedMon        uintptr        // 进最大化或最小化那一刻所在的显示器
	dirtyWhileZoomed bool           // 最大化或最小化期间换过 DPI 或工作区变过：还原时要把位置也收进工作区
	minTrackOverride *minTrackBasis // 换 DPI 那一下摆窗口时，最小尺寸按建议矩形所在的显示器量（见 applyDPIChange）
)

// minTrackBasis 量最小尺寸用的 DPI 和工作区。
type minTrackBasis struct {
	dpi  uint32
	work nccRect
}

// guiThreadInfo 即 Win32 的 GUITHREADINFO（64 位布局）。
type guiThreadInfo struct {
	CbSize                                                                     uint32
	Flags                                                                      uint32
	HwndActive, HwndFocus, HwndCapture, HwndMenuOwner, HwndMoveSize, HwndCaret uintptr
	RcCaret                                                                    nccRect
}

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

// clientOf 窗口矩形 win 的客户区：左上角和大小。
func clientOf(win nccRect, in frameInsets) (x, y, w, h int32) {
	x, y = win.Left+in.Left, win.Top
	return x, y, win.Right - in.Right - x, win.Bottom - in.Bottom - y
}

// emptyRect 矩形是不是空的（工作区取不到时是零值）。
func emptyRect(r nccRect) bool { return r.Right <= r.Left || r.Bottom <= r.Top }

// clampWindowSize 把窗口大小收进「最小客户区到工作区」：比最小客户区小就放大，比工作区大就收小，客户区左上角不动。
// 工作区是空的就不动。
func clampWindowSize(win nccRect, dpi uint32, work nccRect, in frameInsets) nccRect {
	if emptyRect(work) {
		return win
	}
	workW, workH := work.Right-work.Left, work.Bottom-work.Top
	x, y, w, h := clientOf(win, in)
	minW, minH := minClientSize(dpi, workW, workH) // 收过，不会比工作区大
	return windowForClient(x, y, min(max(w, minW), workW), min(max(h, minH), workH), in)
}

// moveIntoWorkArea 大小不变，把窗口挪到客户区整个落在工作区里，已经在里面的不动。客户区比工作区还大的那一边贴着工作区的左边、上边。
// 工作区是空的就不动。
func moveIntoWorkArea(win nccRect, work nccRect, in frameInsets) nccRect {
	if emptyRect(work) {
		return win
	}
	x, y, w, h := clientOf(win, in)
	x = max(min(x, work.Right-w), work.Left)
	y = max(min(y, work.Bottom-h), work.Top)
	return windowForClient(x, y, w, h, in)
}

// fitWindowRect 窗口该怎么摆：大小先收进「最小客户区到工作区」；大小改了，或者 place 为真，再挪进工作区。
// place 为假、大小本来就在范围里的不动，返回 false：用户自己摆的位置不去改。
func fitWindowRect(win nccRect, dpi uint32, work nccRect, in frameInsets, place bool) (nccRect, bool) {
	if emptyRect(work) {
		return win, false
	}
	r := clampWindowSize(win, dpi, work, in)
	if r != win || place {
		r = moveIntoWorkArea(r, work, in)
	}
	return r, r != win
}

// dpiChangeRect 换 DPI 时窗口该摆在哪：suggested 是系统给的建议矩形，work 是它所在那块显示器的工作区，dpi 是新 DPI。
// 大小收进新 DPI 下的「最小客户区到工作区」。moving（用户正拖着窗口）时不改位置，拖完由 fitAfterMoveSize 再挪；别的时候顺带挪进工作区。
func dpiChangeRect(suggested nccRect, dpi uint32, work nccRect, in frameInsets, moving bool) nccRect {
	if moving {
		return clampWindowSize(suggested, dpi, work, in)
	}
	r, _ := fitWindowRect(suggested, dpi, work, in, true)
	return r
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
	return workAreaOf(mon)
}

// workAreaForRect 和矩形 r 重叠最多的那块显示器的工作区；取不到时 ok 为 false。
func workAreaForRect(r nccRect) (work nccRect, ok bool) {
	mon, _, _ := pMonitorFromRect.Call(uintptr(unsafe.Pointer(&r)), _MONITOR_DEFAULTTONEAREST)
	return workAreaOf(mon)
}

func workAreaOf(mon uintptr) (work nccRect, ok bool) {
	if mon == 0 {
		return nccRect{}, false
	}
	var mi monitorInfo
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	if r, _, _ := pGetMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return nccRect{}, false
	}
	return mi.Work, !emptyRect(mi.Work)
}

// inMoveSizeLoop 窗口这会儿是不是在用户拖动、拖边的循环里（GetGUIThreadInfo 的 GUI_INMOVESIZE，看的是本线程）。取不到按不在算。
func inMoveSizeLoop(hwnd uintptr) bool {
	var gti guiThreadInfo
	gti.CbSize = uint32(unsafe.Sizeof(gti))
	if r, _, _ := pGetGUIThreadInfo.Call(uintptr(currentUIThreadID()), uintptr(unsafe.Pointer(&gti))); r == 0 {
		return false
	}
	return gti.Flags&_GUI_INMOVESIZE != 0 && gti.HwndMoveSize == hwnd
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
	basis := minTrackBasis{dpi: windowDPI(hwnd)}
	basis.work, _ = monitorWorkArea(hwnd) // 取不到是零值，就不收
	if minTrackOverride != nil {
		basis = *minTrackOverride
	}
	w, h := minTrackSize(basis.dpi, basis.work.Right-basis.work.Left, basis.work.Bottom-basis.work.Top, windowFrameInsets(basis.dpi))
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

// refitWindow 工作区变了（WM_DISPLAYCHANGE、WM_SETTINGCHANGE 的 SPI_SETWORKAREA）以后调：大小不在范围里了才收、才挪；
// 正最大化或最小化着时先记下，等还原回来再把窗口收进当时的工作区。
func refitWindow(hwnd uintptr) {
	if isIconic(hwnd) || isZoomed(hwnd) {
		dirtyWhileZoomed = true
		return
	}
	fitToWorkArea(hwnd, false)
}

// fitAfterMoveSize 拖动、拖边结束（WM_EXITSIZEMOVE）以后调：大小收进窗口现在所在显示器的范围；大小改了，
// 或者这一路换过 DPI（applyDPIChange 拖着的时候只改了大小），再把位置挪进工作区。
func fitAfterMoveSize(hwnd uintptr) {
	place := dpiChangedInMove
	dpiChangedInMove = false
	fitToWorkArea(hwnd, place)
}

// restoreNeedsPlace 最大化或最小化以后还原时，要不要顺带把窗口位置也收进当前显示器的工作区
// （大小无论如何都会收进「最小客户区到工作区」）：期间换过 DPI 或工作区变过，或者还原时已不在原来的显示器上，都要收。
func restoreNeedsPlace(dirty bool, prevMon, curMon uintptr) bool {
	return dirty || (prevMon != 0 && curMon != 0 && curMon != prevMon)
}

// onWindowSize 处理 WM_SIZE 里的最大化、最小化和还原：记下进最大/最小化时的显示器，还原时把窗口收进当前显示器的工作区。
func onWindowSize(hwnd, wparam uintptr) {
	switch wparam {
	case _SIZE_MAXIMIZED, _SIZE_MINIMIZED:
		if !zoomedOrIconic {
			zoomedOrIconic = true
			zoomedMon, _, _ = pMonitorFromWindow.Call(hwnd, _MONITOR_DEFAULTTONEAREST)
		}
	case _SIZE_RESTORED:
		if !zoomedOrIconic && !dirtyWhileZoomed {
			return
		}
		curMon, _, _ := pMonitorFromWindow.Call(hwnd, _MONITOR_DEFAULTTONEAREST)
		place := restoreNeedsPlace(dirtyWhileZoomed, zoomedMon, curMon)
		zoomedOrIconic, dirtyWhileZoomed, zoomedMon = false, false, 0
		if inMoveSizeLoop(hwnd) {
			if place {
				dpiChangedInMove = true
			}
			return
		}
		fitToWorkArea(hwnd, place)
	}
}

// fitToWorkArea 按窗口所在显示器的工作区和 DPI 摆一次窗口（fitWindowRect）。
// 最大化的不管，由系统铺满工作区；最小化的也不管，这时取到的窗口矩形不是还原以后的大小；若要求重摆位置则记下来等还原时做。
func fitToWorkArea(hwnd uintptr, place bool) {
	if isIconic(hwnd) || isZoomed(hwnd) {
		if place {
			dirtyWhileZoomed = true
		}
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
	if r, changed := fitWindowRect(win, dpi, work, windowFrameInsets(dpi), place); changed {
		setWindowRect(hwnd, r)
	}
}

// applyDPIChange 处理 WM_DPICHANGED（挪到 DPI 不同的显示器上、改了显示器缩放）。微软的文档要 Per-Monitor 感知的程序自己按 lparam 给的
// 建议矩形挪窗口（ICoreWebView2Controller3 的文档里，示例程序也是这样接这条消息的）；以前程序里和 go-webview2 里都没接，直接交给默认过程。
//   - 最小化的先记下，等还原回来再收进当时的工作区。
//   - 最大化的不照建议矩形摆：建议矩形是照旧窗口按比例缩放出来的，套上以后窗口还挂着最大化的样式，大小却不铺满。交给系统铺满新的工作区，
//     这里只记下供还原时收进工作区，再触发一次边框重算，让顶边的缩进（frameless_windows.go 的 maximizedTopInset）按新 DPI 重算。
//   - 别的：大小收进建议矩形所在那块显示器的工作区（用建议矩形去找，不用窗口眼下还在的那块），用户正拖着时不改位置（dpiChangeRect）。
//     这次 SetWindowPos 要过默认过程的 WM_WINDOWPOSCHANGING，它会再问一次 WM_GETMINMAXINFO；那时窗口还在旧位置上，
//     按窗口量会量到旧的那块显示器，所以这一下的最小尺寸临时按建议矩形那块显示器和新 DPI 量（minTrackOverride）。
func applyDPIChange(hwnd, wparam, lparam uintptr) {
	if lparam == 0 {
		return
	}
	if isIconic(hwnd) {
		dirtyWhileZoomed = true
		return
	}
	if isZoomed(hwnd) {
		dirtyWhileZoomed = true
		recalcFrame(hwnd)
		return
	}
	// lparam 由系统指向一个 RECT，本次消息处理期间有效（经 &lparam 取指针的缘由同上）；先抄一份再用
	suggested := **(**nccRect)(unsafe.Pointer(&lparam))
	dpi := uint32(wparam & 0xFFFF) // wparam 的低 16 位是新的横向 DPI（横竖一样）
	if dpi == 0 {
		dpi = windowDPI(hwnd)
	}
	work, ok := workAreaForRect(suggested)
	if !ok {
		setWindowRect(hwnd, suggested)
		return
	}
	moving := inMoveSizeLoop(hwnd)
	if moving {
		dpiChangedInMove = true
	}
	minTrackOverride = &minTrackBasis{dpi: dpi, work: work}
	setWindowRect(hwnd, dpiChangeRect(suggested, dpi, work, windowFrameInsets(dpi), moving))
	minTrackOverride = nil
}

// recalcFrame 大小、位置、层次都不变，只让系统重算一次边框（WM_NCCALCSIZE），不激活窗口。
func recalcFrame(hwnd uintptr) {
	pSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, _SWP_NOMOVE|_SWP_NOSIZE|_SWP_NOZORDER|_SWP_NOACTIVATE|_SWP_FRAMECHANGED)
}
