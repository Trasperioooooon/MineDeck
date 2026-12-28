package main

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"minedeck/internal/machost"
)

type fakeMacSplash struct {
	shown, pumped, closed int
	shownAt               time.Time
	fail                  bool
}

func (s *fakeMacSplash) Show(machost.Config, machost.Handler) bool {
	s.shown++
	s.shownAt = time.Now()
	return !s.fail
}

func (s *fakeMacSplash) Pump() {
	s.pumped++
	time.Sleep(10 * time.Millisecond)
}

func (s *fakeMacSplash) Close() { s.closed++ }

func TestMacSplashWatchdog(t *testing.T) {
	for _, tc := range []struct {
		name       string
		delay      time.Duration
		show, fail bool
	}{
		{"fast", 999 * time.Millisecond, false, false},
		{"justAfter", time.Second + time.Millisecond, true, false},
		{"slow", 3 * time.Second, true, false},
		{"noScreen", 2 * time.Second, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				window := &fakeMacSplash{fail: tc.fail}
				begin := time.Now()
				starts, stops := 0, 0
				stop := waitForWatchdog(window, func() func() {
					starts++
					time.Sleep(tc.delay)
					return func() { stops++ }
				})
				if elapsed := time.Since(begin); elapsed < tc.delay || elapsed > tc.delay+10*time.Millisecond {
					t.Fatalf("监护耗时 %v，主线程等待 %v", tc.delay, elapsed)
				}
				stop()
				if starts != 1 || stops != 1 {
					t.Fatalf("监护启动 %d 次，返回的停止函数执行 %d 次", starts, stops)
				}
				if tc.show {
					if window.shown != 1 {
						t.Fatalf("应尝试显示一次，实际 %d 次", window.shown)
					}
					if elapsed := window.shownAt.Sub(begin); elapsed != time.Second {
						t.Fatalf("等待窗口显示时机错误，已等待 %v", elapsed)
					}
				} else if window.shown != 0 {
					t.Fatal("监护在一秒内启动，不应显示等待窗口")
				}
				visible := tc.show && !tc.fail
				if (window.pumped > 0) != visible || window.closed != 0 {
					t.Fatalf("监护完成后等待窗口状态错误：%+v", window)
				}
			})
		})
	}
}

func TestMacSplashModes(t *testing.T) {
	for _, tc := range []struct {
		goos                  string
		nogui, minimized, mcp bool
	}{
		{"darwin", true, false, false},
		{"darwin", false, true, false},
		{"darwin", false, false, true},
		{"windows", false, false, false},
		{"linux", false, false, false},
	} {
		if macWindowed(tc.goos, tc.nogui, tc.minimized, tc.mcp) {
			t.Fatalf("非窗口模式不应显示启动画面：%+v", tc)
		}
	}
	if !macWindowed("darwin", false, false, false) {
		t.Fatal("Mac 前台启动应启用等待窗口")
	}
	// 未启用 cgo 时，宿主不提供等待窗口。
	stopped := false
	waitForWatchdog(nil, func() func() { return func() { stopped = true } })()
	if !stopped {
		t.Fatal("无原生窗口时仍需返回监护停止函数")
	}
}

type splashMainShell struct {
	fakeMacShell
	run func(machost.Handler) bool
}

func (s *splashMainShell) Run(_ machost.Config, handle machost.Handler) bool {
	return s.run(handle)
}

func TestMacSplashHandoff(t *testing.T) {
	for _, path := range []string{"revealed", "creationFailed", "ending", "earlyReturn"} {
		t.Run(path, func(t *testing.T) {
			splash := &fakeMacSplash{}
			shell := &splashMainShell{}
			shell.run = func(handle machost.Handler) bool {
				if path == "creationFailed" {
					return false
				}
				if path == "revealed" {
					if _, err := handle(macMessage("hostReady")); err != nil {
						t.Fatal(err)
					}
					if len(shell.calls) != 1 || shell.calls[0] != "reveal" || splash.closed != 0 {
						t.Fatal("显示命令尚未执行，等待窗口应保持可见")
					}
				} else if path == "ending" {
					if _, err := handle(macMessage("hostWinQuit")); err != nil {
						t.Fatal(err)
					}
				}
				if splash.closed != 0 {
					t.Fatal("主窗口运行期间不应关闭复用的窗口")
				}
				return true
			}
			w := newMacWindow(shell, uiURL(27333, ""), func() {})
			w.running = func() int { return 0 }
			ok := w.run(machost.Config{}, nil, splash)
			if ok != (path != "creationFailed") || splash.closed != 1 {
				t.Fatalf("窗口返回时应清理尚未接管的窗口：%v，%+v", ok, splash)
			}
		})
	}
}

func TestMacSplashFatal(t *testing.T) {
	window := &fakeMacSplash{}
	alerted := false
	reportMacFailure(window, "启动失败", func(msg string) {
		if window.closed != 1 || msg != "启动失败" {
			t.Fatal("启动失败时应先关闭等待窗口，再显示原有提示")
		}
		alerted = true
	})
	if !alerted {
		t.Fatal("未显示启动失败提示")
	}
}

func TestMacSplashQuit(t *testing.T) {
	for _, reason := range []string{"rlgo", "rest", "shut"} {
		t.Run(reason, func(t *testing.T) { checkMacSplashQuit(t, reason) })
	}
}

func checkMacSplashQuit(t *testing.T, reason string) {
	synctest.Test(t, func(t *testing.T) {
		shell := &splashMainShell{}
		shell.run = func(handle machost.Handler) bool {
			if reply, err := handle(machost.Event{Kind: "quit", Splash: true}); err != nil || reply == true || len(shell.calls) != 0 {
				t.Fatal("等待期间不应响应用户退出请求")
			}
			if reply, err := handle(machost.Event{Kind: "quit", Reason: reason, Splash: true}); err != nil || reply != true {
				t.Fatal("主窗口接管后应接受系统退出请求")
			}
			synctest.Wait()
			if !slices.Equal(shell.calls, []string{"ending", "stop"}) {
				t.Fatalf("系统退出时应沿用主窗口的退出流程：%v", shell.calls)
			}
			return true
		}
		w := newMacWindow(shell, uiURL(27333, ""), func() {})
		w.running = func() int { return 1 }
		w.run(machost.Config{}, nil, &fakeMacSplash{})
	})
}
