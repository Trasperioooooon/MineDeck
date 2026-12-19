package main

import (
	"strings"
	"testing"
)

// TestConfigPublicHostCmd 命令行 minedeck config --public-host：能写、能清、坏值被拒（与网页端同一个校验函数），
// 走 --servers-dir 同一条路（离线单写者分支直接写 config.json）。
func TestConfigPublicHostCmd(t *testing.T) {
	saveCLIEnv(t)
	dir := t.TempDir()

	// 写进去
	handled, code, out := runSubcmdWithIO(t, "", "config", "--datadir", dir, "--public-host", "mc.example.com")
	if !handled || code != 0 {
		t.Fatalf("config --public-host failed: handled=%v code=%d out=%s", handled, code, out)
	}
	if !strings.Contains(out, `publicHost="mc.example.com"`) {
		t.Fatalf("config output missing changed list: %s", out)
	}
	if cfg, ok := readConfigReadOnly(dir); !ok || cfg.PublicHost != "mc.example.com" {
		t.Fatalf("publicHost not persisted into config.json: ok=%v cfg=%+v", ok, cfg)
	}

	// 首尾空白按 NormServerAddr 的规矩去掉
	if handled, code, _ := runSubcmdWithIO(t, "", "config", "--datadir", dir, "--public-host", "  mc.example.com  "); !handled || code != 0 {
		t.Fatalf("config --public-host with surrounding spaces failed: handled=%v code=%d", handled, code)
	}
	if cfg, _ := readConfigReadOnly(dir); cfg.PublicHost != "mc.example.com" {
		t.Fatalf("publicHost should be trimmed, got %q", cfg.PublicHost)
	}

	// IPv6 方括号按 NormServerAddr 的规矩去掉
	if handled, code, _ := runSubcmdWithIO(t, "", "config", "--datadir", dir, "--public-host", "[2001:db8::1]"); !handled || code != 0 {
		t.Fatalf("config --public-host IPv6 failed: handled=%v code=%d", handled, code)
	}
	if cfg, _ := readConfigReadOnly(dir); cfg.PublicHost != "2001:db8::1" {
		t.Fatalf("publicHost should drop IPv6 brackets, got %q", cfg.PublicHost)
	}

	// 空串清掉
	handled, code, out = runSubcmdWithIO(t, "", "config", "--datadir", dir, "--public-host", "")
	if !handled || code != 0 {
		t.Fatalf("config --public-host \"\" failed: handled=%v code=%d out=%s", handled, code, out)
	}
	if cfg, _ := readConfigReadOnly(dir); cfg.PublicHost != "" {
		t.Fatalf("publicHost should be cleared, got %q", cfg.PublicHost)
	}

	// 坏值被拒：带协议、带端口、带路径、中间有空格；拒绝后配置不动
	for _, bad := range []string{"http://mc.example.com", "mc.example.com:25565", "mc.example.com/x", "mc .example.com"} {
		if handled, code, _ := runSubcmdWithIO(t, "", "config", "--datadir", dir, "--public-host", bad); !handled || code == 0 {
			t.Fatalf("config --public-host %q should be rejected: handled=%v code=%d", bad, handled, code)
		}
	}
	if cfg, _ := readConfigReadOnly(dir); cfg.PublicHost != "" {
		t.Fatalf("rejected values must not change publicHost, got %q", cfg.PublicHost)
	}

	// 无参 config 的提示里带 --public-host
	if handled, code, _, errOut := runSubcmdWithAllIO(t, "", "config", "--datadir", dir); !handled || code == 0 || !strings.Contains(errOut, "--public-host") {
		t.Fatalf("config with no options should fail and mention --public-host: handled=%v code=%d err=%s", handled, code, errOut)
	}
}
