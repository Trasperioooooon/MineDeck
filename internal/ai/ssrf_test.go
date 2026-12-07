package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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

	// 打开 AllowLocalAIURL() 后：仅额外放行回环地址与 ollama，仍死拦云元数据、RFC1918 私网、CGNAT、198.18、0.0.0.0、链路本地与转换段，且仍忽略代理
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
	for _, okLoopback := range []string{
		"127.0.0.1:11434",
		"127.1.2.3:80",
		"[::1]:11434",
		"[::ffff:127.0.0.1]:11434",
		"1.1.1.1:443",
	} {
		if err := app.ControlPublicOrLoopbackStrict("tcp", okLoopback, nil); err != nil {
			t.Errorf("AllowLocalAIURL=true 时拨号守卫应放行 %s：%v", okLoopback, err)
		}
	}
	stillBlocked := []string{
		"0.0.0.0:80",
		"0.1.2.3:80",
		"[::]:80",
		"169.254.169.254:80",
		"[::ffff:169.254.169.254]:80",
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
	for _, addr := range stillBlocked {
		if err := app.ControlPublicOrLoopbackStrict("tcp", addr, nil); err == nil {
			t.Errorf("AllowLocalAIURL=true 时拨号守卫仍应拦截 %s，却放行了", addr)
		}
	}

	// DefaultHTTPClient 应可直连本机 127.0.0.1 测试服务端，同时仍不走 HTTP_PROXY/HTTPS_PROXY
	reqLoop, err := http.NewRequestWithContext(context.Background(), http.MethodGet, targetSrv.URL+"/v1/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	respLoop, err := client.Do(reqLoop)
	if err != nil {
		t.Fatalf("AllowLocalAIURL=true 时 DefaultHTTPClient 应允许直连 127.0.0.1：%v", err)
	}
	respLoop.Body.Close()
	if hits.Load() != 1 {
		t.Fatalf("AllowLocalAIURL=true 时目标本机服务应收到 1 次直连请求，实际 %d", hits.Load())
	}
	if proxyHits.Load() != 0 {
		t.Fatalf("AllowLocalAIURL=true 时仍应保持 Proxy: nil 忽略环境代理，代理却收到 %d 次请求", proxyHits.Load())
	}
	// 实测 DefaultHTTPClient 在 AllowLocalAIURL=true 且配置了 HTTP_PROXY 时，访问云元数据与私网地址仍由拨号守卫直接拒绝，且绝不走代理
	for _, blockedURL := range []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://100.100.100.200/latest/meta-data/",
		"http://192.168.1.1/v1/models",
		"http://198.18.0.1/v1/models",
	} {
		bctx, bcancel := context.WithTimeout(context.Background(), 2*time.Second)
		breq, err := http.NewRequestWithContext(bctx, http.MethodGet, blockedURL, nil)
		if err != nil {
			bcancel()
			t.Fatal(err)
		}
		bresp, err := client.Do(breq)
		bcancel()
		if err == nil {
			bresp.Body.Close()
			t.Errorf("AllowLocalAIURL=true 时 DefaultHTTPClient 不应连上 %s", blockedURL)
		} else if !strings.Contains(err.Error(), "已拒绝连接非公网地址") {
			t.Errorf("AllowLocalAIURL=true 时 DefaultHTTPClient 访问 %s 应在拨号层被拒止，实际错误：%v", blockedURL, err)
		}
	}
	if proxyHits.Load() != 0 {
		t.Fatalf("AllowLocalAIURL=true 访问元数据/私网时绝不能经 HTTP_PROXY 绕过，代理却收到 %d 次请求", proxyHits.Load())
	}

	// AllowLocalAIURL=true 下，重定向到回环应放行，但重定向到元数据/私网/198.18 仍必须拦截
	redirLoop, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:11434/v1/models", nil)
	if err := client.CheckRedirect(redirLoop, []*http.Request{prevReq}); err != nil {
		t.Errorf("AllowLocalAIURL=true 时重定向到回环应放行：%v", err)
	}
	for _, badRedir := range []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://[::ffff:169.254.169.254]/v1",
		"http://100.100.100.200/latest/meta-data/",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://192.168.1.1/v1",
		"http://10.0.0.1/v1",
		"http://172.16.0.1/v1",
		"http://198.18.0.1/v1",
		"http://0.0.0.0:11434/v1",
		"http://metadata.google.internal/computeMetadata/v1/",
	} {
		rr, _ := http.NewRequest(http.MethodGet, badRedir, nil)
		if err := client.CheckRedirect(rr, []*http.Request{prevReq}); err == nil {
			t.Errorf("AllowLocalAIURL=true 时应拦截重定向到 %s", badRedir)
		}
	}

	// AllowLocalAIURL=true 下，SetProvider 与 Models 应放行本机回环自定义地址，但仍拒绝元数据与私网
	for _, okURL := range []string{"http://127.0.0.1:11434/v1", "http://localhost:11434/v1", "http://[::1]:11434/v1"} {
		proto := OpenAI
		if err := svc.SetProvider(ProviderPatch{Preset: strp(CustomID), Protocol: &proto, BaseURL: strp(okURL), Model: strp("m")}); err != nil {
			t.Errorf("AllowLocalAIURL=true 时 SetProvider 应放行回环地址 %s：%v", okURL, err)
		}
	}
	for _, stillBadURL := range []string{
		"http://169.254.169.254/latest",
		"http://[::ffff:169.254.169.254]/v1",
		"http://100.100.100.200/latest",
		"http://[fd00:ec2::254]/v1",
		"http://192.168.1.1:8080/v1",
		"http://10.0.0.1/v1",
		"http://172.16.0.1/v1",
		"http://198.18.0.1:8080/v1",
		"http://0.0.0.0:11434/v1",
		"http://metadata.google.internal/v1",
	} {
		proto := OpenAI
		if err := svc.SetProvider(ProviderPatch{Preset: strp(CustomID), Protocol: &proto, BaseURL: strp(stillBadURL), Model: strp("m")}); err == nil {
			t.Errorf("AllowLocalAIURL=true 时 SetProvider 仍应拒绝 %s", stillBadURL)
		}
		if _, err := svc.Models(context.Background(), ModelsRequest{Preset: CustomID, Protocol: OpenAI, BaseURL: stillBadURL}); err == nil {
			t.Errorf("AllowLocalAIURL=true 时 Models 仍应拒绝 %s", stillBadURL)
		}
	}
}

func TestLinuxOutboundSSRFDialControlPublicOrLoopbackStrict(t *testing.T) {
	oldBypass := testBypassSSRFForLocalTests
	oldForce := testForceLinuxSSRF
	testBypassSSRFForLocalTests = false
	testForceLinuxSSRF = true
	app.SetAllowLocalAIURL(true)
	t.Cleanup(func() {
		testBypassSSRFForLocalTests = oldBypass
		testForceLinuxSSRF = oldForce
		app.ResetAllowLocalAIURL()
	})

	var loopHits, proxyHits atomic.Int32
	loopSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		loopHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer loopSrv.Close()

	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxyHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer proxySrv.Close()
	t.Setenv("HTTP_PROXY", proxySrv.URL)
	t.Setenv("HTTPS_PROXY", proxySrv.URL)

	directTr := app.NewPublicOrLoopbackStrictTransport(0)
	defer directTr.CloseIdleConnections()

	dyn, ok := DefaultHTTPClient().Transport.(dynamicOutboundTransport)
	if !ok {
		t.Fatalf("DefaultHTTPClient().Transport 类型不是 dynamicOutboundTransport：%T", DefaultHTTPClient().Transport)
	}
	pickedTr := dyn.pick()
	if pickedTr != dyn.loopback {
		t.Fatalf("AllowLocalAIURL=true 时 dynamicOutboundTransport.pick() 应选中 loopback 线路")
	}

	transports := []struct {
		name string
		rt   http.RoundTripper
	}{
		{"NewPublicOrLoopbackStrictTransport", directTr},
		{"DefaultHTTPClient.Transport.pick(loopback)", pickedTr},
		{"DefaultHTTPClient.Transport", DefaultHTTPClient().Transport},
	}
	blockedTargets := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/v1/models",
		"http://192.168.1.1/v1/models",
	}

	var wantLoopHits int32
	for _, tc := range transports {
		c := &http.Client{Transport: tc.rt}
		for _, target := range blockedTargets {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
			if err != nil {
				cancel()
				t.Fatal(err)
			}
			resp, err := c.Do(req)
			cancel()
			if err == nil {
				resp.Body.Close()
				t.Errorf("%s 拨号层应拦截 %s，却成功返回 HTTP %d", tc.name, target, resp.StatusCode)
				continue
			}
			if !strings.Contains(err.Error(), "已拒绝连接非公网地址") {
				t.Errorf("%s 访问 %s 应由 ControlPublicOrLoopbackStrict 拒止并返回「已拒绝连接非公网地址」，实际错误：%v", tc.name, target, err)
			}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, loopSrv.URL+"/v1/models", nil)
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		resp, err := c.Do(req)
		cancel()
		if err != nil {
			t.Errorf("%s 对 127.0.0.1 httptest 服务应直连成功，实际错误：%v", tc.name, err)
			continue
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s 对 127.0.0.1 返回状态码 %d，期望 200", tc.name, resp.StatusCode)
		}
		wantLoopHits++
	}

	if got := loopHits.Load(); got != wantLoopHits {
		t.Fatalf("127.0.0.1 httptest 服务收到 %d 次直连请求，期望 %d", got, wantLoopHits)
	}
	if got := proxyHits.Load(); got != 0 {
		t.Fatalf("回环严格传输层不应走 HTTP_PROXY/HTTPS_PROXY，代理却收到 %d 次请求", got)
	}
}

func TestConfigAllowLocalAIURLWiring(t *testing.T) {
	oldBypass := testBypassSSRFForLocalTests
	oldForce := testForceLinuxSSRF
	oldBase := app.Base
	oldReady := app.StorageReady()
	oldCfg := app.GetConfig()
	testBypassSSRFForLocalTests = false
	testForceLinuxSSRF = true
	app.ResetAllowLocalAIURL()
	t.Cleanup(func() {
		testBypassSSRFForLocalTests = oldBypass
		testForceLinuxSSRF = oldForce
		app.ResetAllowLocalAIURL()
		app.SetStorageReady(false)
		_, _ = app.UpdateConfig(func(c *app.Config) error {
			*c = oldCfg
			return nil
		})
		app.Base = oldBase
		app.SetStorageReady(oldReady)
	})

	app.Base = t.TempDir()
	app.SetStorageReady(true)
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		*c = app.Config{Source: "auto", AllowLocalAIURL: false}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MINEDECK_ALLOW_LOCAL_AI_URL", "")

	if app.AllowLocalAIURL() {
		t.Fatal("expected AllowLocalAIURL() == false when Config.AllowLocalAIURL is false")
	}
	for _, p := range Presets() {
		if p.ID == "ollama" {
			t.Fatal("Presets() must hide ollama when Config.AllowLocalAIURL is false")
		}
	}
	dyn := DefaultHTTPClient().Transport.(dynamicOutboundTransport)
	if dyn.pick() != dyn.strict {
		t.Fatal("expected strict transport when Config.AllowLocalAIURL is false")
	}
	svc := NewService(Options{Dir: filepath.Join(app.Base, "data", "ai"), Keys: &memKeys{m: map[string]string{}}})
	if err := svc.SetProvider(ProviderPatch{Preset: strp("ollama"), Model: strp("qwen3:8b")}); err == nil {
		t.Fatal("expected SetProvider(ollama) to fail when Config.AllowLocalAIURL is false")
	}

	if _, err := app.UpdateConfig(func(c *app.Config) error {
		c.AllowLocalAIURL = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !app.AllowLocalAIURL() {
		t.Fatal("expected AllowLocalAIURL() == true after Config.AllowLocalAIURL=true")
	}
	foundOllama := false
	for _, p := range Presets() {
		if p.ID == "ollama" {
			foundOllama = true
		}
	}
	if !foundOllama {
		t.Fatal("Presets() must include ollama when Config.AllowLocalAIURL is true")
	}
	if dyn.pick() != dyn.loopback {
		t.Fatal("expected loopback transport when Config.AllowLocalAIURL is true")
	}
	if err := svc.SetProvider(ProviderPatch{Preset: strp("ollama"), Model: strp("qwen3:8b")}); err != nil {
		t.Fatalf("expected SetProvider(ollama) to succeed when Config.AllowLocalAIURL is true: %v", err)
	}
}
