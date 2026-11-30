package main

import (
	"math"
	"reflect"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

// put_ZoomFactor 的参数是 double，靠 Go 在 amd64 上把系统调用的前四个参数也放进 XMM 寄存器（见 pagezoom_windows.go 开头）。
// 拿 C 运行库的 pow(double, double) 核对：两个参数分别在 XMM0、XMM1（put_ZoomFactor 的 double 是第二个参数，也在 XMM1），
// 结果在 XMM0，Go 把它放进第二个返回值。换了 Go 版本、这一步没了，这条测试会失败。
func TestFloatArgReachesNative(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("页面缩放只在 amd64 上做")
	}
	pow := windows.NewLazySystemDLL("msvcrt.dll").NewProc("pow")
	if err := pow.Find(); err != nil {
		t.Skipf("没有 msvcrt.dll 的 pow：%v", err)
	}
	_, r2, _ := syscall.SyscallN(pow.Addr(), float64Arg(2), float64Arg(10))
	if got := math.Float64frombits(uint64(r2)); got != 1024 {
		t.Fatalf("pow(2, 10) 得到 %v：double 参数没传进浮点寄存器", got)
	}
}

// go-webview2 现在这版的控制器类型对得上假定的布局；对不上的类型要报错，不往下调。
func TestCheckControllerLayout(t *testing.T) {
	if err := checkControllerLayout(reflect.TypeFor[edge.ICoreWebView2Controller]()); err != nil {
		t.Fatalf("go-webview2 的控制器布局和假定的不一样：%v", err)
	}
	type twoWords struct{ a, b uintptr }
	type noZoom struct {
		vtbl *struct{ QueryInterface, AddRef, Release edge.ComProc }
	}
	type swapped struct {
		vtbl *struct {
			QueryInterface, AddRef, Release, GetIsVisible, PutIsVisible, GetBounds, PutBounds edge.ComProc
			PutZoomFactor, GetZoomFactor                                                      edge.ComProc
		}
	}
	for _, bad := range []reflect.Type{reflect.TypeFor[twoWords](), reflect.TypeFor[noZoom](), reflect.TypeFor[swapped](), reflect.TypeFor[uintptr]()} {
		if checkControllerLayout(bad) == nil {
			t.Errorf("%s 不是假定的布局，应报错", bad)
		}
	}
}

// 冒充 COM 对象的一块内存和它的虚函数表：放在包级变量里，地址不变。回调把收到的参数记下来。
var (
	fakeCtlVtbl [ctlPutZoomFactor + 1]uintptr
	fakeCtl     = struct {
		vtbl *[ctlPutZoomFactor + 1]uintptr
	}{&fakeCtlVtbl}
	fakeZoom float64
	fakeThis uintptr
	fakeHR   uintptr
)

// getZoomFactor、putZoomFactor 照虚函数表的格子调、把对象自己当 this 传、按 HRESULT 判成败。
// Go 的回调从整数寄存器取参数，验不到 XMM 那一路（那一路见 TestFloatArgReachesNative）。
func TestZoomFactorCalls(t *testing.T) {
	fakeCtlVtbl[ctlGetZoomFactor] = syscall.NewCallback(func(this uintptr, out *float64) uintptr {
		fakeThis = this
		*out = fakeZoom
		return fakeHR
	})
	fakeCtlVtbl[ctlPutZoomFactor] = syscall.NewCallback(func(this, bits uintptr) uintptr {
		fakeThis = this
		if int32(fakeHR) >= 0 {
			fakeZoom = math.Float64frombits(uint64(bits))
		}
		return fakeHR
	})
	obj := unsafe.Pointer(&fakeCtl)

	fakeZoom, fakeHR = 1, 0
	if err := putZoomFactor(obj, 0.839); err != nil || fakeZoom != 0.839 || fakeThis != uintptr(obj) {
		t.Fatalf("put：err=%v，对面收到 %v，this=%#x（应为 %#x）", err, fakeZoom, fakeThis, uintptr(obj))
	}
	fakeThis = 0
	if z, err := getZoomFactor(obj); err != nil || z != 0.839 || fakeThis != uintptr(obj) {
		t.Fatalf("get：得到 %v、err=%v，this=%#x", z, err, fakeThis)
	}

	fakeHR = 0x80070057 // E_INVALIDARG
	if err := putZoomFactor(obj, -1); err == nil {
		t.Error("put 返回失败的 HRESULT 时应报错")
	}
	if _, err := getZoomFactor(obj); err == nil {
		t.Error("get 返回失败的 HRESULT 时应报错")
	}
	fakeHR = 0

	if _, err := comMethod(nil, ctlPutZoomFactor); err == nil {
		t.Error("对象为空时应报错")
	}
	empty := struct {
		vtbl *[ctlPutZoomFactor + 1]uintptr
	}{}
	if _, err := comMethod(unsafe.Pointer(&empty), ctlPutZoomFactor); err == nil {
		t.Error("没有虚函数表时应报错")
	}
	if _, err := comMethod(obj, 3); err == nil {
		t.Error("空的格子应报错")
	}
}
