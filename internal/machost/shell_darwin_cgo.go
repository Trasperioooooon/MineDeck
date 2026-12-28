//go:build darwin && cgo

package machost

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework WebKit -framework CoreServices
#include <libproc.h>
#include "shell_darwin.h"
*/
import "C"
import (
	"encoding/json"
	"os"
	"unsafe"
)

// 等待窗口、Run 和所有委托回调都在应用主线程。
var handle Handler

func encodeConfig(cfg Config) *C.char {
	b, err := json.Marshal(cfg)
	if err != nil {
		return nil
	}
	return C.CString(string(b))
}

func (Native) Run(cfg Config, h Handler) bool {
	p := encodeConfig(cfg)
	if p == nil {
		return false
	}
	defer C.free(unsafe.Pointer(p))
	handle = h
	defer func() { handle = nil }()
	return C.MDRun(p) != 0
}

func (Native) Post(action, value string) {
	a, v := C.CString(action), C.CString(value)
	defer C.free(unsafe.Pointer(a))
	defer C.free(unsafe.Pointer(v))
	C.MDPost(a, v)
}

// HandlesScheme 只查询 Launch Services 认领情况，不启动目标应用。
func HandlesScheme(scheme string) bool {
	p := C.CString(scheme)
	defer C.free(unsafe.Pointer(p))
	return C.MDHandlesScheme(p) != 0
}

// Executable 返回运行中程序的当前路径。应用包被移动后，os.Executable 仍返回启动时的路径。
func Executable() (string, error) {
	var buf [C.PROC_PIDPATHINFO_MAXSIZE]byte
	n, err := C.proc_pidpath(C.int(os.Getpid()), unsafe.Pointer(&buf[0]), C.uint32_t(len(buf)))
	if n <= 0 || int(n) >= len(buf) {
		if err == nil {
			err = os.ErrNotExist
		}
		return "", os.NewSyscallError("proc_pidpath", err)
	}
	return string(buf[:n]), nil
}

func Alert(msg string) {
	p := C.CString(msg)
	defer C.free(unsafe.Pointer(p))
	C.MDAlert(p)
}

//export MDHandle
func MDHandle(p *C.char) *C.char {
	var event Event
	if handle == nil || json.Unmarshal([]byte(C.GoString(p)), &event) != nil {
		return nil
	}
	v, err := handle(event)
	result := map[string]any{"value": v}
	if err != nil {
		result = map[string]any{"error": err.Error()}
	}
	b, err := json.Marshal(result)
	if err != nil {
		return nil
	}
	return C.CString(string(b))
}
