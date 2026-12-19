package main

import (
	"errors"
	"log"
	"net/url"
	"reflect"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

// 库在建窗时就登记了 WebMessageReceived，没留下注销用的 token。它的 Invoke
// 通过 impl 调 MessageReceived，后者先读正文、调 MessageCallback，再无条件回显。
// 在窗口线程上、第一次导航前，只替换这个窗口的 impl。保留原 COM 对象、虚表、
// IUnknown 和 Bind 的分派函数，避免并存两条收消息的路径。
func installWebViewMessageGuard(w webview2.WebView, appURL string) error {
	c, err := webviewChromium(w)
	if err != nil {
		return err
	}
	return guardChromiumMessages(c, appURL, (*edge.Chromium).MessageReceived)
}

// 借库的导出方法推导出未导出的事件参数类型 A，使替换对象能实现库的原接口。
type webMessageGuard[A any] struct {
	*edge.Chromium
	origin *url.URL
}

const (
	messageSourceSlot = 3 // ICoreWebView2WebMessageReceivedEventArgs.get_Source
	messageStringSlot = 5 // TryGetWebMessageAsString
)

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
	guard := reflect.ValueOf(&webMessageGuard[A]{Chromium: c, origin: origin})
	if impl.Kind() != reflect.Interface || !impl.CanAddr() || !guard.Type().Implements(impl.Type()) ||
		impl.IsNil() || impl.Elem().Type() != reflect.TypeFor[*edge.Chromium]() || impl.Elem().UnsafePointer() != unsafe.Pointer(c) {
		return errors.New("WebMessageReceived 处理器的实现与预期不符")
	}
	// 所有检查完成后才写这一个未导出字段。用实际的接口类型赋值，由 Go 管理引用。
	reflect.NewAt(impl.Type(), impl.Addr().UnsafePointer()).Elem().Set(guard)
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
		g.MessageCallback(msg)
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
