package main

import (
	"bytes"
	"log"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

func TestWebViewMessageSource(t *testing.T) {
	const app = "http://127.0.0.1:27333/next/#token=local"
	const body = "private-message"
	c := edge.NewChromium()
	var reads, calls, echoes int
	callback := func(s string) {
		calls++
		if s != body {
			t.Error("unexpected message")
		}
	}
	c.MessageCallback = callback
	if err := guardChromiumMessages(c, app, (*edge.Chromium).MessageReceived); err != nil {
		t.Fatal(err)
	}
	if c.MessageCallback != nil {
		t.Fatal("unguarded binding callback still reachable")
	}
	// 走库原来的 Invoke，验证实际替换成功，且没有走库里读正文、回显的那条路。
	handler := reflect.ValueOf(c).Elem().FieldByName("webMessageReceived").UnsafePointer()
	invoke, err := comMethod(handler, 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkVtblSlot(reflect.TypeFor[edge.ICoreWebView2](), "PostWebMessageAsString", 33); err != nil {
		t.Fatal(err)
	}
	sender := &[34]uintptr{33: syscall.NewCallback(func(_, _ uintptr) uintptr { echoes++; return 0 })}
	var uri string
	dup := windows.NewLazySystemDLL("shlwapi.dll").NewProc("SHStrDupW")
	give := func(out **uint16, s string) uintptr {
		buf, err := windows.UTF16FromString(s)
		if err != nil {
			return 0x80004005
		}
		hr, _, _ := dup.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(out)))
		return hr
	}
	args := &[6]uintptr{
		3: syscall.NewCallback(func(_ uintptr, out **uint16) uintptr {
			if uri == "" {
				give(out, app) // 即使给了字符串也必须检查失败的 HRESULT。
				return 0x80004005
			}
			return give(out, uri)
		}),
		5: syscall.NewCallback(func(_ uintptr, out **uint16) uintptr {
			reads++
			return give(out, body)
		}),
	}
	fire := func(source string) {
		uri = source
		syscall.SyscallN(invoke, uintptr(handler), uintptr(unsafe.Pointer(&sender)), uintptr(unsafe.Pointer(&args)))
	}
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(old)
	rejected := []string{"", "about:blank", "blob:http://127.0.0.1:27333/", "http://localhost:27333/",
		"http://127.0.0.1:27483/#token=private", "https://127.0.0.1:27333/", "http://a@127.0.0.1:27333/"}
	for _, s := range rejected {
		fire(s)
	}
	if reads != 0 || calls != 0 || echoes != 0 || strings.Count(logs.String(), "\n") != len(rejected) || strings.Contains(logs.String(), "private") {
		t.Fatalf("rejected messages: reads=%d calls=%d echoes=%d", reads, calls, echoes)
	}
	fire("http://127.0.0.1:27333/next/#/")
	fire("http://127.0.0.1:027333/?q=%")
	// 另一个窗口用默认 HTTPS 端口，两个实例不能共用来源。
	other := edge.NewChromium()
	other.MessageCallback = callback
	if err := guardChromiumMessages(other, "https://127.0.0.1:443/", (*edge.Chromium).MessageReceived); err != nil {
		t.Fatal(err)
	}
	fire("https://127.0.0.1/")
	if reads != 2 {
		t.Fatal("accepted another window's origin")
	}
	handler = reflect.ValueOf(other).Elem().FieldByName("webMessageReceived").UnsafePointer()
	fire("https://127.0.0.1/")
	if reads != 3 || calls != 3 || echoes != 0 {
		t.Fatalf("trusted messages: reads=%d calls=%d echoes=%d", reads, calls, echoes)
	}
	runtime.KeepAlive(other)
	runtime.KeepAlive(c)
}

func TestWebViewMessageSourceInstallation(t *testing.T) {
	c := edge.NewChromium()
	original := reflect.ValueOf(c).Elem().FieldByName("webMessageReceived").Elem().FieldByName("impl")
	callback := func(string) {}
	c.MessageCallback = callback
	if err := guardChromiumMessages(c, "about:blank", (*edge.Chromium).MessageReceived); err == nil ||
		original.Elem().UnsafePointer() != unsafe.Pointer(c) || c.MessageCallback == nil {
		t.Fatal("failed installation changed default handler")
	}
	if err := guardChromiumMessages(c, "https://127.0.0.1/", (*edge.Chromium).MessageReceived); err != nil {
		t.Fatal(err)
	}
	if err := guardChromiumMessages(c, "https://127.0.0.1:443/", (*edge.Chromium).MessageReceived); err == nil {
		t.Fatal("replaced a non-default handler")
	}
}

func TestWebViewMessageSourceStatus(t *testing.T) {
	defer mainWebViewMessageGuard.Store(false)
	if WebViewMessageGuardEnabled() {
		t.Fatal("guard enabled before installation")
	}
	const app = "http://127.0.0.1:27333/"
	c := edge.NewChromium()
	c.MessageCallback = func(string) {}
	w := &fakeWebViewOddBrowser{browser: c}
	if err := installWebViewMessageGuard(w, "about:blank"); err == nil || WebViewMessageGuardEnabled() || c.MessageCallback == nil {
		t.Fatal("failed installation must preserve bindings and forbid cloud frames")
	}
	if err := installWebViewMessageGuard(w, app); err != nil {
		t.Fatal(err)
	}
	if !WebViewMessageGuardEnabled() || c.MessageCallback != nil {
		t.Fatal("guard not enabled or original callback exposed")
	}
	if err := installWebViewMessageGuard(nil, app); err == nil || WebViewMessageGuardEnabled() {
		t.Fatal("another window inherited guard status")
	}
}
