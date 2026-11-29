//go:build windows

package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
)

// 认不得的窗口结构（依赖库改了、或者根本不是 go-webview2 的窗口）：只返回错误，不 panic，窗口照常打开。
// fakeWebViewNoBrowser、fakeWebViewOddBrowser 定义在 webviewnav_windows_test.go。
func TestDisableStatusBarRejectsMalformed(t *testing.T) {
	for _, tc := range []struct {
		name string
		w    webview2.WebView
	}{
		{"nil", nil},
		{"带类型的空指针", (*fakeWebViewNoBrowser)(nil)},
		{"不是指针", fakeWebViewNoBrowser{}},
		{"没有 browser 字段", &fakeWebViewNoBrowser{}},
		{"browser 是空的", &fakeWebViewOddBrowser{}},
		{"browser 类型不对", &fakeWebViewOddBrowser{browser: "not chromium"}},
		{"browser 是空的 Chromium 指针", &fakeWebViewOddBrowser{browser: (*edge.Chromium)(nil)}},
		{"Chromium 还没初始化", &fakeWebViewOddBrowser{browser: &edge.Chromium{}}},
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
	}
	if _, err := statusBarEnabled(nil); err == nil {
		t.Error("设置对象为空时读回应当返回错误")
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
