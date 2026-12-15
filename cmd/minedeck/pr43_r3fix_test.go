package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
)

// PR #43 第三轮整改复核以后合并前的几处小改（setup 写证书的先后、离线命令的会话文件）。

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

// TestPR43R3Fix_OnlineSetupWritesCertAfterConfigWritten 服务开着时 setup 开自签 HTTPS：
// /_local/config 回「配置已写入但清空会话文件失败」（带 configWritten）时配置已经生效，证书照样要写上，命令照样报错；
// 回的是别的错误时配置没生效，不写证书。
func TestPR43R3Fix_OnlineSetupWritesCertAfterConfigWritten(t *testing.T) {
	saveCLIEnv(t)
	t.Cleanup(app.SetLinuxHeadlessForTest(true))

	t.Run("ConfigWrittenStillWritesCert", func(t *testing.T) {
		dir := t.TempDir()
		calls := stubRunningService(t, func(n int, _ string) error {
			if n == 1 {
				return &localSocketError{Status: 500, Msg: "配置已写入但清空会话文件失败：模拟写盘失败", ConfigWritten: true}
			}
			return nil
		})
		code, stderr := runPublicSetup(t, dir, "Str0ng!R3FixA#2026")
		if code == 0 || !strings.Contains(stderr, "配置已写入") {
			t.Fatalf("want nonzero exit reporting the config-written error, got code=%d stderr=%s", code, stderr)
		}
		for _, name := range []string{app.SelfSignedCertFilename, app.SelfSignedKeyFilename} {
			b, err := os.ReadFile(filepath.Join(dir, "data", name))
			if err != nil || !strings.Contains(string(b), "-----BEGIN ") {
				t.Fatalf("config already points at %s, it must be written: err=%v", name, err)
			}
		}
		if len(*calls) != 1 {
			t.Fatalf("cert write succeeded, no rollback call expected, got %d calls", len(*calls))
		}
	})

	t.Run("OtherErrorDoesNotWriteCert", func(t *testing.T) {
		dir := t.TempDir()
		stubRunningService(t, func(int, string) error {
			return &localSocketError{Status: 400, Msg: "无效监听模式"}
		})
		if code, _ := runPublicSetup(t, dir, "Str0ng!R3FixB#2026"); code == 0 {
			t.Fatalf("want nonzero exit")
		}
		if _, err := os.Stat(filepath.Join(dir, "data", app.SelfSignedCertFilename)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("config was not written, cert must not be written either: %v", err)
		}
	})
}

// TestPR43R3Fix_OnlineSetupCertWriteFailureRevertsCertPaths 服务开着时 setup 已经提交了配置、写证书却失败：
// 再调一次 /_local/config 把证书路径改回提交之前的值；改回也失败时两个错误一起报。
func TestPR43R3Fix_OnlineSetupCertWriteFailureRevertsCertPaths(t *testing.T) {
	saveCLIEnv(t)
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	const prevCfg = `{"source":"auto","listenMode":"lan","listenLan":true,"tlsCertFile":"/srv/old/cert.pem","tlsKeyFile":"/srv/old/key.pem"}`

	assertRevertCall := func(t *testing.T, calls []localCall) {
		t.Helper()
		if len(calls) != 2 || calls[1].path != "/_local/config" {
			t.Fatalf("want a second /_local/config call to revert cert paths, got %+v", calls)
		}
		p := calls[1].payload
		if len(p) != 2 || p["tlsCertFile"] != "/srv/old/cert.pem" || p["tlsKeyFile"] != "/srv/old/key.pem" {
			t.Fatalf("revert call must only restore the previous cert paths, got %v", p)
		}
	}

	t.Run("RevertSucceeds", func(t *testing.T) {
		dir := t.TempDir()
		seedConfigJSON(t, dir, prevCfg)
		blockSelfSignedCert(t, dir)
		calls := stubRunningService(t, func(int, string) error { return nil })
		code, stderr := runPublicSetup(t, dir, "Str0ng!R3FixC#2026")
		if code == 0 || !strings.Contains(stderr, "写入自签名 HTTPS 证书失败") || !strings.Contains(stderr, "已改回原值") {
			t.Fatalf("want cert write failure reported with paths reverted, got code=%d stderr=%s", code, stderr)
		}
		assertRevertCall(t, *calls)
	})

	t.Run("RevertFailsReportsBoth", func(t *testing.T) {
		dir := t.TempDir()
		seedConfigJSON(t, dir, prevCfg)
		blockSelfSignedCert(t, dir)
		calls := stubRunningService(t, func(n int, _ string) error {
			if n == 2 {
				return &localSocketError{Status: 400, Msg: "模拟改回被拒"}
			}
			return nil
		})
		code, stderr := runPublicSetup(t, dir, "Str0ng!R3FixD#2026")
		if code == 0 || !strings.Contains(stderr, "写入自签名 HTTPS 证书失败") || !strings.Contains(stderr, "模拟改回被拒") {
			t.Fatalf("want both the cert write error and the revert error, got code=%d stderr=%s", code, stderr)
		}
		assertRevertCall(t, *calls)
	})

	t.Run("ConfigWrittenAndCertFailsReportsAll", func(t *testing.T) {
		dir := t.TempDir()
		seedConfigJSON(t, dir, prevCfg)
		blockSelfSignedCert(t, dir)
		calls := stubRunningService(t, func(n int, _ string) error {
			if n == 1 {
				return &localSocketError{Status: 500, Msg: "配置已写入但清空会话文件失败：模拟写盘失败", ConfigWritten: true}
			}
			return nil
		})
		code, stderr := runPublicSetup(t, dir, "Str0ng!R3FixE#2026")
		if code == 0 || !strings.Contains(stderr, "配置已写入") || !strings.Contains(stderr, "写入自签名 HTTPS 证书失败") {
			t.Fatalf("want both the config-written error and the cert error, got code=%d stderr=%s", code, stderr)
		}
		assertRevertCall(t, *calls)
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

// TestPR43R3Fix_OfflineSetupReportsRollbackFailure 服务停着时 setup 写证书失败、把配置改回原样也失败（比如旧配置里
// 留着现在不再接受的受信反代写法）：两个错误一起报，不丢掉改回的错误。
func TestPR43R3Fix_OfflineSetupReportsRollbackFailure(t *testing.T) {
	saveCLIEnv(t)
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	dir := t.TempDir()
	seedConfigJSON(t, dir, `{"source":"auto","listenMode":"local","trustedProxies":["nginx-host"]}`)
	blockSelfSignedCert(t, dir)
	code, stderr := runPublicSetup(t, dir, "Str0ng!R3FixF#2026")
	if code == 0 || !strings.Contains(stderr, "写入自签名 HTTPS 证书失败") || !strings.Contains(stderr, "改回 setup 之前的样子也失败了") {
		t.Fatalf("want both the cert write error and the rollback error, got code=%d stderr=%s", code, stderr)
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
