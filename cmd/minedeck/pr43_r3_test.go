package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
)

// TestPR43R3_S4_OfflineConfigLocalClearsSessions 验证 S4：
// 1. Linux 下停服务离线执行 config --listen-mode local（无 TrustedProxies）必须清空 sessions.json；
// 2. 若仍配有 TrustedProxies（远程访问仍启用）则保留，清掉 TrustedProxies 后再清空；
// 3. Windows（!IsLinuxHeadless）下离线切 local 不得凭空创建 sessions.json。
func TestPR43R3_S4_OfflineConfigLocalClearsSessions(t *testing.T) {
	saveCLIEnv(t)

	// Linux headless 分支
	t.Run("LinuxHeadlessClearsSessions", func(t *testing.T) {
		t.Cleanup(app.SetLinuxHeadlessForTest(true))
		dir := t.TempDir()
		strongPw := "Str0ng!S4Test#2026"
		if handled, code, out := runSubcmdWithIO(t, strongPw+"\n", "setup", "--datadir", dir, "--accept-tos", "--password-stdin",
			"--mode", "public", "--host", "panel.example.test"); !handled || code != 0 {
			t.Fatalf("setup failed: handled=%v code=%d out=%s", handled, code, out)
		}
		sessFile := filepath.Join(dir, "data", "sessions.json")
		seed := `{"version":1,"passwordHashDigest":"abc","sessions":[{"id":"old-sess-s4"}]}`
		if err := os.WriteFile(sessFile, []byte(seed), 0o600); err != nil {
			t.Fatal(err)
		}

		// 切回 local（无 TrustedProxies）-> 必须清空 sessions.json
		if handled, code, out := runSubcmdWithIO(t, "", "config", "--datadir", dir, "--listen-mode", "local"); !handled || code != 0 {
			t.Fatalf("config --listen-mode local failed: handled=%v code=%d out=%s", handled, code, out)
		}
		b, err := os.ReadFile(sessFile)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "old-sess-s4") {
			t.Fatalf("S4: offline config --listen-mode local must clear sessions.json, got %s", string(b))
		}

		// 有 TrustedProxies 时切 local 仍属启用远程访问；清空 TrustedProxies 后必须清空 sessions.json
		if handled, code, out := runSubcmdWithIO(t, "", "config", "--datadir", dir, "--trusted-proxies", "127.0.0.1"); !handled || code != 0 {
			t.Fatalf("config --trusted-proxies failed: code=%d out=%s", code, out)
		}
		if err := os.WriteFile(sessFile, []byte(seed), 0o600); err != nil {
			t.Fatal(err)
		}
		if handled, code, out := runSubcmdWithIO(t, "", "config", "--datadir", dir, "--listen-mode", "local"); !handled || code != 0 {
			t.Fatalf("config --listen-mode local with proxy failed: code=%d out=%s", code, out)
		}
		if b2, _ := os.ReadFile(sessFile); !strings.Contains(string(b2), "old-sess-s4") {
			t.Fatalf("S4: keeping trustedProxies keeps remote access enabled, got %s", string(b2))
		}
		if handled, code, out := runSubcmdWithIO(t, "", "config", "--datadir", dir, "--trusted-proxies="); !handled || code != 0 {
			t.Fatalf("config --trusted-proxies= failed: code=%d out=%s", code, out)
		}
		if b3, _ := os.ReadFile(sessFile); strings.Contains(string(b3), "old-sess-s4") {
			t.Fatalf("S4: clearing last trustedProxy in local mode must clear sessions.json, got %s", string(b3))
		}
	})

	// Windows (!headless) 分支：不凭空写出 sessions.json
	t.Run("WindowsDoesNotCreateSessionsFile", func(t *testing.T) {
		t.Cleanup(app.SetLinuxHeadlessForTest(false))
		dir := t.TempDir()
		strongPw := "Str0ng!WinS4#2026"
		if handled, code, out := runSubcmdWithIO(t, strongPw+"\n", "setup", "--datadir", dir, "--accept-tos", "--password-stdin",
			"--mode", "lan"); !handled || code != 0 {
			t.Fatalf("setup lan failed: code=%d out=%s", code, out)
		}
		sessFile := filepath.Join(dir, "data", "sessions.json")
		if _, err := os.Stat(sessFile); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Windows setup must not create sessions.json, stat err=%v", err)
		}
		if handled, code, out := runSubcmdWithIO(t, "", "config", "--datadir", dir, "--listen-mode", "local"); !handled || code != 0 {
			t.Fatalf("Windows config --listen-mode local failed: code=%d out=%s", code, out)
		}
		if _, err := os.Stat(sessFile); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("S4(Windows): offline config --listen-mode local must not create sessions.json, stat err=%v", err)
		}
	})
}

// TestPR43R3_S7_OfflinePasswdAndConfigReportWriteError 验证 S7(CLI)：
// 离线模式下 config.json 或 sessions.json 无法写盘时，passwd 与 config 必须返回非零退出码并报错。
func TestPR43R3_S7_OfflinePasswdAndConfigReportWriteError(t *testing.T) {
	saveCLIEnv(t)
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	dir := t.TempDir()
	strongPw := "Str0ng!S7CLI#2026"
	if handled, code, out := runSubcmdWithIO(t, strongPw+"\n", "setup", "--datadir", dir, "--accept-tos", "--password-stdin", "--mode", "lan"); !handled || code != 0 {
		t.Fatalf("initial setup failed: code=%d out=%s", code, out)
	}

	// 1. config.json 被目录占位 -> passwd / config 均须报错（退出码非 0）
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.Remove(cfgPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cfgPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if handled, code, _, stderr := runSubcmdWithAllIO(t, "An0ther!Str0ng#2026\n", "passwd", "--datadir", dir, "--password-stdin"); !handled || code == 0 {
		t.Fatalf("S7: offline passwd with unwritable config.json expected nonzero exit, got code=%d stderr=%s", code, stderr)
	}
	if handled, code, _, stderr := runSubcmdWithAllIO(t, "", "config", "--datadir", dir, "--listen-mode", "local"); !handled || code == 0 {
		t.Fatalf("S7: offline config with unwritable config.json expected nonzero exit, got code=%d stderr=%s", code, stderr)
	}
	if err := os.Remove(cfgPath); err != nil {
		t.Fatal(err)
	}

	// 2. data/sessions.json 被目录占位 -> passwd 须报错（退出码非 0）
	sessPath := filepath.Join(dir, "data", "sessions.json")
	_ = os.Remove(sessPath)
	if err := os.Mkdir(sessPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if handled, code, _, stderr := runSubcmdWithAllIO(t, "Third!Str0ng#2026\n", "passwd", "--datadir", dir, "--password-stdin"); !handled || code == 0 {
		t.Fatalf("S7: offline passwd with unwritable sessions.json expected nonzero exit, got code=%d stderr=%s", code, stderr)
	}
}

// TestPR43R3_N4_SetupFailurePreservesExistingCert 验证 N4：
// setup 在锁获取失败、/_local/config 失败或离线配置落盘失败时，均不得提前覆盖正在用的自签名证书与私钥
// （配置指着它们；不在用时先写证书、后提交配置，见 TestPR43R3Fix_OnlineSetupCertNotInUse 等）。
func TestPR43R3_N4_SetupFailurePreservesExistingCert(t *testing.T) {
	saveCLIEnv(t)
	t.Cleanup(app.SetLinuxHeadlessForTest(true))

	seedExistingCert := func(t *testing.T, dir string) (string, string, []byte, []byte) {
		t.Helper()
		dataSub := filepath.Join(dir, "data")
		if err := os.MkdirAll(dataSub, 0o700); err != nil {
			t.Fatal(err)
		}
		certPath := filepath.Join(dataSub, app.SelfSignedCertFilename)
		keyPath := filepath.Join(dataSub, app.SelfSignedKeyFilename)
		certSentinel := []byte("ORIGINAL-CERT-SENTINEL")
		keySentinel := []byte("ORIGINAL-KEY-SENTINEL")
		if err := os.WriteFile(certPath, certSentinel, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(keyPath, keySentinel, 0o600); err != nil {
			t.Fatal(err)
		}
		// 配置指着这一对：正在用
		cfg, _ := json.Marshal(map[string]any{"source": "auto", "tlsCertFile": certPath, "tlsKeyFile": keyPath})
		if err := os.WriteFile(filepath.Join(dir, "config.json"), cfg, 0o600); err != nil {
			t.Fatal(err)
		}
		return certPath, keyPath, certSentinel, keySentinel
	}

	assertUnchanged := func(t *testing.T, certPath, keyPath string, wantCert, wantKey []byte) {
		t.Helper()
		gotCert, err := os.ReadFile(certPath)
		if err != nil || string(gotCert) != string(wantCert) {
			t.Fatalf("N4: existing cert was overwritten! got=%q err=%v", string(gotCert), err)
		}
		gotKey, err := os.ReadFile(keyPath)
		if err != nil || string(gotKey) != string(wantKey) {
			t.Fatalf("N4: existing key was overwritten! got=%q err=%v", string(gotKey), err)
		}
	}

	t.Run("LockFailurePreservesCert", func(t *testing.T) {
		dir := t.TempDir()
		certPath, keyPath, wantCert, wantKey := seedExistingCert(t, dir)
		oldProbe := probeSingleWriterFn
		t.Cleanup(func() { probeSingleWriterFn = oldProbe })
		probeSingleWriterFn = func(string) (func(), bool, error) {
			return nil, false, errors.New("lock busy simulated")
		}
		handled, code, _, _ := runSubcmdWithAllIO(t, "Str0ng!N4Lock#2026\n", "setup", "--datadir", dir,
			"--accept-tos", "--password-stdin", "--mode", "public", "--host", "panel.example.test")
		if !handled || code == 0 {
			t.Fatalf("expected setup failure on lock error, got code=%d", code)
		}
		assertUnchanged(t, certPath, keyPath, wantCert, wantKey)
	})

	t.Run("RunningLocalSocketFailurePreservesCert", func(t *testing.T) {
		dir := t.TempDir()
		certPath, keyPath, wantCert, wantKey := seedExistingCert(t, dir)
		oldProbe, oldCall := probeSingleWriterFn, callLocalSocketFn
		t.Cleanup(func() { probeSingleWriterFn, callLocalSocketFn = oldProbe, oldCall })
		probeSingleWriterFn = func(string) (func(), bool, error) { return nil, false, nil }
		callLocalSocketFn = func(string, string, any, any) error { return errors.New("local socket rejected") }

		handled, code, _, _ := runSubcmdWithAllIO(t, "Str0ng!N4Sock#2026\n", "setup", "--datadir", dir,
			"--accept-tos", "--password-stdin", "--mode", "public", "--host", "panel.example.test")
		if !handled || code == 0 {
			t.Fatalf("expected setup failure on local socket error, got code=%d", code)
		}
		assertUnchanged(t, certPath, keyPath, wantCert, wantKey)
	})

	t.Run("OfflineConfigWriteFailurePreservesCert", func(t *testing.T) {
		dir := t.TempDir()
		certPath, keyPath, wantCert, wantKey := seedExistingCert(t, dir)
		// 写 config.json 时换成同名文件夹，模拟离线写配置失败（读配置时它还在，能认出证书正在用）
		failConfigWriteOnce(t, dir)
		handled, code, _, _ := runSubcmdWithAllIO(t, "Str0ng!N4Disk#2026\n", "setup", "--datadir", dir,
			"--accept-tos", "--password-stdin", "--mode", "public", "--host", "panel.example.test")
		if !handled || code == 0 {
			t.Fatalf("expected setup failure on unwritable config.json, got code=%d", code)
		}
		assertUnchanged(t, certPath, keyPath, wantCert, wantKey)
	})
}
