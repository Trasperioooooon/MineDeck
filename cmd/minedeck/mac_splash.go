package main

import (
	"time"

	"minedeck/internal/app"
	"minedeck/internal/machost"
)

// 只在 Mac 前台启动且启用 cgo 时提供。窗口和覆盖视图由同一个原生宿主管理。
var macLaunch machost.Splash

func macWindowed(goos string, nogui, minimized, mcp bool) bool {
	return goos == "darwin" && !nogui && !minimized && !mcp
}

func macWindowConfig() machost.Config {
	color, _ := app.ParseHexColor(app.GetConfig().ChromeColor)
	return machost.Config{Width: designW, Height: designH, Color: color, Dark: defaultBgDark, Light: defaultBgLight}
}

func macZoom(e machost.Event) (any, error) {
	z, _ := logicalPageZoom(e.Width, e.Height)
	return z, nil
}

// 监护启动完成前不能加载服务器或监听端口。只把监护移出主线程，窗口事件仍由主线程处理。
func waitForWatchdog(window machost.Splash, start func() func()) func() {
	if window == nil {
		return start()
	}
	done := make(chan func(), 1)
	go func() { done <- start() }()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case stop := <-done:
		return stop
	case <-timer.C:
	}
	// 主线程调度较晚时，计时器和结果可能同时就绪。
	select {
	case stop := <-done:
		return stop
	default:
	}
	if !window.Show(macWindowConfig(), macZoom) {
		return <-done
	}
	for {
		select {
		case stop := <-done:
			return stop
		default:
			window.Pump()
		}
	}
}

func reportMacFailure(window machost.Splash, msg string, alert func(string)) {
	if window != nil {
		// fatal 在提示后直接调用 os.Exit，不能依赖 main 的 defer。
		window.Close()
		alert(msg)
	}
}
