package main

// 页面缩放（后端改动清单 B2-01）：屏幕放不下 1280×800 时窗口收到工作区那么大（minsize_windows.go），
// 页面仍按 1280×800 排，用 WebView2 自带的页面缩放（ICoreWebView2Controller 的 ZoomFactor）整页等比缩小。
//
// 缩放跟着窗口的客户区算：客户区（逻辑像素）不小于 1280×800 时是 1，不放大；小了就取 min(宽 ÷ 1280, 高 ÷ 800)，
// 再往下留一点余量（见 pageZoom）。WebView2 的控制器铺满客户区（物理像素），渲染时先按显示器缩放（RasterizationScale，
// 默认跟着窗口所在显示器走）、再按 ZoomFactor 缩放，所以网页里的 CSS 像素 = 逻辑像素 ÷ ZoomFactor：网页量到的视口
// 不会小于 1280×800，新界面里网页自己那份缩放（给局域网里的浏览器用的）在窗口里不会再缩一次。
//
// 什么时候算：WM_SIZE（拖大拖小、最大化和还原、换 DPI 以后挪窗口）和 WM_DPICHANGED（DPI 变了、物理大小可能没变）之后，
// 见 tray_windows.go；还有打开页面之前一次，见 webview_windows.go。算出来和现在设着的一样就不设：屏幕放得下时从头到尾是 1，
// 一次都不调，页面上 Ctrl+滚轮、Ctrl+加减号照旧能改缩放（WebView2 的文档：用户自己改的缩放只管当前页面，刷新、跳转以后
// 回到宿主设的那个；Ctrl+0 也回到宿主设的那个）。屏幕放不下时，窗口大小一变就按算出来的重设，盖掉用户自己改的。
//
// go-webview2 没封装 ZoomFactor。库里的控制器 edge.ICoreWebView2Controller 就是 COM 接口指针（库自己调方法时把它原样当 this 传），
// 这里照 WebView2.h 里 ICoreWebView2Controller 的声明顺序，从它的虚函数表取 get_ZoomFactor、put_ZoomFactor（ctlGetZoomFactor 那几行）。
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
	// get_ZoomFactor、put_ZoomFactor 在 ICoreWebView2Controller 虚函数表里的位置：IUnknown 占 0..2，
	// 之后按 WebView2.h 的声明顺序是 get_IsVisible、put_IsVisible、get_Bounds、put_Bounds（3..6），接着就是这两个。
	ctlGetZoomFactor = 7
	ctlPutZoomFactor = 8

	// minPageZoom 缩放的下限。WebView2 的文档只说内部有一个支持的范围、超出的会被拉回范围，没写数；
	// 这里不让它低于 0.25（Chromium 缩放菜单的最小一档），要工作区小到 320×200 逻辑像素以下才会碰到。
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
	// 按比设计尺寸多半个像素算，再往下取到千分之一：缩小以后网页量到的视口至少是 1280.5×800.5（CSS 像素），
	// 不会因为浮点误差算成 1279.99、让网页自己那份缩放再缩一点。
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
	ctl := c.GetController()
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

// applyPageZoom 设页面缩放。头一次设完读回来核对一遍，对不上只记日志：double 参数要是传错了，日志里看得出来；
// 设完马上读是不是一定读到新值，没在真窗口里确认过，所以不因为这个停掉缩放。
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

// checkControllerLayout 核对库的控制器类型 t 是不是假定的样子：只有一个字，是指向虚函数表结构的 vtbl，
// 虚函数表结构里 GetZoomFactor、PutZoomFactor 在 ctlGetZoomFactor、ctlPutZoomFactor 那两格（库也照 WebView2.h 排，两边对得上）。
// 只看类型，不碰内存。
func checkControllerLayout(t reflect.Type) error {
	word := unsafe.Sizeof(uintptr(0))
	if t.Kind() != reflect.Struct || t.Size() != word || t.NumField() != 1 {
		return fmt.Errorf("go-webview2 的控制器 %s 不是只有一个字的结构", t)
	}
	f := t.Field(0)
	if f.Name != "vtbl" || f.Offset != 0 || f.Type.Kind() != reflect.Pointer || f.Type.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("go-webview2 的控制器 %s 的第一个字不是虚函数表指针 vtbl", t)
	}
	vt := f.Type.Elem()
	for name, slot := range map[string]uintptr{"GetZoomFactor": ctlGetZoomFactor, "PutZoomFactor": ctlPutZoomFactor} {
		m, ok := vt.FieldByName(name)
		if !ok || len(m.Index) != 1 || m.Type != reflect.TypeFor[edge.ComProc]() || m.Offset != slot*word {
			return fmt.Errorf("go-webview2 的虚函数表 %s 里 %s 不在第 %d 格", vt, name, slot)
		}
	}
	return nil
}

// comMethod 取 COM 对象 obj 的虚函数表第 slot 格的函数地址。
func comMethod(obj unsafe.Pointer, slot uintptr) (uintptr, error) {
	if obj == nil {
		return 0, errors.New("COM 对象为空")
	}
	vtbl := *(*unsafe.Pointer)(obj) // COM 对象的第一个字是虚函数表的地址
	if vtbl == nil {
		return 0, errors.New("COM 对象没有虚函数表")
	}
	fn := *(*uintptr)(unsafe.Add(vtbl, slot*unsafe.Sizeof(uintptr(0))))
	if fn == 0 {
		return 0, fmt.Errorf("虚函数表第 %d 格是空的", slot)
	}
	return fn, nil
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
