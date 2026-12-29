// Package main 提供 Dart FFI 入口。网络操作由工作 isolate 调用。
package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"unsafe"

	"minedeck/internal/mobile"
)

var bridge mobile.Bridge

//export MineDeckCall
func MineDeckCall(input *C.char) *C.char {
	return C.CString(bridge.Call(C.GoString(input)))
}

//export MineDeckFree
func MineDeckFree(p *C.char) {
	C.free(unsafe.Pointer(p))
}

func main() {}
