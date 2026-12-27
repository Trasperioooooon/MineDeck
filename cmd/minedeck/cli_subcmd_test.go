package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/mcp"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/tunnel"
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

func runSubcmdWithAllIO(t *testing.T, stdinText string, args ...string) (handled bool, code int, stdout, stderr string) {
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
	rErr, wErr, err := os.Pipe()
	if err != nil {
		_ = rIn.Close()
		_ = rOut.Close()
		_ = wOut.Close()
		t.Fatal(err)
	}

	oldIn, oldOut, oldErr := os.Stdin, os.Stdout, os.Stderr
	os.Stdin, os.Stdout, os.Stderr = rIn, wOut, wErr
	defer func() {
		os.Stdin, os.Stdout, os.Stderr = oldIn, oldOut, oldErr
		_ = rIn.Close()
		_ = rOut.Close()
		_ = rErr.Close()
	}()

	var outBuf, errBuf bytes.Buffer
	outDone := make(chan struct{})
	errDone := make(chan struct{})
	go func() {
		_, _ = io.Copy(&outBuf, rOut)
		close(outDone)
	}()
	go func() {
		_, _ = io.Copy(&errBuf, rErr)
		close(errDone)
	}()

	handled, code = maybeRunSubcommand(args)
	_ = wOut.Close()
	_ = wErr.Close()
	<-outDone
	<-errDone
	return handled, code, outBuf.String(), errBuf.String()
}

func runSubcmdWithIO(t *testing.T, stdinText string, args ...string) (handled bool, code int, stdout string) {
	t.Helper()
	handled, code, stdout, _ = runSubcmdWithAllIO(t, stdinText, args...)
	return handled, code, stdout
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
	listenFile := filepath.Join(dir, "data", listenRuntimeFilename)
	if err := os.WriteFile(listenFile, []byte(`{"pid":1,"port":8443,"localPort":27334,"https":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	handled, code, splitOut := runSubcmdWithIO(t, "", "url", "--datadir", dir)
	if !handled || code != 0 || !strings.HasPrefix(strings.TrimSpace(splitOut), "http://127.0.0.1:27334/next/#token=") {
		t.Fatalf("url with localPort failed: handled=%v code=%d out=%q", handled, code, splitOut)
	}
	_ = os.Remove(listenFile)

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

	// 6. passwd 更新密码并清空 sessions.json（只有 Linux 无界面版读写这个文件，别的平台离线命令不碰它，
	// 见 TestPR43R3Fix_NonLinuxOfflineLeavesSessionsFileAlone；这里按 Linux 无界面版跑）
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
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

	// 7. 必须修 #10：离线 setup 更换密码同样须清掉既有 sessions.json，并在服务加载后使旧会话失效
	_ = os.WriteFile(sessFile, []byte(`{"version":1,"passwordHashDigest":"olddigest","sessions":[{"id":"stale-setup-sess"}]}`), 0o600)
	setupNextPw := "SetupN3w!Pass#2026"
	if handled, code, out := runSubcmdWithIO(t, setupNextPw+"\n", "setup", "--datadir", dir, "--accept-tos", "--password-stdin", "--mode", "lan"); !handled || code != 0 {
		t.Fatalf("offline setup reset failed: handled=%v code=%d out=%s", handled, code, out)
	}
	afterSetupSess, _ := os.ReadFile(sessFile)
	if strings.Contains(string(afterSetupSess), "stale-setup-sess") {
		t.Fatalf("offline setup must clear existing sessions.json, got %s", string(afterSetupSess))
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

	badArgs := []string{
		"0.0.0.0/0",
		"::/0",
		"::ffff:0.0.0.0/0",
		"::ffff:0.0.0.0/1",
		"::ffff:0.0.0.0/16",
		"::ffff:0.0.0.0/64",
		"::ffff:0.0.0.0/95",
		"::ffff:0.0.0.0/96",
		"127.0.0.1,0.0.0.0/0",
		"127.0.0.1,::/0",
	}

	for _, cidr := range badArgs {
		if err := web.ValidateTrustedProxies(splitCommaList(cidr)); err == nil || !strings.Contains(err.Error(), "全网段") {
			t.Fatalf("ValidateTrustedProxies(%q) = %v, want 全网段 error", cidr, err)
		}
		handled, code, _ := runSubcmdWithIO(t, pw+"\n",
			"setup", "--datadir", dir, "--accept-tos", "--password-stdin",
			"--mode", "public", "--host", "mc.example.com", "--trusted-proxies", cidr,
		)
		if !handled || code == 0 {
			t.Fatalf("setup with trusted-proxies=%q unexpectedly succeeded", cidr)
		}
		if _, statErr := os.Stat(filepath.Join(dir, "config.json")); !os.IsNotExist(statErr) {
			t.Fatalf("failed setup with %q must not write config.json", cidr)
		}
	}

	// 初始化一个合法配置后，验证 config 拒绝各类全网段/IPv4-mapped <= /96 及混合列表且不覆盖原配置
	handled, code, out := runSubcmdWithIO(t, pw+"\n",
		"setup", "--datadir", dir, "--accept-tos", "--password-stdin",
		"--mode", "public", "--host", "mc.example.com", "--trusted-proxies", "127.0.0.1",
	)
	if !handled || code != 0 {
		t.Fatalf("valid setup failed: code=%d out=%s", code, out)
	}
	for _, cidr := range badArgs {
		handled, code, _ = runSubcmdWithIO(t, "", "config", "--datadir", dir, "--trusted-proxies", cidr)
		if !handled || code == 0 {
			t.Fatalf("config --trusted-proxies %q must fail", cidr)
		}
		err := runConfigCmd(dir, []string{"--datadir", dir, "--trusted-proxies", cidr})
		if err == nil || !strings.Contains(err.Error(), "全网段") {
			t.Fatalf("runConfigCmd(%q) error = %v, want clear Chinese rejection mentioning 全网段", cidr, err)
		}
	}
	app.SetDataDir(dir)
	_ = app.Init()
	cfg := app.GetConfig()
	if len(cfg.TrustedProxies) != 1 || cfg.TrustedProxies[0] != "127.0.0.1" {
		t.Fatalf("rejected config update modified TrustedProxies: %v", cfg.TrustedProxies)
	}

	// 合法的 IPv4-mapped 窄前缀（::ffff:127.0.0.1/128）应正常通过并归一化为 127.0.0.1/32
	if err := runConfigCmd(dir, []string{"--datadir", dir, "--trusted-proxies", "::ffff:127.0.0.1/128"}); err != nil {
		t.Fatalf("valid IPv4-mapped narrow prefix must be accepted, got %v", err)
	}
	prefixes, err := app.ParseAndValidateTrustedProxies([]string{"::ffff:127.0.0.1/128"})
	if err != nil || len(prefixes) != 1 || !prefixes[0].IsValid() || prefixes[0].String() != "127.0.0.1/32" {
		t.Fatalf("expected ::ffff:127.0.0.1/128 -> 127.0.0.1/32, got %v err=%v", prefixes, err)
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

func TestConfigAllowRemoteJavaAgent(t *testing.T) {
	saveCLIEnv(t)
	dir := t.TempDir()
	handled, code, out := runSubcmdWithIO(t, "Str0ng!Agent#2026\n",
		"setup", "--datadir", dir, "--accept-tos", "--password-stdin", "--mode", "local")
	if !handled || code != 0 {
		t.Fatalf("setup failed: code=%d out=%s", code, out)
	}
	customSrv := filepath.Join(dir, "srv-agent")
	handled, code, out = runSubcmdWithIO(t, "", "config", "--datadir", dir, "--servers-dir", customSrv, "--allow-remote-javaagent=true")
	if !handled || code != 0 {
		t.Fatalf("config --allow-remote-javaagent=true failed: code=%d out=%s", code, out)
	}
	app.SetDataDir(dir)
	_ = app.Init()
	cfg := app.GetConfig()
	if !cfg.AllowRemoteJavaAgent || cfg.ServersDir != filepath.Clean(customSrv) {
		t.Fatalf("unexpected config after enabling allowRemoteJavaAgent: %+v", cfg)
	}

	handled, code, out = runSubcmdWithIO(t, "", "config", "--datadir", dir, "--allow-remote-javaagent=false")
	if !handled || code != 0 {
		t.Fatalf("config --allow-remote-javaagent=false failed: code=%d out=%s", code, out)
	}
	app.SetDataDir(dir)
	_ = app.Init()
	cfg = app.GetConfig()
	if cfg.AllowRemoteJavaAgent || cfg.ServersDir != filepath.Clean(customSrv) {
		t.Fatalf("config --allow-remote-javaagent=false failed or clobbered serversDir: %+v", cfg)
	}
}

// TestUnixRootRefusesNonRootDataDirBeforeLockOrWrite 跨平台验证以 root 操作非 root 属主数据目录时：
// 1. setup、passwd、config、tls-regen、token-reset、auth-unban 与 runSingleWriter 均在触碰 .minedeck.lock 或写任何文件前立即拒绝并提示 sudo -u 降权命令；
// 2. 只读子命令 minedeck url 在离线分支直接只读解析 config.json，不在非 root 数据目录内新建任何子目录或修改 config.json。
func TestUnixRootRefusesNonRootDataDirBeforeLockOrWrite(t *testing.T) {
	saveCLIEnv(t)
	dir := t.TempDir()

	origEUid := cliEUidFn
	origStat := cliStatOwnerFn
	origLookup := cliLookupUserFn
	t.Cleanup(func() {
		cliEUidFn = origEUid
		cliStatOwnerFn = origStat
		cliLookupUserFn = origLookup
	})

	cliEUidFn = func() int { return 0 }
	cliStatOwnerFn = func(d string) (int, bool, error) {
		return 1000, true, nil
	}
	cliLookupUserFn = func(uid int) string {
		if uid == 1000 {
			return "minedeck"
		}
		return ""
	}

	err := ensureDataDirOwnerForRoot(dir, "setup")
	if err == nil || !strings.Contains(err.Error(), "sudo -u minedeck minedeck setup --datadir ") {
		t.Fatalf("expected sudo -u minedeck guidance, got %v", err)
	}

	if err := runSingleWriter(dir, func() error { return nil }, func() error { return nil }); err == nil || !strings.Contains(err.Error(), "sudo -u minedeck minedeck write --datadir ") {
		t.Fatalf("runSingleWriter must refuse root targeting non-root datadir before locking, got %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("runSingleWriter left files inside datadir despite owner protection: entries=%v err=%v", entries, err)
	}

	cases := []struct {
		name  string
		stdin string
		args  []string
	}{
		{
			name:  "setup",
			stdin: "Str0ng!Owner#2026\n",
			args:  []string{"setup", "--datadir", dir, "--accept-tos", "--password-stdin", "--mode", "lan", "--https"},
		},
		{
			name:  "passwd",
			stdin: "Str0ng!Owner#2026\n",
			args:  []string{"passwd", "--datadir", dir, "--password-stdin"},
		},
		{
			name: "config",
			args: []string{"config", "--datadir", dir, "--allow-local-webhook-url=true"},
		},
		{
			name: "tls-regen",
			args: []string{"tls-regen", "--datadir", dir, "--lan"},
		},
		{
			name: "token-reset",
			args: []string{"token-reset", "--datadir", dir},
		},
		{
			name: "auth-unban",
			args: []string{"auth-unban", "--datadir", dir, "all"},
		},
	}

	for _, tc := range cases {
		handled, code, out, errOut := runSubcmdWithAllIO(t, tc.stdin, tc.args...)
		if !handled || code == 0 {
			t.Fatalf("%s must fail when root targets non-root owned datadir: handled=%v code=%d out=%s err=%s", tc.name, handled, code, out, errOut)
		}
		wantHint := "sudo -u minedeck minedeck " + tc.name + " --datadir "
		if !strings.Contains(errOut, wantHint) {
			t.Fatalf("%s error must cite owner-protection guidance %q, got stderr=%q", tc.name, wantHint, errOut)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatalf("%s created/modified files inside datadir despite owner protection: %v", tc.name, entries)
		}
	}

	// 只读子命令 minedeck url 离线分支（含触发 app.Init() 建目录与 cfApiKey 迁移的字段）必须严格零写盘
	urlDir := t.TempDir()
	dataSub := filepath.Join(urlDir, "data")
	if err := os.MkdirAll(dataSub, 0o700); err != nil {
		t.Fatal(err)
	}
	tok := strings.Repeat("a", 64)
	if err := os.WriteFile(filepath.Join(dataSub, "local.token"), []byte(tok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgRaw := `{"source":"auto","tosAccepted":true,"cfApiKey":"legacy-cf-key","tlsCertFile":"cert.pem","tlsKeyFile":"key.pem"}`
	cfgPath := filepath.Join(urlDir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(cfgRaw), 0o600); err != nil {
		t.Fatal(err)
	}

	handled, code, urlOut, urlErr := runSubcmdWithAllIO(t, "", "url", "--datadir", urlDir)
	if !handled || code != 0 {
		t.Fatalf("offline url failed: handled=%v code=%d out=%q err=%q", handled, code, urlOut, urlErr)
	}
	wantURL := "https://127.0.0.1:27333/next/#token=" + tok
	if strings.TrimSpace(urlOut) != wantURL {
		t.Fatalf("offline url output = %q, want %q", strings.TrimSpace(urlOut), wantURL)
	}
	rootEntries, err := os.ReadDir(urlDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(rootEntries) != 2 {
		names := make([]string, 0, len(rootEntries))
		for _, e := range rootEntries {
			names = append(names, e.Name())
		}
		t.Fatalf("offline url must not create subdirectories or files in datadir, got entries: %v", names)
	}
	dataEntries, err := os.ReadDir(dataSub)
	if err != nil {
		t.Fatal(err)
	}
	if len(dataEntries) != 1 || dataEntries[0].Name() != "local.token" {
		t.Fatalf("offline url modified data/ directory: %v", dataEntries)
	}
	if afterCfg, err := os.ReadFile(cfgPath); err != nil || string(afterCfg) != cfgRaw {
		t.Fatalf("offline url modified config.json: got=%q err=%v", string(afterCfg), err)
	}

	// 离线 config.json 配置了回环反代与自定义 localPort 时，只读解析同样应推导出 http://127.0.0.1:<localPort> 且零写盘
	cfgProxyRaw := `{"source":"auto","tosAccepted":true,"trustedProxies":["127.0.0.1"],"localPort":27444,"tlsCertFile":"cert.pem","tlsKeyFile":"key.pem"}`
	if err := os.WriteFile(cfgPath, []byte(cfgProxyRaw), 0o600); err != nil {
		t.Fatal(err)
	}
	handled, code, proxyURLOut, proxyURLErr := runSubcmdWithAllIO(t, "", "url", "--datadir", urlDir)
	if !handled || code != 0 {
		t.Fatalf("offline url (loopback proxy) failed: handled=%v code=%d out=%q err=%q", handled, code, proxyURLOut, proxyURLErr)
	}
	wantProxyURL := "http://127.0.0.1:27444/next/#token=" + tok
	if strings.TrimSpace(proxyURLOut) != wantProxyURL {
		t.Fatalf("offline url (loopback proxy) output = %q, want %q", strings.TrimSpace(proxyURLOut), wantProxyURL)
	}
	if rootEntries2, err := os.ReadDir(urlDir); err != nil || len(rootEntries2) != 2 {
		t.Fatalf("offline url (loopback proxy) created unexpected entries: %v err=%v", rootEntries2, err)
	}

	// 验证 user.LookupId 解析不到用户名时自动退回 #UID 提示
	cliLookupUserFn = func(uid int) string { return "" }
	err = ensureDataDirOwnerForRoot(dir, "config")
	if err == nil || !strings.Contains(err.Error(), "sudo -u #1000 minedeck config") {
		t.Fatalf("expected #1000 fallback guidance, got %v", err)
	}
}

func TestWriteListenRuntimeNonLinuxCreatesNothingAndConfigAndTLSGuards(t *testing.T) {
	saveCLIEnv(t)

	// 1. 必须修 #8：非 Linux 调 writeListenRuntime 不得在空目录创建任何文件或文件夹
	if runtime.GOOS != "linux" {
		emptyDir := t.TempDir()
		app.SetDataDir(emptyDir)
		writeListenRuntime(27333, 27334, true)
		ents, err := os.ReadDir(emptyDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(ents) != 0 {
			t.Fatalf("non-Linux writeListenRuntime must not create any files/dirs in %q, got %d entries", emptyDir, len(ents))
		}
		removeListenRuntime()
	}

	dir := t.TempDir()
	strongPw := "Str0ng!Cli#2026Valid"

	// 2. 建议改 #8：public 模式无内置 TLS 且无反代+hosts 时离线与运行态均直接报错拒绝
	if handled, code, _ := runSubcmdWithIO(t, "", "config", "--datadir", dir, "--listen-mode", "public"); !handled || code == 0 {
		t.Fatalf("offline config --listen-mode public without TLS or proxy+hosts should fail, got handled=%v code=%d", handled, code)
	}

	// 3. 建议改 #8：--allowed-hosts 与 --add-allowed-host 拒绝带协议/路径/空白/非法端口的条目
	for _, badArgs := range [][]string{
		{"config", "--datadir", dir, "--allowed-hosts", "https://example.com/"},
		{"config", "--datadir", dir, "--allowed-hosts", "example.com/path"},
		{"config", "--datadir", dir, "--add-allowed-host", "example.com?q=1"},
		{"config", "--datadir", dir, "--add-allowed-host", "example.com#frag"},
		{"config", "--datadir", dir, "--add-allowed-host", "bad host"},
		{"config", "--datadir", dir, "--add-allowed-host", "example.com:notaport"},
	} {
		handled, code, out := runSubcmdWithIO(t, "", badArgs...)
		if !handled || code == 0 {
			t.Fatalf("expected validation error for %v, got handled=%v code=%d out=%s", badArgs, handled, code, out)
		}
	}

	// 4. 建议改 #1：--add-allowed-host 追加保留原有域名，--allowed-hosts 整份替换
	if handled, code, out := runSubcmdWithIO(t, "", "config", "--datadir", dir, "--allowed-hosts", "a.example.com"); !handled || code != 0 {
		t.Fatalf("config --allowed-hosts failed: handled=%v code=%d out=%s", handled, code, out)
	}
	if handled, code, out := runSubcmdWithIO(t, "", "config", "--datadir", dir, "--add-allowed-host", "b.example.com,c.example.com:8443"); !handled || code != 0 {
		t.Fatalf("config --add-allowed-host failed: handled=%v code=%d out=%s", handled, code, out)
	}
	app.SetDataDir(dir)
	if err := app.Init(); err != nil {
		t.Fatal(err)
	}
	app.SetStorageReady(true)
	cfg := app.GetConfig()
	gotMap := map[string]bool{}
	for _, h := range cfg.AllowedHosts {
		gotMap[h] = true
	}
	for _, want := range []string{"a.example.com", "b.example.com", "b.example.com:27333", "c.example.com:8443"} {
		if !gotMap[want] {
			t.Fatalf("--add-allowed-host missing %q, got %v", want, cfg.AllowedHosts)
		}
	}
	// --allowed-hosts 整份替换
	if handled, code, _ := runSubcmdWithIO(t, "", "config", "--datadir", dir, "--allowed-hosts", "only.example.com"); !handled || code != 0 {
		t.Fatal("config --allowed-hosts replace failed")
	}
	_ = app.Init()
	if got := app.GetConfig().AllowedHosts; len(got) != 1 || got[0] != "only.example.com" {
		t.Fatalf("expected --allowed-hosts to replace list cleanly, got %v", got)
	}

	// 5. tls-regen --force 保护：① 未启用内置 TLS 时拒绝开启；② 自定义证书时拒绝覆盖；传 --force 放行
	if handled, code, _ := runSubcmdWithIO(t, "", "tls-regen", "--datadir", dir, "--host", "lan.example.com"); !handled || code == 0 {
		t.Fatalf("tls-regen without --force when TLSCertFile is empty must fail")
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "custom"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	kder, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	customCert := filepath.Join(dir, "custom.crt")
	customKey := filepath.Join(dir, "custom.key")
	_ = os.WriteFile(customCert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	_ = os.WriteFile(customKey, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kder}), 0o600)
	_, _ = app.UpdateConfig(func(c *app.Config) error {
		c.TLSCertFile = customCert
		c.TLSKeyFile = customKey
		return nil
	})
	if handled, code, _ := runSubcmdWithIO(t, "", "tls-regen", "--datadir", dir); !handled || code == 0 {
		t.Fatalf("tls-regen without --force on custom cert must fail")
	}
	if handled, code, out := runSubcmdWithIO(t, "", "tls-regen", "--datadir", dir, "--force", "--host", "self.example.com"); !handled || code != 0 {
		t.Fatalf("tls-regen --force failed: handled=%v code=%d out=%s", handled, code, out)
	}
	_ = app.Init()
	if !web.IsSelfSignedTLS(app.GetConfig()) {
		t.Fatalf("tls-regen --force should switch to self-signed cert, got %+v", app.GetConfig())
	}

	// 6. 必须修 #3 + 建议改 #8 在线态：运行中守护进程调 setup / config 必须输出重启提示与 sudo systemctl restart minedeck，且 /_local/config 拒绝无条件切 public
	rtDir := t.TempDir()
	app.SetDataDir(rtDir)
	_ = app.Init()
	app.SetStorageReady(true)
	_ = app.EnsureDirs()
	_, _ = app.EnsureDataDir()
	tok, err := web.LoadOrCreateLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	aiSvc := catalog.NewAI()
	reg := catalog.New(catalog.Env{Mgr: mgr, Tun: tun, AI: aiSvc, Port: 27333, Token: tok})
	asst := catalog.NewAssistant(reg, aiSvc, tok)
	srvHandler := web.New(mgr, tun, reg, asst)

	oldProbe := probeSingleWriterFn
	oldCall := callLocalSocketFn
	t.Cleanup(func() {
		probeSingleWriterFn = oldProbe
		callLocalSocketFn = oldCall
	})
	probeSingleWriterFn = func(string) (func(), bool, error) { return nil, false, nil }
	callLocalSocketFn = func(_ string, apiPath string, payload any, out any) error {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		req := httptest.NewRequest(http.MethodPost, "http://localhost"+apiPath, bytes.NewReader(raw))
		req = req.WithContext(mcp.WithLocalSocket(req.Context()))
		req.RemoteAddr = "@"
		req.Host = "localhost"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Token", tok)
		rec := httptest.NewRecorder()
		srvHandler.ServeHTTP(rec, req)
		if rec.Code >= 400 {
			var errResp struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(rec.Body.Bytes(), &errResp)
			if errResp.Error == "" {
				errResp.Error = rec.Body.String()
			}
			return errors.New(errResp.Error)
		}
		if out != nil {
			return json.Unmarshal(rec.Body.Bytes(), out)
		}
		return nil
	}
	_ = os.WriteFile(filepath.Join(rtDir, "data", listenRuntimeFilename), []byte(`{"pid":1,"port":27333}`), 0o600)

	// 同为本机模式时，setup 会提交完整监听配置，但普通本机监听没有发生变化。
	app.RuntimeListenMode, app.RuntimeTLS, app.RuntimeLocalPort, app.RuntimeTrustLoopbackProx = app.ListenModeLocal, false, 0, false
	for _, tc := range []struct {
		mode string
		tls  bool
		port int
		want bool
	}{
		{app.ListenModeLocal, false, 0, false},
		{app.ListenModeLAN, false, 0, true},
		{app.ListenModeLocal, true, 0, true},
		{app.ListenModeLocal, false, app.DefaultLocalPort, true},
	} {
		app.RuntimeListenMode, app.RuntimeTLS, app.RuntimeLocalPort = tc.mode, tc.tls, tc.port
		handled, code, out, stderr := runSubcmdWithAllIO(t, strongPw+"\n", "setup", "--datadir", rtDir, "--accept-tos", "--password-stdin", "--mode", "local")
		if !handled || code != 0 || strings.Contains(out, "systemctl restart") != tc.want {
			t.Errorf("运行中的监听状态 %+v，得到 %v %d %s %s", tc, handled, code, out, stderr)
		}
	}
	app.RuntimeListenMode, app.RuntimeTLS, app.RuntimeLocalPort = app.ListenModeLocal, false, 0

	// 在线无 TLS/反代切 public 被 /_local/config 拒绝
	if handled, code, _ := runSubcmdWithIO(t, "", "config", "--datadir", rtDir, "--listen-mode", "public"); !handled || code == 0 {
		t.Fatalf("running daemon config --listen-mode public without TLS or proxy+hosts must fail")
	}

	handled, code, cfgRunOut := runSubcmdWithIO(t, "", "config", "--datadir", rtDir, "--listen-mode", "lan")
	if !handled || code != 0 {
		t.Fatalf("running config --listen-mode lan failed: handled=%v code=%d out=%s", handled, code, cfgRunOut)
	}
	if !strings.Contains(strings.ToLower(cfgRunOut), "restart") || !strings.Contains(cfgRunOut, "sudo systemctl restart minedeck") {
		t.Fatalf("running config must print restart hint with sudo systemctl restart minedeck, got:\n%s", cfgRunOut)
	}

	handled, code, setupRunOut := runSubcmdWithIO(t, strongPw+"\n", "setup", "--datadir", rtDir, "--accept-tos", "--password-stdin", "--mode", "lan")
	if !handled || code != 0 {
		t.Fatalf("running setup failed: handled=%v code=%d out=%s", handled, code, setupRunOut)
	}
	if !strings.Contains(strings.ToLower(setupRunOut), "restart") || !strings.Contains(setupRunOut, "sudo systemctl restart minedeck") {
		t.Fatalf("running setup must print restart hint with sudo systemctl restart minedeck, got:\n%s", setupRunOut)
	}

	handled, code, agentOnOut := runSubcmdWithIO(t, "", "config", "--datadir", rtDir, "--allow-remote-javaagent=true")
	if !handled || code != 0 || !app.GetConfig().AllowRemoteJavaAgent {
		t.Fatalf("running config --allow-remote-javaagent=true failed: handled=%v code=%d active=%v out=%s", handled, code, app.GetConfig().AllowRemoteJavaAgent, agentOnOut)
	}
	handled, code, agentOffOut := runSubcmdWithIO(t, "", "config", "--datadir", rtDir, "--allow-remote-javaagent=false")
	if !handled || code != 0 || app.GetConfig().AllowRemoteJavaAgent {
		t.Fatalf("running config --allow-remote-javaagent=false failed: handled=%v code=%d active=%v out=%s", handled, code, app.GetConfig().AllowRemoteJavaAgent, agentOffOut)
	}
}
