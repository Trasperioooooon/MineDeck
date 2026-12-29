// Package hostdlg 在这台电脑的桌面上弹系统对话框（「选择文件夹」和「另存为」）。
//
// 以前是起一个 PowerShell 去调 WinForms 的 FolderBrowserDialog：MineDeck 是窗口程序，PowerShell 是控制台程序，
// 于是每次都多冒出一个黑色的终端窗口；把那个黑窗关掉，PowerShell 被杀，界面上报的是「exit status 0xc000013a」。
// 现在先用系统自带的新式对话框（IFileOpenDialog，就是资源管理器那种带地址栏的，挂在 MineDeck 窗口上）；
// 这条路走不通时（极少见：COM 初始化不了）退回 PowerShell 那一套，但不再带控制台窗口。
// 取消不算错（返回空路径）；真打不开时返回 ErrUnavailable，原因写进日志，界面上只说人话。
package hostdlg

import (
	"sync"
	"sync/atomic"
	"time"

	"minedeck/internal/msg"
)

// ErrBusy 已经有一个对话框开着（上一次点的还没选完）。
var ErrBusy = msg.Errorf("create.dialog.busy", nil, "选择文件夹的窗口已经开着了，先在那个窗口里选好，或者把它关掉")

// ErrUnavailable 对话框打不开。具体原因在日志里。
var ErrUnavailable = msg.Errorf("create.dialog.unavailable", nil, "没能打开选择文件夹的窗口，请再试一次")

var (
	owner          atomic.Uintptr // MineDeck 主窗口的句柄；浏览器模式（-nogui）下是 0
	busy           sync.Mutex
	dispMu         sync.Mutex
	activeDisp     *dispatcher
	nativePicker   = pickFolderNative
	fallbackPicker = pickFolderFallback
	nativeSaver    = saveFileNative
	fallbackSaver  = saveFileFallback
	// rewakeInterval 派发出去的弹窗还没开始执行时，隔多久补发一次唤醒（见 callNativePicker）
	rewakeInterval = 200 * time.Millisecond
)

type dispatcher struct {
	uiThreadID uint32
	fn         func(func())
	stopped    chan struct{}
	stopOnce   sync.Once
}

// SetOwner 记下主窗口的句柄：对话框挂在它上面，开着的时候主窗口点不动，也不会被主窗口盖住。
func SetOwner(hwnd uintptr) { owner.Store(hwnd) }

// HasWindow 当前是否运行在原生桌面窗口内（已登记主窗口句柄）；-nogui 浏览器模式为 false。
func HasWindow() bool { return owner.Load() != 0 }

// SetDispatcher 注册主窗口 UI 线程的派发入口。非 UI 线程调用 PickFolder 时，
// 原生系统对话框会切回 UI 线程执行，避免跨线程持有 hwndOwner 时模态弹窗卡死或失焦。
// dispatch 会被调好几次（补发唤醒），也会在 UI 线程上被调，不能阻塞。
// 返回的 clear 应在主窗口消息循环退出时调用，以解除绑定并唤醒仍在等待的调用。
func SetDispatcher(uiThreadID uint32, dispatch func(func())) (clear func()) {
	var d *dispatcher
	if dispatch != nil {
		d = &dispatcher{
			uiThreadID: uiThreadID,
			fn:         dispatch,
			stopped:    make(chan struct{}),
		}
	}
	dispMu.Lock()
	prev := activeDisp
	activeDisp = d
	dispMu.Unlock()
	if prev != nil {
		prev.stop()
	}
	if d == nil {
		return func() {}
	}
	return func() {
		dispMu.Lock()
		if activeDisp == d {
			activeDisp = nil
		}
		dispMu.Unlock()
		d.stop()
	}
}

func (d *dispatcher) stop() {
	d.stopOnce.Do(func() { close(d.stopped) })
}

func currentDispatcher() *dispatcher {
	dispMu.Lock()
	d := activeDisp
	dispMu.Unlock()
	return d
}

// callNativePicker 在登记了 UI 派发器且当前不在 UI 线程上时，将原生弹窗切到 UI 线程执行；
// 若本身已在 UI 线程或未登记派发器（-nogui / 单元测试），则直接在当前线程打开以免自锁。
//
// go-webview2 的派发是「回调排队 + 发一条线程消息叫醒 UI 线程」，系统的模态循环会吞掉这条消息（对话框实测过；拖动窗口、托盘菜单的模态循环按同一个机制推断，没单独测），
// 排着的回调要等下一次有人派发才执行。所以：对话框关掉以后补派发一次空的，冲出开着期间别处派发的回调（绑定函数的回应等）；
// 弹窗还没开始执行时隔 rewakeInterval 补发一次空的，开始执行或派发器被清掉就停。
// UI 线程上直调的那条路不补发：现在没有这样调的地方，以后有了要调用方自己补派发一次。
func callNativePicker(ownerHWND uintptr, title string) (path string, stopped bool, err error) {
	return callNativeWithOwner(ownerHWND, func(h uintptr) (string, error) {
		return nativePicker(h, title)
	})
}

func callNativeWithOwner(ownerHWND uintptr, fn func(uintptr) (string, error)) (path string, stopped bool, err error) {
	d := currentDispatcher()
	if d == nil || (d.uiThreadID != 0 && currentThreadID() == d.uiThreadID) {
		p, e := fn(ownerHWND)
		return p, false, e
	}
	type nativeRes struct {
		path string
		err  error
	}
	doneCh := make(chan nativeRes, 1)
	started := make(chan struct{})
	d.fn(func() {
		close(started)
		p, e := fn(ownerHWND)
		d.fn(func() {})
		doneCh <- nativeRes{path: p, err: e}
	})
	rewake := time.NewTicker(rewakeInterval)
	defer rewake.Stop()
	startedC, rewakeC := (<-chan struct{})(started), rewake.C
	for {
		select {
		case r := <-doneCh:
			return r.path, false, r.err
		case <-d.stopped:
			select {
			case r := <-doneCh:
				return r.path, false, r.err
			default:
				return "", true, nil
			}
		case <-startedC:
			rewake.Stop()
			startedC, rewakeC = nil, nil // 已经开始了：不再看它，也不再补发
		case <-rewakeC:
			d.fn(func() {})
		}
	}
}

// PickFolder 弹出「选择文件夹」，返回选中的目录；用户取消时返回空串、不报错。
// 同一时间只开一个：上一个还没关就再调，返回 ErrBusy。logf 用来记打不开的原因（可以是 nil）。
func PickFolder(title string, logf func(format string, a ...any)) (string, error) {
	if !busy.TryLock() {
		return "", ErrBusy
	}
	defer busy.Unlock()
	if logf == nil {
		logf = func(string, ...any) {}
	}
	path, stopped, err := callNativePicker(owner.Load(), title)
	if stopped {
		logf("选择文件夹：主窗口已退出，取消等待弹窗")
		return "", ErrUnavailable
	}
	if err == nil {
		return path, nil
	}
	logf("选择文件夹：系统对话框打不开（%v），改用 PowerShell", err)
	path, err = fallbackPicker(title)
	if err != nil {
		logf("选择文件夹：PowerShell 这条路也没走通：%v", err)
		return "", ErrUnavailable
	}
	return path, nil
}

// 保存和选择文件夹共用忙碌与不可用两类错误。保留 errors.Is 的判断，让调用方沿用原来的响应码。
type saveError struct {
	cause error
	text  string
}

func (e saveError) Error() string { return e.text }
func (e saveError) Unwrap() error { return e.cause }

var (
	errSaveBusy        = saveError{ErrBusy, "「另存为」窗口已经开着了，先在那个窗口里选好，或者把它关掉"}
	errSaveUnavailable = saveError{ErrUnavailable, "没能打开「另存为」窗口，请再试一次"}
)

// SaveFile 弹出「另存为」系统对话框，返回用户选择的保存路径；用户取消时返回空串、不报错。
// 与 PickFolder 共用 busy 互斥锁，同一时间仅允许一个系统对话框。
func SaveFile(title, defaultName string, logf func(format string, a ...any)) (string, error) {
	if !busy.TryLock() {
		return "", errSaveBusy
	}
	defer busy.Unlock()
	if logf == nil {
		logf = func(string, ...any) {}
	}
	path, stopped, err := callNativeWithOwner(owner.Load(), func(h uintptr) (string, error) {
		return nativeSaver(h, title, defaultName)
	})
	if stopped {
		logf("另存为：主窗口已退出，取消等待弹窗")
		return "", errSaveUnavailable
	}
	if err == nil {
		return path, nil
	}
	logf("另存为：系统对话框打不开（%v），改用 PowerShell", err)
	path, err = fallbackSaver(title, defaultName)
	if err != nil {
		logf("另存为：PowerShell 这条路也没走通：%v", err)
		return "", errSaveUnavailable
	}
	return path, nil
}
