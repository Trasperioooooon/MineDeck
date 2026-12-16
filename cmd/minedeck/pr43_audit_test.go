package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/mcp"
	"minedeck/internal/secret"
	"minedeck/internal/web"
)

// 复用正式 CLI 的单写者分支及正式 handler。只将 Unix 套接字的传输换成内存 recorder。
func pr43CLI(t *testing.T) string {
	t.Helper()
	saveCLIEnv(t)
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	oldKeyDir := secret.KeyDir()
	oldProbe, oldCall := probeSingleWriterFn, callLocalSocketFn
	t.Cleanup(func() {
		probeSingleWriterFn, callLocalSocketFn = oldProbe, oldCall
		secret.SetKeyDir(oldKeyDir)
	})
	dir := t.TempDir()
	app.SetDataDir(dir)
	if err := app.Init(); err != nil {
		t.Fatal(err)
	}
	app.SetStorageReady(true)
	token, err := web.LoadOrCreateLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	h := web.New(nil, nil, nil, nil)
	probeSingleWriterFn = func(string) (func(), bool, error) { return nil, false, nil }
	callLocalSocketFn = func(root, path string, payload, result any) error {
		if root != dir || (path != "/_local/config" && path != "/_local/tls-regen") {
			return fmt.Errorf("unexpected CLI destination %q %q", root, path)
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		r := httptest.NewRequest(http.MethodPost, "http://localhost"+path, bytes.NewReader(raw))
		r = r.WithContext(mcp.WithLocalSocket(r.Context()))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Token", token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != http.StatusOK {
			return fmt.Errorf("local handler HTTP %d: %s", rec.Code, rec.Body)
		}
		return json.Unmarshal(rec.Body.Bytes(), result)
	}
	return dir
}

// 回归测试（D1）：在线模式提交空列表必须序列化为 JSON 空数组并真正清空，未传字段保持原值。
func TestPR43Audit_Regression_ConfigEmptyReplacement(t *testing.T) {
	dir := pr43CLI(t)
	if err := runConfigCmd(dir, []string{"--allowed-hosts=panel.example.test", "--trusted-proxies=192.0.2.20"}); err != nil {
		t.Fatal(err)
	}
	if cfg := app.GetConfig(); len(cfg.AllowedHosts) != 1 || len(cfg.TrustedProxies) != 1 {
		t.Fatal("nonempty replacement did not reach handler")
	}
	if err := runConfigCmd(dir, []string{"--allowed-hosts="}); err != nil {
		t.Fatal(err)
	}
	if cfg := app.GetConfig(); len(cfg.AllowedHosts) != 0 || len(cfg.TrustedProxies) != 1 {
		t.Fatalf("clearing only allowedHosts got hosts=%d proxies=%d, want 0/1", len(cfg.AllowedHosts), len(cfg.TrustedProxies))
	}
	if err := runConfigCmd(dir, []string{"--trusted-proxies="}); err != nil {
		t.Fatal(err)
	}
	if cfg := app.GetConfig(); len(cfg.AllowedHosts) != 0 || len(cfg.TrustedProxies) != 0 {
		t.Fatalf("CLI succeeded but retained hosts=%d proxies=%d, want 0/0", len(cfg.AllowedHosts), len(cfg.TrustedProxies))
	}
}

// 回归测试（D4）：tls-regen 显式 --port 越界（<=0 或 >65535）时必须拒绝且不改动 TLS 配置。
func TestPR43Audit_Regression_TLSRegenPortRange(t *testing.T) {
	dir := pr43CLI(t)
	for _, portArg := range []string{"--port=65536", "--port=0", "--port=-1"} {
		err := runTLSRegenCmd(dir, []string{"--force", "--host=panel.example.test", portArg})
		if err == nil {
			t.Fatalf("out-of-range port %s accepted, generated list validation: %v", portArg, web.ValidateAllowedHostEntries(app.GetConfig().AllowedHosts))
		}
		if c := app.GetConfig(); c.HasTLS() || len(c.AllowedHosts) != 0 {
			t.Errorf("invalid port %s must leave TLS settings unchanged", portArg)
		}
	}
}

// 回归测试（D2/D4）：setup 参数端口校验失败前不得创建自签证书或私钥文件。
func TestPR43Audit_Regression_SetupValidationBeforeCertWrite(t *testing.T) {
	for _, tc := range []struct {
		flagArg string
		wantErr string
	}{
		{"--local-port=65536", "--local-port"},
		{"--port=65536", "--port"},
	} {
		t.Run(tc.flagArg, func(t *testing.T) {
			dir := pr43CLI(t)
			handled, code, _, stderr := runSubcmdWithAllIO(t, "Test-Sentinel!2026\n", "setup", "--datadir", dir,
				"--accept-tos", "--password-stdin", "--mode=public", "--host=panel.example.test", tc.flagArg)
			if !handled || code == 0 || !bytes.Contains([]byte(stderr), []byte(tc.wantErr)) {
				t.Fatalf("expected %s validation error, handled=%v code=%d stderr=%s", tc.wantErr, handled, code, stderr)
			}
			for _, name := range []string{app.SelfSignedCertFilename, app.SelfSignedKeyFilename} {
				if _, err := os.Stat(filepath.Join(dir, "data", name)); !os.IsNotExist(err) {
					t.Errorf("rejected setup left %s (stat err=%v)", name, err)
				}
			}
		})
	}
}

func TestPR43Audit_Verified_CLIConfigRoundTrip(t *testing.T) {
	dir := pr43CLI(t)
	if err := os.WriteFile(filepath.Join(dir, "data", listenRuntimeFilename), []byte(`{"port":8443}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runConfigCmd(dir, []string{"--allowed-hosts=first.example.test", "--add-allowed-host=panel.example.test,Panel.example.test"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"first.example.test", "panel.example.test", "panel.example.test:8443"}
	if got := app.GetConfig().AllowedHosts; !slices.Equal(got, want) {
		t.Fatalf("got hosts %v, want %v", got, want)
	}
	for _, args := range [][]string{
		{"--allowed-hosts=bad host"}, {"--add-allowed-host="}, {"--listen-mode=public"}, {"--local-port=0"},
	} {
		if err := runConfigCmd(dir, args); err == nil {
			t.Errorf("unexpected success for %q", args)
		}
		if cfg := app.GetConfig(); cfg.EffectiveListenMode() != app.ListenModeLocal || !slices.Equal(cfg.AllowedHosts, want) {
			t.Errorf("rejected %q changed configuration", args)
		}
	}
}

func TestPR43Audit_Verified_CLIRegenForce(t *testing.T) {
	dir := pr43CLI(t)
	for _, stem := range []string{"", "custom"} {
		if _, err := app.UpdateConfig(func(c *app.Config) error {
			if stem != "" {
				c.TLSCertFile, c.TLSKeyFile = filepath.Join(dir, stem+".crt"), filepath.Join(dir, stem+".key")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		before := app.GetConfig()
		if err := runTLSRegenCmd(dir, nil); err == nil {
			t.Fatalf("expected --force requirement for %q", stem)
		}
		if after := app.GetConfig(); before.TLSCertFile != after.TLSCertFile || before.TLSKeyFile != after.TLSKeyFile {
			t.Fatal("rejected regeneration changed TLS settings")
		}
	}
	if err := runTLSRegenCmd(dir, []string{"--force", "--host=panel.example.test", "--port=8443"}); err != nil {
		t.Fatal(err)
	}
	if cfg := app.GetConfig(); !app.IsSelfSignedTLS(cfg) || !slices.Contains(cfg.AllowedHosts, "panel.example.test:8443") {
		t.Fatal("expected built-in TLS and explicit port")
	}
}

func TestPR43Audit_Verified_ListenRuntimePlatform(t *testing.T) {
	saveCLIEnv(t)
	dir := t.TempDir()
	app.Base = dir
	path := filepath.Join(dir, "data", listenRuntimeFilename)
	writeListenRuntime(27333, 27334, true)
	if runtime.GOOS == "linux" {
		rt, ok := readListenRuntime(dir)
		if !ok || rt.Port != 27333 || rt.LocalPort != 27334 || !rt.HTTPS || rt.PID != os.Getpid() {
			t.Fatalf("listen.json = %+v, ok=%v", rt, ok)
		}
		removeListenRuntime()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("runtime record not removed: %v", err)
		}
		return
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("desktop write created a data directory: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("test-sentinel"), 0600); err != nil {
		t.Fatal(err)
	}
	removeListenRuntime()
	if b, err := os.ReadFile(path); err != nil || string(b) != "test-sentinel" {
		t.Fatalf("desktop cleanup touched pre-existing file: %v", err)
	}
}

// 与运行态的空列表替换用相同参数，重载磁盘配置，避免仅比较格式化的 CLI 输出。
func TestPR43Audit_Verified_OfflineEmptyReplacement(t *testing.T) {
	dir := pr43CLI(t)
	probeSingleWriterFn = func(string) (func(), bool, error) {
		return func() {}, true, nil
	}
	for _, tc := range []struct {
		hosts, proxies string
		want           int
	}{
		{"panel.example.test", "192.0.2.20", 1},
		{"", "", 0},
	} {
		if err := runConfigCmd(dir, []string{"--allowed-hosts=" + tc.hosts, "--trusted-proxies=" + tc.proxies}); err != nil {
			t.Fatal(err)
		}
		if err := app.Init(); err != nil {
			t.Fatal(err)
		}
		cfg := app.GetConfig()
		if len(cfg.AllowedHosts) != tc.want || len(cfg.TrustedProxies) != tc.want {
			t.Fatalf("after reload hosts=%d proxies=%d want %d each", len(cfg.AllowedHosts), len(cfg.TrustedProxies), tc.want)
		}
	}
}
