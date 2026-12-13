package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/pem"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/web"
)

func saveCLIEnv(t *testing.T) {
	t.Helper()
	oldBase, oldSrv, oldBak, oldCache, oldRt := app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir
	oldMode, oldLocalPort, oldAdminPort, oldTLS, oldLoop := app.RuntimeListenMode, app.RuntimeLocalPort, app.LocalAdminPort(), app.RuntimeTLS, app.RuntimeTrustLoopbackProx
	oldReady := app.StorageReady()
	oldCfg := app.GetConfig()
	oldTok := web.Token
	oldEnv := os.Getenv("MINEDECK_DATA_DIR")
	t.Cleanup(func() {
		app.ResetAllowLocalAIURL()
		app.ResetAllowLocalWebhookURL()
		app.SetStorageReady(false)
		_, _ = app.UpdateConfig(func(c *app.Config) error {
			*c = oldCfg
			return nil
		})
		app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir = oldBase, oldSrv, oldBak, oldCache, oldRt
		app.RuntimeListenMode, app.RuntimeLocalPort, app.RuntimeTLS, app.RuntimeTrustLoopbackProx = oldMode, oldLocalPort, oldTLS, oldLoop
		app.SetLocalAdminPort(oldAdminPort)
		app.SetStorageReady(oldReady)
		app.SetDataDir("")
		web.Token = oldTok
		if oldEnv == "" {
			_ = os.Unsetenv("MINEDECK_DATA_DIR")
		} else {
			_ = os.Setenv("MINEDECK_DATA_DIR", oldEnv)
		}
	})
}

func runSubcmdWithIO(t *testing.T, stdinText string, args ...string) (handled bool, code int, stdout string) {
	t.Helper()
	rIn, wIn, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(wIn, stdinText)
	_ = wIn.Close()

	rOut, wOut, err := os.Pipe()
	if err != nil {
		_ = rIn.Close()
		t.Fatal(err)
	}

	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = rIn, wOut
	defer func() {
		os.Stdin, os.Stdout = oldIn, oldOut
		_ = rIn.Close()
		_ = rOut.Close()
	}()

	handled, code = maybeRunSubcommand(args)
	_ = wOut.Close()
	var buf bytes.Buffer
	_, _ = io.Copy(&buf, rOut)
	return handled, code, buf.String()
}

func TestRejectPlainPasswordFlag(t *testing.T) {
	bad := [][]string{
		{"--password", "secret"},
		{"-password=secret"},
		{"--password=secret"},
	}
	for _, args := range bad {
		if err := rejectPlainPasswordFlag(args); err == nil {
			t.Errorf("rejectPlainPasswordFlag(%v) = nil, want error", args)
		}
	}
	if err := rejectPlainPasswordFlag([]string{"--password-stdin", "--mode", "local"}); err != nil {
		t.Fatalf("unexpected error for --password-stdin: %v", err)
	}
}

func TestGenerateSelfSignedCertSANsAndPerm(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath, fp, sans, err := generateSelfSignedCert(dir, []string{"panel.example.com:8443", "203.0.113.10"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if certPath == "" || keyPath == "" || !strings.Contains(fp, ":") {
		t.Fatalf("unexpected result cert=%q key=%q fp=%q sans=%v", certPath, keyPath, fp, sans)
	}
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	blk, _ := pem.Decode(certPEM)
	if blk == nil {
		t.Fatal("failed to decode cert PEM")
	}
	cert, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cert.PublicKey.(*ecdsa.PublicKey); !ok {
		t.Fatalf("expected ECDSA public key, got %T", cert.PublicKey)
	}
	hasDNS := false
	for _, d := range cert.DNSNames {
		if d == "panel.example.com" {
			hasDNS = true
		}
	}
	if !hasDNS {
		t.Fatalf("DNS SAN missing panel.example.com: %v", cert.DNSNames)
	}
	hasIP := false
	for _, ip := range cert.IPAddresses {
		if ip.String() == "203.0.113.10" {
			hasIP = true
		}
	}
	if !hasIP {
		t.Fatalf("IP SAN missing 203.0.113.10: %v", cert.IPAddresses)
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(keyPath)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("self-signed key perm=%o, want 0600", st.Mode().Perm())
		}
	}
}

func TestSubcommandsSetupPasswdURLTokenResetTLSRegen(t *testing.T) {
	saveCLIEnv(t)
	dir := t.TempDir()
	strongPw := "Str0ng!Setup#2026"

	// 1. 拒绝明文 --password 参数与弱密码
	if handled, code, _ := runSubcmdWithIO(t, "", "setup", "--datadir", dir, "--password", strongPw); !handled || code == 0 {
		t.Fatalf("setup --password should fail cleanly: handled=%v code=%d", handled, code)
	}
	if handled, code, _ := runSubcmdWithIO(t, "short123\n", "setup", "--datadir", dir, "--accept-tos", "--password-stdin", "--mode", "local"); !handled || code == 0 {
		t.Fatalf("setup weak password should fail: handled=%v code=%d", handled, code)
	}

	// 2. 公网 setup 自动生成 P-256 自签证书、写 0600 config.json 与 local.token，且访问地址包含非标端口 :8443
	handled, code, out := runSubcmdWithIO(t, strongPw+"\n",
		"setup", "--datadir", dir, "--accept-tos", "--password-stdin",
		"--mode", "public", "--host", "203.0.113.5", "--port", "8443",
	)
	if !handled || code != 0 {
		t.Fatalf("setup public failed: handled=%v code=%d out=%s", handled, code, out)
	}
	if !strings.Contains(out, "SHA-256") {
		t.Fatalf("setup output missing SHA-256 fingerprint: %s", out)
	}
	if !strings.Contains(out, "访问地址：https://203.0.113.5:8443") {
		t.Fatalf("setup output missing non-standard port in access URL: %s", out)
	}

	app.SetDataDir(dir)
	_ = app.Init()
	cfg := app.GetConfig()
	if cfg.ListenMode != app.ListenModePublic || cfg.TLSCertFile == "" || cfg.TLSKeyFile == "" {
		t.Fatalf("unexpected setup config: %+v", cfg)
	}
	hasHost8443 := false
	for _, h := range cfg.AllowedHosts {
		if h == "203.0.113.5:8443" {
			hasHost8443 = true
		}
	}
	if !hasHost8443 {
		t.Fatalf("expected 203.0.113.5:8443 in AllowedHosts: %v", cfg.AllowedHosts)
	}

	// 3. url 读取持久化令牌并支持 listen.json 回环分口输出
	handled, code, urlOut := runSubcmdWithIO(t, "", "url", "--datadir", dir)
	if !handled || code != 0 || !strings.HasPrefix(strings.TrimSpace(urlOut), "https://127.0.0.1:27333/next/#token=") {
		t.Fatalf("url failed: handled=%v code=%d out=%q", handled, code, urlOut)
	}

	// 写入模拟运行中 listen.json 带回环分口，检查 url 切换输出到 http://127.0.0.1:27334
	writeListenRuntime(8443, 27334, true)
	handled, code, splitOut := runSubcmdWithIO(t, "", "url", "--datadir", dir)
	if !handled || code != 0 || !strings.HasPrefix(strings.TrimSpace(splitOut), "http://127.0.0.1:27334/next/#token=") {
		t.Fatalf("url with localPort failed: handled=%v code=%d out=%q", handled, code, splitOut)
	}
	removeListenRuntime()

	// 4. token-reset 重置令牌
	oldTok, err := web.ReadLocalTokenForCLI(dir)
	if err != nil {
		t.Fatal(err)
	}
	handled, code, _ = runSubcmdWithIO(t, "", "token-reset", "--datadir", dir)
	if !handled || code != 0 {
		t.Fatalf("token-reset failed: handled=%v code=%d", handled, code)
	}
	newTok, err := web.ReadLocalTokenForCLI(dir)
	if err != nil || newTok == oldTok || len(newTok) != 64 {
		t.Fatalf("token did not reset cleanly: old=%q new=%q err=%v", oldTok, newTok, err)
	}

	// 5. tls-regen 重新签发证书
	handled, code, regenOut := runSubcmdWithIO(t, "", "tls-regen", "--datadir", dir, "--host", "example.org", "--port", "8443")
	if !handled || code != 0 || !strings.Contains(regenOut, "SHA-256") {
		t.Fatalf("tls-regen failed: handled=%v code=%d out=%s", handled, code, regenOut)
	}

	// 6. passwd 更新密码并清空 sessions.json
	sessFile := filepath.Join(dir, "data", "sessions.json")
	_ = os.WriteFile(sessFile, []byte(`{"version":1,"sessions":[{"id":"abc"}]}`), 0o600)
	nextPw := "An0ther!Str0ngPass"
	handled, code, _ = runSubcmdWithIO(t, nextPw+"\n", "passwd", "--datadir", dir, "--password-stdin")
	if !handled || code != 0 {
		t.Fatalf("passwd failed: handled=%v code=%d", handled, code)
	}
	sessBytes, _ := os.ReadFile(sessFile)
	if strings.Contains(string(sessBytes), "abc") {
		t.Fatalf("passwd must clear existing sessions.json, got %s", string(sessBytes))
	}
}

func TestSubcommandSetupDefaultPortAuthUnbanFlagsAndConfig(t *testing.T) {
	saveCLIEnv(t)
	dir := t.TempDir()
	strongPw := "Str0ng!Setup#2026"

	// 1. 默认端口 27333（非 443）setup --mode public --host 203.0.113.5 打印的访问地址必须带 :27333
	handled, code, out := runSubcmdWithIO(t, strongPw+"\n",
		"setup", "--datadir", dir, "--accept-tos", "--password-stdin",
		"--mode", "public", "--host", "203.0.113.5",
	)
	if !handled || code != 0 {
		t.Fatalf("setup default port failed: handled=%v code=%d out=%s", handled, code, out)
	}
	if !strings.Contains(out, "访问地址：https://203.0.113.5:27333\n") {
		t.Fatalf("setup default port output missing :27333: %s", out)
	}

	// 2. 443 端口不赘写 :443
	dir443 := t.TempDir()
	handled, code, out443 := runSubcmdWithIO(t, strongPw+"\n",
		"setup", "--datadir", dir443, "--accept-tos", "--password-stdin",
		"--mode", "public", "--host", "203.0.113.5", "--port", "443",
	)
	if !handled || code != 0 {
		t.Fatalf("setup port 443 failed: handled=%v code=%d out=%s", handled, code, out443)
	}
	if !strings.Contains(out443, "访问地址：https://203.0.113.5\n") {
		t.Fatalf("setup port 443 output unexpected: %s", out443)
	}

	// 3. auth-unban 位置参数后传 --datadir 必须生效，多余位置参数必须报错
	handled, code, unbanOut := runSubcmdWithIO(t, "", "auth-unban", "all", "--datadir", dir)
	if !handled || code != 0 || !strings.Contains(unbanOut, "target=all") {
		t.Fatalf("auth-unban positional before --datadir failed: handled=%v code=%d out=%s", handled, code, unbanOut)
	}
	if handled, code, _ := runSubcmdWithIO(t, "", "auth-unban", "all", "extra-arg", "--datadir", dir); !handled || code == 0 {
		t.Fatalf("auth-unban with extra positional arg should fail: handled=%v code=%d", handled, code)
	}

	// 4. tls-regen 无参离线执行必须保留既有 AllowedHosts，追加重复主机时去重
	handled, code, _ = runSubcmdWithIO(t, "", "tls-regen", "--datadir", dir)
	if !handled || code != 0 {
		t.Fatalf("tls-regen without --host failed: handled=%v code=%d", handled, code)
	}
	app.SetDataDir(dir)
	_ = app.Init()
	cfg := app.GetConfig()
	if len(cfg.AllowedHosts) == 0 {
		t.Fatal("tls-regen without --host cleared AllowedHosts")
	}
	certPEM, err := os.ReadFile(cfg.TLSCertFile)
	if err != nil {
		t.Fatal(err)
	}
	blk, _ := pem.Decode(certPEM)
	cert, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	found203 := false
	for _, ip := range cert.IPAddresses {
		if ip.String() == "203.0.113.5" {
			found203 = true
		}
	}
	if !found203 {
		t.Fatalf("tls-regen without --host dropped 203.0.113.5 from SANs: %v", cert.IPAddresses)
	}

	// 5. minedeck config 修改 --allow-local-ai-url、--servers-dir、--backups-dir
	customSrv := filepath.Join(dir, "srv-disk2")
	customBak := filepath.Join(dir, "bak-disk2")
	handled, code, cfgOut := runSubcmdWithIO(t, "",
		"config", "--datadir", dir,
		"--allow-local-ai-url=true",
		"--servers-dir", customSrv,
		"--backups-dir", customBak,
	)
	if !handled || code != 0 {
		t.Fatalf("config subcommand failed: handled=%v code=%d out=%s", handled, code, cfgOut)
	}
	app.SetDataDir(dir)
	_ = app.Init()
	cfg = app.GetConfig()
	if !cfg.AllowLocalAIURL || cfg.ServersDir != filepath.Clean(customSrv) || cfg.BackupsDir != filepath.Clean(customBak) {
		t.Fatalf("config subcommand did not persist expected fields: %+v", cfg)
	}
	// 仅改 --allow-local-ai-url=false 不得覆盖已设置的 serversDir/backupsDir
	handled, code, _ = runSubcmdWithIO(t, "", "config", "--allow-local-ai-url=false", "--datadir", dir)
	if !handled || code != 0 {
		t.Fatalf("config toggle allow-local-ai-url=false failed: handled=%v code=%d", handled, code)
	}
	app.SetDataDir(dir)
	_ = app.Init()
	cfg = app.GetConfig()
	if cfg.AllowLocalAIURL || cfg.ServersDir != filepath.Clean(customSrv) || cfg.BackupsDir != filepath.Clean(customBak) {
		t.Fatalf("config partial update clobbered unrelated fields: %+v", cfg)
	}
	// 拦截 --allow-local-ai-url false 这类带空格误用位置参数
	if handled, code, _ := runSubcmdWithIO(t, "", "config", "--datadir", dir, "--allow-local-ai-url", "false"); !handled || code == 0 {
		t.Fatalf("config space-separated bool arg must error: handled=%v code=%d", handled, code)
	}
	// 拦截无参 config
	if handled, code, _ := runSubcmdWithIO(t, "", "config", "--datadir", dir); !handled || code == 0 {
		t.Fatalf("config with no options must error: handled=%v code=%d", handled, code)
	}
}

func TestShouldFailOnPortBusyAndMCPPortArgs(t *testing.T) {
	if !shouldFailOnPortBusy("linux", false) {
		t.Fatal("linux must fail when port is busy even without explicit -port")
	}
	if !shouldFailOnPortBusy("linux", true) {
		t.Fatal("linux with explicit -port must fail when port is busy")
	}
	if shouldFailOnPortBusy("windows", false) {
		t.Fatal("windows without explicit -port should keep auto random port fallback")
	}
	if shouldFailOnPortBusy("darwin", false) {
		t.Fatal("darwin without explicit -port should keep auto random port fallback")
	}
	if !shouldFailOnPortBusy("windows", true) || !shouldFailOnPortBusy("darwin", true) {
		t.Fatal("windows/darwin with explicit -port must fail when port is busy")
	}

	serve, wanted := mcpPortArgs(27335, 27333, 0)
	if serve != 27335 || wanted != 27333 {
		t.Fatalf("mcpPortArgs desktop fallback = (%d,%d), want (27335,27333)", serve, wanted)
	}
	serve, wanted = mcpPortArgs(27333, 27333, 27334)
	if serve != 27334 || wanted != 27334 {
		t.Fatalf("mcpPortArgs loopback admin port = (%d,%d), want (27334,27334)", serve, wanted)
	}
}

func TestResolveMainBindHost(t *testing.T) {
	if got := resolveMainBindHost(app.ListenModeLocal, true, false, nil); got != "127.0.0.1" {
		t.Fatalf("local mode bindHost = %q, want 127.0.0.1", got)
	}
	if got := resolveMainBindHost(app.ListenModeLAN, false, false, nil); got != "127.0.0.1" {
		t.Fatalf("without password bindHost = %q, want 127.0.0.1", got)
	}
	if got := resolveMainBindHost(app.ListenModeLAN, true, false, nil); got != "0.0.0.0" {
		t.Fatalf("lan mode bindHost = %q, want 0.0.0.0", got)
	}
	if got := resolveMainBindHost(app.ListenModePublic, true, false, []string{"127.0.0.1", "::1"}); got != "127.0.0.1" {
		t.Fatalf("public mode with only loopback trustedProxies and no TLS must bind 127.0.0.1, got %q", got)
	}
	if got := resolveMainBindHost(app.ListenModePublic, true, false, []string{"127.0.0.1", "10.0.0.5"}); got != "0.0.0.0" {
		t.Fatalf("public mode with non-loopback proxy must bind 0.0.0.0, got %q", got)
	}
	if got := resolveMainBindHost(app.ListenModePublic, true, true, []string{"127.0.0.1"}); got != "0.0.0.0" {
		t.Fatalf("public mode with TLS enabled must bind 0.0.0.0, got %q", got)
	}
}

func TestTrustedProxiesRejectZeroInCLI(t *testing.T) {
	saveCLIEnv(t)
	dir := t.TempDir()
	pw := "Str0ng!Proxy#2026"

	for _, cidr := range []string{"0.0.0.0/0", "::/0", "::ffff:0.0.0.0/96"} {
		if err := web.ValidateTrustedProxies([]string{cidr}); err == nil || !strings.Contains(err.Error(), "全网段") {
			t.Fatalf("ValidateTrustedProxies(%q) = %v, want 全网段 error", cidr, err)
		}
		handled, code, _ := runSubcmdWithIO(t, pw+"\n",
			"setup", "--datadir", dir, "--accept-tos", "--password-stdin",
			"--mode", "public", "--host", "mc.example.com", "--trusted-proxies", cidr,
		)
		if !handled || code == 0 {
			t.Fatalf("setup with trusted-proxies=%q unexpectedly succeeded", cidr)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "data", "config.json")); !os.IsNotExist(statErr) {
			t.Fatalf("failed setup with %q must not write config.json", cidr)
		}
	}

	// 初始化一个合法配置后，再用 config --trusted-proxies 0.0.0.0/0 / ::/0 验证也会拒绝且不覆盖原配置
	handled, code, out := runSubcmdWithIO(t, pw+"\n",
		"setup", "--datadir", dir, "--accept-tos", "--password-stdin",
		"--mode", "public", "--host", "mc.example.com", "--trusted-proxies", "127.0.0.1",
	)
	if !handled || code != 0 {
		t.Fatalf("valid setup failed: code=%d out=%s", code, out)
	}
	for _, cidr := range []string{"0.0.0.0/0", "::/0"} {
		handled, code, _ = runSubcmdWithIO(t, "", "config", "--datadir", dir, "--trusted-proxies", cidr)
		if !handled || code == 0 {
			t.Fatalf("config --trusted-proxies %q must fail", cidr)
		}
		err := runConfigCmd(dir, []string{"--datadir", dir, "--trusted-proxies", cidr})
		if err == nil || !strings.Contains(err.Error(), "全网段") {
			t.Fatalf("runConfigCmd error = %v, want clear Chinese rejection mentioning 全网段", err)
		}
	}
	app.SetDataDir(dir)
	_ = app.Init()
	cfg := app.GetConfig()
	if len(cfg.TrustedProxies) != 1 || cfg.TrustedProxies[0] != "127.0.0.1" {
		t.Fatalf("rejected config update modified TrustedProxies: %v", cfg.TrustedProxies)
	}
}

func TestSetupShowTOSAndTOSSubcommand(t *testing.T) {
	saveCLIEnv(t)
	handled1, code1, showOut := runSubcmdWithIO(t, "", "setup", "--show-tos")
	if !handled1 || code1 != 0 {
		t.Fatalf("setup --show-tos failed: handled=%v code=%d out=%s", handled1, code1, showOut)
	}
	handled2, code2, tosOut := runSubcmdWithIO(t, "", "tos")
	if !handled2 || code2 != 0 {
		t.Fatalf("tos subcommand failed: handled=%v code=%d out=%s", handled2, code2, tosOut)
	}
	if showOut != tosOut {
		t.Fatalf("setup --show-tos output differs from tos subcommand")
	}
	for _, want := range []string{
		"《MineDeck 用户服务协议与免责声明》（第 2 版）",
		"GNU AGPL-3.0",
		"NOT AN OFFICIAL MINECRAFT PRODUCT",
		"随迹（杭州）信息技术有限公司",
		"https://minedeck.cn",
	} {
		if !strings.Contains(tosOut, want) {
			t.Fatalf("full ToS missing %q:\n%s", want, tosOut)
		}
	}

	dir := t.TempDir()
	handled3, code3, promptOut := runSubcmdWithIO(t, "n\n", "setup", "--datadir", dir)
	if !handled3 || code3 == 0 {
		t.Fatalf("declined interactive setup must exit non-zero: handled=%v code=%d", handled3, code3)
	}
	if strings.Contains(promptOut, "服务器运行沙箱范围") {
		t.Fatalf("setup prompt still contains removed fabricated wording: %s", promptOut)
	}
	for _, want := range []string{"minedeck tos", "minedeck setup --show-tos", "https://minedeck.cn"} {
		if !strings.Contains(promptOut, want) {
			t.Fatalf("setup prompt missing %q: %s", want, promptOut)
		}
	}
}

func TestConfigAllowLocalWebhookURL(t *testing.T) {
	saveCLIEnv(t)
	dir := t.TempDir()
	handled, code, out := runSubcmdWithIO(t, "Str0ng!Webhook#2026\n",
		"setup", "--datadir", dir, "--accept-tos", "--password-stdin", "--mode", "local")
	if !handled || code != 0 {
		t.Fatalf("setup failed: code=%d out=%s", code, out)
	}
	customSrv := filepath.Join(dir, "srv-wh")
	handled, code, out = runSubcmdWithIO(t, "", "config", "--datadir", dir, "--servers-dir", customSrv, "--allow-local-webhook-url=true")
	if !handled || code != 0 {
		t.Fatalf("config --allow-local-webhook-url=true failed: code=%d out=%s", code, out)
	}
	app.SetDataDir(dir)
	_ = app.Init()
	cfg := app.GetConfig()
	if !cfg.AllowLocalWebhookURL || !app.AllowLocalWebhookURL() || cfg.ServersDir != filepath.Clean(customSrv) {
		t.Fatalf("unexpected config after enabling webhook local url: %+v active=%v", cfg, app.AllowLocalWebhookURL())
	}

	handled, code, _ = runSubcmdWithIO(t, "", "config", "--datadir", dir, "--allow-local-webhook-url=false")
	if !handled || code != 0 {
		t.Fatalf("config --allow-local-webhook-url=false failed: code=%d", code)
	}
	app.SetDataDir(dir)
	_ = app.Init()
	cfg = app.GetConfig()
	if cfg.AllowLocalWebhookURL || app.AllowLocalWebhookURL() || cfg.ServersDir != filepath.Clean(customSrv) {
		t.Fatalf("config --allow-local-webhook-url=false failed or clobbered serversDir: %+v active=%v", cfg, app.AllowLocalWebhookURL())
	}
}
