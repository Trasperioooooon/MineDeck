package hostdlg

import "sync"

// 原生面板的生命周期跟随事件循环。请求来自 HTTP goroutine，宿主负责投递到主线程。
type panelFunc func(save bool, title, name string) (string, error)

var panels struct {
	sync.RWMutex
	open panelFunc
}

func RegisterPanels(open func(bool, string, string) (string, error)) func() {
	panels.Lock()
	panels.open = open
	SetOwner(1)
	panels.Unlock()
	return func() {
		panels.Lock()
		panels.open = nil
		SetOwner(0)
		panels.Unlock()
	}
}
func present(save bool, title, name string) (string, error) {
	panels.RLock()
	open := panels.open
	panels.RUnlock()
	if open == nil {
		return "", ErrUnavailable
	}
	return open(save, title, name)
}
func pickFolderNative(_ uintptr, title string) (string, error)     { return present(false, title, "") }
func saveFileNative(_ uintptr, title, name string) (string, error) { return present(true, title, name) }
func pickFolderFallback(string) (string, error)                    { return "", ErrUnavailable }
func saveFileFallback(string, string) (string, error)              { return "", ErrUnavailable }
func currentThreadID() uint32                                      { return 0 }
