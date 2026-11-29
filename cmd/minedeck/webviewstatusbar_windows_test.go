//go:build windows

package main

import (
	"os"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
)

// browser 字段在、但不是接口的假窗口
type fakeWebViewPtrBrowser struct {
	webview2.WebView
	browser *edge.Chromium
}

// 认不得的窗口结构（依赖库改了、或者根本不是 go-webview2 的窗口）：只返回错误，不 panic，窗口照常打开；报的原因和实际情况对得上。
// fakeWebViewNoBrowser、fakeWebViewOddBrowser 定义在 webviewnav_windows_test.go。
func TestDisableStatusBarRejectsMalformed(t *testing.T) {
	for _, tc := range []struct {
		name string
		w    webview2.WebView
		why  string // 报错里应有的原因
	}{
		{"nil", nil, "WebView 实例为空"},
		{"带类型的空指针", (*fakeWebViewNoBrowser)(nil), "意外的 WebView 实现类型"},
		{"不是指针", fakeWebViewNoBrowser{}, "意外的 WebView 实现类型"},
		{"没有 browser 字段", &fakeWebViewNoBrowser{}, "找不到 browser 字段"},
		{"browser 不是接口", &fakeWebViewPtrBrowser{browser: &edge.Chromium{}}, "browser 字段不是接口"},
		{"browser 是空的", &fakeWebViewOddBrowser{}, "browser 字段是空的"},
		{"browser 类型不对", &fakeWebViewOddBrowser{browser: "not chromium"}, "不是 *edge.Chromium，是 string"},
		{"browser 是空的 Chromium 指针", &fakeWebViewOddBrowser{browser: (*edge.Chromium)(nil)}, "空的 *edge.Chromium 指针"},
		{"Chromium 还没初始化", &fakeWebViewOddBrowser{browser: &edge.Chromium{}}, "还没有初始化好"},
	} {
		err := disableStatusBar(tc.w)
		if err == nil {
			t.Errorf("%s：应当返回错误", tc.name)
			continue
		}
		// 每种畸形输入都该由前面的检查挡下，而不是靠 recover 兜底
		if strings.Contains(err.Error(), "关闭状态栏时出错") {
			t.Errorf("%s：走到了 panic 兜底：%v", tc.name, err)
		}
		if !strings.Contains(err.Error(), tc.why) {
			t.Errorf("%s：报错应说「%s」，实际：%v", tc.name, tc.why, err)
		}
	}
	if _, err := statusBarEnabled(nil); err == nil {
		t.Error("设置对象为空时读回应当返回错误")
	}
}

// 读回用的假 COM 对象：虚函数表第 9 格是记账的 get_IsStatusBarEnabled（写回 TRUE）。回调只建一次，-count 多跑几遍也不多占系统回调槽位。
var (
	fakeGetStatusBarCalls atomic.Int32
	fakeGetStatusBar      = edge.NewComProc(func(_ uintptr, out *int32) uintptr {
		fakeGetStatusBarCalls.Add(1)
		*out = 1
		return comSOK
	})
)

type fakeSettingsObject struct{ vtbl *[12]uintptr }

// 和库的布局一样（一个字的 vtbl，第 9 格是 GetIsStatusBarEnabled）、别的都不一样的几种类型，用来核对布局检查
type (
	vtblSame struct {
		_                     [9]edge.ComProc
		GetIsStatusBarEnabled edge.ComProc
	}
	vtblShifted struct {
		_                     [8]edge.ComProc
		GetIsStatusBarEnabled edge.ComProc
	}
	vtblWrongType struct {
		_                     [9]edge.ComProc
		GetIsStatusBarEnabled uintptr
	}
	vtblMissing      struct{ _ [12]edge.ComProc }
	vtblInner        struct{ vtblSame }
	settingsSame     struct{ vtbl *vtblSame }
	settingsShifted  struct{ vtbl *vtblShifted }
	settingsWrongTyp struct{ vtbl *vtblWrongType }
	settingsMissing  struct{ vtbl *vtblMissing }
	settingsPromoted struct{ vtbl *vtblInner }
	settingsRenamed  struct{ table *vtblSame }
	settingsTwoWords struct {
		vtbl  *vtblSame
		extra uintptr
	}
	settingsNotPtr struct{ vtbl uintptr }
)

// 布局对不上时不调用、只返回错误；对得上时（库的真实类型，和布局相同的另一个类型）照常调用、读回结果。
func TestReadStatusBarChecksLayout(t *testing.T) {
	var table [12]uintptr
	table[settingsGetIsStatusBarEnabled] = uintptr(fakeGetStatusBar)
	obj := unsafe.Pointer(&fakeSettingsObject{vtbl: &table})

	for _, ok := range []reflect.Type{reflect.TypeFor[edge.ICoreWebViewSettings](), reflect.TypeFor[settingsSame]()} {
		before := fakeGetStatusBarCalls.Load()
		on, err := readStatusBar(obj, ok)
		if err != nil || !on || fakeGetStatusBarCalls.Load() != before+1 {
			t.Errorf("%s 的布局对得上，应调一次并读回开着：on=%v err=%v 调了 %d 次", ok, on, err, fakeGetStatusBarCalls.Load()-before)
		}
	}
	for _, bad := range []reflect.Type{
		reflect.TypeFor[settingsShifted](), reflect.TypeFor[settingsWrongTyp](), reflect.TypeFor[settingsMissing](),
		reflect.TypeFor[settingsPromoted](), reflect.TypeFor[settingsRenamed](), reflect.TypeFor[settingsTwoWords](),
		reflect.TypeFor[settingsNotPtr](), reflect.TypeFor[uintptr](),
	} {
		before := fakeGetStatusBarCalls.Load()
		if _, err := readStatusBar(obj, bad); err == nil {
			t.Errorf("%s 的布局对不上，应返回错误", bad)
		}
		if n := fakeGetStatusBarCalls.Load() - before; n != 0 {
			t.Errorf("%s 的布局对不上，不该调用（调了 %d 次）", bad, n)
		}
	}
	if _, err := readStatusBar(nil, reflect.TypeFor[edge.ICoreWebViewSettings]()); err == nil {
		t.Error("对象为空时应返回错误")
	}
}

// 用真实的 WebView2 隐藏窗口：状态栏默认开着，disableStatusBar 以后读回来是关的。
func TestDisableStatusBarLive(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	endHidden := beginHiddenCreate("webview", true, true)
	defer endHidden()

	dataDir, err := os.MkdirTemp("", "minedeck-statusbar-test")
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

	w := webview2.NewWithOptions(webview2.WebViewOptions{DataPath: dataDir})
	if w == nil {
		t.Fatal("WebView2 创建失败")
	}
	defer func() {
		w.Destroy()
		w.Run() // 处理完关窗的消息再走，WebView2 的进程跟着退出
	}()

	s, err := webviewSettings(w)
	if err != nil {
		t.Fatalf("取设置对象失败：%v", err)
	}
	if on, err := statusBarEnabled(s); err != nil || !on {
		t.Fatalf("新建的窗口状态栏应是开着的（WebView2 的默认值）：on=%v err=%v", on, err)
	}
	if err := disableStatusBar(w); err != nil {
		t.Fatalf("关闭状态栏失败：%v", err)
	}
	if on, err := statusBarEnabled(s); err != nil || on {
		t.Fatalf("关闭以后读回来应是关的：on=%v err=%v", on, err)
	}
	if err := disableStatusBar(w); err != nil { // 已经关了的再关一次照样成功
		t.Fatalf("再关一次失败：%v", err)
	}
}
