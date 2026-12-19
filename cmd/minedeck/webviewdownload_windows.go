package main

import (
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
	"unicode/utf16"
	"unsafe"

	"minedeck/internal/hostdlg"
	"minedeck/internal/winname"

	"github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

var downloadSaveFile = hostdlg.SaveFile

// 远端只能建议文件名。按 Windows 的 UTF-16 码元计数，截断时保留能放下的扩展名。
func downloadFileName(path string) string {
	if path == "" || strings.HasSuffix(path, "/") || strings.HasSuffix(path, `\`) {
		return "download"
	}
	name := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, filepath.Base(path))
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	const limit = 255
	ext := filepath.Ext(name)
	left := limit
	for _, r := range ext {
		left -= utf16.RuneLen(r)
	}
	if left <= 0 {
		ext, left = "", limit
	}
	for i, r := range strings.TrimSuffix(name, ext) {
		left -= utf16.RuneLen(r)
		if left < 0 {
			name = strings.TrimRight(name[:i]+ext, ". ")
			break
		}
	}
	if !winname.OK(name) {
		return "download"
	}
	return name
}

// 按 WebView2 SDK 的 Raw 接口声明顺序（IUnknown 占 0..2）。库只声明到 _3。
// ICoreWebView2 到 60，_2 到 67，_3 到 72，_4 先加一对 FrameCreated。
const (
	downloadGetCore = 25 // ICoreWebView2Controller.get_CoreWebView2
	downloadAdd     = 75 // ICoreWebView2_4.add_DownloadStarting
	downloadRemove  = 76

	// ICoreWebView2DownloadStartingEventArgs：3 是 DownloadOperation，
	// 4/5 是 Cancel，6/7 是 ResultFilePath。保留 Handled（8/9）默认值，照常显示下载进度。
	downloadPutCancel   = 5
	downloadGetPath     = 6
	downloadPutPath     = 7
	downloadGetDeferral = 10
	downloadComplete    = 3 // ICoreWebView2Deferral.Complete
)

var (
	iidDownloadCore4   = windows.GUID{Data1: 0x20d02d59, Data2: 0x6df2, Data3: 0x42dc, Data4: [8]byte{0xbd, 0x06, 0xf9, 0x8a, 0x69, 0x4b, 0x13, 0x02}}
	iidDownloadHandler = windows.GUID{Data1: 0xefedc989, Data2: 0xc396, Data3: 0x41ca, Data4: [8]byte{0x83, 0xf7, 0x07, 0xf8, 0x45, 0xa5, 0x57, 0x24}}
)

// 指针到 uintptr 的转换都写在调用处，确保 COM 调用期间参数仍有效。
//
//go:uintptrescapes
func downloadCall(obj unsafe.Pointer, slot uintptr, args ...uintptr) error {
	fn, err := comMethod(obj, slot)
	if err != nil {
		return err
	}
	hr, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
	runtime.KeepAlive(obj)
	// IUnknown.AddRef 和 Release 返回引用计数，其余方法返回 HRESULT。
	if slot != 1 && slot != 2 && int32(hr) < 0 {
		return fmt.Errorf("WebView2 虚表第 %d 格调用失败，HRESULT=0x%08X", slot, uint32(hr))
	}
	return nil
}

func downloadRelease(obj unsafe.Pointer) {
	if obj != nil {
		if err := downloadCall(obj, 2); err != nil {
			log.Println("释放 WebView2 下载接口失败：", err)
		}
	}
}

func installWebViewDownloads(w webview2.WebView) (stop func(), err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("无法安装 WebView2 下载处理器")
		}
	}()
	c, err := webviewChromium(w)
	if err != nil {
		return nil, err
	}
	return subscribeDownloads(c.GetController(), w.Dispatch)
}

func subscribeDownloads(ctl *edge.ICoreWebView2Controller, dispatch func(func())) (stop func(), err error) {
	if err := checkVtblSlot(reflect.TypeFor[edge.ICoreWebView2Controller](), "GetCoreWebView2", downloadGetCore); err != nil {
		return nil, err
	}
	if err := checkVtblSlot(reflect.TypeFor[edge.ICoreWebView2_3](), "ClearVirtualHostNameToFolderMapping", 72); err != nil {
		return nil, err
	}
	var core, core4 unsafe.Pointer
	err = downloadCall(unsafe.Pointer(ctl), downloadGetCore, uintptr(unsafe.Pointer(&core)))
	defer downloadRelease(core)
	if err != nil {
		return nil, err
	}
	// 必须先 QueryInterface，不能在旧运行时的基础虚表上直接读第 75 格。
	err = downloadCall(core, 0, uintptr(unsafe.Pointer(&iidDownloadCore4)), uintptr(unsafe.Pointer(&core4)))
	defer func() {
		if stop == nil {
			downloadRelease(core4)
		}
	}()
	if err != nil {
		return nil, fmt.Errorf("查询 ICoreWebView2_4 失败：%w", err)
	}
	if _, err := comMethod(core4, downloadRemove); err != nil {
		return nil, err
	}

	d := &windowDownloads{dispatch: dispatch, pending: make(map[chan struct{}]downloadEvent)}
	h := &downloadHandler{vtbl: &downloadVtbl}
	h.refs.Store(1)
	d.pin.Pin(h)
	downloadHandlers.Store(h, d)
	defer releaseDownloadHandler(h) // add 成功后 WebView2 持有自己的引用
	var token uint64
	if err := downloadCall(core4, downloadAdd, uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(&token))); err != nil {
		return nil, err
	}
	return sync.OnceFunc(func() {
		d.close()
		defer downloadRelease(core4)
		// EventRegistrationToken 按值传递，在 32 位上占两个字。
		words := []uintptr{uintptr(token)}
		if unsafe.Sizeof(uintptr(0)) == 4 {
			words = append(words, uintptr(token>>32))
		}
		if err := downloadCall(core4, downloadRemove, words...); err != nil {
			log.Println("注销 WebView2 下载事件失败：", err)
		}
	}), nil
}

// 只把固定地址的 COM 对象交给 WebView2。即使注销失败，也等最后一次 Release 再解除固定。
type downloadHandler struct {
	vtbl *[4]uintptr
	refs atomic.Int32
}

var (
	downloadHandlers sync.Map // *downloadHandler -> *windowDownloads
	downloadVtbl     = [4]uintptr{
		syscall.NewCallback(queryDownloadHandler),
		syscall.NewCallback(addRefDownloadHandler),
		syscall.NewCallback(releaseDownloadHandler),
		syscall.NewCallback(invokeDownloadHandler),
	}
)

func queryDownloadHandler(h *downloadHandler, iid *windows.GUID, out *uintptr) uintptr {
	if out == nil {
		return comEPointer
	}
	*out = 0
	if h == nil || iid == nil {
		return comEPointer
	}
	if *iid != iidIUnknown && *iid != iidDownloadHandler {
		return comENoIface
	}
	addRefDownloadHandler(h)
	*out = uintptr(unsafe.Pointer(h))
	return comSOK
}

func addRefDownloadHandler(h *downloadHandler) uintptr { return uintptr(h.refs.Add(1)) }

func releaseDownloadHandler(h *downloadHandler) uintptr {
	n := h.refs.Add(-1)
	if n == 0 {
		if v, ok := downloadHandlers.LoadAndDelete(h); ok {
			v.(*windowDownloads).pin.Unpin()
		}
	}
	return uintptr(n)
}

func suggestedDownloadName(args unsafe.Pointer) string {
	// 通过带 uintptrescapes 的 downloadCall 传出参。嵌套的 Go 回调可能扩栈，
	// 这时 COM 正在写的 LPWSTR* 不能随栈一起移动。
	var path *uint16
	err := downloadCall(args, downloadGetPath, uintptr(unsafe.Pointer(&path)))
	if path != nil {
		defer windows.CoTaskMemFree(unsafe.Pointer(path))
	}
	if err != nil || path == nil {
		return "download"
	}
	return downloadFileName(windows.UTF16PtrToString(path))
}

func invokeDownloadHandler(h *downloadHandler, _ unsafe.Pointer, args unsafe.Pointer) uintptr {
	defer func() {
		if recover() != nil {
			log.Println("WebView2 下载回调异常，取消下载")
			cancelDownload(args)
		}
	}()
	v, ok := downloadHandlers.Load(h)
	if !ok || v.(*windowDownloads).pending == nil {
		cancelDownload(args)
		return comSOK
	}
	d := v.(*windowDownloads)
	name := suggestedDownloadName(args)
	if err := downloadCall(args, 1); err != nil {
		log.Println("保留 WebView2 下载参数失败：", err)
		cancelDownload(args)
		return comSOK
	}
	var deferral unsafe.Pointer
	if err := downloadCall(args, downloadGetDeferral, uintptr(unsafe.Pointer(&deferral))); err != nil || deferral == nil {
		log.Println("无法取得 WebView2 下载延期，取消下载")
		cancelDownload(args)
		downloadRelease(deferral)
		downloadRelease(args)
		return comSOK
	}
	done := make(chan struct{})
	d.pending[done] = downloadEvent{args, deferral}
	go d.choose(name, done)
	return comSOK
}

type downloadEvent struct {
	args, deferral unsafe.Pointer
}

type windowDownloads struct {
	pin      runtime.Pinner
	dispatch func(func())
	pending  map[chan struct{}]downloadEvent // 只在界面线程访问，nil 表示已关窗
}

// 对话框出错时只记原因类别，路径、远端内容和 panic 原文都不写进日志。
func askDownloadPath(name string) (path string) {
	defer func() {
		if recover() != nil {
			log.Println("另存为对话框异常，已取消下载")
			path = ""
		}
	}()
	path, err := downloadSaveFile("另存为", name, nil)
	if err == nil {
		return path
	}
	if errors.Is(err, hostdlg.ErrBusy) {
		log.Println("另存为对话框正忙，已取消下载")
	} else {
		log.Println("无法打开另存为对话框，已取消下载")
	}
	return ""
}

// SaveFile 自己会派发到界面线程并等待，所以从别的 goroutine 调。后台只拿名字和完成信号。
func (d *windowDownloads) choose(name string, done chan struct{}) {
	select {
	case <-done:
		return
	default:
	}
	path := askDownloadPath(name)
	select {
	case <-done:
		return
	default:
	}
	d.dispatch(func() {
		if event, ok := d.pending[done]; ok { // 关窗已收尾时，丢弃晚到的结果
			delete(d.pending, done)
			event.finish(done, path)
		}
	})
	// 托盘菜单等模态循环可能吞掉 Dispatch 的线程消息。和 hostdlg 一样只补唤醒，不重复派发结果。
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			d.dispatch(func() {})
		}
	}
}

func cancelDownload(args unsafe.Pointer) {
	if err := downloadCall(args, downloadPutCancel, 1); err != nil {
		log.Println("取消 WebView2 下载失败：", err)
	}
}

func (event downloadEvent) finish(done chan struct{}, path string) {
	close(done)
	defer downloadRelease(event.args)
	defer downloadRelease(event.deferral)
	if path != "" {
		p, err := windows.UTF16PtrFromString(path)
		if err == nil {
			err = downloadCall(event.args, downloadPutPath, uintptr(unsafe.Pointer(p)))
		}
		if err != nil {
			log.Println("设置 WebView2 下载路径失败，取消下载")
			path = ""
		}
	}
	if path == "" {
		cancelDownload(event.args)
	}
	if err := downloadCall(event.deferral, downloadComplete); err != nil {
		log.Println("完成 WebView2 下载延期失败：", err)
	}
}

// w.Run 已返回，不能再等 Dispatch。趁还在界面线程上，主动取消并完成每一笔延期。
func (d *windowDownloads) close() {
	pending := d.pending
	d.pending = nil
	for done, event := range pending {
		event.finish(done, "")
	}
}
