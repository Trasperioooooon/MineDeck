package main

import (
	"bytes"
	"log"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"minedeck/internal/hostdlg"

	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

func TestWebViewDownloadFileName(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`C:\Users\张三\Downloads\世界 1.zip`, "世界 1.zip"},
		{`..\../server/备份.zip`, "备份.zip"},
		{`\\server\dir\文件.txt`, "文件.txt"},
		{`C:notes.txt`, "notes.txt"},
		{`C:\folder\`, "download"},
		{"", "download"}, {"..", "download"}, {`dir\..`, "download"},
		{"CON", "download"}, {"aux.txt", "download"}, {"lPt² .tar.gz", "download"},
		{"N?UL.zip", "download"}, {"console.txt", "console.txt"},
		{"name.zip. .  ", "name.zip"}, {"a\nb:<>*?\"|\x00c", "abc"},
		{`*?<>:"|`, "download"}, {"\x00\r\n\t", "download"},
		{strings.Repeat("a", 300), strings.Repeat("a", 255)},
		{strings.Repeat("😀", 130) + ".zip", strings.Repeat("😀", 125) + ".zip"},
		{strings.Repeat("中", 251) + ".zip", strings.Repeat("中", 251) + ".zip"},
	} {
		if got := downloadFileName(tc.raw); got != tc.want {
			t.Errorf("downloadFileName(%q) = %q，期望 %q", tc.raw, got, tc.want)
		}
	}
}

const downloadTestFailure = 0x80004005

// 假控制器、基础接口和 _4 共用这一对象。槽位独立按 SDK 填，测试也走实际的 QueryInterface 和订阅。
type testDownloadView struct {
	vtbl               *[77]uintptr
	handler            *downloadHandler
	refs, removes      int
	failQuery, failAdd bool
	token              uint64
}

const downloadTestToken = 0x123456789abcdef0

var testDownloadViewVtbl = [77]uintptr{
	25: syscall.NewCallback(func(v *testDownloadView, out **testDownloadView) uintptr {
		v.refs++
		*out = v
		return 0
	}),
	0: syscall.NewCallback(func(v *testDownloadView, iid *windows.GUID, out **testDownloadView) uintptr {
		if v.failQuery || *iid != iidDownloadCore4 {
			return comENoIface
		}
		v.refs++
		*out = v
		return 0
	}),
	2: syscall.NewCallback(func(v *testDownloadView) uintptr {
		v.refs--
		return uintptr(v.refs)
	}),
	75: syscall.NewCallback(func(v *testDownloadView, h *downloadHandler, token *uint64) uintptr {
		if v.failAdd {
			return downloadTestFailure
		}
		var got *downloadHandler
		hr, _, _ := edge.ComProc(h.vtbl[0]).Call(uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(&iidDownloadHandler)), uintptr(unsafe.Pointer(&got)))
		if int32(hr) < 0 {
			return hr
		}
		if got != h {
			return downloadTestFailure
		}
		v.handler = got
		*token = downloadTestToken
		return 0
	}),
	76: testDownloadRemoveCallback(),
}

func testDownloadRemoveCallback() uintptr {
	remove := func(v *testDownloadView, token uint64) uintptr {
		v.removes++
		v.token = token
		syscall.SyscallN(v.handler.vtbl[2], uintptr(unsafe.Pointer(v.handler)))
		return 0
	}
	if unsafe.Sizeof(uintptr(0)) == 4 {
		return syscall.NewCallback(func(v *testDownloadView, lo, hi uintptr) uintptr {
			return remove(v, uint64(lo)|uint64(hi)<<32)
		})
	}
	return syscall.NewCallback(remove)
}

func (v *testDownloadView) subscribe(t *testing.T, dispatch func(func())) (func(), error) {
	// 假 COM 接口要跨回调持有，不能留在会随栈增长而搬动的 Go 栈上。
	var pin runtime.Pinner
	pin.Pin(v)
	t.Cleanup(pin.Unpin)
	v.vtbl = &testDownloadViewVtbl
	return subscribeDownloads((*edge.ICoreWebView2Controller)(unsafe.Pointer(v)), dispatch)
}

func TestWebViewDownloadSubscription(t *testing.T) {
	for _, v := range []*testDownloadView{{failQuery: true}, {failAdd: true}} {
		stop, err := v.subscribe(t, nil)
		if err == nil || stop != nil || v.refs != 0 || v.removes != 0 {
			t.Fatalf("订阅失败未清理：%+v, err=%v", v, err)
		}
	}
	v := new(testDownloadView)
	stop, err := v.subscribe(t, func(func()) {})
	if err != nil {
		t.Fatal(err)
	}
	if v.refs != 1 || v.handler == nil || v.handler.refs.Load() != 1 {
		t.Fatalf("订阅后的引用不对：%+v", v)
	}
	stop()
	stop()
	_, registered := downloadHandlers.Load(v.handler)
	if v.refs != 0 || registered || v.handler.refs.Load() != 0 || v.removes != 1 || v.token != downloadTestToken {
		t.Fatalf("注销后仍有引用或 token 不对：%+v", v)
	}
}

// 模拟两张不同的虚表，记录每次 COM 调用的线程和顺序，包括 Complete 后的两次 Release。
type testDownloadArgs struct {
	vtbl                        *[11]uintptr
	deferral                    testDownloadDeferral
	ui                          uint32
	steps                       []string
	suggested, result           string
	failGet, failSet, failDefer bool
	failComplete                bool
}

type testDownloadDeferral struct {
	vtbl *[4]uintptr
	args *testDownloadArgs
}

func (a *testDownloadArgs) record(step string) uintptr {
	if currentUIThreadID() != a.ui {
		step += "(非界面线程)"
	}
	a.steps = append(a.steps, step)
	return 0
}

var testDownloadDup = windows.NewLazySystemDLL("shlwapi.dll").NewProc("SHStrDupW")

var testDownloadArgsVtbl = [11]uintptr{
	1: syscall.NewCallback(func(a *testDownloadArgs) uintptr { a.record("retain"); return 2 }),
	2: syscall.NewCallback(func(a *testDownloadArgs) uintptr { a.record("releaseArgs"); return 1 }),
	5: syscall.NewCallback(func(a *testDownloadArgs, cancel uintptr) uintptr {
		if cancel != 1 {
			return a.record("wrongCancel")
		}
		return a.record("cancel")
	}),
	6: syscall.NewCallback(func(a *testDownloadArgs, out **uint16) uintptr {
		a.record("read")
		p, _ := windows.UTF16PtrFromString(a.suggested)
		hr, _, _ := testDownloadDup.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(out)))
		if a.failGet {
			return downloadTestFailure // 即使交出了字符串也不能采信
		}
		return hr
	}),
	7: syscall.NewCallback(func(a *testDownloadArgs, path *uint16) uintptr {
		a.record("set")
		if a.failSet {
			return downloadTestFailure
		}
		a.result = windows.UTF16PtrToString(path)
		return 0
	}),
	9: syscall.NewCallback(func(a *testDownloadArgs, _ uintptr) uintptr { return a.record("handled") }),
	10: syscall.NewCallback(func(a *testDownloadArgs, out **testDownloadDeferral) uintptr {
		a.record("defer")
		if a.failDefer {
			return downloadTestFailure
		}
		*out = &a.deferral
		return 0
	}),
}

var testDownloadDeferralVtbl = [4]uintptr{
	2: syscall.NewCallback(func(d *testDownloadDeferral) uintptr { return d.args.record("releaseDeferral") }),
	3: syscall.NewCallback(func(d *testDownloadDeferral) uintptr {
		d.args.record("complete")
		if d.args.failComplete {
			return downloadTestFailure
		}
		return 0
	}),
}

func (a *testDownloadArgs) fire(h *downloadHandler) {
	a.vtbl = &testDownloadArgsVtbl
	a.deferral = testDownloadDeferral{&testDownloadDeferralVtbl, a}
	a.ui = currentUIThreadID()
	edge.ComProc(h.vtbl[3]).Call(uintptr(unsafe.Pointer(h)), 0, uintptr(unsafe.Pointer(a)))
}

func (a *testDownloadArgs) check(t *testing.T, steps, result string) {
	t.Helper()
	if got := strings.Join(a.steps, " "); got != steps || a.result != result {
		t.Fatalf("实际调用 %q，路径 %q，期望 %q，路径 %q", got, a.result, steps, result)
	}
}

func nextDownloadDispatch(t *testing.T, jobs <-chan func()) func() {
	t.Helper()
	select {
	case job := <-jobs:
		return job
	case <-time.After(3 * time.Second):
		t.Fatal("等不到返回界面线程的派发")
		return nil
	}
}

const (
	downloadStarted  = "read retain defer"
	downloadFinished = " complete releaseDeferral releaseArgs"
)

func TestWebViewDownloadStarting(t *testing.T) {
	const dest = `D:\备份\我的文件.zip`
	for _, tc := range []struct {
		name, chosen                string
		err                         error
		failGet, failSet, failDefer bool
		failComplete, panicDialog   bool
		wantAction, wantPath        string
		wantLog                     bool
	}{
		{name: "保存", chosen: dest, wantAction: "set", wantPath: dest},
		{name: "取消", wantAction: "cancel"},
		{name: "对话框正忙", err: hostdlg.ErrBusy, wantAction: "cancel", wantLog: true},
		{name: "对话框不可用", err: hostdlg.ErrUnavailable, chosen: dest, wantAction: "cancel", wantLog: true},
		{name: "对话框异常", panicDialog: true, wantAction: "cancel", wantLog: true},
		{name: "读取失败忽略建议路径", failGet: true, chosen: dest, wantAction: "set", wantPath: dest},
		{name: "设置路径失败", chosen: dest, failSet: true, wantAction: "set cancel", wantLog: true},
		{name: "取不到延期", failDefer: true, wantLog: true},
		{name: "完成延期失败仍释放", failComplete: true, wantAction: "cancel", wantLog: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			jobs := make(chan func(), 8)
			view := new(testDownloadView)
			stop, err := view.subscribe(t, func(job func()) { jobs <- job })
			if err != nil {
				t.Fatal(err)
			}
			defer stop()
			var logs bytes.Buffer
			writer := log.Writer()
			log.SetOutput(&logs)
			defer log.SetOutput(writer)
			a := &testDownloadArgs{
				suggested: `C:\private\远?端.zip`, failGet: tc.failGet, failSet: tc.failSet,
				failDefer: tc.failDefer, failComplete: tc.failComplete,
			}
			old := downloadSaveFile
			defer func() { downloadSaveFile = old }()
			var calls int
			downloadSaveFile = func(_, name string, _ func(string, ...any)) (string, error) {
				calls++
				want := "远端.zip"
				if tc.failGet {
					want = "download"
				}
				if currentUIThreadID() == a.ui || name != want {
					t.Errorf("SaveFile 线程或文件名不对：%d，%q", currentUIThreadID(), name)
				}
				if tc.panicDialog {
					panic("private")
				}
				return tc.chosen, tc.err
			}
			a.fire(view.handler)
			if tc.failDefer {
				a.check(t, downloadStarted+" cancel releaseArgs", "")
				if calls != 0 {
					t.Fatal("没有延期仍尝试弹窗")
				}
			} else {
				job := nextDownloadDispatch(t, jobs)
				a.check(t, downloadStarted, "")
				job()
				a.check(t, downloadStarted+" "+tc.wantAction+downloadFinished, tc.wantPath)
				if calls != 1 {
					t.Fatalf("SaveFile 调用次数 = %d", calls)
				}
			}
			if (logs.Len() > 0) != tc.wantLog || strings.Count(logs.String(), "\n") > 1 ||
				strings.Contains(logs.String(), "private") || strings.Contains(logs.String(), "远") || strings.Contains(logs.String(), dest) {
				t.Fatalf("日志不符合预期：%q", logs.String())
			}
		})
	}
}

func TestWebViewDownloadClose(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	view := new(testDownloadView)
	jobs := make(chan func(), 8)
	stop, err := view.subscribe(t, func(job func()) { jobs <- job })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	old := downloadSaveFile
	defer func() { downloadSaveFile = old }()
	waiting, resume := make(chan struct{}), make(chan struct{})
	defer close(resume)
	downloadSaveFile = func(_, name string, _ func(string, ...any)) (string, error) {
		if name == "waiting.zip" {
			close(waiting)
			<-resume
		} else if name != "queued.zip" {
			t.Errorf("关窗测试收到意外的文件名 %q", name)
		}
		return `D:\late.zip`, nil
	}
	// 第一笔选完已派发但消息循环没执行，第二笔还在等弹窗返回。
	a := &testDownloadArgs{suggested: "queued.zip"}
	a.fire(view.handler)
	queued := nextDownloadDispatch(t, jobs)
	b := &testDownloadArgs{suggested: "waiting.zip"}
	b.fire(view.handler)
	select {
	case <-waiting:
	case <-time.After(3 * time.Second):
		t.Fatal("第二笔下载没进入对话框")
	}
	stop()
	queued()
	for _, event := range []*testDownloadArgs{a, b} {
		event.check(t, downloadStarted+" cancel"+downloadFinished, "")
	}
}
