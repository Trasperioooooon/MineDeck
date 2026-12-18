package web

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
)

// 与 md_render_test.go 一样，Node 只用于运行仓库自己的前端代码。
// server.js 的参数 0 由操作系统分配回环端口，不使用现有服务或环境代理。
func pr43MockApp(t *testing.T, state map[string]any) map[string]any {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("未安装 Node，无法比较 tools/ui-dev/server.js")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "server.js", "0")
	cmd.Dir = filepath.Join("..", "..", "tools", "ui-dev")
	cmd.Env = append(os.Environ(), "NODE_OPTIONS=", "NODE_PATH=", "NODE_COMPILE_CACHE=")
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("mock startup: %v", err)
	}
	const base = "http://127.0.0.1:"
	_, tail, ok := strings.Cut(line, base)
	portText, _, slash := strings.Cut(tail, "/")
	port, err := strconv.ParseUint(portText, 10, 16)
	if !ok || !slash || err != nil || port == 0 {
		t.Fatalf("unexpected mock listener: %q", line)
	}
	client := &http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true},
		Timeout:       4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	run := func(method, path string, body io.Reader) map[string]any {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, base+portText+path, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Token", "mock")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var result map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || resp.StatusCode != 200 || result["ok"] != true {
			t.Fatalf("mock %s status=%d err=%v", path, resp.StatusCode, err)
		}
		return result
	}
	state["headless"] = true
	state["platform"] = "linux"
	state["local"] = true
	state["tlsSelfSigned"] = false
	body, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	run("POST", "/__mock/state", bytes.NewReader(body))
	return run("GET", "/api/app", nil)
}

// 真服务与仿真服务均使用本机令牌。配置已选 LAN，运行态和当前请求协议可独立设置。
func pr43AppContract(t *testing.T, active string, tls bool) (map[string]any, map[string]any) {
	t.Helper()
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	h := pr43Web(t)
	prev := app.LANListening
	t.Cleanup(func() { app.LANListening = prev })
	app.RuntimeListenMode, app.RuntimeTLS = active, tls
	app.LANListening = active == app.ListenModeLAN
	app.RuntimeLocalPort = 0
	r := httptest.NewRequest("GET", "http://127.0.0.1:27334/api/app", nil)
	r.RemoteAddr = "127.0.0.1:31000"
	r.Header.Set("X-Token", getLocalToken())
	if tls {
		app.RuntimeLocalPort = 27334
		app.RuntimeTrustLoopbackProx = true
		app.SetLocalAdminPort(app.RuntimeLocalPort)
		cert, key := filepath.Join(app.Base, "panel.crt"), filepath.Join(app.Base, "panel.key")
		makeTestCertFiles(t, cert, key, 43, time.Now())
		if _, err := app.UpdateConfig(func(c *app.Config) error {
			c.TrustedProxies = []string{"127.0.0.1"}
			c.TLSCertFile, c.TLSKeyFile = cert, key
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		r = r.WithContext(WithLocalPort(r.Context()))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	var real map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &real); err != nil || rec.Code != 200 || real["ok"] != true {
		t.Fatalf("GET /api/app: status=%d err=%v", rec.Code, err)
	}
	mock := pr43MockApp(t, map[string]any{
		"listenMode": "", "listenLan": true, "lanActive": app.LANListening, "localPort": app.RuntimeLocalPort,
		"tlsActive": tls, "https": false, "unseenAuthAlerts": 0,
		"trustedProxies": app.GetConfig().TrustedProxies,
	})
	return real, mock
}

func pr43CompareApp(t *testing.T, real, mock, expected map[string]any) {
	t.Helper()
	for _, level := range []string{"top", "data"} {
		a, b := real, mock
		if level == "data" {
			a, _ = real[level].(map[string]any)
			b, _ = mock[level].(map[string]any)
			if a == nil || b == nil {
				t.Fatal("missing app data")
			}
		}
		for key, want := range expected {
			value, present := a[key]
			if value != want || present != (want != nil) {
				t.Fatalf("Go %s.%s=%v present=%t want=%v", level, key, value, present, want)
			}
			if got, ok := b[key]; ok != present || got != value {
				t.Errorf("%s.%s: Go=%v (present=%t) mock=%v (present=%t)", level, key, value, present, got, ok)
			}
		}
	}
}

func TestPR43Audit_Verified_MockViewIdentity(t *testing.T) {
	real, mock := pr43AppContract(t, app.ListenModeLAN, false)
	pr43CompareApp(t, real, mock, map[string]any{
		"authMode": "token", "local": true, "remoteAdmin": false, "canManage": true,
		"headless": true, "tlsSelfSigned": false, "remoteSwitchLocked": false,
		"listenMode": app.ListenModeLAN, "effectiveListenMode": app.ListenModeLAN,
	})
}

// 回归测试（D6）：待重启时仿真 listenMode（运行态）与 effectiveListenMode（已保存生效目标态）与 Go 保持一致。
func TestPR43Audit_Regression_MockPendingListen(t *testing.T) {
	real, mock := pr43AppContract(t, app.ListenModeLocal, false)
	pr43CompareApp(t, real, mock, map[string]any{"listenMode": app.ListenModeLocal, "effectiveListenMode": app.ListenModeLAN})
}

// 回归测试（D7）：主监听开 TLS 而当前走专属本机 HTTP 分口时，https=false 且 tlsActive=true。
func TestPR43Audit_Regression_MockRequestScheme(t *testing.T) {
	real, mock := pr43AppContract(t, app.ListenModeLAN, true)
	pr43CompareApp(t, real, mock, map[string]any{"https": false, "tlsActive": true})
}

// 回归测试（D8）：未读异常告警数为 0 时，顶层与 data 均省略 unseenAuthAlerts。
func TestPR43Audit_Regression_MockZeroAlerts(t *testing.T) {
	real, mock := pr43AppContract(t, app.ListenModeLAN, false)
	pr43CompareApp(t, real, mock, map[string]any{"unseenAuthAlerts": nil})
}
