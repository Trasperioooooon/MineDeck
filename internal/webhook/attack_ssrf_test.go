package webhook

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"minedeck/internal/app"
)

// TestAttack_T9_WebhookOutboundSSRFAndRedirect 验证 Linux Webhook 出站在默认严格模式与
// AllowLocalWebhookURL=true 模式下对云元数据（169.254.169.254、100.100.100.200、fd00:ec2::254）及 307 跳转的零连接拦截。
func TestAttack_T9_WebhookOutboundSSRFAndRedirect(t *testing.T) {
	restoreLinux := app.SetLinuxHeadlessForTest(true)
	app.SetAllowLocalWebhookURL(false)
	t.Cleanup(func() {
		restoreLinux()
		app.ResetAllowLocalWebhookURL()
	})

	var sentinelHits atomic.Int64
	sentinel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		sentinelHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer sentinel.Close()

	blockedStrict := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://100.100.100.200/latest/meta-data/",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://[::ffff:169.254.169.254]/hook",
		"http://[64:ff9b::a9fe:a9fe]/hook",
		"http://[2002:a9fe:a9fe::]/hook",
		sentinel.URL + "/hook",
	}
	for _, u := range blockedStrict {
		if ok := post(u, []byte(`{"event":"test"}`)); ok {
			t.Errorf("严格模式下 webhook.post(%s) 必须失败", u)
		}
	}
	if got := sentinelHits.Load(); got != 0 {
		t.Fatalf("严格模式下 Webhook 本地哨兵连接数 = %d，期望严格 == 0", got)
	}

	app.SetAllowLocalWebhookURL(true)
	for _, metaURL := range blockedStrict[:5] {
		if ok := post(metaURL, []byte(`{"event":"test"}`)); ok {
			t.Errorf("AllowLocalWebhookURL=true 时直接请求云元数据 %s 仍必须被拒", metaURL)
		}
	}

	var redirTarget atomic.Value
	localRedirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, redirTarget.Load().(string), http.StatusTemporaryRedirect)
	}))
	defer localRedirector.Close()

	for _, metaHop := range []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://100.100.100.200/latest/meta-data/",
		"http://[fd00:ec2::254]/latest/meta-data/",
	} {
		redirTarget.Store(metaHop)
		if ok := post(localRedirector.URL+"/hook", []byte(`{"event":"test"}`)); ok {
			t.Errorf("AllowLocalWebhookURL=true 时经 307 跳转至云元数据 %s 必须被阻断", metaHop)
		}
	}
}
