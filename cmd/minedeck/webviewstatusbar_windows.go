//go:build windows

package main

// 宿主在打开页面之前改 WebView2 的两项设置（ICoreWebView2Settings），都是关掉，见 applyHostSettings：
//   - IsStatusBarEnabled（默认 TRUE）：鼠标停在链接上时，WebView2 会在窗口左下角冒出一条网址（它的「状态栏」）。
//     MineDeck 是一个程序窗口，不是浏览器：这条网址对用户没有用，还会盖住界面左下角。
//   - IsZoomControlEnabled（默认 TRUE）：用户用 Ctrl+加号、Ctrl+减号、Ctrl+滚轮改页面缩放。作者 2026-11-30 定窗口版关掉：
//     新界面固定按 1280×800 排，放大以后视口不够，会被网页自己那份缩放再缩回去，等于白放大；嫌字小的用 Windows 的显示缩放。
//     关掉以后宿主照样能经 ZoomFactor 设缩放（屏幕放不下时整页缩小，见 pagezoom_windows.go）。
//
// 出处是微软的文档 https://learn.microsoft.com/microsoft-edge/webview2/reference/win32/icorewebview2settings ：
// 两项的默认值；IsZoomControlEnabled 关掉以后用户不能用 Ctrl++、Ctrl+-、Ctrl+鼠标滚轮缩放，缩放由 ZoomFactor 接口设；
// 在 NavigationStarting 之后改的设置要到下一次顶层导航才生效，所以要在 Navigate 之前调。
//
// go-webview2 把这个设置对象封装成 edge.ICoreWebViewSettings，用导出的 (*edge.Chromium).GetSettings 取得，
// 上面有导出的 PutIsStatusBarEnabled、PutIsZoomControlEnabled。
//
// 库里这些方法拿系统调用的 last-error 当结果，不看 COM 返回的 HRESULT；它的 Get 方法还把 4 字节的 BOOL
// 写进 1 字节的 Go bool。所以库的 Put 方法的返回值不作数（不单凭它判成功，也不单凭它判失败），
// 关没关掉只看设完以后按 COM 虚函数表自己调 get_ 读回来的结果（看 HRESULT，结果写进 4 字节的整数）：
// 读回来是关的就是关掉了；读不出来，或者读回来还开着，就算没关掉。
//
// 有两处依赖库的内部结构，都在用之前按反射核对，对不上就返回错误、不往下做，窗口照常打开，只是那一项没关掉：
//   - webview2.WebView 接口不给出窗口里面那个 *edge.Chromium，用反射读它实现类型里未导出的 browser 字段（webviewChromium）；
//   - 读回时把库的设置对象当作 COM 接口指针用：假定 edge.ICoreWebViewSettings 只有一个字、就是虚函数表指针 vtbl，
//     并且库自己声明的虚函数表里 get_ 方法在 boolSetting 写的那一格（checkVtblSlot）。访问违例 recover 兜不住，所以先核对、后调用。
//     pagezoom_windows.go 对控制器 edge.ICoreWebView2Controller 也用同一个核对。

import (
	"errors"
	"fmt"
	"log"
	"reflect"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
)

// boolSetting ICoreWebView2Settings 上的一个 BOOL 属性。
type boolSetting struct {
	label   string                                       // 报错里的叫法
	name    string                                       // 属性名，库的虚函数表结构里 get_ 那一格叫 "Get"+name
	getSlot uintptr                                      // get_ 在虚函数表里的格子
	put     func(*edge.ICoreWebViewSettings, bool) error // 库的 Put 方法，返回值不作数（见文件开头）
}

// 格子按库里 _ICoreWebViewSettingsVtbl 的声明顺序数（官方文档网页上的成员表按字母排，对不了格子；读回之前 checkVtblSlot 核对库里就是这一格）：
// IUnknown 占 0..2，之后 IsScriptEnabled、IsWebMessageEnabled、AreDefaultScriptDialogsEnabled 各占一读一写（3..8），
// IsStatusBarEnabled 的读在 9；IsStatusBarEnabled、AreDevToolsEnabled、AreDefaultContextMenusEnabled、AreHostObjectsAllowed
// 各占一读一写（9..16），IsZoomControlEnabled 的读在 17。
var (
	statusBarSetting   = boolSetting{"状态栏", "IsStatusBarEnabled", 9, (*edge.ICoreWebViewSettings).PutIsStatusBarEnabled}
	zoomControlSetting = boolSetting{"用户缩放", "IsZoomControlEnabled", 17, (*edge.ICoreWebViewSettings).PutIsZoomControlEnabled}
)

// applyHostSettings 打开页面之前关掉状态栏和用户缩放（见文件开头）。哪一项没关掉只记一行日志，另一项照做，窗口照常打开。
func applyHostSettings(w webview2.WebView) {
	if err := disableSetting(w, statusBarSetting); err != nil {
		log.Println("关闭 WebView2 的链接状态栏失败:", err)
	}
	if err := disableSetting(w, zoomControlSetting); err != nil {
		log.Println("关闭 WebView2 的用户缩放（Ctrl+滚轮、Ctrl+加减号）失败:", err)
	}
}

// disableSetting 关掉 w 的设置项 bs，成没成以读回来的结果为准（见文件开头）。出了任何问题都只返回错误、不往外抛 panic：
// openWebView 开头的 recover 接到 panic 会退回浏览器模式，关不掉一项设置不值得这样。
func disableSetting(w webview2.WebView, bs boolSetting) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("关闭%s时出错：%v", bs.label, r)
		}
	}()
	s, err := webviewSettings(w)
	if err != nil {
		return err
	}
	putErr := bs.put(s, false) // 不作数，只在没关掉时附进报错里
	on, err := settingEnabled(s, bs)
	if err == nil && on {
		err = errors.New("设置以后读回来仍是开着的")
	}
	if err != nil && putErr != nil {
		err = fmt.Errorf("%w（put_%s 报的是：%v）", err, bs.name, putErr)
	}
	return err
}

// webviewChromium 取出 go-webview2 窗口里面的 *edge.Chromium（实现类型未导出的 browser 字段）。
// 每一种不认得的结构都在这里挡下、返回错误，不靠 panic。
func webviewChromium(w webview2.WebView) (*edge.Chromium, error) {
	if w == nil {
		return nil, errors.New("WebView 实例为空")
	}
	wv := reflect.ValueOf(w)
	if wv.Kind() != reflect.Pointer || wv.IsNil() || wv.Elem().Kind() != reflect.Struct {
		return nil, errors.New("意外的 WebView 实现类型")
	}
	bf := wv.Elem().FieldByName("browser")
	switch {
	case !bf.IsValid():
		return nil, errors.New("找不到 browser 字段")
	case bf.Kind() != reflect.Interface:
		return nil, fmt.Errorf("browser 字段不是接口，是 %s", bf.Type())
	case bf.IsNil():
		return nil, errors.New("browser 字段是空的")
	}
	cv := bf.Elem()
	switch {
	case cv.Type() != reflect.TypeFor[*edge.Chromium]():
		return nil, fmt.Errorf("go-webview2 的 browser 不是 *edge.Chromium，是 %s", cv.Type())
	case cv.IsNil():
		return nil, errors.New("go-webview2 的 browser 是空的 *edge.Chromium 指针")
	}
	// 未导出字段里的值不能 Interface()；类型上面核对过了，按指针取出来
	return (*edge.Chromium)(cv.UnsafePointer()), nil
}

// webviewSettings 取窗口的 WebView2 设置对象。库的 GetSettings 取的是库里的 WebView 对象（ICoreWebView2），没建好时它是空的、会空指针；
// 库在同一个回调里先填控制器、再填 WebView 对象，这里借 GetController() == nil 判断初始化好没有，没好就返回错误。
func webviewSettings(w webview2.WebView) (*edge.ICoreWebViewSettings, error) {
	c, err := webviewChromium(w)
	if err != nil {
		return nil, err
	}
	if c.GetController() == nil {
		return nil, errors.New("WebView2 还没有初始化好")
	}
	s, err := c.GetSettings()
	if err != nil {
		return nil, fmt.Errorf("取 WebView2 设置失败：%w", err)
	}
	if s == nil {
		return nil, errors.New("WebView2 没有给出设置对象")
	}
	return s, nil
}

// settingEnabled 读回设置对象上的 bs（HRESULT get_…(BOOL*)）。
func settingEnabled(s *edge.ICoreWebViewSettings, bs boolSetting) (bool, error) {
	if s == nil {
		return false, errors.New("设置对象为空")
	}
	return readBoolSetting(unsafe.Pointer(s), reflect.TypeFor[edge.ICoreWebViewSettings](), bs)
}

// readBoolSetting 把 obj 当作布局为 layout 的 COM 接口指针，调它虚函数表里 bs 的 get_。
// 布局先经 checkVtblSlot 核对，对不上时不调用、返回错误。
func readBoolSetting(obj unsafe.Pointer, layout reflect.Type, bs boolSetting) (bool, error) {
	if err := checkVtblSlot(layout, "Get"+bs.name, bs.getSlot); err != nil {
		return false, err
	}
	get, err := comMethod(obj, bs.getSlot)
	if err != nil {
		return false, err
	}
	var on int32 // COM 的 BOOL 是 4 字节
	// 指针转 uintptr 写在 syscall.SyscallN 的参数里（unsafe.Pointer 规则第 4 条），调用期间 on 和 obj 一定还在、不会被挪走
	r, _, _ := syscall.SyscallN(get, uintptr(obj), uintptr(unsafe.Pointer(&on)))
	if int32(r) < 0 {
		return false, fmt.Errorf("get_%s 失败：HRESULT=0x%08X", bs.name, uint32(r))
	}
	return on != 0, nil
}

// checkVtblSlot 核对 go-webview2 的 COM 对象类型 obj 是不是假定的布局：只有一个字，是指向虚函数表结构的 vtbl；
// 虚函数表结构里直接声明着 ComProc 类型的 method，在第 slot 格。只看类型，不碰内存。
func checkVtblSlot(obj reflect.Type, method string, slot uintptr) error {
	word := unsafe.Sizeof(uintptr(0))
	if obj.Kind() != reflect.Struct || obj.Size() != word || obj.NumField() != 1 {
		return fmt.Errorf("go-webview2 的 %s 不是只有一个字的结构", obj)
	}
	f := obj.Field(0)
	if f.Name != "vtbl" || f.Offset != 0 || f.Type.Kind() != reflect.Pointer || f.Type.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("go-webview2 的 %s 的第一个字不是虚函数表指针 vtbl", obj)
	}
	// 格子按字数，要求库的 ComProc 本身就是一个字的整数（现在是 uintptr），只比类型名不够
	if cp := reflect.TypeFor[edge.ComProc](); cp.Kind() != reflect.Uintptr || cp.Size() != word {
		return fmt.Errorf("go-webview2 的 edge.ComProc 不是一个字的整数，是 %s", cp.Kind())
	}
	vt := f.Type.Elem()
	m, ok := vt.FieldByName(method)
	if !ok || len(m.Index) != 1 || m.Type != reflect.TypeFor[edge.ComProc]() || m.Offset != slot*word {
		return fmt.Errorf("go-webview2 的虚函数表 %s 里 %s 不在第 %d 格", vt, method, slot)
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
