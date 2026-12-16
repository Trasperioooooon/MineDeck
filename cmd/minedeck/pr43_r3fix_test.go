package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
)

// PR #43 第三轮整改复核以后合并前的几处小改（setup 自签证书和配置谁先落地、离线命令的会话文件）。

type localCall struct {
	path    string
	payload map[string]any
}

// stubRunningService 把 setup 引到「服务正在运行」那一支：锁被占着，/_local/* 由 respond 回答，调用依次记下。
func stubRunningService(t *testing.T, respond func(n int, path string) error) *[]localCall {
	t.Helper()
	oldProbe, oldCall := probeSingleWriterFn, callLocalSocketFn
	t.Cleanup(func() { probeSingleWriterFn, callLocalSocketFn = oldProbe, oldCall })
	probeSingleWriterFn = func(string) (func(), bool, error) { return nil, false, nil }
	var calls []localCall
	callLocalSocketFn = func(_ string, path string, payload any, _ any) error {
		p, _ := payload.(map[string]any)
		calls = append(calls, localCall{path: path, payload: p})
		return respond(len(calls), path)
	}
	return &calls
}

func seedConfigJSON(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// blockSelfSignedCert 在内置自签证书的位置放一个同名文件夹，让写证书失败。
func blockSelfSignedCert(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "data", app.SelfSignedCertFilename), 0o700); err != nil {
		t.Fatal(err)
	}
}

func runPublicSetup(t *testing.T, dir, pw string) (code int, stderr string) {
	t.Helper()
	handled, code, _, stderr := runSubcmdWithAllIO(t, pw+"\n", "setup", "--datadir", dir,
		"--accept-tos", "--password-stdin", "--mode", "public", "--host", "panel.example.test")
	if !handled {
		t.Fatalf("setup not handled")
	}
	return code, stderr
}

// selfSignedPaths 内置自签证书和私钥在数据目录里的位置。
func selfSignedPaths(dir string) (string, string) {
	return filepath.Join(dir, "data", app.SelfSignedCertFilename), filepath.Join(dir, "data", app.SelfSignedKeyFilename)
}

func isPEMFile(p string) bool {
	b, err := os.ReadFile(p)
	return err == nil && strings.Contains(string(b), "-----BEGIN ")
}

// seedInUseSelfSigned 放一对占位的内置自签证书，并让 config.json 指着它们：这对证书正在用。
func seedInUseSelfSigned(t *testing.T, dir string) (certPath, keyPath string, certBody, keyBody []byte) {
	t.Helper()
	certPath, keyPath = selfSignedPaths(dir)
	if err := os.MkdirAll(filepath.Dir(certPath), 0o700); err != nil {
		t.Fatal(err)
	}
	certBody, keyBody = []byte("IN-USE-CERT-SENTINEL"), []byte("IN-USE-KEY-SENTINEL")
	if err := os.WriteFile(certPath, certBody, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, keyBody, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _ := json.Marshal(map[string]any{
		"source": "auto", "listenMode": "lan", "listenLan": true, "tosAccepted": true, "onboarded": true,
		"tlsCertFile": certPath, "tlsKeyFile": keyPath,
	})
	seedConfigJSON(t, dir, string(cfg))
	return certPath, keyPath, certBody, keyBody
}

func fileEquals(p string, want []byte) bool {
	b, err := os.ReadFile(p)
	return err == nil && bytes.Equal(b, want)
}

// failConfigWriteOnce 下一次写 config.json 时，在换上新文件之前把它换成同名文件夹，让这次写盘失败。
func failConfigWriteOnce(t *testing.T, dir string) {
	t.Helper()
	target := filepath.Clean(filepath.Join(dir, "config.json"))
	old := atomicfile.Hook
	t.Cleanup(func() { atomicfile.Hook = old })
	var once sync.Once
	atomicfile.Hook = func(p string) {
		if !strings.EqualFold(filepath.Clean(p), target) {
			return
		}
		once.Do(func() {
			_ = os.Remove(target)
			_ = os.Mkdir(target, 0o700)
		})
	}
}

// TestPR43R3Fix_OnlineSetupCertNotInUse 服务开着时第一次开自签（配置没指着内置证书）：先写证书再提交配置；
// 写证书失败时根本不调 /_local/config，配置一点不动；配置被拒时刚写的证书留着没人用。
func TestPR43R3Fix_OnlineSetupCertNotInUse(t *testing.T) {
	saveCLIEnv(t)
	t.Cleanup(app.SetLinuxHeadlessForTest(true))

	t.Run("CertWrittenBeforeConfig", func(t *testing.T) {
		dir := t.TempDir()
		certPath, keyPath := selfSignedPaths(dir)
		var certReadyAtSubmit bool
		calls := stubRunningService(t, func(n int, _ string) error {
			if n == 1 {
				certReadyAtSubmit = isPEMFile(certPath) && isPEMFile(keyPath)
			}
			return nil
		})
		if code, stderr := runPublicSetup(t, dir, "Str0ng!R3FixA#2026"); code != 0 {
			t.Fatalf("setup failed: code=%d stderr=%s", code, stderr)
		}
		if len(*calls) != 1 || !certReadyAtSubmit {
			t.Fatalf("cert not in use: it must be written before /_local/config (calls=%d, certReadyAtSubmit=%v)", len(*calls), certReadyAtSubmit)
		}
	})

	t.Run("CertWriteFailsSubmitsNothing", func(t *testing.T) {
		dir := t.TempDir()
		blockSelfSignedCert(t, dir)
		calls := stubRunningService(t, func(int, string) error { return nil })
		code, stderr := runPublicSetup(t, dir, "Str0ng!R3FixB#2026")
		if code == 0 || !strings.Contains(stderr, "写入自签名 HTTPS 证书失败") {
			t.Fatalf("want cert write failure, got code=%d stderr=%s", code, stderr)
		}
		if len(*calls) != 0 {
			t.Fatalf("cert write failed: no config may be submitted, got %+v", *calls)
		}
	})

	t.Run("ConfigRejectedLeavesUnusedCert", func(t *testing.T) {
		dir := t.TempDir()
		certPath, _ := selfSignedPaths(dir)
		calls := stubRunningService(t, func(int, string) error {
			return &localSocketError{Status: 400, Msg: "无效监听模式"}
		})
		if code, _ := runPublicSetup(t, dir, "Str0ng!R3FixC#2026"); code == 0 {
			t.Fatalf("want nonzero exit")
		}
		if len(*calls) != 1 || !isPEMFile(certPath) {
			t.Fatalf("config rejected: one submit, and the already written cert just stays unused (calls=%d)", len(*calls))
		}
	})
}

// TestPR43R3Fix_OnlineSetupCertInUse 服务开着时重跑 setup、重新生成正在用的那一对内置证书：先提交配置、后写证书；
// /_local/config 回 configWritten 的 500 时照样写；配置被拒时正在用的那一对不动；写证书失败时如实报错，不再调接口改回什么。
func TestPR43R3Fix_OnlineSetupCertInUse(t *testing.T) {
	saveCLIEnv(t)
	t.Cleanup(app.SetLinuxHeadlessForTest(true))

	t.Run("ConfigBeforeCert", func(t *testing.T) {
		dir := t.TempDir()
		certPath, keyPath, certBody, keyBody := seedInUseSelfSigned(t, dir)
		var untouchedAtSubmit bool
		stubRunningService(t, func(n int, _ string) error {
			if n == 1 {
				untouchedAtSubmit = fileEquals(certPath, certBody) && fileEquals(keyPath, keyBody)
			}
			return nil
		})
		if code, stderr := runPublicSetup(t, dir, "Str0ng!R3FixD#2026"); code != 0 {
			t.Fatalf("setup failed: code=%d stderr=%s", code, stderr)
		}
		if !untouchedAtSubmit {
			t.Fatalf("cert in use: it must not be replaced before the config is submitted")
		}
		if !isPEMFile(certPath) || !isPEMFile(keyPath) {
			t.Fatalf("new cert must be written after the config is submitted")
		}
	})

	t.Run("ConfigWrittenStillWritesCert", func(t *testing.T) {
		dir := t.TempDir()
		certPath, _, _, _ := seedInUseSelfSigned(t, dir)
		calls := stubRunningService(t, func(int, string) error {
			return &localSocketError{Status: 500, Msg: "配置已写入但清空会话文件失败：模拟写盘失败", ConfigWritten: true}
		})
		code, stderr := runPublicSetup(t, dir, "Str0ng!R3FixE#2026")
		if code == 0 || !strings.Contains(stderr, "配置已写入") {
			t.Fatalf("want nonzero exit reporting the config-written error, got code=%d stderr=%s", code, stderr)
		}
		if len(*calls) != 1 || !isPEMFile(certPath) {
			t.Fatalf("config already written: the new cert must still be written (calls=%d)", len(*calls))
		}
	})

	t.Run("ConfigRejectedKeepsInUseCert", func(t *testing.T) {
		dir := t.TempDir()
		certPath, keyPath, certBody, keyBody := seedInUseSelfSigned(t, dir)
		stubRunningService(t, func(int, string) error { return &localSocketError{Status: 400, Msg: "无效监听模式"} })
		if code, _ := runPublicSetup(t, dir, "Str0ng!R3FixF#2026"); code == 0 {
			t.Fatalf("want nonzero exit")
		}
		if !fileEquals(certPath, certBody) || !fileEquals(keyPath, keyBody) {
			t.Fatalf("config rejected: the cert pair in use must stay as it was")
		}
	})

	t.Run("CertWriteFailsReportsBothNoRevert", func(t *testing.T) {
		dir := t.TempDir()
		certPath, _, _, _ := seedInUseSelfSigned(t, dir)
		if err := os.Remove(certPath); err != nil {
			t.Fatal(err)
		}
		blockSelfSignedCert(t, dir)
		calls := stubRunningService(t, func(int, string) error {
			return &localSocketError{Status: 500, Msg: "配置已写入但清空会话文件失败：模拟写盘失败", ConfigWritten: true}
		})
		code, stderr := runPublicSetup(t, dir, "Str0ng!R3FixG#2026")
		if code == 0 || !strings.Contains(stderr, "配置已写入") || !strings.Contains(stderr, "写入自签名 HTTPS 证书失败") {
			t.Fatalf("want both the config-written error and the cert error, got code=%d stderr=%s", code, stderr)
		}
		if len(*calls) != 1 {
			t.Fatalf("no revert call expected any more, got %+v", *calls)
		}
	})
}

// TestPR43R3Fix_OfflineSetupCertNotInUse 服务停着时第一次开自签：先写证书再写配置。
// 写证书失败时 config.json 一字不变；写配置失败时刚写的证书已经在那里（没人用）。
func TestPR43R3Fix_OfflineSetupCertNotInUse(t *testing.T) {
	saveCLIEnv(t)
	t.Cleanup(app.SetLinuxHeadlessForTest(true))

	t.Run("CertWriteFailsConfigUnchanged", func(t *testing.T) {
		dir := t.TempDir()
		if handled, code, out := runSubcmdWithIO(t, "Str0ng!R3FixH#2026\n", "setup", "--datadir", dir, "--accept-tos", "--password-stdin", "--mode", "lan"); !handled || code != 0 {
			t.Fatalf("initial lan setup failed: code=%d out=%s", code, out)
		}
		before, err := os.ReadFile(filepath.Join(dir, "config.json"))
		if err != nil {
			t.Fatal(err)
		}
		blockSelfSignedCert(t, dir)
		code, stderr := runPublicSetup(t, dir, "An0ther!R3FixH#2026")
		if code == 0 || !strings.Contains(stderr, "写入自签名 HTTPS 证书失败") {
			t.Fatalf("want cert write failure, got code=%d stderr=%s", code, stderr)
		}
		after, err := os.ReadFile(filepath.Join(dir, "config.json"))
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("cert write failed before anything was committed: config.json must be unchanged (err=%v)", err)
		}
	})

	t.Run("CertWrittenBeforeConfig", func(t *testing.T) {
		dir := t.TempDir()
		certPath, keyPath := selfSignedPaths(dir)
		failConfigWriteOnce(t, dir)
		if code, _ := runPublicSetup(t, dir, "Str0ng!R3FixI#2026"); code == 0 {
			t.Fatalf("want nonzero exit when config.json cannot be written")
		}
		if !isPEMFile(certPath) || !isPEMFile(keyPath) {
			t.Fatalf("cert not in use: it must already be written before config.json is written")
		}
	})
}

// TestPR43R3Fix_OfflineSetupCertInUse 服务停着时重跑 setup、重新生成正在用的那一对：先写配置、后写证书。
// 写配置失败时正在用的那一对不动；写证书失败时如实报错，配置保持提交后的样子（不回滚），会话文件照样清。
func TestPR43R3Fix_OfflineSetupCertInUse(t *testing.T) {
	saveCLIEnv(t)
	t.Cleanup(app.SetLinuxHeadlessForTest(true))

	t.Run("ConfigWriteFailsKeepsInUseCert", func(t *testing.T) {
		dir := t.TempDir()
		certPath, keyPath, certBody, keyBody := seedInUseSelfSigned(t, dir)
		failConfigWriteOnce(t, dir)
		if code, _ := runPublicSetup(t, dir, "Str0ng!R3FixJ#2026"); code == 0 {
			t.Fatalf("want nonzero exit when config.json cannot be written")
		}
		if !fileEquals(certPath, certBody) || !fileEquals(keyPath, keyBody) {
			t.Fatalf("cert in use: it must not be replaced before the config is written")
		}
	})

	t.Run("CertWriteFailsKeepsCommittedConfig", func(t *testing.T) {
		dir := t.TempDir()
		certPath, _, _, _ := seedInUseSelfSigned(t, dir)
		if err := os.Remove(certPath); err != nil {
			t.Fatal(err)
		}
		blockSelfSignedCert(t, dir)
		sessFile := filepath.Join(dir, "data", "sessions.json")
		if err := os.WriteFile(sessFile, []byte(`{"version":1,"sessions":[{"id":"old-sess-r3fix"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		code, stderr := runPublicSetup(t, dir, "Str0ng!R3FixK#2026")
		if code == 0 || !strings.Contains(stderr, "写入自签名 HTTPS 证书失败") {
			t.Fatalf("want cert write failure reported, got code=%d stderr=%s", code, stderr)
		}
		cfg, ok := readConfigReadOnly(dir)
		if !ok || cfg.ListenMode != app.ListenModePublic || !strings.HasPrefix(cfg.AccessPasswordHash, "$2") || cfg.TLSCertFile != certPath {
			t.Fatalf("config must stay as committed (no rollback), got ok=%v mode=%q cert=%q", ok, cfg.ListenMode, cfg.TLSCertFile)
		}
		if b, _ := os.ReadFile(sessFile); strings.Contains(string(b), "old-sess-r3fix") {
			t.Fatalf("config with the new password was committed: sessions.json must still be cleared, got %s", b)
		}
	})
}

// TestPR43R3Fix_LocalSocketHTTPErrorKeepsTextAndConfigWritten 命令行解析 local.sock 的报错：
// 报错文字和以前一样，configWritten 原样带出来。
func TestPR43R3Fix_LocalSocketHTTPErrorKeepsTextAndConfigWritten(t *testing.T) {
	err := localSocketHTTPError(500, []byte(`{"ok":false,"error":"配置已写入但清空会话文件失败：x","configWritten":true}`))
	if err.Error() != "配置已写入但清空会话文件失败：x (HTTP 500)" || !isConfigWrittenErr(err) {
		t.Fatalf("got %q configWritten=%v", err.Error(), isConfigWrittenErr(err))
	}
	err = localSocketHTTPError(500, []byte(`{"ok":false,"error":"写入 config.json 失败：x"}`))
	if isConfigWrittenErr(err) {
		t.Fatalf("an error without configWritten must not be treated as config written")
	}
	err = localSocketHTTPError(502, []byte("bad gateway"))
	if err.Error() != "HTTP 502: bad gateway" || isConfigWrittenErr(err) {
		t.Fatalf("non-JSON body: got %q", err.Error())
	}
}

// TestPR43R3Fix_NonLinuxOfflineLeavesSessionsFileAlone Windows、macOS 不读不写 sessions.json：
// 离线 passwd、setup、切回仅本机的 config 都不探测、不覆写已经在的文件（装过测试构建留下的也一样）。
func TestPR43R3Fix_NonLinuxOfflineLeavesSessionsFileAlone(t *testing.T) {
	saveCLIEnv(t)
	t.Cleanup(app.SetLinuxHeadlessForTest(false))
	dir := t.TempDir()
	if handled, code, out := runSubcmdWithIO(t, "Str0ng!R3FixG#2026\n", "setup", "--datadir", dir, "--accept-tos", "--password-stdin", "--mode", "lan"); !handled || code != 0 {
		t.Fatalf("setup failed: code=%d out=%s", code, out)
	}
	sessFile := filepath.Join(dir, "data", "sessions.json")
	const leftover = `{"version":1,"passwordHashDigest":"abc","sessions":[{"id":"leftover-sess"}]}`
	if err := os.WriteFile(sessFile, []byte(leftover), 0o600); err != nil {
		t.Fatal(err)
	}
	if handled, code, out := runSubcmdWithIO(t, "An0ther!R3FixG#2026\n", "passwd", "--datadir", dir, "--password-stdin"); !handled || code != 0 {
		t.Fatalf("passwd failed: code=%d out=%s", code, out)
	}
	if handled, code, out := runSubcmdWithIO(t, "", "config", "--datadir", dir, "--listen-mode", "local"); !handled || code != 0 {
		t.Fatalf("config --listen-mode local failed: code=%d out=%s", code, out)
	}
	if handled, code, out := runSubcmdWithIO(t, "Third!R3FixG#2026\n", "setup", "--datadir", dir, "--accept-tos", "--password-stdin", "--mode", "lan"); !handled || code != 0 {
		t.Fatalf("second setup failed: code=%d out=%s", code, out)
	}
	if b, err := os.ReadFile(sessFile); err != nil || string(b) != leftover {
		t.Fatalf("non-Linux offline commands must leave sessions.json untouched, got %q err=%v", b, err)
	}

	// 会话文件的位置被同名文件夹占着也不影响命令（以前 Windows 会去覆写它、因此报错）
	if err := os.Remove(sessFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(sessFile, 0o700); err != nil {
		t.Fatal(err)
	}
	if handled, code, out := runSubcmdWithIO(t, "Fourth!R3FixG#2026\n", "passwd", "--datadir", dir, "--password-stdin"); !handled || code != 0 {
		t.Fatalf("non-Linux passwd must not touch sessions.json at all, got code=%d out=%s", code, out)
	}
}
