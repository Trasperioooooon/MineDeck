package main

// 窗口版里的外部链接交给系统默认浏览器（3.1.1 起）。
//
// 界面上的外部链接（Minecraft EULA、申请 CurseForge Key、「设置 → 更新与关于」里的 openfrp.net、AI 回答里的链接……）
// 以前在窗口版里点开，弹出来的是 WebView2 自带的简易窗口：宿主没有接管 WebView2 的「开新窗口」请求，它就自己开一个，
// 用不了用户自己浏览器里的密码管理器、扩展和登录状态。现在前端（ui/js/core/host.js 的 handOffLinks）拦下这些点击和 window.open，
// 调宿主函数 hostOpenURL（main.go 里 Bind），由这里交给系统默认浏览器。
//
// 宿主函数对页面里的任何脚本都开放（go-webview2 不查消息来自哪个页面），所以地址在这里自己把关：
// 只认 http / https 的绝对地址，不能借它在本机打开程序、文件、系统设置或别的协议。

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// shellOpenURL 用 ShellExecuteEx 的 open 把网址交给系统，系统按 http / https 的关联（默认浏览器）打开。
// 网址作为一个整体交过去，不经过 cmd、rundll32 这类会重新拆命令行的中间程序，也不按 PATH 找程序。
// 微软的文档要求调用的线程先初始化 COM（单线程套间）：它可能经 COM 交给外壳扩展去执行。
func shellOpenURL(target string) error {
	runtime.LockOSThread() // COM 的初始化跟着线程走，这段时间把 goroutine 固定在同一个线程上
	defer runtime.UnlockOSThread()
	// 这个线程以前初始化过 COM 时返回 S_FALSE（x/sys 把它当错误返回），同样要配一次 CoUninitialize；
	// 已经按别的方式初始化过（RPC_E_CHANGED_MODE）就不动它，照样能打开
	if hr := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); hr == nil || hr == syscall.Errno(windows.S_FALSE) {
		defer windows.CoUninitialize()
	}
	return shellOpen(target)
}

var procShellExecuteExW = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// shellExecuteInfo 对应 Windows 的 SHELLEXECUTEINFOW（x/sys 里没有）。字段的顺序和类型照 C 的定义写，
// 中间的对齐 Go 会照样补上；hIcon 和 hMonitor 在 C 里共用一个位置。64 位下 112 字节、hProcess 在第 104 字节，
// 32 位下 60 字节（openurl_windows_test.go 的 TestShellExecuteInfoLayout 核对）。
// 这里用到的 fMask 都放在下面这一组：打开网址用 NOASYNC | FLAG_NO_UI，以管理员身份跑 PowerShell（defender_windows.go）再加 NOCLOSEPROCESS。
type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         windows.Handle
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     windows.Handle
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    windows.Handle
	dwHotKey     uint32
	hIcon        windows.Handle
	hProcess     windows.Handle
}

const (
	// seeMaskNoCloseProcess（SEE_MASK_NOCLOSEPROCESS）交回新进程的句柄（hProcess），好等它结束、取退出码。
	seeMaskNoCloseProcess = 0x00000040
	// seeMaskNoAsync（SEE_MASK_NOASYNC）等交给外壳扩展的活儿（DDE、COM 激活）做完再返回。我们在后台线程上调、调完就撤掉 COM，
	// 不带它的话，异步的那一半可能还没走完就断了，浏览器没打开，返回的却是成功（微软的文档就是这么要求的）。
	seeMaskNoAsync = 0x00000100
	// seeMaskFlagNoUI（SEE_MASK_FLAG_NO_UI）出错时不弹系统的对话框（没有主窗口，它会跑到别的窗口后面去），由页面上的报错提示来说。
	seeMaskFlagNoUI = 0x00000400
)

// shellOpen 用 ShellExecuteEx 的 open 打开 file，调用的线程要已经初始化好 COM（见 shellOpenURL）。
func shellOpen(file string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	f, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	info := shellExecuteInfo{fMask: seeMaskNoAsync | seeMaskFlagNoUI, lpVerb: verb, lpFile: f, nShow: windows.SW_SHOWNORMAL}
	info.cbSize = uint32(unsafe.Sizeof(info))
	r, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(verb)
	runtime.KeepAlive(f)
	if r != 0 {
		return nil
	}
	if errno, ok := callErr.(syscall.Errno); ok && errno != 0 {
		return errno
	}
	return errors.New("系统没能打开它（ShellExecuteEx 失败）")
}
