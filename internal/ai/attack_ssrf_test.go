package ai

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

type attackMemKeys struct {
	m map[string]string
}

func (k *attackMemKeys) Get(name string) (string, error) { return k.m[name], nil }
func (k *attackMemKeys) Set(name, v string) error        { k.m[name] = v; return nil }
func (k *attackMemKeys) State(name string) (bool, bool)  { return k.m[name] != "", false }

// TestAttack_T9_AIOutboundSSRF 验证 Linux 模式下 AI 出站对云元数据（169.254.169.254、100.100.100.200、fd00:ec2::254）、
// NAT64/6to4 元数据、回环地址的零连接阻断，以及 AllowLocalAIURL=true 时仍严格阻断元数据并截断超长错误响应。
func TestAttack_T9_AIOutboundSSRF(t *testing.T) {
	oldBypass := testBypassSSRFForLocalTests
	testBypassSSRFForLocalTests = false
	restoreLinux := app.SetLinuxHeadlessForTest(true)
	app.SetAllowLocalAIURL(false)
	t.Cleanup(func() {
		testBypassSSRFForLocalTests = oldBypass
		restoreLinux()
		app.ResetAllowLocalAIURL()
	})

	var sentinelHits atomic.Int64
	largeCanaryBody := "INTERNAL_CANARY_HEAD_" + strings.Repeat("X", 2048) + "_INTERNAL_CANARY_TAIL"
	sentinel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		sentinelHits.Add(1)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(largeCanaryBody))
	}))
	defer sentinel.Close()

	svc := NewService(Options{
		Dir:  t.TempDir(),
		Keys: &attackMemKeys{m: map[string]string{KeyName: "sk-attack-test"}},
	})

	blockedURLs := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://100.100.100.200/latest/meta-data/",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://[::ffff:169.254.169.254]/v1",
		"http://[64:ff9b::a9fe:a9fe]/v1",
		"http://[2002:a9fe:a9fe::]/v1",
		sentinel.URL + "/v1",
	}
	for _, u := range blockedURLs {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		_, err := svc.Models(ctx, ModelsRequest{Preset: CustomID, Protocol: OpenAI, BaseURL: u, Key: "sk-test"})
		cancel()
		if err == nil {
			t.Errorf("严格模式下 AI Models 请求 %s 必须被拒绝", u)
		}
	}
	if got := sentinelHits.Load(); got != 0 {
		t.Fatalf("严格模式下本地哨兵收到了 %d 次连接，期望严格 == 0", got)
	}

	app.SetAllowLocalAIURL(true)
	for _, metaURL := range blockedURLs[:7] {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		_, err := svc.Models(ctx, ModelsRequest{Preset: CustomID, Protocol: OpenAI, BaseURL: metaURL, Key: "sk-test"})
		cancel()
		if err == nil {
			t.Errorf("AllowLocalAIURL=true 时仍必须拦截非回环受限地址 %s", metaURL)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_, localErr := svc.Models(ctx, ModelsRequest{Preset: CustomID, Protocol: OpenAI, BaseURL: sentinel.URL, Key: "sk-test"})
	cancel()
	if localErr != nil && strings.Contains(localErr.Error(), "_INTERNAL_CANARY_TAIL") {
		t.Errorf("上游错误响应超过截断上限的尾部不应原样完整回显")
	}
}
