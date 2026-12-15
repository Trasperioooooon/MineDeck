//go:build !windows

package main

import (
	"log"

	"minedeck/internal/inst"
)

// notifyAutoStartFailed 没有托盘气泡的平台：只写日志（没开成的原因在卡片的「上次没能启动」里）。
func notifyAutoStartFailed(fails []inst.AutoStartFailure) {
	log.Println(autoStartNoticeTitle + "：" + autoStartNoticeText(fails))
}
