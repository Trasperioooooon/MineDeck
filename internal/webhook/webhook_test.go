package webhook

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/app"
)

func TestLinuxWebhookSSRFGuard(t *testing.T) {
	restoreLinux := app.SetLinuxHeadlessForTest(true)
	app.SetAllowLocalAIURL(false)
	app.SetAllowLocalWebhookURL(false)
	t.Cleanup(func() {
		restoreLinux()
		app.ResetAllowLocalAIURL()
		app.ResetAllowLocalWebhookURL()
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

	// 开启 AllowLocalWebhookURL=true：放行回环与内网私网地址（且仍绕开 HTTP_PROXY），但拨号层与重定向依然死拦云元数据与链路本地
	app.SetAllowLocalWebhookURL(true)
	if !post(srv.URL, []byte(`{"event":"local_ok"}`)) {
		t.Fatalf("AllowLocalWebhookURL=true 时本机回环 Webhook %s 应推送成功", srv.URL)
	}
	if hookHits.Load() != 1 {
		t.Fatalf("AllowLocalWebhookURL=true 时本地服务端应收到 1 次推送，实际 %d", hookHits.Load())
	}
	if proxyHits.Load() != 0 {
		t.Fatalf("AllowLocalWebhookURL=true 时仍不应走 HTTP_PROXY，代理收到 %d 次请求", proxyHits.Load())
	}
	for _, allowAddr := range []string{"127.0.0.1:8080", "[::1]:8080", "10.0.0.5:8080", "172.16.1.2:8080", "192.168.1.50:8080", "[fd12:3456::1]:8080", "100.64.10.2:8080"} {
		if err := app.ControlWebhookAllowLocal("", allowAddr, nil); err != nil {
			t.Errorf("AllowLocalWebhookURL=true 时拨号层应放行内网/回环 %s，实际报错：%v", allowAddr, err)
		}
	}
	for _, blocked := range []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://[::ffff:169.254.169.254]/hook",
		"http://169.254.10.1/hook",
		"http://[fe80::1]/hook",
		"http://100.100.100.200/latest/meta-data/",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
	} {
		if post(blocked, []byte(`{"event":"test"}`)) {
			t.Errorf("AllowLocalWebhookURL=true 时仍应死拦云元数据/链路本地：%s", blocked)
		}
	}
	for _, blockedAddr := range []string{"169.254.169.254:80", "[::ffff:169.254.169.254]:80", "169.254.1.2:80", "[fe80::1]:80", "100.100.100.200:80", "[fd00:ec2::254]:80"} {
		if err := app.ControlWebhookAllowLocal("", blockedAddr, nil); err == nil {
			t.Errorf("AllowLocalWebhookURL=true 时拨号层仍应死拦云元数据/链路本地 %s", blockedAddr)
		}
	}

	// 直接经 allowLocalWebhookClient.Transport.DialContext 拨号云元数据地址，验证 ControlWebhookAllowLocal 确实挂载在拨号器上（防 DNS 重绑定绕过预检）
	allowTr, ok := allowLocalWebhookClient.Transport.(*http.Transport)
	if !ok || allowTr.DialContext == nil {
		t.Fatal("allowLocalWebhookClient.Transport 必须是带 DialContext 的 *http.Transport")
	}
	for _, blockedDialAddr := range []string{"169.254.169.254:80", "100.100.100.200:80"} {
		dialCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		conn, dialErr := allowTr.DialContext(dialCtx, "tcp", blockedDialAddr)
		cancel()
		if conn != nil {
			_ = conn.Close()
		}
		if dialErr == nil || !strings.Contains(dialErr.Error(), "已拒绝连接受限地址（云元数据或链路本地）") {
			t.Fatalf("allowLocalWebhookClient.Transport.DialContext(%s) 应由拨号层 Control 拒绝受限地址，实际 err=%v", blockedDialAddr, dialErr)
		}
	}
	for _, redirURL := range []string{"http://169.254.169.254/latest/meta-data/", "http://100.100.100.200/x", "http://[fe80::1]/x", "http://[fd00:ec2::254]/x", "http://metadata.google.internal/x"} {
		redirReq, _ := http.NewRequest(http.MethodPost, redirURL, nil)
		if err := allowLocalWebhookClient.CheckRedirect(redirReq, []*http.Request{prevReq}); err == nil {
			t.Errorf("AllowLocalWebhookURL=true 时重定向仍应死拦 %s", redirURL)
		}
	}
	for _, okRedir := range []string{srv.URL, "http://192.168.1.50:8080/hook", "http://10.0.0.5:8080/hook"} {
		redirReq, _ := http.NewRequest(http.MethodPost, okRedir, nil)
		if err := allowLocalWebhookClient.CheckRedirect(redirReq, []*http.Request{prevReq}); err != nil {
			t.Errorf("AllowLocalWebhookURL=true 时重定向应放行本机/内网 %s，实际报错：%v", okRedir, err)
		}
	}
}

// 云服务器的连接状态、启动完成这两种内部事件不推给 Webhook，别的事件照推。
func TestWebhookSkipsInternalEvents(t *testing.T) {
	for typ, want := range map[string]bool{
		"cloud.state":      false,
		"cloud.anything":   false,
		"instance.ready":   false,
		"player.join":      true,
		"instance.start":   true,
		"backup.done":      true,
		"cloudy.lookalike": true,
	} {
		if got := forwarded(typ); got != want {
			t.Errorf("forwarded(%q) = %v，应当是 %v", typ, got, want)
		}
	}
}
