package main

import (
	"log"
	"os"
)

// 【探针，不合并】Linux 无界面版摸底用的宿主：不开窗口也不开浏览器，后端起来以后等退出信号。
// 见 docs/计划/2026-12-07-Linux无界面版-摸底.md。

func setDPIAware() {}

func bridgeIdle() {}

var runningServers func() int

func openWebView(url string, sig chan os.Signal, minimized bool) bool {
	log.Println("Linux 上没有窗口，请在浏览器里打开上面的地址")
	<-sig
	return true
}
