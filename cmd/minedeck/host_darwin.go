package main

import (
	"log"
	"os"
	"os/exec"
	"runtime"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/hostdlg"
	"minedeck/internal/machost"
)

// AppKit 必须在启动线程上初始化和运行。
func init()        { runtime.LockOSThread() }
func setDPIAware() {}
func bridgeIdle()  {}

var runningServers func() int
var macStopAll func()

func openWebView(raw string, sig chan os.Signal, minimized bool) bool {
	w := newMacWindow(machost.Native{}, raw, macStopAll)
	if w == nil {
		return false
	}
	w.running = runningServers
	w.panel = make(chan string, 1)
	w.register = func() func() { return hostdlg.RegisterPanels(w.panelRequest) }
	color, _ := app.ParseHexColor(app.GetConfig().ChromeColor)
	return w.run(machost.Config{URL: raw, Minimized: minimized, Width: designW, Height: designH,
		Boot: bootID, Season: seasonAt(time.Now()), Color: color, Dark: defaultBgDark, Light: defaultBgLight}, sig)
}

func macFallback(raw string, minimized bool) {
	if minimized {
		return
	}
	log.Println("原生窗口不可用，使用默认浏览器打开界面")
	cmd := exec.Command("/usr/bin/open", raw)
	if err := cmd.Start(); err != nil {
		log.Println("打开浏览器失败", err)
		return
	}
	go func() { _ = cmd.Wait() }()
}

func macFatal(msg string) { machost.Alert(msg) }

func startSessionEndGuard(_ func() int, stop func(), _ func()) { macStopAll = stop }
