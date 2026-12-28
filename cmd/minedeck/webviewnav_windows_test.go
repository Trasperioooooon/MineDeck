//go:build windows

package main

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
)

// 冒充 go-webview2 窗口的假实现：嵌入接口只为满足 webview2.WebView，方法都不会被调到。
type fakeWebViewNoBrowser struct{ webview2.WebView }

type fakeWebViewOddBrowser struct {
	webview2.WebView
	browser any
}

func TestExtractCoreWebView2RejectsMalformed(t *testing.T) {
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
		{"Chromium 里还没有 ICoreWebView2", &fakeWebViewOddBrowser{browser: &edge.Chromium{}}},
	} {
		_, _, _, err := extractCoreWebView2(tc.w)
		if err == nil {
			t.Errorf("%s：应当返回错误", tc.name)
			continue
		}
		// 每种畸形输入都该由前面的检查挡下，而不是靠反射 panic 后的兜底
		if strings.Contains(err.Error(), "反射读取") {
			t.Errorf("%s：走到了 panic 兜底：%v", tc.name, err)
		}
	}
}

var (
	fakePutCancelCalls atomic.Int32
	fakePutCancelValue atomic.Int32
	// 记账用的 put_Cancel：只建一次，-count 多跑几遍也不会多占系统回调槽位
	fakePutCancel = edge.NewComProc(func(_, cancel uintptr) uintptr {
		fakePutCancelCalls.Add(1)
		fakePutCancelValue.Store(int32(cancel))
		return comSOK
	})
)

func TestNavHandlerInvokeCancelsWhenCallbackPanics(t *testing.T) {
	fakePutCancelCalls.Store(0)
	fakePutCancelValue.Store(0)
	id := registerNavCallback(func(*navStartingEventArgs) { panic("模拟回调出错") })
	t.Cleanup(func() {
		navHandlersMu.Lock()
		delete(navHandlers, id)
		navHandlersMu.Unlock()
	})
	var logBuf bytes.Buffer
	oldOut := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(oldOut) })

	args := &navStartingEventArgs{vtbl: &navStartingEventArgsVtbl{PutCancel: fakePutCancel}}
	if r := navHandlerInvoke(&navStartingHandler{id: id}, nil, args); r != comSOK {
		t.Errorf("回调出错也应照常回 S_OK，实际 0x%X", r)
	}
	if n, v := fakePutCancelCalls.Load(), fakePutCancelValue.Load(); n != 1 || v != 1 {
		t.Errorf("回调出错后应取消这次导航（put_Cancel(1) 一次），实际调了 %d 次、最后一次的值 %d", n, v)
	}
	if !strings.Contains(logBuf.String(), "导航拦截") {
		t.Errorf("回调出错应记日志，实际日志：%q", logBuf.String())
	}
}

// 真窗口用例等事件的上限。第一页要先等 WebView2 的进程启动，CI 机器忙时超过 10 秒；
// 事件一到就往下走，上限放宽不会拖慢正常的运行。
const liveWindowWait = time.Minute

// waitLive 等一个应当发生的事件。没等到时报错并返回 false，调用方应停下：后面的步骤都以它为前提，继续比对只会连带报错。
func waitLive[T any](t *testing.T, ch <-chan T, what string) (v T, ok bool) {
	t.Helper()
	select {
	case v = <-ch:
		return v, true
	case <-time.After(liveWindowWait):
		t.Errorf("%s：%s 内没有等到", what, liveWindowWait)
		return v, false
	}
}

// 用真实 WebView2 隐藏窗口验证 NavigationStarting 拦截（全部走本地 httptest.Server，不连外网）：
//  1. 同源页面正常加载并能读回标题；
//  2. 页面内脚本 location.href 跳到外部本地服务 extSrv 时，主窗口取消提交并留在 APP_HOME，
//     外跳 URL 转交 launchURL 且打开失败时回调 onFail；
//  3. 非 http(s) 地址（file:///）被拦下留在原页且不交给 launchURL；
//  4. 同源跳转（查询带反斜杠、# 后带零散 % 和反斜杠再刷新）照常加载、不交外部浏览器；退出消息循环前 removeGuard 幂等清理不崩溃。
func TestWebViewNavInterceptorLive(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	endHidden := beginHiddenCreate("webview", true, true)
	defer endHidden()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/next":
			fmt.Fprint(w, `<!doctype html><title>SAME_NEXT</title>`)
		default:
			fmt.Fprint(w, `<!doctype html><title>APP_HOME</title>`)
		}
	}))
	defer srv.Close()

	// 只记下、不断言：取消导航挡不住请求本身，这一笔发不发是 WebView2 的事，这里只把看到的写进测试输出
	extSeen := make(chan string, 8)
	extSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case extSeen <- r.Method + " " + r.URL.Path + " Sec-Fetch-Mode=" + r.Header.Get("Sec-Fetch-Mode"):
		default:
		}
		fmt.Fprint(w, `<!doctype html><title>EXT_PAGE</title>`)
	}))
	defer extSrv.Close()
	defer func() {
		var seen []string
		for len(extSeen) > 0 {
			seen = append(seen, <-extSeen)
		}
		t.Logf("导航被取消时外部服务收到 %d 笔请求：%q", len(seen), seen)
	}()

	dataDir, err := os.MkdirTemp("", "minedeck-nav-test")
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

	extTarget := extSrv.URL + "/fail-open"
	launched := make(chan string, 4)
	launchErr := make(chan error, 1)
	oldLaunch := launchURL
	launchURL = func(u string) error {
		launched <- u
		if u == extTarget {
			return errors.New("模拟浏览器拉起失败")
		}
		return nil
	}
	t.Cleanup(func() { launchURL = oldLaunch })

	w := webview2.NewWithOptions(webview2.WebViewOptions{DataPath: dataDir})
	if w == nil {
		t.Fatal("WebView2 创建失败")
	}
	defer func() {
		w.Destroy()
		w.Run()
	}()

	removeGuard, err := installWebViewNavGuard(w, srv.URL, func(err error) {
		launchErr <- err
	})
	if err != nil {
		t.Fatalf("installWebViewNavGuard 失败：%v", err)
	}

	stepCh := make(chan string, 8)
	locCh := make(chan string, 4)
	_ = w.Bind("reportPage", func(title string) {
		stepCh <- title
	})
	_ = w.Bind("reportLoc", func(s string) {
		locCh <- s
	})
	w.Init("window.addEventListener('DOMContentLoaded', () => { reportPage(document.title); });")

	w.Navigate(srv.URL + "/")
	go func() {
		defer w.Dispatch(func() {
			removeGuard()
			removeGuard()
			w.Terminate()
		})
		waitTitle := func(want string) bool {
			for {
				got, ok := waitLive(t, stepCh, "页面 "+strconv.Quote(want))
				if !ok || got == want {
					return ok
				}
				t.Errorf("收到意外页面标题：got=%q want=%q", got, want)
			}
		}
		// 读回当前地址和标题，应仍是首页
		stayedHome := func(step string) bool {
			w.Dispatch(func() { w.Eval("reportLoc(location.href + '|' + document.title)") })
			got, ok := waitLive(t, locCh, step+"：读回 location.href")
			if want := srv.URL + "/|APP_HOME"; ok && got != want {
				t.Errorf("%s：没有拦住，当前页面是 %q，应停留在 %q", step, got, want)
			}
			return ok
		}

		if !waitTitle("APP_HOME") {
			return
		}

		// 2. 页面内脚本企图通过 location.href 跳到外部服务：必须取消且留在原页 APP_HOME。
		w.Dispatch(func() { w.Eval("location.href = " + strconv.Quote(extTarget)) })
		ext, ok := waitLive(t, launched, "外跳地址转交系统默认浏览器")
		if !ok {
			return
		}
		if ext != extTarget {
			t.Errorf("交给外部浏览器的地址不符：%q", ext)
		}
		openErr, ok := waitLive(t, launchErr, "外部打开失败时回调 onFail")
		if !ok {
			return
		}
		if openErr == nil {
			t.Error("期望收到非空 onFail 错误")
		}
		time.Sleep(250 * time.Millisecond)
		if !stayedHome("外跳以后") {
			return
		}
		select {
		case title := <-stepCh:
			t.Errorf("拦截外跳期间不应提交新页面：got=%q", title)
		default:
		}

		// 3. 非 http(s) 协议（file:///）：应取消导航，既不交给 launchURL 也留在 APP_HOME。
		w.Dispatch(func() { w.Navigate("file:///C:/Windows/win.ini") })
		noneLaunched := func(step string) {
			select {
			case u := <-launched:
				t.Errorf("%s：不该交给外部浏览器：%q", step, u)
			case <-time.After(300 * time.Millisecond):
			}
		}
		noneLaunched("file:/// 地址")
		if !stayedHome("file:/// 导航以后") {
			return
		}

		// 4. 同源脚本跳转照常加载，地址里的反斜杠、# 后面零散的 % 也不能让它被当成外部链接（A89）。
		w.Dispatch(func() { w.Eval(`location.href = '/next?p=C:\\x'`) })
		if !waitTitle("SAME_NEXT") {
			return
		}
		noneLaunched("同源地址的查询里带反斜杠")
		w.Dispatch(func() { w.Eval(`location.hash = 'a%zz\\b'; location.reload()`) })
		if !waitTitle("SAME_NEXT") {
			return
		}
		noneLaunched("同源地址的 # 后面带零散的 % 和反斜杠再刷新")
	}()

	w.Run()
}
