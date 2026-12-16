//go:build linux

package main

import (
	"log"
	"os"
)

// Linux 无界面版宿主：不创建桌面窗口，也不打开桌面浏览器，仅打印提示并阻塞等待退出信号。

func setDPIAware() {}

func bridgeIdle() {}

var runningServers func() int

func openWebView(url string, sig chan os.Signal, minimized bool) bool {
	if minimized {
		log.Println("Linux 无界面服务已就绪（静默模式），地址:", url)
	} else {
		log.Println("Linux 无界面服务已就绪，请在浏览器中打开:", url)
	}
	<-sig
	return true
}
