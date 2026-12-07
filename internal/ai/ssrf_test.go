package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"minedeck/internal/app"
)

func init() {
	// 仅在测试文件开启，防止历史 httptest(127.0.0.1) 单测在 Linux 上被生产拨号器拦截。
	testBypassSSRFForLocalTests = true
}

func TestLinuxOutboundSSRFBlocksPrivateAndMetadataAddresses(t *testing.T) {
	oldBypass := testBypassSSRFForLocalTests
	oldForce := testForceLinuxSSRF
	testBypassSSRFForLocalTests = false
	testForceLinuxSSRF = true
	app.SetAllowLocalAIURL(false)
	t.Cleanup(func() {
		testBypassSSRFForLocalTests = oldBypass
		testForceLinuxSSRF = oldForce
		app.ResetAllowLocalAIURL()
	})

	blockedAddrs := []string{
		"127.0.0.1:11434",
		"127.1.2.3:80",
		"[::1]:11434",
		"0.0.0.0:80",
		"0.1.2.3:80",
		"[::]:80",
		"169.254.169.254:80",
		"[::ffff:169.254.169.254]:80",
		"[::ffff:127.0.0.1]:11434",
		"100.100.100.200:80",
		"[fd00:ec2::254]:80",
		"10.0.0.1:443",
		"172.16.0.1:443",
		"192.168.1.1:443",
		"100.64.0.1:443",
		"198.18.0.1:443",
		"198.19.255.254:443",
		"[fe80::1]:443",
		"[64:ff9b::808:808]:443",
		"[2002:808:808::1]:443",
		"[2001::1]:443",
	}
	for _, addr := range blockedAddrs {
		if err := app.ControlPublicStrict("tcp", addr, nil); err == nil {
			t.Errorf("生产拨号守卫应拦截 %s，却放行了", addr)
		}
	}

	if err := app.ControlPublicStrict("tcp", "1.1.1.1:443", nil); err != nil {
		t.Errorf("公网地址 1.1.1.1:443 应放行：%v", err)
	}
	if !app.IsPublicStrictAddr(netip.MustParseAddr("2606:4700:4700::1111")) {
		t.Error("公网 IPv6 地址应判为允许")
	}

	// 验证真实生产 DefaultHTTPClient() 在有 httptest(127.0.0.1) 与代理环境变量时仍直接拦截，且不走环境代理。
	var hits, proxyHits atomic.Int32
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer targetSrv.Close()
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxyHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer proxySrv.Close()
	t.Setenv("HTTP_PROXY", proxySrv.URL)
	t.Setenv("HTTPS_PROXY", proxySrv.URL)

	client := DefaultHTTPClient()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, targetSrv.URL+"/v1/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Do(req); err == nil {
		t.Fatal("严格模式下 DefaultHTTPClient 不应连上 127.0.0.1")
	}
	if hits.Load() != 0 {
		t.Fatalf("目标本机服务收到了 %d 次请求，应为 0", hits.Load())
	}
	if proxyHits.Load() != 0 {
		t.Fatalf("严格模式应忽略 HTTP_PROXY/HTTPS_PROXY，代理却收到了 %d 次请求", proxyHits.Load())
	}

	// 验证重定向到内网/元数据时在 CheckPublicRedirect 阶段拦截
	redirReq, _ := http.NewRequest(http.MethodGet, "http://169.254.169.254/latest/meta-data/", nil)
	prevReq, _ := http.NewRequest(http.MethodGet, "https://api.example.com/v1/models", nil)
	if err := client.CheckRedirect(redirReq, []*http.Request{prevReq}); err == nil {
		t.Fatal("应拦截 302 跳转到元数据地址")
	}
	redirMapped, _ := http.NewRequest(http.MethodGet, "http://[::ffff:169.254.169.254]/v1", nil)
	if err := client.CheckRedirect(redirMapped, []*http.Request{prevReq}); err == nil {
		t.Fatal("应拦截 302 跳转到 IPv4 映射元数据地址")
	}
	redirBench, _ := http.NewRequest(http.MethodGet, "http://198.18.0.1/v1", nil)
	if err := client.CheckRedirect(redirBench, []*http.Request{prevReq}); err == nil {
		t.Fatal("应拦截 302 跳转到 198.18.0.1")
	}

	// 验证 Linux 严格模式下隐藏与拒绝 ollama 预设、拒绝 127.0.0.1/169.254.169.254/198.18.0.1 自定义地址
	for _, p := range Presets() {
		if p.ID == "ollama" {
			t.Fatal("Linux 严格模式下 Presets() 不应暴露本机 ollama 预设")
		}
	}
	svc := NewService(Options{Dir: t.TempDir(), Keys: &memKeys{m: map[string]string{}}})
	if err := svc.SetProvider(ProviderPatch{Preset: strp("ollama"), Model: strp("qwen3:8b")}); err == nil || !strings.Contains(err.Error(), "Ollama") {
		t.Fatalf("应拒绝保存本机 ollama 预设：%v", err)
	}
	for _, badURL := range []string{
		"http://127.0.0.1:11434/v1",
		"http://localhost:11434/v1",
		"http://169.254.169.254/latest",
		"http://[::ffff:169.254.169.254]/v1",
		"http://198.18.0.1:8080/v1",
	} {
		proto := OpenAI
		if err := svc.SetProvider(ProviderPatch{Preset: strp(CustomID), Protocol: &proto, BaseURL: strp(badURL), Model: strp("m")}); err == nil {
			t.Errorf("SetProvider 应拒绝非公网地址 %s", badURL)
		}
		if _, err := svc.Models(context.Background(), ModelsRequest{Preset: CustomID, Protocol: OpenAI, BaseURL: badURL}); err == nil {
			t.Errorf("Models 应拒绝非公网地址 %s", badURL)
		}
	}

	// 打开 AllowLocalAIURL() 后应恢复允许（并恢复展示 ollama）
	app.SetAllowLocalAIURL(true)
	foundOllama := false
	for _, p := range Presets() {
		if p.ID == "ollama" {
			foundOllama = true
		}
	}
	if !foundOllama {
		t.Fatal("AllowLocalAIURL=true 时应允许显示 ollama 预设")
	}
	if err := svc.SetProvider(ProviderPatch{Preset: strp("ollama"), Model: strp("qwen3:8b")}); err != nil {
		t.Fatalf("AllowLocalAIURL=true 时应允许配置 ollama：%v", err)
	}
}
