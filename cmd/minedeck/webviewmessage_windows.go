package main

import (
	"errors"
	"log"
	"net/url"
	"reflect"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

var mainWebViewMessageGuard atomic.Bool

// WebViewMessageGuardEnabled 报告当前主窗口是否已安装宿主消息来源过滤。
// 只有返回 true 时，才允许在主窗口内打开云服务器框。
func WebViewMessageGuardEnabled() bool {
	return mainWebViewMessageGuard.Load()
}

// 在主窗口线程上、第一次导航前安装。窗口退出时由 openWebView 清除状态。
func installWebViewMessageGuard(w webview2.WebView, appURL string) error {
	mainWebViewMessageGuard.Store(false)
	c, err := webviewChromium(w)
	if err != nil {
		return err
	}
	if err := guardChromiumMessages(c, appURL, (*edge.Chromium).MessageReceived); err != nil {
		return err
	}
	mainWebViewMessageGuard.Store(true)
	return nil
}

type webMessageGuard[A any] struct {
	*edge.Chromium
	origin   *url.URL
	callback func(string)
}

const (
	messageSourceSlot = 3 // ICoreWebView2WebMessageReceivedEventArgs.get_Source
	messageStringSlot = 5 // TryGetWebMessageAsString
)

// go-webview2 的 CreateCoreWebView2ControllerCompleted 连续注册五个事件，复用局部
// token，拿不到 RemoveWebMessageReceived 所需的原令牌。另挂处理器仍会让原处理器
// 先读正文并无条件回显，所以只替换本窗口 Invoke 调用的 impl，保留原 COM 对象和虚表。
// impl 接口和事件参数类型都未导出，但方法名均已导出。用最后一个参数从
// (*edge.Chromium).MessageReceived 推导 A，再嵌入 *edge.Chromium 提供 IUnknown 方法。
// 升级库时核对消息订阅（含子框）和 MessageCallback 的所有读写，复跑
// go test ./cmd/minedeck -run TestWebViewMessageSource -count=1，覆盖来源、回显、安装及状态。
func guardChromiumMessages[A any](c *edge.Chromium, appURL string, _ func(*edge.Chromium, *edge.ICoreWebView2, *A) uintptr) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("无法安装 WebView2 消息处理器")
		}
	}()
	origin, ok := navOrigin(appURL)
	if !ok || origin.User != nil || (origin.Scheme != "http" && origin.Scheme != "https") {
		return errors.New("本机界面的源无效")
	}
	if c == nil || c.MessageCallback == nil {
		return errors.New("找不到 WebView2 绑定回调")
	}
	args := reflect.TypeFor[A]()
	if err := checkVtblSlot(args, "GetSource", messageSourceSlot); err != nil {
		return err
	}
	if err := checkVtblSlot(args, "TryGetWebMessageAsString", messageStringSlot); err != nil {
		return err
	}
	handler := reflect.ValueOf(c).Elem().FieldByName("webMessageReceived")
	if handler.Kind() != reflect.Pointer || handler.IsNil() || handler.Elem().Kind() != reflect.Struct {
		return errors.New("找不到 WebMessageReceived 处理器")
	}
	impl := handler.Elem().FieldByName("impl")
	guard := reflect.ValueOf(&webMessageGuard[A]{Chromium: c, origin: origin, callback: c.MessageCallback})
	if impl.Kind() != reflect.Interface || !impl.CanAddr() || !guard.Type().Implements(impl.Type()) ||
		impl.IsNil() || impl.Elem().Type() != reflect.TypeFor[*edge.Chromium]() || impl.Elem().UnsafePointer() != unsafe.Pointer(c) {
		return errors.New("WebMessageReceived 处理器的实现与预期不符")
	}
	// 所有检查完成后才写这一个未导出字段。用实际的接口类型赋值，由 Go 管理引用。
	reflect.NewAt(impl.Type(), impl.Addr().UnsafePointer()).Elem().Set(guard)
	// Bind 只从通过来源检查的路径分派，避免库将来新增子框处理器时直接调用原回调。
	c.MessageCallback = nil
	return nil
}

func (g *webMessageGuard[A]) MessageReceived(_ *edge.ICoreWebView2, args *A) uintptr {
	defer func() {
		if recover() != nil {
			// panic 的内容也可能带有网址、令牌或消息。
			log.Println("WebView2 宿主消息处理失败")
		}
	}()
	source, read := webMessageString(unsafe.Pointer(args), messageSourceSlot)
	origin, ok := navOrigin(source)
	if !read || !ok || origin.User != nil || !sameHTTPOrigin(origin, g.origin) {
		log.Println("已拒绝 WebView2 宿主消息，来源不可读或与本机界面不同源")
		return comSOK
	}
	if msg, ok := webMessageString(unsafe.Pointer(args), messageStringSlot); ok {
		// 原回调自行用 Eval 完成 RPC，不需要 PostWebMessageAsString 回显。
		g.callback(msg)
	}
	return comSOK
}

func webMessageString(args unsafe.Pointer, slot uintptr) (string, bool) {
	fn, err := comMethod(args, slot)
	if err != nil {
		return "", false
	}
	var value *uint16
	hr, _, _ := syscall.SyscallN(fn, uintptr(args), uintptr(unsafe.Pointer(&value)))
	if value == nil {
		return "", false
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(value))
	if int32(hr) < 0 {
		return "", false
	}
	return windows.UTF16PtrToString(value), true
}
