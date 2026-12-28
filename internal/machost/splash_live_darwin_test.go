//go:build darwin && cgo

package machost

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"
)

// 与 WebKit 真窗口用例一样，在独立进程的启动线程操作 AppKit。
func init() {
	path := os.Getenv("MINEDECK_SPLASH_CHILD")
	if path != "handoff" && path != "abort" && path != "failed" {
		return
	}
	runtime.LockOSThread()
	time.AfterFunc(15*time.Second, func() { os.Exit(2) })
	if err := checkLiveSplash(path); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func checkLiveSplash(path string) error {
	window := NewSplash()
	cfg := Config{Width: 1280, Height: 800, Dark: "#171d1a", Light: "#f0ece1"}
	if !window.Show(cfg, func(Event) (any, error) { return 1, nil }) {
		return fmt.Errorf("无法显示启动画面")
	}
	state := splashState()
	if state.windows != 1 || state.visible == 0 || state.disabled != 3 || state.splash != 1 || state.page != 0 ||
		float64(state.width) != min(float64(cfg.Width), float64(state.screenWidth)) ||
		float64(state.height) != min(float64(cfg.Height), float64(state.screenHeight)) {
		return fmt.Errorf("启动时窗口尺寸、可见性或三键状态错误：%+v", state)
	}
	switch path {
	case "abort":
		window.Close()
	case "failed":
		cfg.URL = "http://["
		if (Native{}).Run(cfg, func(Event) (any, error) { return nil, nil }) {
			return fmt.Errorf("无效地址不应启动网页")
		}
	case "handoff":
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
			window.Pump()
			if s := splashState(); s.windows != 1 || s.number != state.number || s.disabled != 3 || s.visible == 0 {
				return fmt.Errorf("等待期间窗口状态错误：%+v", s)
			}
		}
		if err := checkLiveHandoff(cfg, int(state.number)); err != nil {
			return err
		}
	}
	// Run 应自行释放宿主。给 AppKit 处理延迟释放的机会，不再调用 Close。
	for end := time.Now().Add(time.Second); time.Now().Before(end); {
		window.Pump()
		if splashState().windows == 0 {
			return nil
		}
	}
	return fmt.Errorf("关闭后仍有窗口：%+v", splashState())
}

func checkLiveHandoff(cfg Config, number int) error {
	// 与网页的 host.ready() 一样等待两帧。超时只停止用例，不代替网页发出 reveal。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><script>
		if (window.__MD_HOST.splash === true) requestAnimationFrame(() => requestAnimationFrame(() => {
			if (document.visibilityState === "visible") window.hostReady();
		}));
		</script>`)
	}))
	defer srv.Close()
	cfg.URL = srv.URL
	shell := Native{}
	var timer *time.Timer
	var failure error
	var ready, revealed bool
	ok := shell.Run(cfg, func(e Event) (any, error) {
		switch e.Kind {
		case "policy":
			return "allow", nil
		case "zoom":
			return 1, nil
		case "started":
			timer = time.AfterFunc(3*time.Second, func() { shell.Post("stop", "") })
		case "bridge":
			var msg struct{ Fn string }
			if json.Unmarshal(e.Body, &msg) != nil {
				return nil, nil
			}
			switch msg.Fn {
			case "hostReady":
				ready = true
				shell.Post("reveal", "")
				// 同一主队列中的下一条命令让网页在 reveal 执行后再回调一次。
				shell.Post("eval", "window.hostWinIsMax()")
			case "hostWinIsMax":
				revealed = true
				shell.Post("stop", "")
			default:
				return nil, nil
			}
		default:
			return nil, nil
		}
		s := splashState()
		if s.windows != 1 || int(s.number) != number || s.visible == 0 || s.page == 0 ||
			(!revealed && (s.covered == 0 || s.disabled != 3)) ||
			(revealed && (s.splash != 0 || s.enabled != 3)) {
			failure = fmt.Errorf("窗口接管状态错误，reveal 已执行 %t：%+v", revealed, s)
			shell.Post("stop", "")
		}
		return nil, nil
	})
	if timer != nil {
		timer.Stop()
	}
	if failure != nil {
		return failure
	}
	if !ok || !ready || !revealed {
		return fmt.Errorf("覆盖期间未完成两次动画帧回调和首屏交接，启动 %t，就绪 %t，显示 %t", ok, ready, revealed)
	}
	return nil
}

func TestMacSplashLive(t *testing.T) {
	if os.Getenv("MINEDECK_SPLASH_LIVE") != "1" {
		t.Skip("需要 macOS 图形会话，设置 MINEDECK_SPLASH_LIVE=1 启用")
	}
	for _, path := range []string{"handoff", "abort", "failed"} {
		t.Run(path, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^$")
			cmd.Env = append(os.Environ(), "MINEDECK_SPLASH_CHILD="+path)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		})
	}
}
