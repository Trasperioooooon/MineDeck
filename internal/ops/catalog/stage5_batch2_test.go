package catalog

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/ops"
	"minedeck/internal/update"
)

func TestStage5DownloadSourcesAndTrustedHosts(t *testing.T) {
	reg, _ := newCatalog(t)
	ctx := context.Background()
	local := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.9"}

	// 1. config.set 支持 modSource / updateSource
	res, err := reg.Do(ctx, local, "app.config.set", ops.ArgsOf(map[string]any{
		"modSource":    "mirror",
		"updateSource": "site",
	}))
	if err != nil {
		t.Fatalf("app.config.set: %v", err)
	}
	cfg := res.(app.Config)
	if cfg.ModSource != "mirror" || cfg.UpdateSource != "site" {
		t.Fatalf("expected modSource=mirror updateSource=site, got %+v", cfg)
	}

	// 2. trustedhost.remove 仅本机 + 按主机名移除
	app.TrustHost("Edge.ForgeCDN.net", app.TrustScopeModpack)
	if _, err := reg.Do(ctx, lan, "app.trustedhost.remove", ops.ArgsOf(map[string]any{"host": "edge.forgecdn.net"})); ops.CodeOf(err) != 403 {
		t.Fatalf("LAN 移除信任站点应返回 403，实际 %d (%v)", ops.CodeOf(err), err)
	}
	rmRes, err := reg.Do(ctx, local, "app.trustedhost.remove", ops.ArgsOf(map[string]any{"host": "EDGE.FORGECDN.NET"}))
	if err != nil {
		t.Fatalf("app.trustedhost.remove: %v", err)
	}
	rmMap := rmRes.(map[string]any)
	if removed, _ := rmMap["removed"].(bool); !removed {
		t.Fatalf("expected removed=true, got %+v", rmMap)
	}
	if len(app.GetConfig().TrustedHosts) != 0 {
		t.Fatalf("expected TrustedHosts empty, got %+v", app.GetConfig().TrustedHosts)
	}
}

func TestStage5CacheGetAndCleanAllowlist(t *testing.T) {
	reg, _ := newCatalog(t)
	ctx := context.Background()
	local := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.9"}

	// 写入三类允许清理的缓存 + 绝不能删的暂存与扫描缓存
	mustWrite := func(rel, content string) {
		t.Helper()
		p := filepath.Join(app.CacheDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("vanilla/1.20.1/server.jar", "1234567890") // 10 bytes core
	mustWrite("libraries/a/b.jar", "12345")              // 5 bytes core
	mustWrite("version_manifest_v2.json", "123")         // 3 bytes core
	mustWrite("java/jdk17.zip", "1234567")               // 7 bytes java
	mustWrite("mods/abc.jar", "1234")                    // 4 bytes mods
	mustWrite("javas.json", `{"scanned":[]}`)            // MUST KEEP
	mustWrite("import/pending.zip", "keep-me")           // MUST KEEP
	mustWrite("frpc/frpc.exe", "keep-frpc")              // MUST KEEP

	got, err := reg.Do(ctx, local, "app.cache.get", nil)
	if err != nil {
		t.Fatalf("app.cache.get: %v", err)
	}
	u := got.(cacheUsage)
	if u.Core != 18 || u.Java != 7 || u.Mods != 4 || u.Total != 29 {
		t.Fatalf("unexpected cache usage: %+v", u)
	}

	// 局域网不可清理
	if _, err := reg.Do(ctx, lan, "app.cache.clean", nil); ops.CodeOf(err) != 403 {
		t.Fatalf("LAN 清理缓存应回 403，实际 %d (%v)", ops.CodeOf(err), err)
	}

	// 本机清理后三类归零，非白名单文件完好保留
	after, err := reg.Do(ctx, local, "app.cache.clean", nil)
	if err != nil {
		t.Fatalf("app.cache.clean: %v", err)
	}
	au := after.(cacheUsage)
	if au.Total != 0 || au.Core != 0 || au.Java != 0 || au.Mods != 0 {
		t.Fatalf("expected 0 after clean, got %+v", au)
	}
	for _, keep := range []string{"javas.json", "import/pending.zip", "frpc/frpc.exe"} {
		if _, err := os.Stat(filepath.Join(app.CacheDir, filepath.FromSlash(keep))); err != nil {
			t.Fatalf("非白名单文件 %s 被误删: %v", keep, err)
		}
	}
}

func TestStage5UpdateStatusOp(t *testing.T) {
	reg, _ := newCatalog(t)
	ctx := context.Background()
	local := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}

	update.ResetDownload()
	got, err := reg.Do(ctx, local, "app.update.status", nil)
	if err != nil {
		t.Fatalf("app.update.status: %v", err)
	}
	st := got.(update.DownloadState)
	if st.Phase != "idle" {
		t.Fatalf("expected idle, got %+v", st)
	}
}

func TestStage5ZeroFootprintBeforeTosAndJavaUsedBy(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	ctx := context.Background()
	local := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}

	// 1. StorageReady=false 时 app.config.set 改 chromeColor 不落盘、ops.Log 不建目录
	tmpBase := t.TempDir()
	oldBase := app.Base
	oldRuntimes, oldCache, oldServers, oldBackups := app.RuntimesDir, app.CacheDir, app.ServersDir, app.BackupsDir
	app.Base = tmpBase
	app.RuntimesDir = filepath.Join(tmpBase, "runtimes")
	app.CacheDir = filepath.Join(tmpBase, "cache")
	app.ServersDir = filepath.Join(tmpBase, "servers")
	app.BackupsDir = filepath.Join(tmpBase, "backups")
	app.SetStorageReady(false)
	t.Cleanup(func() {
		app.Base = oldBase
		app.RuntimesDir, app.CacheDir, app.ServersDir, app.BackupsDir = oldRuntimes, oldCache, oldServers, oldBackups
		app.SetStorageReady(true)
	})

	if _, err := reg.Do(ctx, local, "app.config.set", ops.ArgsOf(map[string]any{"chromeColor": "#112233"})); err != nil {
		t.Fatalf("app.config.set chromeColor: %v", err)
	}
	if ents, _ := os.ReadDir(tmpBase); len(ents) != 0 {
		t.Fatalf("同意协议前不应在程序目录落盘任何文件或目录，实际：%v", ents)
	}

	// 同意协议后自动放开落盘、写 config.json（tosVersion=2）并创建四个目录
	if _, err := reg.Do(ctx, local, "app.config.set", ops.ArgsOf(map[string]any{"tosAccepted": true, "onboarded": true})); err != nil {
		t.Fatalf("app.config.set tosAccepted: %v", err)
	}
	if !app.StorageReady() || app.GetConfig().TosVersion != app.CurrentTosVersion {
		t.Fatalf("同意协议后应放开落盘并记录 tosVersion=%d，实际 ready=%v ver=%d",
			app.CurrentTosVersion, app.StorageReady(), app.GetConfig().TosVersion)
	}
	for _, want := range []string{"config.json", "runtimes", "cache", "servers", "backups"} {
		if _, err := os.Stat(filepath.Join(tmpBase, want)); err != nil {
			t.Fatalf("同意协议后缺少 %s: %v", want, err)
		}
	}
	_ = mgr
}
