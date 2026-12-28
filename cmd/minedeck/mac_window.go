package main

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strconv"
	"sync"
	"time"

	"minedeck/internal/machost"
)

type macWindow struct {
	macFiles
	register func() func()
	macCloseState
	shell   machost.Shell
	base    *url.URL
	ready   sync.Once
	ending  sync.Once
	done    chan struct{}
	stopAll func()
	crashes []time.Time
}

func newMacWindow(shell machost.Shell, raw string, stop func()) *macWindow {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "127.0.0.1" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil
	}
	return &macWindow{shell: shell, base: u, done: make(chan struct{}), stopAll: stop}
}

func (w *macWindow) run(cfg machost.Config, sig <-chan os.Signal, splash machost.Splash) bool {
	if splash != nil {
		defer splash.Close()
	}
	if w.stopAll == nil || w.running == nil {
		return false
	}
	defer close(w.done)
	defer func() {
		for id := range w.downloads {
			_ = w.finish(id, false)
		}
	}()
	var clear func()
	defer func() {
		if clear != nil {
			clear()
		}
	}()
	return w.shell.Run(cfg, func(e machost.Event) (any, error) {
		if e.Kind == "started" {
			if w.register != nil {
				clear = w.register()
			}
			go w.watch(sig)
			return nil, nil
		}
		return w.event(e)
	})
}

func (w *macWindow) watch(sig <-chan os.Signal) {
	var active bool
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	w.updateActivity(&active)
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-w.done:
			return
		case <-sig:
			w.quit()
			return
		case <-ticker.C:
			w.updateActivity(&active)
		case <-timer.C:
			w.reveal()
		}
	}
}

func (w *macWindow) reveal() { w.ready.Do(func() { w.shell.Post("reveal", "") }) }

func (w *macWindow) quit() {
	w.ending.Do(func() {
		w.shell.Post("ending", "")
		go func() {
			w.stopAll()
			w.shell.Post("stop", "")
			// 面板或菜单的内层事件循环可能没有返回。此时服务器已经全部收尾。
			select {
			case <-w.done:
			case <-time.After(2 * time.Second):
				os.Exit(0)
			}
		}()
	})
}

func (w *macWindow) recoverPage(now time.Time) bool {
	for len(w.crashes) > 0 && now.Sub(w.crashes[0]) >= 10*time.Second {
		w.crashes = w.crashes[1:]
	}
	if len(w.crashes) >= 3 {
		return false
	}
	w.crashes = append(w.crashes, now)
	return true
}

func (w *macWindow) event(e machost.Event) (any, error) {
	switch e.Kind {
	case "quit":
		if w.systemQuit(e.Reason) {
			return true, nil
		}
		// 原生覆盖视图移除前只响应系统退出请求。
		if !e.Splash {
			w.requestQuit(time.Now())
		}
		return nil, nil
	case "zoom":
		return macZoom(e)
	case "crash":
		w.held = false
		w.ask = closeAsker{}
		if w.recoverPage(time.Now()) {
			return "reload", nil
		}
		if w.running() > 0 {
			return "stopAndQuit", nil
		}
		return "quit", nil
	case "quitAfterCrash":
		// 用户已在原生提示中选择退出，崩溃的网页无法再响应关闭确认。
		w.quit()
		return nil, nil
	case "navigate":
		return classifyMainFrameNavigation(e.URL, w.base.String()) == navAllow, nil
	case "bridge":
		port := e.Port
		if port == 0 {
			if e.Scheme == "https" {
				port = 443
			} else {
				port = 80
			}
		}
		if !e.Main || e.Scheme != w.base.Scheme || e.Host != w.base.Hostname() || strconv.Itoa(port) != effectiveURLPort(w.base) {
			return nil, errors.New("调用来源与窗口地址不一致")
		}
		return w.bridge(e)
	}
	return w.fileEvent(e)
}

func (w *macWindow) bridge(e machost.Event) (any, error) {
	var call struct {
		Fn   string
		Args []json.RawMessage
	}
	invalid := errors.New("无效的窗口调用")
	if json.Unmarshal(e.Body, &call) != nil || call.Args == nil {
		return nil, invalid
	}
	if call.Fn == "hostOpenURL" && len(call.Args) == 1 {
		var raw string
		if json.Unmarshal(call.Args[0], &raw) != nil {
			return nil, invalid
		}
		return nil, w.external(raw)
	}
	if call.Fn == "hostPageHeld" && w.setPageHeld(call.Args) {
		return nil, nil
	}
	if call.Fn == "appearance" && len(call.Args) == 1 {
		var pref string
		if json.Unmarshal(call.Args[0], &pref) != nil || (pref != "auto" && pref != "light" && pref != "dark") {
			return nil, invalid
		}
		w.shell.Post("appearance", pref)
		return nil, nil
	}
	if len(call.Args) != 0 {
		return nil, invalid
	}
	switch call.Fn {
	case "hostCloseAck":
		w.ask.acked = true
	case "hostReady":
		w.reveal()
	case "hostWinIsMax":
		return e.Zoomed, nil
	case "hostDblClickTime":
		return e.Millis, nil
	case "hostWinQuit":
		w.quit()
	case "hostWinMin", "hostWinClose", "hostWinMaxToggle", "hostWinDrag", "hostWinHide":
		w.shell.Post(call.Fn, "")
	default:
		return nil, invalid
	}
	return nil, nil
}
