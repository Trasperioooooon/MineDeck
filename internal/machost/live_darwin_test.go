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

// 在独立测试进程的启动线程运行 AppKit。主测试进程仍可正常跑其他用例。
func init() {
	if os.Getenv("MINEDECK_WK_CHILD") != "1" {
		return
	}
	runtime.LockOSThread()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><iframe srcdoc="<script>
    window.webkit.messageHandlers.mineDeck.postMessage({fn:'hostReady',args:[]})
    .then(()=>parent.postMessage('allowed','*'),()=>parent.postMessage('denied','*'))
    </script>"></iframe><script>
    window.onmessage=async e=>{
      const host=window.__MD_HOST;
      if(e.data==='denied'&&host.platform==='darwin'&&host.titleHeight>0&&host.trafficWidth>0){
        document.documentElement.dataset.themePref="light";
        await new Promise(resolve=>setTimeout(resolve,50));
        await window.hostReady();
      }
    }
    </script>`)
	}))
	defer srv.Close()
	shell := Native{}
	passed, appearance := false, false
	time.AfterFunc(15*time.Second, func() { os.Exit(2) })
	ok := shell.Run(Config{URL: srv.URL, Minimized: true, Width: 1280, Height: 800}, func(e Event) (any, error) {
		if e.Kind == "policy" {
			return "allow", nil
		}
		if e.Kind == "navigate" {
			return true, nil
		}
		if e.Kind == "bridge" {
			var msg struct {
				Fn   string
				Args []string
			}
			_ = json.Unmarshal(e.Body, &msg)
			if msg.Fn == "appearance" && len(msg.Args) == 1 && msg.Args[0] == "light" {
				appearance = true
			}
			if msg.Fn == "hostReady" {
				passed = appearance && e.Main && e.Host == "127.0.0.1"
				shell.Post("stop", "")
			}
		}
		return nil, nil
	})
	if !ok || !passed {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestWebKitLive(t *testing.T) {
	if os.Getenv("MINEDECK_WK_LIVE") != "1" {
		t.Skip("需要 macOS 图形会话，设置 MINEDECK_WK_LIVE=1 启用")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "MINEDECK_WK_CHILD=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
