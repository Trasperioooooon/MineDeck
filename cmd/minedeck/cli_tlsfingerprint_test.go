package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/web"
)

// TestTLSFingerprintCmd 只读打印证书指纹：和 tls-regen 打出的一致、配置读得到但没开 HTTPS 时报没有启用、配置读不到时读默认位置的自签证书、
// 两样都没有时报「当前没有启用内置 HTTPS」、全程零写盘、位置参数报错、文件里没有证书块也报错。
func TestTLSFingerprintCmd(t *testing.T) {
	saveCLIEnv(t)
	dir := t.TempDir()

	// 先用 tls-regen --force 造出自签证书（离线单写者分支，直接写盘）
	handled, code, regenOut := runSubcmdWithIO(t, "", "tls-regen", "--datadir", dir, "--force")
	if !handled || code != 0 {
		t.Fatalf("tls-regen --force failed: handled=%v code=%d out=%s", handled, code, regenOut)
	}
	// 从 tls-regen 的输出里取它打出的指纹：「新证书 SHA-256 指纹：\n  <指纹>」
	const fpLabel = "新证书 SHA-256 指纹：\n  "
	i := strings.Index(regenOut, fpLabel)
	if i < 0 {
		t.Fatalf("tls-regen output missing fingerprint label: %s", regenOut)
	}
	fp := strings.TrimSpace(regenOut[i+len(fpLabel):])
	if j := strings.IndexAny(fp, " \t\r\n"); j >= 0 {
		fp = fp[:j]
	}
	if fp == "" || !strings.Contains(fp, ":") {
		t.Fatalf("bad fingerprint parsed from tls-regen output: %q", fp)
	}
	cfg, ok := readConfigReadOnly(dir)
	if !ok || cfg.TLSCertFile == "" {
		t.Fatalf("tls-regen should have written tlsCertFile into config.json: ok=%v cfg=%+v", ok, cfg)
	}
	certPath := cfg.TLSCertFile

	// 跑 tls-fingerprint 之前给数据目录拍个快照（相对路径 → 文件内容），跑完必须一模一样
	snapshot := func(root string) map[string]string {
		t.Helper()
		out := map[string]string{}
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			if d.IsDir() {
				out[rel+"/"] = "dir"
				return nil
			}
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				return rerr
			}
			out[rel] = string(b)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := snapshot(dir)

	handled, code, out := runSubcmdWithIO(t, "", "tls-fingerprint", "--datadir", dir)
	if !handled || code != 0 {
		t.Fatalf("tls-fingerprint failed: handled=%v code=%d out=%s", handled, code, out)
	}
	if !strings.Contains(out, "证书 SHA-256 指纹：\n  "+fp+"\n") {
		t.Fatalf("tls-fingerprint output missing fingerprint %q:\n%s", fp, out)
	}
	if !strings.Contains(out, "证书文件："+certPath+"\n") {
		t.Fatalf("tls-fingerprint output missing cert path %q:\n%s", certPath, out)
	}

	// 只读：跑完以后数据目录里的文件和跑之前一样
	after := snapshot(dir)
	if len(after) != len(before) {
		t.Fatalf("tls-fingerprint changed the datadir entries: before=%v after=%v", before, after)
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("tls-fingerprint modified %s", k)
		}
	}

	// 配置读得到、但没开内置 HTTPS：数据目录里留着的旧自签证书不是正在用的，照样报「没有启用」
	dir2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir2, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	certRaw, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	fallbackCert := filepath.Join(dir2, "data", web.SelfSignedCertFilename)
	if err := os.WriteFile(fallbackCert, certRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir2, "config.json"), []byte(`{"source":"auto"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if handled, code, _, errOut := runSubcmdWithAllIO(t, "", "tls-fingerprint", "--datadir", dir2); !handled || code == 0 || !strings.Contains(errOut, "当前没有启用内置 HTTPS") {
		t.Fatalf("TLS 没开时不该读旧的自签证书: handled=%v code=%d err=%s", handled, code, errOut)
	}

	// config.json 读不到时（真机上多半是没用 sudo）退到默认的自签证书位置（兜底分支）
	if err := os.Remove(filepath.Join(dir2, "config.json")); err != nil {
		t.Fatal(err)
	}
	handled, code, out2 := runSubcmdWithIO(t, "", "tls-fingerprint", "--datadir", dir2)
	if !handled || code != 0 {
		t.Fatalf("tls-fingerprint fallback failed: handled=%v code=%d out=%s", handled, code, out2)
	}
	if !strings.Contains(out2, "证书 SHA-256 指纹：\n  "+fp+"\n") || !strings.Contains(out2, "证书文件："+fallbackCert+"\n") {
		t.Fatalf("tls-fingerprint fallback output wrong:\n%s", out2)
	}

	// 数据目录里没有证书：报「当前没有启用内置 HTTPS」，且不建任何文件
	dir3 := t.TempDir()
	handled, code, _, errOut := runSubcmdWithAllIO(t, "", "tls-fingerprint", "--datadir", dir3)
	if !handled || code == 0 {
		t.Fatalf("tls-fingerprint without cert should fail: handled=%v code=%d", handled, code)
	}
	if !strings.Contains(errOut, "当前没有启用内置 HTTPS，没有证书指纹可查") {
		t.Fatalf("tls-fingerprint without cert error = %q", errOut)
	}
	if entries, err := os.ReadDir(dir3); err != nil || len(entries) != 0 {
		t.Fatalf("tls-fingerprint without cert must not create files: entries=%v err=%v", entries, err)
	}

	// 带位置参数报错
	if handled, code, _, errOut := runSubcmdWithAllIO(t, "", "tls-fingerprint", "--datadir", dir, "extra"); !handled || code == 0 || !strings.Contains(errOut, "不接受额外位置参数") {
		t.Fatalf("tls-fingerprint with positional arg should fail: handled=%v code=%d err=%s", handled, code, errOut)
	}

	// 证书文件里没有 CERTIFICATE 块：报「证书文件里没有找到证书」
	dir4 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir4, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir4, "data", web.SelfSignedCertFilename), []byte("not a pem\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if handled, code, _, errOut := runSubcmdWithAllIO(t, "", "tls-fingerprint", "--datadir", dir4); !handled || code == 0 || !strings.Contains(errOut, "证书文件里没有找到证书") {
		t.Fatalf("tls-fingerprint with non-cert file should fail: handled=%v code=%d err=%s", handled, code, errOut)
	}
}
