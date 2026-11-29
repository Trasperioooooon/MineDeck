//go:build windows

package main

// 鼠标停在链接上时，WebView2 会在窗口左下角冒出一条网址（它的「状态栏」）。MineDeck 是一个程序窗口，不是浏览器：
// 这条网址对用户没有用，还会盖住界面左下角，所以建好窗口、打开页面之前把它关掉。
//
// 用的是 WebView2 公开的设置 ICoreWebView2Settings 的 IsStatusBarEnabled（默认 TRUE）。微软的文档
// （https://learn.microsoft.com/microsoft-edge/webview2/reference/win32/icorewebview2settings）写明：在 NavigationStarting
// 之后改的设置要到下一次顶层导航才生效，所以要在 Navigate 之前调。
//
// go-webview2 把这个设置对象封装成 edge.ICoreWebViewSettings，用导出的 (*edge.Chromium).GetSettings 取得，
// 上面有导出的 PutIsStatusBarEnabled。但 webview2.WebView 接口不给出窗口里面那个 *edge.Chromium，
// 这里用反射读它实现类型里未导出的 browser 字段：这是唯一依赖库内部结构的一处，库改了结构时返回错误，窗口照常打开。
//
// 库里这些方法拿系统调用的 last-error 当结果，不看 COM 返回的 HRESULT；它的 GetIsStatusBarEnabled 还把 4 字节的 BOOL
// 写进 1 字节的 Go bool。所以 PutIsStatusBarEnabled 的返回值不作数（不单凭它判成功，也不单凭它判失败），
// 关没关掉只看设完以后按 COM 虚函数表自己调 get_IsStatusBarEnabled 读回来的结果（看 HRESULT，结果写进 4 字节的整数）：
// 读回来是关的就是关掉了；读不出来，或者读回来还开着，就算没关掉。

import (
	"errors"
	"fmt"
	"reflect"
	"unsafe"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
)

// disableStatusBar 关掉 WebView2 的链接状态栏，成没成以读回来的结果为准（见文件开头）。出了任何问题都只返回错误、不往外抛 panic：
// openWebView 开头的 recover 接到 panic 会退回浏览器模式，关不掉状态栏不值得这样。
func disableStatusBar(w webview2.WebView) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("关闭状态栏时出错：%v", r)
		}
	}()
	s, err := webviewSettings(w)
	if err != nil {
		return err
	}
	putErr := s.PutIsStatusBarEnabled(false) // 不作数，只在没关掉时附进报错里
	on, err := statusBarEnabled(s)
	if err == nil && on {
		err = errors.New("设置以后读回来仍是开着的")
	}
	if err != nil && putErr != nil {
		err = fmt.Errorf("%w（put_IsStatusBarEnabled 报的是：%v）", err, putErr)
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
	if !bf.IsValid() || bf.Kind() != reflect.Interface || bf.IsNil() {
		return nil, errors.New("找不到 browser 字段")
	}
	cv := bf.Elem()
	if cv.Type() != reflect.TypeFor[*edge.Chromium]() || cv.IsNil() {
		return nil, errors.New("go-webview2 的 browser 不是 *edge.Chromium")
	}
	// 未导出字段里的值不能 Interface()；类型上面核对过了，按指针取出来
	return (*edge.Chromium)(cv.UnsafePointer()), nil
}

// webviewSettings 取窗口的 WebView2 设置对象。WebView2 还没建好（没有控制器）时返回错误：这时库的 GetSettings 会空指针。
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

// settingsGetIsStatusBarEnabled 是 get_IsStatusBarEnabled 在 ICoreWebView2Settings 虚函数表里的位置：IUnknown 占 0..2，
// 之后按 WebView2.h 的声明顺序，IsScriptEnabled、IsWebMessageEnabled、AreDefaultScriptDialogsEnabled 各占一读一写（3..8），
// 接着就是 IsStatusBarEnabled 的读。go-webview2 的 edge._ICoreWebView2SettingsVtbl 也是这个顺序。
const settingsGetIsStatusBarEnabled = 9

// statusBarEnabled 读回设置对象上的 IsStatusBarEnabled（HRESULT get_IsStatusBarEnabled(BOOL*)）。
func statusBarEnabled(s *edge.ICoreWebViewSettings) (bool, error) {
	if s == nil {
		return false, errors.New("设置对象为空")
	}
	vtbl := *(*unsafe.Pointer)(unsafe.Pointer(s)) // COM 对象的第一个字是虚函数表的地址
	if vtbl == nil {
		return false, errors.New("设置对象没有虚函数表")
	}
	get := *(*edge.ComProc)(unsafe.Add(vtbl, settingsGetIsStatusBarEnabled*unsafe.Sizeof(uintptr(0))))
	if get == 0 {
		return false, errors.New("设置对象的虚函数表里没有 get_IsStatusBarEnabled")
	}
	var on int32 // COM 的 BOOL 是 4 字节
	r, _, _ := get.Call(uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(&on)))
	if int32(r) < 0 {
		return false, fmt.Errorf("get_IsStatusBarEnabled 失败：HRESULT=0x%08X", uint32(r))
	}
	return on != 0, nil
}
