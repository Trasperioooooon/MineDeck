//go:build windows

package main

import (
	"errors"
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
	"github.com/jchv/go-webview2/webviewloader"
)

// browser 字段在、但不是接口的假窗口
type fakeWebViewPtrBrowser struct {
	webview2.WebView
	browser *edge.Chromium
}

// 认不得的窗口结构（依赖库改了、或者根本不是 go-webview2 的窗口）：只返回错误，不 panic，窗口照常打开；报的原因和实际情况对得上。
// 状态栏、用户缩放、捏合缩放、浏览器功能键、滑动前进后退几项走的是同一条路，每项都试。fakeWebViewNoBrowser、fakeWebViewOddBrowser 定义在 webviewnav_windows_test.go。
func TestDisableSettingRejectsMalformed(t *testing.T) {
	for _, bs := range hostSettings {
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
			err := disableSetting(tc.w, bs)
			if err == nil {
				t.Errorf("%s、%s：应当返回错误", bs.name, tc.name)
				continue
			}
			// 每种畸形输入都该由前面的检查挡下，而不是靠 recover 兜底
			if strings.Contains(err.Error(), "关闭"+bs.label+"时出错") {
				t.Errorf("%s、%s：走到了 panic 兜底：%v", bs.name, tc.name, err)
			}
			if !strings.Contains(err.Error(), tc.why) {
				t.Errorf("%s、%s：报错应说「%s」，实际：%v", bs.name, tc.name, tc.why, err)
			}
		}
		if _, err := settingEnabled(nil, bs); err == nil {
			t.Errorf("%s：设置对象为空时读回应当返回错误", bs.name)
		}
	}
}

// 读回用的假 COM 对象：虚函数表第 9 格是记账的 get_IsStatusBarEnabled（写回 TRUE），第 17 格是 get_IsZoomControlEnabled（写回 FALSE）。
// 回调只建一次，-count 多跑几遍也不多占系统回调槽位。
var (
	fakeGetStatusBarCalls atomic.Int32
	fakeGetStatusBar      = edge.NewComProc(func(_ uintptr, out *int32) uintptr {
		fakeGetStatusBarCalls.Add(1)
		*out = 1
		return comSOK
	})
	fakeGetZoomControlCalls atomic.Int32
	fakeGetZoomControl      = edge.NewComProc(func(_ uintptr, out *int32) uintptr {
		fakeGetZoomControlCalls.Add(1)
		*out = 0
		return comSOK
	})
)

type fakeSettingsObject struct{ vtbl *[20]uintptr }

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
func TestReadBoolSettingChecksLayout(t *testing.T) {
	var table [20]uintptr
	table[statusBarSetting.getSlot] = uintptr(fakeGetStatusBar)
	table[zoomControlSetting.getSlot] = uintptr(fakeGetZoomControl)
	obj := unsafe.Pointer(&fakeSettingsObject{vtbl: &table})

	for _, ok := range []reflect.Type{reflect.TypeFor[edge.ICoreWebViewSettings](), reflect.TypeFor[settingsSame]()} {
		before := fakeGetStatusBarCalls.Load()
		on, err := readBoolSetting(obj, ok, statusBarSetting)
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
		if _, err := readBoolSetting(obj, bad, statusBarSetting); err == nil {
			t.Errorf("%s 的布局对不上，应返回错误", bad)
		}
		if n := fakeGetStatusBarCalls.Load() - before; n != 0 {
			t.Errorf("%s 的布局对不上，不该调用（调了 %d 次）", bad, n)
		}
	}
	if _, err := readBoolSetting(nil, reflect.TypeFor[edge.ICoreWebViewSettings](), statusBarSetting); err == nil {
		t.Error("对象为空时应返回错误")
	}

	// 用户缩放那一项：库的真实类型里 GetIsZoomControlEnabled 在第 17 格，读的是那一格（写回 FALSE），不是状态栏那一格
	before, sbBefore := fakeGetZoomControlCalls.Load(), fakeGetStatusBarCalls.Load()
	if on, err := readBoolSetting(obj, reflect.TypeFor[edge.ICoreWebViewSettings](), zoomControlSetting); err != nil || on ||
		fakeGetZoomControlCalls.Load() != before+1 || fakeGetStatusBarCalls.Load() != sbBefore {
		t.Errorf("用户缩放应读第 %d 格一次、读回关着、不碰状态栏那一格：on=%v err=%v 调了 %d 次（状态栏那一格 %d 次）", zoomControlSetting.getSlot, on, err,
			fakeGetZoomControlCalls.Load()-before, fakeGetStatusBarCalls.Load()-sbBefore)
	}
	// 只有状态栏那一格对得上的类型：问用户缩放要报错、不调用
	before = fakeGetZoomControlCalls.Load()
	if _, err := readBoolSetting(obj, reflect.TypeFor[settingsSame](), zoomControlSetting); err == nil {
		t.Error("类型里没有 GetIsZoomControlEnabled，应返回错误")
	}
	if n := fakeGetZoomControlCalls.Load() - before; n != 0 {
		t.Errorf("用户缩放的布局对不上，不该调用（调了 %d 次）", n)
	}
	// 要关的每一项，格子都和库里声明的对得上（浏览器功能键在第 23 格、捏合在第 29 格、滑动前进后退在第 31 格，库把 Settings 到 Settings9 接成一张表）
	for _, bs := range hostSettings {
		if err := checkVtblSlot(reflect.TypeFor[edge.ICoreWebViewSettings](), "Get"+bs.name, bs.getSlot); err != nil {
			t.Errorf("%s 的格子和库里的对不上：%v", bs.name, err)
		}
	}
}

// 基础接口以外的项先看运行时版本：太旧、取不到、比不了都不动，不往下调虚函数表；本机装着的真运行时够新
func TestRuntimeAtLeast(t *testing.T) {
	older := int32(-1)
	fake := func(v1, v2 string) (int, error) {
		switch {
		case v1 == "bad":
			return 0, errors.New("格式不对")
		case v1 < v2: // 测试里的几个版本号按字面比就对
			return int(uint32(older)), nil // 和库在 64 位上给的一样：只有低 32 位是 -1
		case v1 > v2:
			return 1, nil
		}
		return 0, nil
	}
	for _, c := range []struct {
		ver    string
		verErr error
		ok     bool
	}{
		{"131.0.2903.40", nil, true},
		{"100.0.0.0", nil, true},
		{"099.0.1150.39", nil, false},
		{"", nil, false},
		{"131.0.2903.40", errors.New("没装"), false},
		{"bad", nil, false},
	} {
		if err := runtimeAtLeast(c.ver, c.verErr, "100.0.0.0", fake); (err == nil) != c.ok {
			t.Errorf("版本 %q（取的时候出错 %v）应 ok=%v，得到 %v", c.ver, c.verErr, c.ok, err)
		}
	}
	// 用库里真的比较函数：早一点的要认得出来
	if err := runtimeAtLeast("93.0.961.44", nil, "100.0.0.0", webviewloader.CompareBrowserVersions); err == nil {
		t.Error("真的比较函数：93 应早于 100，却放行了")
	}
	if err := runtimeAtLeast("131.0.2903.40", nil, "100.0.0.0", webviewloader.CompareBrowserVersions); err != nil {
		t.Errorf("真的比较函数：131 应不早于 100：%v", err)
	}
	ver, err := webviewloader.GetInstalledVersion()
	if err != nil || ver == "" {
		t.Skipf("本机取不到 WebView2 运行时版本：%q %v", ver, err)
	}
	for _, bs := range hostSettings {
		if bs.minRuntime == "" {
			continue
		}
		if err := runtimeAtLeast(ver, nil, bs.minRuntime, webviewloader.CompareBrowserVersions); err != nil {
			t.Errorf("本机的运行时 %s 应够新、能关%s：%v", ver, bs.label, err)
		}
	}
}

// 用真实的 WebView2 隐藏窗口，核对窗口版打开页面之前做的那一步（applyHostSettings）：
// 五项默认都开着；只关状态栏时另外几项不受影响；applyHostSettings 以后每一项读回来都是关的。
func TestHostSettingsLive(t *testing.T) {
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
	ver, verErr := webviewloader.GetInstalledVersion()
	for _, bs := range hostSettings {
		if bs.minRuntime == "" {
			continue
		}
		if err := runtimeAtLeast(ver, verErr, bs.minRuntime, webviewloader.CompareBrowserVersions); err != nil {
			t.Skipf("下面要直接读%s那一格，本机的运行时可能没有：%v", bs.label, err)
		}
	}
	for _, bs := range hostSettings {
		if on, err := settingEnabled(s, bs); err != nil || !on {
			t.Fatalf("新建的窗口 %s 应是开着的（WebView2 的默认值）：on=%v err=%v", bs.name, on, err)
		}
	}
	if err := disableSetting(w, statusBarSetting); err != nil {
		t.Fatalf("关闭状态栏失败：%v", err)
	}
	for _, bs := range hostSettings[1:] {
		if on, err := settingEnabled(s, bs); err != nil || !on {
			t.Fatalf("只关状态栏，%s 应还开着（是不同的格子）：on=%v err=%v", bs.name, on, err)
		}
	}

	applyHostSettings(w)
	for _, bs := range hostSettings {
		if on, err := settingEnabled(s, bs); err != nil || on {
			t.Fatalf("applyHostSettings 以后 %s 读回来应是关的：on=%v err=%v", bs.name, on, err)
		}
		if err := disableSetting(w, bs); err != nil { // 已经关了的再关一次照样成功
			t.Fatalf("%s 再关一次失败：%v", bs.name, err)
		}
	}
}
