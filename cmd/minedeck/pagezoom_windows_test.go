package main

import (
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

// 测试页：加载完、视口变了各报一次 innerWidth、innerHeight、devicePixelRatio（report 由宿主经 Bind 注入）。
const zoomProbePage = `<!doctype html><meta charset="utf-8"><title>zoom</title><script>
function send(tag) { window.report(tag, window.innerWidth, window.innerHeight, window.devicePixelRatio); }
addEventListener("load", function () { send("load"); });
addEventListener("resize", function () { send("resize"); });
</script>`

// 页面缩放在真的 WebView2 上（复审意见第 3 条）。窗口版的做法照搬：先关用户缩放（applyHostSettings）、取控制器（setupPageZoom），
// 在打开页面之前设一个缩放，然后：
//  1. 设了马上读回：0.839 读回 0.839，虚函数表的格子、double 参数的传法在真 WebView2 上对得上；
//  2. 打开一个本机页面，加载完以后读回缩放、在页面里量视口，记进日志（结论写在 pagezoom_windows.go 开头），
//     并核对视口 = 客户区 ÷ 缩放（测试进程不感知 DPI，按 96 算，逻辑像素就是物理像素）；
//  3. 这时调 resyncPageZoom（窗口版在页面调 hostReady 时做的那一步）：按客户区重算、设上，页面量到的视口不小于 1280×800。
func TestPageZoomLive(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("页面缩放只在 amd64 上做")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	endHidden := beginHiddenCreate("webview", true, true)
	defer endHidden()

	dataDir, err := os.MkdirTemp("", "minedeck-zoom-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for i := 0; i < 50; i++ {
			if os.RemoveAll(dataDir) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Logf("临时的 WebView2 数据目录没删掉：%s", dataDir)
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, zoomProbePage)
	}))
	defer srv.Close()

	w := webview2.NewWithOptions(webview2.WebViewOptions{DataPath: dataDir})
	if w == nil {
		t.Fatal("WebView2 创建失败")
	}
	defer func() {
		w.Destroy()
		w.Run() // 处理完关窗的消息再走，WebView2 的进程跟着退出
	}()
	hwnd := uintptr(w.Window())
	applyHostSettings(w)
	if err := setupPageZoom(w); err != nil {
		t.Fatalf("取控制器失败：%v", err)
	}
	defer stopPageZoom()
	if zoomApplied != 1 {
		t.Errorf("新建的 WebView2 缩放应是 1，读到 %v", zoomApplied)
	}

	const preset = 0.839
	if err := putZoomFactor(zoomCtl, preset); err != nil {
		t.Fatalf("设缩放失败：%v", err)
	}
	if got, err := getZoomFactor(zoomCtl); err != nil || got != preset {
		t.Fatalf("设了 %v 马上读回：%v（err=%v）", preset, got, err)
	}
	var rc nccRect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	cw, ch := rc.Right-rc.Left, rc.Bottom-rc.Top
	dpi := windowDPI(hwnd)
	want, ok := pageZoom(cw, ch, dpi)
	if !ok || want >= 1 || want == preset {
		t.Fatalf("测试窗口的客户区 %d×%d（DPI %d）算出来的缩放 %v，应小于 1、和 %v 不同", cw, ch, dpi, want, preset)
	}
	// 宿主以为已经设好了按客户区算的那个数，实际是 0.839：就是换页以后缩放被改掉、宿主不知道的样子。
	// resyncPageZoom 要以读回来的为准，不然它看 zoomApplied 和算出来的一样就不设了
	zoomApplied = want

	type sample struct {
		w, h      int
		dpr, zoom float64
	}
	near := func(got int, exact float64) bool { return math.Abs(float64(got)-exact) <= 2 }
	var loadSeen bool
	var loaded, resized, last *sample
	var synced float64
	w.Bind("report", func(tag string, iw, ih int, dpr float64) {
		z, _ := getZoomFactor(zoomCtl)
		s := &sample{iw, ih, dpr, z}
		last = s
		if tag == "load" {
			loadSeen = true
		}
		switch {
		case loadSeen && loaded == nil && z > 0 && near(iw, float64(cw)/z) && near(ih, float64(ch)/z):
			// put_ZoomFactor 在宿主线程上立等可读，但传到渲染进程改视口是异步的；
			// 机器忙时极简测试页的 load 可能先到（视口还是未缩放的客户区），紧接着那次 resize 才落到客户区 ÷ z
			loaded = s
			resyncPageZoom(hwnd)
			synced, _ = getZoomFactor(zoomCtl)
		case tag == "resize" && loaded != nil && resized == nil && synced > 0 && near(iw, float64(cw)/synced) && near(ih, float64(ch)/synced):
			resized = s
			w.Terminate()
		}
	})
	timer := time.AfterFunc(liveWindowWait, func() { w.Dispatch(w.Terminate) })
	defer timer.Stop()
	w.Navigate(srv.URL)
	w.Run()

	if loaded == nil {
		t.Fatalf("%s 内页面视口没落到打开后的缩放（最后一次上报：%#v）", liveWindowWait, last)
	}
	t.Logf("客户区 %d×%d（DPI %d）；打开页面之前设 %v，加载完读回 %v，页面量到 innerWidth=%d innerHeight=%d devicePixelRatio=%v",
		cw, ch, dpi, preset, loaded.zoom, loaded.w, loaded.h, loaded.dpr)
	if !near(loaded.w, float64(cw)/loaded.zoom) || !near(loaded.h, float64(ch)/loaded.zoom) {
		t.Errorf("加载完：视口 %d×%d 应约等于客户区 ÷ 缩放 = %.1f×%.1f", loaded.w, loaded.h, float64(cw)/loaded.zoom, float64(ch)/loaded.zoom)
	}
	if synced != want || zoomApplied != want {
		t.Errorf("resyncPageZoom 以后缩放读回 %v、宿主记着 %v，应为按客户区算的 %v", synced, zoomApplied, want)
	}
	if resized == nil {
		t.Fatalf("重算缩放（%v）以后页面视口没跟上，%s 到时（最后一次上报：%#v）", synced, liveWindowWait, last)
	}
	t.Logf("resyncPageZoom 设成 %v 以后：innerWidth=%d innerHeight=%d devicePixelRatio=%v", synced, resized.w, resized.h, resized.dpr)
	if resized.w < designW || resized.h < designH {
		t.Errorf("重算以后视口 %d×%d，应不小于 %d×%d", resized.w, resized.h, designW, designH)
	}
	if !near(resized.w, float64(cw)/want) || !near(resized.h, float64(ch)/want) {
		t.Errorf("重算以后：视口 %d×%d 应约等于客户区 ÷ 缩放 = %.1f×%.1f", resized.w, resized.h, float64(cw)/want, float64(ch)/want)
	}
}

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
