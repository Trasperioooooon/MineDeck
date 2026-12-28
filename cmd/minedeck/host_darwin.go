package main

import (
	"log"
	"os"
	"os/exec"
	"runtime"
	"time"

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
		if macLaunch != nil {
			macLaunch.Close()
		}
		return false
	}
	w.running = runningServers
	w.panel = make(chan string, 1)
	w.register = func() func() { return hostdlg.RegisterPanels(w.panelRequest) }
	cfg := macWindowConfig()
	cfg.URL, cfg.Minimized = raw, minimized
	cfg.Boot, cfg.Season = bootID, seasonAt(time.Now())
	return w.run(cfg, sig, macLaunch)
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
