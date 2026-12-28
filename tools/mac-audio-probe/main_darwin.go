//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -mmacosx-version-min=13.0
#cgo LDFLAGS: -framework AppKit -framework AudioUnit -framework AudioToolbox -framework CoreAudio
#include "probe_darwin.h"
*/
import "C"

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
	"unsafe"

	"minedeck/internal/music"
)

func init() { runtime.LockOSThread() }

func alert(title, detail string, start int) {
	t, d := C.CString(title), C.CString(detail)
	defer C.free(unsafe.Pointer(t))
	defer C.free(unsafe.Pointer(d))
	C.MDProbeAlert(t, d, C.int(start))
}

func main() {
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(os.Args) == 3 && os.Args[1] == "--child" {
		if err := childMain(exe, os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	// 只允许从应用包启动，确保系统能显示用途说明和独立的授权项。
	bundle := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	if filepath.Ext(bundle) != ".app" {
		fmt.Fprintln(os.Stderr, "请打开打包后的 MineDeck 音频验证.app。")
		os.Exit(1)
	}
	alert("即将验证音频采集", "将播放低音量测试音。请允许录制系统音频。授权后验证约需一分钟，报告不含录音。", 1)
	done := make(chan string, 1)
	go func() {
		r := report{Started: time.Now(), System: music.Detect().String()}
		r.finish(r.run(exe))
		message := r.Conclusion
		if err := r.save(filepath.Dir(bundle)); err != nil {
			message += "报告写入失败。请将应用移到可写的文件夹后重试。"
		} else {
			message += "报告已保存到应用所在的文件夹。"
		}
		done <- message
	}()
	for {
		select {
		case message := <-done:
			alert("音频采集验证结束", message, 0)
			return
		default:
			C.MDProbeEvents()
		}
	}
}
