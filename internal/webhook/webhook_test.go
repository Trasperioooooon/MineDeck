package webhook

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"minedeck/internal/app"
)

func TestLinuxWebhookSSRFGuard(t *testing.T) {
	oldForce := testForceLinuxSSRF
	testForceLinuxSSRF = true
	app.SetAllowLocalAIURL(false)
	t.Cleanup(func() {
		testForceLinuxSSRF = oldForce
		app.ResetAllowLocalAIURL()
	})

	var hookHits, proxyHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hookHits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxyHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer proxySrv.Close()
	t.Setenv("HTTP_PROXY", proxySrv.URL)
	t.Setenv("HTTPS_PROXY", proxySrv.URL)

	for _, u := range []string{
		srv.URL,
		"http://localhost:8080/hook",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::ffff:169.254.169.254]/hook",
		"http://100.100.100.200/latest/meta-data/",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://198.18.0.1/hook",
		"http://10.0.0.1/hook",
		"http://192.168.1.1/hook",
	} {
		if post(u, []byte(`{"event":"test"}`)) {
			t.Errorf("严格 SSRF 模式下 Webhook 应拦截 %s", u)
		}
	}
	if hookHits.Load() != 0 {
		t.Fatalf("本地 Webhook 测试服务端收到 %d 次请求，应为 0", hookHits.Load())
	}
	if proxyHits.Load() != 0 {
		t.Fatalf("Webhook 严格客户端不应走 HTTP_PROXY，代理却收到 %d 次请求", proxyHits.Load())
	}

	// 验证底层 strictWebhookClient.Transport 的 DialContext 也死拦 127.0.0.1 等地址（绕开 URL 预检模拟 DNS 重绑定/302）
	req, _ := http.NewRequest(http.MethodPost, srv.URL, nil)
	if _, err := strictWebhookClient.Do(req); err == nil {
		t.Fatal("strictWebhookClient 拨号器应直接拒绝 127.0.0.1")
	}
	if hookHits.Load() != 0 {
		t.Fatalf("拨号器未拦截本地服务端，收到 %d 次请求", hookHits.Load())
	}

	// 开启 AllowLocalAIURL=true 仅影响 internal/ai 的回环访问，绝不放松 Webhook 的公网严格 SSRF 拦截
	app.SetAllowLocalAIURL(true)
	for _, u := range []string{
		srv.URL,
		"http://localhost:8080/hook",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::ffff:169.254.169.254]/hook",
		"http://100.100.100.200/latest/meta-data/",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://198.18.0.1/hook",
		"http://10.0.0.1/hook",
		"http://192.168.1.1/hook",
	} {
		if post(u, []byte(`{"event":"test"}`)) {
			t.Errorf("AllowLocalAIURL=true 时 Webhook 仍应死拦 %s", u)
		}
	}
	if hookHits.Load() != 0 {
		t.Fatalf("AllowLocalAIURL=true 时本地 Webhook 测试服务端仍应收到 0 次请求，实际 %d", hookHits.Load())
	}
	if proxyHits.Load() != 0 {
		t.Fatalf("AllowLocalAIURL=true 时 Webhook 仍不应走 HTTP_PROXY，代理收到 %d 次请求", proxyHits.Load())
	}
	prevReq, _ := http.NewRequest(http.MethodPost, "https://hooks.example.com/notify", nil)
	for _, redirURL := range []string{srv.URL, "http://169.254.169.254/latest/meta-data/", "http://192.168.1.1/hook"} {
		redirReq, _ := http.NewRequest(http.MethodPost, redirURL, nil)
		if err := strictWebhookClient.CheckRedirect(redirReq, []*http.Request{prevReq}); err == nil {
			t.Errorf("AllowLocalAIURL=true 时 Webhook 重定向仍应拦截 %s", redirURL)
		}
	}
}
