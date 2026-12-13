//go:build !windows

package main

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/tunnel"
	"minedeck/internal/web"
)

// TestRuntimeCLISubcommandsOverLocalSockInPublicMode 在真实 Unix local.sock + .minedeck.lock 持锁运行态下，
// 验证 public 模式下 auth-unban（位置参数先于 --datadir）、tls-regen（保留既有 AllowedHosts 与热重载）和 config 单写者链路。
func TestRuntimeCLISubcommandsOverLocalSockInPublicMode(t *testing.T) {
	saveCLIEnv(t)
	dir, err := os.MkdirTemp("", "mdcli-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	strongPw := "Str0ng!Runtime#2026"

	// 先离线完成 public setup
	handled, code, out := runSubcmdWithIO(t, strongPw+"\n",
		"setup", "--datadir", dir, "--accept-tos", "--password-stdin",
		"--mode", "public", "--host", "203.0.113.5",
	)
	if !handled || code != 0 {
		t.Fatalf("initial setup failed: handled=%v code=%d out=%s", handled, code, out)
	}

	// 模拟运行中的主服务：持有 .minedeck.lock 并启动 0600 local.sock（public 模式）
	relLock, acquired, err := acquireSingleInstance(dir)
	if err != nil || !acquired {
		t.Fatalf("acquireSingleInstance failed: acquired=%v err=%v", acquired, err)
	}
	defer relLock()

	app.SetDataDir(dir)
	if err := app.Init(); err != nil {
		t.Fatal(err)
	}
	app.SetStorageReady(true)
	app.RuntimeListenMode = app.ListenModePublic
	app.RuntimeTLS = true
	if _, err := web.LoadOrCreateLocalToken(); err != nil {
		t.Fatal(err)
	}
	cfg := app.GetConfig()
	reloader, err := web.NewCertReloader(cfg.TLSCertFile, cfg.TLSKeyFile)
	if err != nil {
		t.Fatal(err)
	}
	web.SetActiveCertReloader(reloader)
	t.Cleanup(func() { web.SetActiveCertReloader(nil) })

	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	aiSvc := catalog.NewAI()
	reg := catalog.New(catalog.Env{Mgr: mgr, Tun: tun, AI: aiSvc, Port: 27333, Token: web.CurrentLocalToken()})
	asst := catalog.NewAssistant(reg, aiSvc, web.CurrentLocalToken())
	handler := web.New(mgr, tun, reg, asst)

	_, stopSock, err := startLocalSocketServer(handler)
	if err != nil {
		t.Fatal(err)
	}
	defer stopSock()

	// 1. public 运行态下 auth-unban 位置参数先于 --datadir 必须经 local.sock 成功返回 0
	handled, code, unbanOut := runSubcmdWithIO(t, "", "auth-unban", "all", "--datadir", dir)
	if !handled || code != 0 || !strings.Contains(unbanOut, "target=all") {
		t.Fatalf("runtime auth-unban all --datadir failed in public mode: handled=%v code=%d out=%s", handled, code, unbanOut)
	}

	// 2. public 运行态下无参 tls-regen 经 /_local/tls-regen 单写者更新：不得抹除 203.0.113.5 且热重载生效
	handled, code, regenOut := runSubcmdWithIO(t, "", "tls-regen", "--datadir", dir)
	if !handled || code != 0 || !strings.Contains(regenOut, "热加载") {
		t.Fatalf("runtime tls-regen without --host failed: handled=%v code=%d out=%s", handled, code, regenOut)
	}
	certPEM, err := os.ReadFile(app.GetConfig().TLSCertFile)
	if err != nil {
		t.Fatal(err)
	}
	blk, _ := pem.Decode(certPEM)
	cert, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	has203 := false
	for _, ip := range cert.IPAddresses {
		if ip.String() == "203.0.113.5" {
			has203 = true
		}
	}
	if !has203 {
		t.Fatalf("runtime tls-regen dropped original SAN 203.0.113.5: %v", cert.IPAddresses)
	}

	// 带新 --host 重签：必须与既有 AllowedHosts 合并去重，不覆盖 203.0.113.5
	handled, code, regen2Out := runSubcmdWithIO(t, "", "tls-regen", "--datadir", dir, "--host", "panel.example.com")
	if !handled || code != 0 {
		t.Fatalf("runtime tls-regen --host failed: handled=%v code=%d out=%s", handled, code, regen2Out)
	}
	gotAllowed := app.GetConfig().AllowedHosts
	wantAllowed := map[string]bool{"203.0.113.5": false, "203.0.113.5:27333": false, "panel.example.com": false, "panel.example.com:27333": false}
	for _, h := range gotAllowed {
		if _, ok := wantAllowed[h]; ok {
			wantAllowed[h] = true
		}
	}
	for k, ok := range wantAllowed {
		if !ok {
			t.Fatalf("runtime tls-regen AllowedHosts missing %q: %v", k, gotAllowed)
		}
	}

	// 3. public 运行态下 minedeck config 经 /_local/config 单写者修改内存态与 0600 磁盘配置
	newSrv := filepath.Join(dir, "runtime-srv")
	newBak := filepath.Join(dir, "runtime-bak")
	handled, code, cfgOut := runSubcmdWithIO(t, "",
		"config", "--datadir", dir,
		"--allow-local-ai-url=true",
		"--servers-dir", newSrv,
		"--backups-dir", newBak,
	)
	if !handled || code != 0 {
		t.Fatalf("runtime config subcommand failed: handled=%v code=%d out=%s", handled, code, cfgOut)
	}
	liveCfg := app.GetConfig()
	if !liveCfg.AllowLocalAIURL || liveCfg.ServersDir != newSrv || liveCfg.BackupsDir != newBak {
		t.Fatalf("runtime config did not update live server config: %+v", liveCfg)
	}
	st, err := os.Stat(app.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("config.json perm=%o want 0600", st.Mode().Perm())
	}
	if !app.AllowLocalAIURL() {
		t.Fatal("app.AllowLocalAIURL() must become true after runtime minedeck config --allow-local-ai-url=true")
	}

	// 4. public 运行态下 minedeck token-reset 经 /_local/token-reset 轮换后，既有 Redactor 立即脱敏新令牌
	origTok := web.CurrentLocalToken()
	redactor := catalog.NewRedactor(origTok)
	handled, code, tokOut := runSubcmdWithIO(t, "", "token-reset", "--datadir", dir)
	if !handled || code != 0 {
		t.Fatalf("runtime token-reset failed: handled=%v code=%d out=%s", handled, code, tokOut)
	}
	newTok := web.CurrentLocalToken()
	if newTok == "" || newTok == origTok {
		t.Fatalf("token-reset did not rotate token: orig=%q new=%q", origTok, newTok)
	}
	if got := redactor.Text("X-Token=" + newTok); got != "X-Token=***" || strings.Contains(got, newTok) {
		t.Fatalf("Redactor failed to mask rotated token after minedeck token-reset: got %q", got)
	}
}

// TestUnixRootRefusesNonRootDataDirBeforeLockOrWrite 验证类 Unix 下以 root 操作非 root 属主的数据目录时，
// setup、passwd、config、tls-regen、token-reset、auth-unban 均在触碰 .minedeck.lock 或写任何文件前立即拒绝并提示 sudo -u 降权命令。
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
		handled, code, out := runSubcmdWithIO(t, tc.stdin, tc.args...)
		if !handled || code == 0 {
			t.Fatalf("%s must fail when root targets non-root owned datadir: handled=%v code=%d out=%s", tc.name, handled, code, out)
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatalf("%s created/modified files inside datadir despite owner protection: %v", tc.name, entries)
		}
	}

	// 验证 user.LookupId 解析不到用户名时自动退回 #UID 提示
	cliLookupUserFn = func(uid int) string { return "" }
	err = ensureDataDirOwnerForRoot(dir, "config")
	if err == nil || !strings.Contains(err.Error(), "sudo -u #1000 minedeck config") {
		t.Fatalf("expected #1000 fallback guidance, got %v", err)
	}
}
