//go:build darwin && cgo

package machost

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework WebKit -framework CoreServices
#include "shell_darwin.h"
*/
import "C"
import (
	"encoding/json"
	"unsafe"
)

// Run 和所有委托回调都在应用主线程，只有这一处持有 Go 回调。
var handle Handler

func (Native) Run(cfg Config, h Handler) bool {
	b, err := json.Marshal(cfg)
	if err != nil {
		return false
	}
	p := C.CString(string(b))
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
