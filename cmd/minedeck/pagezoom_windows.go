package main

// 页面缩放（后端改动清单 B2-01）：屏幕放不下 1280×800 时窗口收到工作区那么大（minsize_windows.go），
// 页面仍按 1280×800 排，用 WebView2 自带的页面缩放（ICoreWebView2Controller 的 ZoomFactor）整页等比缩小。
// 用户自己改不了缩放：Ctrl+滚轮、Ctrl+加减号在打开页面之前就关掉了（IsZoomControlEnabled，见 webviewstatusbar_windows.go 的 applyHostSettings）。
//
// 缩放跟着窗口的客户区算：客户区（逻辑像素）不小于 1280×800 时是 1，不放大；小了就取 min(宽 ÷ 1280, 高 ÷ 800)，
// 再往下留一点余量（见 pageZoom）。这样网页量到的视口不会小于 1280×800，新界面里网页自己那份缩放（给局域网里的浏览器用的）
// 在窗口里不会再缩一次。这一步的依据：go-webview2 把客户区的物理像素矩形交给 put_Bounds；按微软的文档，「逻辑大小 × RasterizationScale
// = 物理像素大小」，ShouldDetectMonitorScaleChanges 为真时 WebView2 让 RasterizationScale 跟着显示器的 DPI 缩放走
// （ICoreWebView2Controller3 的文档），Bounds 和 ZoomFactor 按同一个比例变时 window.innerWidth、innerHeight 不变
// （ICoreWebView2Controller 的 SetBoundsAndZoomFactor），所以 CSS 像素 = 逻辑像素 ÷ ZoomFactor。TestPageZoomLive 在真的 WebView2 上量过：
// 客户区 624×441、缩放 0.839 时页面量到 743×525，缩放 0.487 时 1281×905，也就是客户区 ÷ 缩放再往下取整。测试进程不感知 DPI，只量了 96 DPI。
// 同一页文档还说 RasterizationScale 是显示器缩放和用户设的文本缩放合起来的；Windows「文本大小」调大时 WebView2 自己会不会乘进去，文档没说清，没处理。
//
// 什么时候算：WM_SIZE（拖大拖小、最大化和还原、换 DPI 以后挪窗口）和 WM_DPICHANGED（DPI 变了、物理大小可能没变）之后，
// 见 tray_windows.go；打开页面之前一次，见 webview_windows.go；页面打开以后每次调 hostReady（冷启动、刷新）再一次（resyncPageZoom）。
// 算出来和现在设着的一样就不设：屏幕放得下时从头到尾一次都不设（setupPageZoom、每次 hostReady 时各读一次）。
//
// 打开页面以后缩放还在不在：ICoreWebView2Controller 的文档在 ZoomFactor 那里说宿主设的缩放会成为默认缩放、跳转以后照样有效，
// 在 ZoomFactorChanged 那里又说 WebView 按网站记住上次用的缩放，换页时缩放可能跟着变（事件在 ContentLoading 之后发）。
// 11-30 在真的 WebView2 上看到过：打开页面之前设 0.839，打开 http://127.0.0.1:端口/ 加载完读回还是 0.839，页面也是按 0.839 排的。
// TestPageZoomLive 只把加载完读回的缩放打进日志、不断言它还是 0.839（断言的是页面按读回的那个数排、重算以后跟上），
// 换一版 WebView2 这一条变了测试也不会挂，宿主本来就不依赖它。那是一个新建的数据目录；窗口版的数据目录一直留着，按网站记住的缩放会不会在下一次启动时盖过来没试过。所以不靠这一条：
// 每次页面调 hostReady 时都以读回来的实际缩放为准重算一次（resyncPageZoom），那时页面已经画出来、冷启动的窗口还藏着。
//
// go-webview2 没封装 ZoomFactor。库里的控制器 edge.ICoreWebView2Controller 就是 COM 接口指针（库自己调方法时把它原样当 this 传），
// 这里从它的虚函数表取 get_ZoomFactor、put_ZoomFactor（ctlGetZoomFactor 那几行）。
// put_ZoomFactor 的参数是 double：Windows x64 的调用约定里，第二个参数是浮点数时放在 XMM1。Go 在 amd64 上发系统调用时
// 把前四个参数同时放进整数寄存器和 XMM0～XMM3（Go 源码 internal/runtime/syscall/windows/asm_windows_amd64.s），
// 所以把 double 的位当 uintptr 传就行（float64Arg，TestFloatArgReachesNative 拿 C 运行库的 pow 核对）。
// 别的架构 Go 没有这一步，参数到不了浮点寄存器，所以只在 amd64 上做（发布版只编 amd64），别处报不支持、不缩放。

import (
	"errors"
	"fmt"
	"log"
	"math"
	"reflect"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
)

const (
	// get_ZoomFactor、put_ZoomFactor 在 ICoreWebView2Controller 虚函数表里的位置，按库里 _ICoreWebView2ControllerVtbl 的声明顺序数
	// （官方文档网页上的成员表按字母排，对不了格子；checkControllerLayout 核对库里就是这两格）：IUnknown 占 0..2，
	// 之后是 get_IsVisible、put_IsVisible、get_Bounds、put_Bounds（3..6），接着就是这两个。
	ctlGetZoomFactor = 7
	ctlPutZoomFactor = 8

	// minPageZoom 缩放的下限。ICoreWebView2Controller 的文档只说内部有一个支持的范围、超出的会被拉回范围，没写数；
	// 0.25 是这里自己定的，要工作区小到 320×200 逻辑像素以下才会碰到。
	minPageZoom = 0.25
)

// 只在窗口线程上读写（openWebView 和子类化的窗口过程都在这个线程上）。
var (
	zoomCtl     unsafe.Pointer // 窗口的 ICoreWebView2Controller（COM 接口指针）；nil：没取到，或者设失败过，不再管缩放
	zoomApplied float64        // 现在设着的页面缩放
	zoomChecked bool           // 头一次设完已经读回来核对过
)

// pageZoom 客户区 clientW×clientH（物理像素）在 dpi 下该用的页面缩放。客户区是空的（最小化）时 ok 为 false，不改缩放。dpi 取不到（0）按 96 算。
func pageZoom(clientW, clientH int32, dpi uint32) (z float64, ok bool) {
	if clientW <= 0 || clientH <= 0 {
		return 0, false
	}
	if dpi == 0 {
		dpi = 96
	}
	w := float64(clientW) * 96 / float64(dpi) // 逻辑像素
	h := float64(clientH) * 96 / float64(dpi)
	if w >= designW && h >= designH {
		return 1, true
	}
	// 按比设计尺寸多半个像素算，再往下取到千分之一。照「CSS 像素 = 逻辑像素 ÷ 缩放」推算，缩小以后视口至少是 1280.5×800.5，
	// 网页量到的 innerWidth、innerHeight 往下取整也还有 1280×800（真 WebView2 上是往下取整的，见文件开头），不会因为浮点误差
	// 变成 1279、让网页自己那份缩放再缩一点。碰到下面 minPageZoom 的下限时这一条不成立。
	z = min(w/(designW+0.5), h/(designH+0.5), 1)
	z = math.Floor(z*1000) / 1000
	return max(z, minPageZoom), true
}

// setupPageZoom 取出窗口的 WebView2 控制器备用。出了问题只返回错误：页面照常打开，只是屏幕放不下时不缩。
// 不往外抛 panic：openWebView 开头的 recover 接到 panic 会退回浏览器模式，缩不了不值得这样。
func setupPageZoom(w webview2.WebView) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("取 WebView2 控制器时出错：%v", r)
		}
	}()
	zoomCtl, zoomApplied, zoomChecked = nil, 1, false
	if runtime.GOARCH != "amd64" {
		return fmt.Errorf("页面缩放只在 amd64 上做了（put_ZoomFactor 的 double 参数怎么传跟架构有关），这里是 %s", runtime.GOARCH)
	}
	c, err := webviewChromium(w) // webviewstatusbar_windows.go
	if err != nil {
		return err
	}
	// 类型写明：库以后改了 GetController 的返回类型就编不过，不会带着按旧类型做的布局核对照样往下走
	var ctl *edge.ICoreWebView2Controller = c.GetController()
	if ctl == nil {
		return errors.New("WebView2 还没有初始化好")
	}
	if err := checkControllerLayout(reflect.TypeFor[edge.ICoreWebView2Controller]()); err != nil {
		return err
	}
	z, err := getZoomFactor(unsafe.Pointer(ctl))
	if err != nil {
		return err
	}
	zoomCtl, zoomApplied = unsafe.Pointer(ctl), z
	return nil
}

// stopPageZoom 窗口关了以后不再碰控制器。
func stopPageZoom() { zoomCtl = nil }

// updatePageZoom 按窗口现在的客户区和 DPI 算页面缩放，和现在设着的不一样才设。设失败了记一行日志，之后不再管缩放。
func updatePageZoom(hwnd uintptr) {
	if zoomCtl == nil || isIconic(hwnd) {
		return
	}
	var rc nccRect
	if r, _, _ := pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); r == 0 {
		return
	}
	z, ok := pageZoom(rc.Right-rc.Left, rc.Bottom-rc.Top, windowDPI(hwnd))
	if !ok || z == zoomApplied {
		return
	}
	if err := applyPageZoom(z); err != nil {
		log.Println("设置页面缩放失败，之后不再缩放:", err)
		zoomCtl = nil
	}
}

// resyncPageZoom 页面打开以后（每次页面调 hostReady：冷启动、刷新）按客户区重算一次缩放。以读回来的实际缩放为准、不以 zoomApplied 为准，
// 不一样就设（见文件开头）。读不回来时当不知道，照算出来的设一次。panic 不往外抛：它在页面回调里跑。
func resyncPageZoom(hwnd uintptr) {
	defer func() {
		if r := recover(); r != nil {
			log.Println("页面打开以后重算缩放时出错:", r)
		}
	}()
	if zoomCtl == nil {
		return
	}
	if z, err := getZoomFactor(zoomCtl); err == nil {
		zoomApplied = z
	} else {
		zoomApplied = math.NaN() // 和谁比都不相等，updatePageZoom 一定会设
	}
	updatePageZoom(hwnd)
}

// applyPageZoom 设页面缩放。头一次设完读回来核对一遍，对不上只记日志：double 参数要是传错了，日志里看得出来。
// ICoreWebView2Controller 的文档说经 ZoomFactor 改的时候内部的缩放马上就更新，TestPageZoomLive 在真的 WebView2 上也是设了马上读回一样；
// 对不上也不停掉缩放，免得一次误判以后都不缩了。
func applyPageZoom(z float64) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("设页面缩放时出错：%v", r)
		}
	}()
	if err := putZoomFactor(zoomCtl, z); err != nil {
		return err
	}
	zoomApplied = z
	if zoomChecked {
		return nil
	}
	zoomChecked = true
	if got, err := getZoomFactor(zoomCtl); err != nil {
		log.Println("页面缩放设完以后读不回来:", err)
	} else if math.Abs(got-z) > 1e-9 {
		log.Printf("页面缩放设的是 %g，读回来是 %g", z, got)
	}
	return nil
}

// checkControllerLayout 核对库的控制器类型 t 是不是假定的样子：一个字的 vtbl，虚函数表结构里 GetZoomFactor、PutZoomFactor
// 在 ctlGetZoomFactor、ctlPutZoomFactor 那两格（checkVtblSlot、comMethod 在 webviewstatusbar_windows.go，设置对象也用它们）。
func checkControllerLayout(t reflect.Type) error {
	if err := checkVtblSlot(t, "GetZoomFactor", ctlGetZoomFactor); err != nil {
		return err
	}
	return checkVtblSlot(t, "PutZoomFactor", ctlPutZoomFactor)
}

// getZoomFactor 调 HRESULT get_ZoomFactor(double*)。
func getZoomFactor(ctl unsafe.Pointer) (float64, error) {
	fn, err := comMethod(ctl, ctlGetZoomFactor)
	if err != nil {
		return 0, err
	}
	var z float64
	// 指针转 uintptr 写在 syscall.SyscallN 的参数里（unsafe.Pointer 规则第 4 条），调用期间 z 一定还在、不会被挪走
	r, _, _ := syscall.SyscallN(fn, uintptr(ctl), uintptr(unsafe.Pointer(&z)))
	if int32(r) < 0 {
		return 0, fmt.Errorf("get_ZoomFactor 失败：HRESULT=0x%08X", uint32(r))
	}
	return z, nil
}

// putZoomFactor 调 HRESULT put_ZoomFactor(double)。只在 amd64 上对（见文件开头），setupPageZoom 已经挡掉了别的架构。
func putZoomFactor(ctl unsafe.Pointer, z float64) error {
	fn, err := comMethod(ctl, ctlPutZoomFactor)
	if err != nil {
		return err
	}
	r, _, _ := syscall.SyscallN(fn, uintptr(ctl), float64Arg(z))
	if int32(r) < 0 {
		return fmt.Errorf("put_ZoomFactor(%g) 失败：HRESULT=0x%08X", z, uint32(r))
	}
	return nil
}

// float64Arg 把一个 double 参数交给 syscall.SyscallN：传它的位，amd64 上 Go 会把它同时放进对应的 XMM 寄存器（见文件开头）。
func float64Arg(z float64) uintptr { return uintptr(math.Float64bits(z)) }
