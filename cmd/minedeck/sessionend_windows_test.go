package main

import (
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 这里的窗口消息只发给用例自己建的窗口，绝不能广播：别的程序会当真，以为系统要关机。

// sessionRecorder 按先后记下会话结束时做过的事。停服在另一条协程上做，所以要加锁。
type sessionRecorder struct {
	mu    sync.Mutex
	steps []string
}

func (r *sessionRecorder) add(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.steps = append(r.steps, s)
}

func (r *sessionRecorder) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.steps)
}

func (r *sessionRecorder) count(s string) (n int) {
	for _, v := range r.list() {
		if v == s {
			n++
		}
	}
	return n
}

func (r *sessionRecorder) want(t *testing.T, steps ...string) {
	t.Helper()
	if got := r.list(); !slices.Equal(got, steps) {
		t.Fatalf("做过的事 = %v，应为 %v", got, steps)
	}
}

// newFakeSession 不开窗口的会话结束处理：在运行的台数由 running 指，停服时跑 stop。
func newFakeSession(r *sessionRecorder, running *int, stop func()) *sessionEnd {
	return &sessionEnd{
		running: func() int { return *running },
		stop: func() {
			r.add("停服")
			stop()
			r.add("停完")
		},
		quit: func() { r.add("退出") },
		block: func(on bool) {
			if on {
				r.add("登记")
			} else {
				r.add("撤掉")
			}
		},
		wait: func(done <-chan struct{}, limit time.Duration) bool {
			select {
			case <-done:
				return true
			case <-time.After(limit):
				return false
			}
		},
		limit: 10 * time.Second,
		ask:   10 * time.Second, // 用例里要等满的那一条自己改短
	}
}

// inTime 在限时内跑完 f，跑不完多半是死锁。
func inTime(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal(what + "：一直没有返回")
	}
}

// 没有服务器在运行：不登记原因、不停服、不等，自己退出。
func TestSessionEndWithoutServers(t *testing.T) {
	var r sessionRecorder
	running := 0
	s := newFakeSession(&r, &running, func() {})
	s.query()
	r.want(t)
	s.end()
	r.want(t, "退出")
}

// 有服务器在运行：问的时候只登记原因，不停服；真要结束时才停，停完撤掉原因再退出。
func TestSessionEndStopsServersFirst(t *testing.T) {
	var r sessionRecorder
	running := 2
	s := newFakeSession(&r, &running, func() { time.Sleep(50 * time.Millisecond); running = 0 })
	s.query()
	r.want(t, "登记")
	inTime(t, "会话结束", s.end)
	r.want(t, "登记", "停服", "停完", "撤掉", "退出")

	// 强制关机可能不问就来：照样登记、照样停
	var forced sessionRecorder
	running = 1
	s = newFakeSession(&forced, &running, func() {})
	inTime(t, "没有先问的会话结束", s.end)
	forced.want(t, "登记", "停服", "停完", "撤掉", "退出")
}

// 问过以后取消了：撤掉原因，服务器一台不停，程序不退出；下一次关机照常处理。
func TestSessionEndCancelled(t *testing.T) {
	var r sessionRecorder
	running := 1
	s := newFakeSession(&r, &running, func() {})
	s.query()
	s.cancel()
	r.want(t, "登记", "撤掉")
	s.query()
	inTime(t, "会话结束", s.end)
	r.want(t, "登记", "撤掉", "登记", "停服", "停完", "撤掉", "退出")
}

// 停服途中又收到询问、取消和结束：只停一遍，不会互相等死；停完以前不撤原因。
func TestSessionEndRepeatedWhileStopping(t *testing.T) {
	var r sessionRecorder
	running := 1
	release := make(chan struct{})
	s := newFakeSession(&r, &running, func() { <-release })
	plain, depth := s.wait, 0
	s.wait = func(done <-chan struct{}, limit time.Duration) bool {
		depth++
		if depth == 1 {
			s.query()
			s.cancel()
			if r.count("撤掉") != 0 {
				t.Error("还没停完就撤掉了拦截原因")
			}
			s.end() // 第二遍，等的是同一次停服
		} else {
			close(release) // 走到这里说明第二遍也等上了，放停服做完
		}
		return plain(done, limit)
	}
	s.query()
	inTime(t, "停服途中重复收到消息", s.end)
	if depth != 2 {
		t.Fatalf("等了 %d 次，应为 2 次", depth)
	}
	if n := r.count("停服"); n != 1 {
		t.Fatalf("停服做了 %d 遍，应为 1 遍", n)
	}
	inTime(t, "停完以后又收到一遍", func() { s.query(); s.end() })
	if n := r.count("停服"); n != 1 || depth != 2 {
		t.Fatalf("停完以后又收到一遍：停服 %d 遍、等了 %d 次，应为 1 遍、2 次", n, depth)
	}
}

// 有台服务器正在启动、占着锁，状态一时数不出来：不等它，先当有服务器在运行，登记原因、马上答复；真要结束时照样去停服。
func TestSessionEndStatusCheckBlocked(t *testing.T) {
	var r sessionRecorder
	unblock := make(chan struct{})
	defer close(unblock)
	running := 1
	s := newFakeSession(&r, &running, func() {})
	s.running = func() int { <-unblock; return 1 }
	s.ask = 50 * time.Millisecond
	t0 := time.Now()
	inTime(t, "状态查不出来时的询问", s.query)
	if el := time.Since(t0); el > time.Second {
		t.Fatalf("询问过了 %v 才答，系统只给一秒", el)
	}
	r.want(t, "登记")
	inTime(t, "状态查不出来时的会话结束", s.end)
	r.want(t, "登记", "停服", "停完", "撤掉", "退出")
	if sessionEndAsk >= time.Second {
		t.Errorf("程序里用的时限是 %v，应比系统给的一秒短", sessionEndAsk)
	}

	// 问的时候没数出来、先登记了，真要结束时又数得出没有服务器：不停服，原因也要撤掉
	var none sessionRecorder
	s = newFakeSession(&none, &running, func() {})
	var free atomic.Bool
	s.running = func() int {
		if !free.Load() {
			<-unblock
		}
		return 0
	}
	s.ask = 50 * time.Millisecond
	s.query()
	free.Store(true)
	s.ask = 10 * time.Second
	s.end()
	none.want(t, "登记", "撤掉", "退出")
}

// 停服一直做不完：到时间就不再拖着，撤掉原因并退出；再来一遍也不重新计时，更不会停第二遍。
func TestSessionEndTimeout(t *testing.T) {
	var r sessionRecorder
	running := 1
	never := make(chan struct{})
	defer close(never)
	s := newFakeSession(&r, &running, func() { <-never })
	s.limit = 300 * time.Millisecond
	t0 := time.Now()
	inTime(t, "停服超时", s.end)
	if el := time.Since(t0); el < s.limit {
		t.Fatalf("只等了 %v，没等满 %v", el, s.limit)
	}
	s.limit = time.Hour // 按第一次算好的时间，不看这个
	inTime(t, "超时以后又收到一遍", s.end)
	if n := r.count("停服"); n != 1 {
		t.Fatalf("停服做了 %d 遍，应为 1 遍", n)
	}
	if n := r.count("停完"); n != 0 {
		t.Fatal("停服还没做完")
	}
	got := r.list()
	if got[len(got)-1] != "退出" || r.count("撤掉") == 0 {
		t.Fatalf("超时以后应撤掉原因并退出：%v", got)
	}
}

// 用户先点了退出、程序正在停服，这时系统来关机：等的是同一次停服，不停第二遍。
func TestSessionEndJoinsNormalExit(t *testing.T) {
	var r sessionRecorder
	running := 1
	started, release := make(chan struct{}), make(chan struct{})
	s := newFakeSession(&r, &running, nil)
	stopAll := sync.OnceFunc(func() { // 和 main 里一样只做一遍
		r.add("停服")
		close(started)
		<-release
		r.add("停完")
	})
	s.stop = stopAll
	exited := make(chan struct{})
	go func() { defer close(exited); stopAll() }()
	<-started
	s.query()
	ended := make(chan struct{})
	go func() { defer close(ended); s.end() }()
	select {
	case <-ended:
		t.Fatal("正常退出还没停完，会话结束那边不该先返回")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	inTime(t, "等正常退出停完", func() { <-ended; <-exited })
	if n := r.count("停服"); n != 1 {
		t.Fatalf("停服做了 %d 遍，应为 1 遍", n)
	}
}

// ---- 真的窗口 ----

const (
	_ENDSESSION_CRITICAL = 0x40000000
	_ENDSESSION_LOGOFF   = 0x80000000
)

// sendToOwnWindow 从别的线程给用例自己的窗口发一条消息，和系统的发法一样要等对方处理完。ok 为假是 timeout 内没有回应。
func sendToOwnWindow(hwnd uintptr, msg uint32, wparam, lparam uintptr, timeout time.Duration) (ret uintptr, ok bool) {
	r, _, _ := user32t.NewProc("SendMessageTimeoutW").Call(hwnd, uintptr(msg), wparam, lparam, 0, uintptr(timeout.Milliseconds()), uintptr(unsafe.Pointer(&ret)))
	return ret, r != 0
}

// shutdownBlockReason 窗口上登记着的拦截原因，没有登记时是空串。按文档只能在建窗的线程上查。
func shutdownBlockReason(t *testing.T, hwnd uintptr) string {
	t.Helper()
	var buf [256]uint16
	n := uint32(len(buf))
	r, _, err := user32t.NewProc("ShutdownBlockReasonQuery").Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		if err == windows.ERROR_ACCESS_DENIED {
			t.Fatal("不在建窗的线程上，查不了拦截原因")
		}
		return ""
	}
	return windows.UTF16ToString(buf[:])
}

// 拦截原因真的登记到了窗口上、该撤时撤掉。窗口建在用例自己的线程上，消息也从这里发，这样才查得了。
func TestSessionEndBlockReason(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var r sessionRecorder
	running := 1
	s := newFakeSession(&r, &running, func() {})
	hwnd, err := createSessionEndWindow(s)
	if err != nil {
		t.Fatal("建窗口失败：", err)
	}
	defer pDestroyWindow.Call(hwnd)
	want := func(when, reason string) {
		t.Helper()
		if got := shutdownBlockReason(t, hwnd); got != reason {
			t.Fatalf("%s：拦截原因 = %q，应为 %q", when, got, reason)
		}
	}
	query := func() {
		t.Helper()
		if ret, _, _ := pSendMessageW.Call(hwnd, _WM_QUERYENDSESSION, 0, 0); ret != 1 {
			t.Fatalf("询问应答应，得到 %d", ret)
		}
	}
	want("开始时", "")
	query()
	want("询问以后", sessionEndReason)
	pSendMessageW.Call(hwnd, _WM_ENDSESSION, 0, 0)
	want("取消以后", "")
	if r.count("停服") != 0 {
		t.Fatal("取消以后不该停服")
	}
	query()
	pumping, waited := s.wait, false
	s.wait = func(done <-chan struct{}, limit time.Duration) bool {
		waited = true
		want("停服途中", sessionEndReason)
		return pumping(done, limit)
	}
	pSendMessageW.Call(hwnd, _WM_ENDSESSION, 1, 0)
	if !waited || r.count("停完") != 1 {
		t.Fatalf("应等停完才返回：%v", r.list())
	}
	want("停完以后", "")

	running, s.done = 0, nil
	query()
	want("没有服务器在运行时询问", "")
}

// 真的等停服的那个函数：到时间还没停完就返回。
func TestWaitPumpingTimeout(t *testing.T) {
	wait := func(done <-chan struct{}, limit time.Duration) (ok bool) {
		inTime(t, "等停服", func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			ok = waitPumping(done, limit)
		})
		return ok
	}
	never, done := make(chan struct{}), make(chan struct{})
	defer close(never)
	close(done)
	t0 := time.Now()
	if wait(never, 200*time.Millisecond) {
		t.Error("一直没停完，应返回假")
	}
	if el := time.Since(t0); el < 200*time.Millisecond {
		t.Errorf("只等了 %v，没等满", el)
	}
	if !wait(done, time.Minute) {
		t.Error("已经停完，应返回真")
	}
}

// 系统是从别的线程发消息过来的，要等窗口处理完：会话结束的消息停完才返回，等的时候再问一遍也能马上答上。
func TestSessionEndWindow(t *testing.T) {
	var r sessionRecorder
	running := 1
	started, release := make(chan struct{}), make(chan struct{})
	s := newFakeSession(&r, &running, func() { close(started); <-release })
	hwnd, err := newSessionEndWindow(s)
	if err != nil {
		t.Fatal("建窗口失败：", err)
	}
	if isWindowVisible(hwnd) {
		t.Error("这个窗口不该显示出来")
	}
	parent, _, _ := user32t.NewProc("GetAncestor").Call(hwnd, 1) // GA_PARENT
	if desktop, _, _ := user32t.NewProc("GetDesktopWindow").Call(); parent != desktop {
		t.Error("要是顶层窗口：只收消息的窗口收不到系统的关机通知")
	}

	query := func(when string, lparam uintptr) {
		t.Helper()
		if ret, ok := sendToOwnWindow(hwnd, _WM_QUERYENDSESSION, 0, lparam, time.Second); !ok || ret != 1 {
			t.Fatalf("%s：询问要在一秒内答应，得到 %d（回应了：%v）", when, ret, ok)
		}
	}
	end := func(lparam uintptr) chan bool {
		c := make(chan bool, 1)
		go func() {
			_, ok := sendToOwnWindow(hwnd, _WM_ENDSESSION, 1, lparam, 30*time.Second)
			c <- ok
		}()
		return c
	}
	query("注销", _ENDSESSION_LOGOFF)
	first := end(_ENDSESSION_LOGOFF)
	inTime(t, "开始停服", func() { <-started })
	query("停服途中强制", _ENDSESSION_CRITICAL)
	second := end(_ENDSESSION_CRITICAL)
	select {
	case <-first:
		t.Fatal("还没停完，会话结束的消息就返回了，系统会马上结束进程")
	case <-second:
		t.Fatal("还没停完，第二遍会话结束的消息就返回了")
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	inTime(t, "停完以后返回", func() {
		if !<-first || !<-second {
			t.Error("会话结束的消息没有回应")
		}
	})
	if n := r.count("停服"); n != 1 {
		t.Fatalf("停服做了 %d 遍，应为 1 遍", n)
	}
	if r.count("退出") == 0 {
		t.Error("停完以后应请程序退出")
	}

	// taskkill 不带 /F 时会给每个顶层窗口发 WM_CLOSE：不能把这个窗口关掉
	if _, ok := sendToOwnWindow(hwnd, _WM_CLOSE, 0, 0, time.Second); !ok {
		t.Error("关闭的消息没有处理")
	}
	if ok, _, _ := user32t.NewProc("IsWindow").Call(hwnd); ok == 0 {
		t.Error("收到关闭的消息以后窗口没了，之后就接不到关机通知")
	}
}

const shutdownLevelEnv = "MINEDECK_TEST_SHUTDOWN_LEVEL"

// MineDeck 要排在它起的子进程（Java）前面收到关机通知。子进程不继承 MineDeck 的先后顺序，是系统给的默认值。
func TestSessionEndBeforeChildren(t *testing.T) {
	level := func() uint32 {
		var l, flags uint32
		if err := windows.GetProcessShutdownParameters(&l, &flags); err != nil {
			t.Fatal(err)
		}
		return l
	}
	if os.Getenv(shutdownLevelEnv) != "" { // 下面起的子进程走到这里，把自己的值报回去
		os.Stdout.WriteString("level=" + strconv.Itoa(int(level())) + "\n")
		return
	}
	startSessionEndGuard(func() int { return 0 }, func() {}, func() {})
	mine := level()
	cmd := exec.Command(os.Args[0], "-test.run=^TestSessionEndBeforeChildren$")
	cmd.Env = append(os.Environ(), shutdownLevelEnv+"=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal("起子进程失败：", err)
	}
	_, rest, ok := strings.Cut(string(out), "level=")
	line, _, _ := strings.Cut(rest, "\n")
	child, cerr := strconv.Atoi(strings.TrimSpace(line))
	if !ok || cerr != nil {
		t.Fatalf("没读到子进程的值：%q", out)
	}
	if mine <= uint32(child) {
		t.Fatalf("自己的值 %#x 应大于子进程的 %#x，系统从高到低依次结束", mine, child)
	}
}
