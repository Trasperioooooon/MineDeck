package main

// Windows 关机、重启、注销时先停服。
//
// Java 进程放在一个 Job 里，MineDeck 一结束它们就跟着被结束（internal/procutil 的 InitJob）。所以系统来结束 MineDeck 时
// 要先把服务器停好，不然服务端收不到 stop，上次自动存档以后的进度就没了。系统用两条窗口消息通知程序：
//   - WM_QUERYENDSESSION 问能不能结束会话。一律马上答应；有服务器在运行就先登记拦截原因，系统的关机画面上会显示这句话。
//     登记过的程序，没有可见窗口（收在托盘里、-nogui）时也不受 5 秒的限制。
//   - WM_ENDSESSION 说会话真要结束了（wparam 为真），或者取消了（为假）。停服在这里做，停完才返回：一返回，系统就可以
//     结束进程。过 5 秒还没返回，系统会显示关机画面，用户选「仍要关机」以后最多再等 30 秒。
//
// 依据是微软的文档「Application Shutdown Changes in Windows Vista」（ms700677）。
//
// 接这两条消息的是一个从不显示的顶层窗口，从启动活到进程结束，和主窗口不在一条线程上：
//   - 主窗口关掉以后程序还要停服，-nogui 和改用浏览器时压根没有主窗口。一个窗口都没有的进程收不到通知，会被直接结束。
//   - 控制台事件替不了它：进程加载了 user32.dll，系统就不再发 CTRL_LOGOFF_EVENT、CTRL_SHUTDOWN_EVENT。
//   - 只收消息的窗口（HWND_MESSAGE）也不行，系统枚举不到它。
//   - 主窗口照旧走默认过程，马上答应。按文档，系统依次通知这个进程的每个顶层窗口，都返回了才结束进程，有这一个拖着就够了。
//     这一条是照文档推断的，只用模拟的消息试过，没有真的关机验证。

import (
	"log"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	_WM_QUERYENDSESSION = 0x0011
	_WM_ENDSESSION      = 0x0016

	_PM_REMOVE = 0x0001

	sessionEndClass  = "MineDeckSessionEnd"
	sessionEndReason = "正在停止服务器" // 显示在 Windows 的关机画面上

	// sessionEndLimit 最多拖住关机多久，从开始停服算起。停服自己最多等 30 秒，前面还有停广播、停隧道几步；
	// 到时间还没做完就不等了，免得一直关不了机。
	sessionEndLimit = 40 * time.Second

	// sessionEndAsk 看有没有服务器在运行最多花多久。用户选了「仍要关机」以后，系统只等一秒就要答复。
	sessionEndAsk = 300 * time.Millisecond

	// sessionEndLevel 系统按这个值从高到低结束各个程序，不设的都是 0x280，Java 也是。0x300 起是留给应用的「先关」一档：
	// 排在 Java 前面，系统才不会抢在停服之前把它结束掉。子进程不继承这个值。
	sessionEndLevel = 0x300
)

var (
	pRegisterClassEx            = user32t.NewProc("RegisterClassExW")
	pCreateWindowEx             = user32t.NewProc("CreateWindowExW")
	pGetMessage                 = user32t.NewProc("GetMessageW")
	pPeekMessage                = user32t.NewProc("PeekMessageW")
	pDispatchMessage            = user32t.NewProc("DispatchMessageW")
	pShutdownBlockReasonCreate  = user32t.NewProc("ShutdownBlockReasonCreate")
	pShutdownBlockReasonDestroy = user32t.NewProc("ShutdownBlockReasonDestroy")
)

// ---- 该不该等、等什么 ----

// sessionEnd 决定会话结束时做什么，不直接碰 Win32。只在接消息的那条线程上用，不加锁。
type sessionEnd struct {
	running func() int                                           // 正在运行（含启动中、停止中）的服务器台数
	stop    func()                                               // 停服和别的收尾，返回时已经做完；和正常退出是同一个，只会执行一遍
	quit    func()                                               // 请程序退出
	block   func(on bool)                                        // 登记、撤掉拦截原因
	wait    func(done <-chan struct{}, limit time.Duration) bool // 等 done，超过 limit 返回假
	limit   time.Duration                                        // 停服最多等多久
	ask     time.Duration                                        // 数服务器最多等多久

	blocked  bool          // 拦截原因登记着
	done     chan struct{} // 开始停服以后才有，停完关掉
	deadline time.Time     // 等到什么时候为止
}

func (s *sessionEnd) setBlocked(on bool) {
	if s.blocked != on {
		s.blocked = on
		s.block(on)
	}
}

// pending 有没有要等的：停服已经开始就看停没停完，还没开始就看有没有服务器在运行。
func (s *sessionEnd) pending() bool {
	if s.done == nil {
		return s.anyRunning()
	}
	select {
	case <-s.done:
		return false
	default:
		return true
	}
}

// anyRunning 有没有服务器在运行。看状态要拿每台服务器的锁，正在启动的那台会占上一会儿（读服务端文件、起 Java），
// 到时间还没数完就当有：没有也不要紧，停服马上就做完了；答晚了，系统会不等停服就结束程序。
func (s *sessionEnd) anyRunning() bool {
	n := make(chan int, 1)
	go func() { n <- s.running() }()
	select {
	case v := <-n:
		return v > 0
	case <-time.After(s.ask):
		return true
	}
}

// query 系统问能不能结束会话。只登记原因，先不停服：用户还可能取消。
func (s *sessionEnd) query() {
	if s.pending() {
		s.setBlocked(true)
	}
}

// cancel 会话不结束了，服务器照常运行。已经在停的停不回来，原因留到停完再撤。
func (s *sessionEnd) cancel() {
	if s.done == nil {
		s.setBlocked(false)
	}
}

// end 会话要结束了：有服务器在运行就停服，停完才返回。停服途中又收到一遍时（wait 里照样收消息），等的是同一次停服。
func (s *sessionEnd) end() {
	if s.pending() {
		s.setBlocked(true) // 强制关机时可能没有先问
		if s.done == nil {
			done := make(chan struct{})
			s.done, s.deadline = done, time.Now().Add(s.limit)
			log.Println("Windows 正在关机、重启或注销，先停止服务器")
			go func() {
				defer close(done)
				s.stop()
			}()
		}
		if !s.wait(s.done, time.Until(s.deadline)) {
			log.Printf("停服超过 %v 还没做完，不再拖住 Windows", s.limit)
		}
	}
	s.setBlocked(false)
	s.quit() // 自己也要退出：关机可能在停服途中被取消，这时系统不会来结束我们，而服务器和别的服务都已经停了
}

// ---- 接消息的窗口 ----

// wndClassEx 即 Win32 的 WNDCLASSEXW。
type wndClassEx struct {
	Size, Style                        uint32
	WndProc                            uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	MenuName, ClassName                *uint16
	IconSm                             uintptr
}

// winMsg 即 Win32 的 MSG（64 位布局）。
type winMsg struct {
	HWnd           uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	Pt             point
	Private        uint32
}

// startSessionEndGuard 开始接系统的关机通知。running 是在运行的服务器台数，stop 是退出前的收尾（要能重复调，只做一遍），
// quit 请程序退出。建不成窗口只记一行日志，程序照常用，只是关机时不会先停服。
func startSessionEndGuard(running func() int, stop, quit func()) {
	if err := windows.SetProcessShutdownParameters(sessionEndLevel, 0); err != nil {
		log.Println("调整关机顺序失败，Windows 可能先结束 Java:", err)
	}
	s := &sessionEnd{running: running, stop: stop, quit: quit, limit: sessionEndLimit, ask: sessionEndAsk}
	if _, err := newSessionEndWindow(s); err != nil {
		log.Println("建不了接收关机通知的窗口，关机时不会先停服:", err)
	}
}

// newSessionEndWindow 在一条专用的线程上建窗口、跑消息循环，窗口建好才返回。s 的 block 和 wait 由这里填上。
func newSessionEndWindow(s *sessionEnd) (hwnd uintptr, err error) {
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread() // 窗口的消息只发给建它的线程；这条线程一直用到进程结束，不还
		hwnd, err = createSessionEndWindow(s)
		ok := err == nil
		close(ready)
		if !ok {
			return
		}
		var m winMsg
		for {
			if r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
				return
			}
			pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	<-ready
	return hwnd, err
}

func createSessionEndWindow(s *sessionEnd) (uintptr, error) {
	cls, err := windows.UTF16PtrFromString(sessionEndClass)
	if err != nil {
		return 0, err
	}
	title, err := windows.UTF16PtrFromString("MineDeck")
	if err != nil {
		return 0, err
	}
	var hinst windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &hinst)
	wc := wndClassEx{WndProc: pDefWindowProcW.Addr(), Instance: uintptr(hinst), ClassName: cls}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 && err != windows.ERROR_CLASS_ALREADY_EXISTS {
		return 0, err
	}
	// 不带 WS_VISIBLE，没有父窗口：不显示，但仍是顶层窗口，系统找得到
	hwnd, _, err := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)), 0, 0, 0, 0, 0, 0, 0, uintptr(hinst), 0)
	if hwnd == 0 {
		return 0, err
	}
	s.block = func(on bool) { setShutdownBlockReason(hwnd, on) }
	s.wait = waitPumping
	idx := _GWLP_WNDPROC
	if r, _, err := pSetWindowLongPtr.Call(hwnd, uintptr(idx), windows.NewCallback(sessionEndProc(s))); r == 0 {
		pDestroyWindow.Call(hwnd)
		return 0, err
	}
	return hwnd, nil
}

// sessionEndProc 这个窗口的窗口过程。
func sessionEndProc(s *sessionEnd) func(hwnd, msg, wparam, lparam uintptr) uintptr {
	return func(hwnd, msg, wparam, lparam uintptr) (ret uintptr) {
		defer func() { _ = recover() }() // 回调经 C 边界调入，panic 不能漏出去
		switch msg {
		case _WM_QUERYENDSESSION:
			ret = 1 // 先定下返回值：后面就算 panic，也不能变成 0（那是不许关机）
			s.query()
			return ret
		case _WM_ENDSESSION:
			if wparam != 0 {
				s.end()
			} else {
				s.cancel()
			}
			return 0
		case _WM_CLOSE:
			// taskkill 不带 /F 时每个顶层窗口都会收到。关窗怎么办由主窗口决定，这里不理；
			// 也不能交给默认过程，那会把这个窗口销毁，之后就接不到关机通知了
			return 0
		}
		r, _, _ := pDefWindowProcW.Call(hwnd, msg, wparam, lparam)
		return r
	}
}

// setShutdownBlockReason 登记或撤掉拦截原因。系统只认建窗那条线程发的调用。
func setShutdownBlockReason(hwnd uintptr, on bool) {
	if !on {
		pShutdownBlockReasonDestroy.Call(hwnd)
		return
	}
	p, err := windows.UTF16PtrFromString(sessionEndReason)
	if err != nil {
		return
	}
	if r, _, err := pShutdownBlockReasonCreate.Call(hwnd, uintptr(unsafe.Pointer(p))); r == 0 {
		log.Println("登记关机拦截原因失败:", err)
	}
}

// waitPumping 等 done，等的时候照样收这条线程的消息。用户在关机画面上点「仍要关机」时，系统会带着强制标志再问一遍，
// 一秒内不答就结束进程；一直不收消息，还会被当成没有响应。
func waitPumping(done <-chan struct{}, limit time.Duration) bool {
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	var m winMsg
	for {
		for {
			if r, _, _ := pPeekMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, _PM_REMOVE); r == 0 {
				break
			}
			pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
		select {
		case <-done:
			return true
		case <-deadline.C:
			return false
		case <-tick.C:
		}
	}
}
