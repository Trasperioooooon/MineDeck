//go:build darwin && cgo

package music

/*
#include <CoreAudio/AudioHardwareBase.h>
#include "tap_darwin.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

// ZeroSamplesWarning 是 StreamInfo.Warning 在活动音源连续三秒只有零采样时的值。
// 该现象也可能来自静音的播放器，不能用来认定系统拒绝了授权。
const ZeroSamplesWarning = tapSilenceWarning

// 环形缓冲分配在原生端。两侧的包大小、槽数或头部布局不一致时禁止构建。
var (
	_ [C.sizeof_MDTapRing]byte                       = [unsafe.Sizeof(tapRing{})]byte{}
	_ [unsafe.Offsetof(C.MDTapRing{}.callbacks)]byte = [unsafe.Offsetof(tapRing{}.callbacks)]byte{}
	_ [C.sizeof_MDPacket]byte                        = [unsafe.Sizeof(tapPacket{})]byte{}
	_ [unsafe.Offsetof(C.MDPacket{}.data)]byte       = [unsafe.Offsetof(tapPacket{}.data)]byte{}
)

func openMacTap(members []tapMember) (*tapInput, error) {
	if len(members) == 0 {
		return nil, errNoOutput
	}
	outputs := make([]C.MDOutput, len(members))
	for i, m := range members {
		outputs[i] = C.MDOutput{pid: C.uint32_t(m.process.pid), object: C.uint32_t(m.object)}
	}
	var tap C.MDTap
	status := C.MDOpenTap(&outputs[0], C.uint32_t(len(outputs)), &tap)
	closeTap := func() error {
		if status := C.MDCloseTap(tap.handle); status != 0 {
			return fmt.Errorf("释放音频采集资源失败（Core Audio %d）", status)
		}
		return nil
	}
	if status != 0 {
		err := fmt.Errorf("%s 失败（Core Audio %d）", C.GoString(tap.step), status)
		if closeErr := closeTap(); closeErr != nil {
			return nil, errors.Join(err, closeErr)
		}
		// 创建原生会话前只核验进程。此时音频对象消失或输出停止，交给上层等待。
		if tap.handle == nil {
			if status == C.kAudioHardwareNotRunningError {
				return nil, errNoOutput
			}
			return nil, err
		}
		switch status {
		case C.kAudioHardwareBadDeviceError, C.kAudioHardwareBadStreamError, C.kAudioHardwareNotReadyError, C.kAudioHardwareNotRunningError,
			C.kAudioHardwareBadPropertySizeError, C.kAudioDeviceUnsupportedFormatError:
			return nil, &tapChange{err}
		}
		return nil, err
	}
	return &tapInput{
		ring:         (*tapRing)(unsafe.Pointer(tap.ring)),
		format:       sampleFormat{Channels: int(tap.channels), Rate: int(tap.rate), Bits: int(tap.bits), Float: tap.floating != 0},
		bufferFrames: uint32(tap.bufferFrames),
		close:        closeTap,
	}, nil
}

// Start 在授权及协商期间也保持最初选定的进程身份。Mac 没有整机采集路径。
func Start(opts Options) (*Capture, error) {
	if opts.Mode == ModeSystem {
		return nil, errMacSystem
	}
	if err := validate(opts); err != nil {
		return nil, err
	}
	if opts.Format != "" || opts.FTM {
		return nil, errors.New("Mac 不支持指定 Windows 采集格式或 COM 封送方式")
	}
	if Detect().Mode == 0 {
		return nil, errMacVersion
	}
	target, err := macProcess(opts.PID)
	if err != nil {
		return nil, err
	}
	stop := make(chan struct{})
	if opts.Queue <= 0 {
		opts.Queue = 50
	}
	c := &Capture{frames: make(chan Frame, opts.Queue), done: make(chan struct{}), stop: func() { close(stop) }}
	c.info.Program = macProgramName(opts.PID)
	s := &tapSession{c: c, gain: opts.Gain, target: target, lookup: macProcess, snapshot: macMembers, open: openMacTap}
	if err := s.rebuild(); err != nil {
		return nil, err
	}
	go s.run(stop)
	return c, nil
}
