//go:build darwin && cgo

package main

/*
#include "probe_darwin.h"
*/
import "C"

import (
	"fmt"
	"slices"
	"unsafe"
)

type inventory struct {
	devices, taps []uint32
	output        uint32
}

func objectIDs(taps int) ([]uint32, error) {
	var ptr *C.uint32_t
	var n C.uint32_t
	status := C.MDProbeInventory(C.int(taps), &ptr, &n)
	defer C.free(unsafe.Pointer(ptr))
	if status != 0 {
		return nil, fmt.Errorf("读取音频对象列表失败（%d）", status)
	}
	ids := slices.Clone(unsafe.Slice((*uint32)(unsafe.Pointer(ptr)), int(n)))
	slices.Sort(ids)
	return ids, nil
}

func audioInventory() (inventory, error) {
	var list inventory
	var err error
	if list.devices, err = objectIDs(0); err != nil {
		return list, err
	}
	if list.taps, err = objectIDs(1); err != nil {
		return list, err
	}
	var output C.uint32_t
	if status := C.MDProbeDefault(&output); status != 0 || output == 0 {
		return list, fmt.Errorf("无法确认默认输出设备（%d）", status)
	}
	list.output = uint32(output)
	return list, nil
}

func (i inventory) equal(other inventory) bool {
	return i.output == other.output && slices.Equal(i.devices, other.devices) && slices.Equal(i.taps, other.taps)
}

func (o *pauseObservations) observeProcess(pid uint32) {
	var present C.uint32_t
	if status := C.MDProbeProcessPresent(C.uint32_t(pid), &present); status != 0 {
		o.ProcessError = fmt.Sprintf("查询音频进程列表失败（%d）", status)
		return
	}
	found := present != 0
	o.ProcessPresent = &found
}
