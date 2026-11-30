package catalog

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
)

func withFakeMemProbe(t *testing.T, total, avail, proc int) {
	t.Helper()
	old := memProbe
	t.Cleanup(func() { memProbe = old })
	memProbe.total = func() int { return total }
	memProbe.avail = func() int { return avail }
	memProbe.proc = func(int) int { return proc }
}

func TestMemCapCalculationAndFallback(t *testing.T) {
	c := &cat{}

	withFakeMemProbe(t, 16384, 7900, 0)
	info := c.memCapFor("")
	if info.CapMB != 7680 || info.RAMMB != 16384 || info.AvailMB != 7900 || info.AvailUnknown {
		t.Fatalf("unexpected normal memcap: %+v", info)
	}

	// 可用内存不足 512 MB 时最少给 512 MB
	withFakeMemProbe(t, 4096, 300, 0)
	info = c.memCapFor("")
	if info.CapMB != 512 {
		t.Fatalf("want floor cap 512, got %+v", info)
	}

	// 可用内存读不到（<=0）时按 max(512, ramMb - 2048) 兜底
	withFakeMemProbe(t, 16384, 0, 0)
	info = c.memCapFor("")
	if !info.AvailUnknown || info.CapMB != 14336 || info.AvailMB != 0 {
		t.Fatalf("unexpected fallback memcap: %+v", info)
	}

	// 默认内存：未传时取 min(2048, capMb)
	withFakeMemProbe(t, 4096, 1200, 0)
	got, err := c.defaultOrCheckMem(0)
	if err != nil || got != 1024 {
		t.Fatalf("defaultOrCheckMem(0) = (%d, %v), want (1024, nil)", got, err)
	}
	if _, err := c.defaultOrCheckMem(2048); err == nil {
		t.Fatalf("expected error when xmxMb > capMb")
	}
}

func TestMemCapEnforcementOnCreateAndSettings(t *testing.T) {
	old := []string{app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir}
	t.Cleanup(func() {
		app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir = old[0], old[1], old[2], old[3], old[4]
	})
	app.Base = t.TempDir()
	app.ServersDir = filepath.Join(app.Base, "servers")
	app.BackupsDir = filepath.Join(app.Base, "backups")
	app.CacheDir = filepath.Join(app.Base, "cache")
	app.RuntimesDir = filepath.Join(app.Base, "runtimes")
	if _, err := app.UpdateConfig(func(c *app.Config) error { *c = app.Config{Source: "auto"}; return nil }); err != nil {
		t.Fatal(err)
	}

	// 预先放一台原本分配 8192 MB 的实例，模拟升级/内存紧张后的已有超上限服务器
	dir := filepath.Join(app.ServersDir, "big")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(inst.Settings{
		Name: "big", Core: "paper", MC: "1.21.4", JavaMajor: 21, JavaPath: filepath.Join(app.Base, "java.exe"),
		XmxMB: 8192, XmsMB: 1024, LaunchTarget: "jar:server.jar",
	})
	if err := os.WriteFile(filepath.Join(dir, "instance.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}

	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mgr.ShutdownAll(time.Second) })

	// 设定当前可用内存 6400 MB → 硬上限 6144 MB (6 GB)
	withFakeMemProbe(t, 16384, 6400, 0)

	reg := New(Env{Mgr: mgr, Port: 27333})
	ctx := context.Background()
	ui := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}

	// 1) app.memcap 返回 6144
	res, err := reg.Do(ctx, ui, "app.memcap", ops.Args(`{}`))
	if err != nil {
		t.Fatalf("app.memcap failed: %v", err)
	}
	mc, ok := res.(MemCapInfo)
	if !ok || mc.CapMB != 6144 {
		t.Fatalf("app.memcap = %#v, want CapMB=6144", res)
	}

	// 2) 新建超上限被拦（400）
	_, err = reg.Do(ctx, ui, "instance.create", ops.Args(`{"name":"new1","core":"paper","mc":"1.21.4","xmxMb":8192,"eula":true}`))
	if err == nil || !strings.Contains(err.Error(), "6 GB") {
		t.Fatalf("expected over-cap error mentioning 6 GB, got: %v", err)
	}

	// 3) 接管超上限被拦（400）
	_, err = reg.Do(ctx, ui, "instance.adopt", ops.Args(`{"dir":"C:\\nope","name":"ad1","core":"paper","mc":"1.21.4","launchTarget":"jar:a.jar","xmxMb":7168}`))
	if err == nil || !strings.Contains(err.Error(), "6 GB") {
		t.Fatalf("expected over-cap error on adopt, got: %v", err)
	}

	// 4) 已有超上限实例（8192 MB）仅改 JVM 参数、不动 xmxMb（传 0 或原值 8192）均放行
	if _, err := reg.Do(ctx, ui, "instance.settings.set", ops.Args(`{"inst":"big","xmxMb":0,"extraJvm":["-XX:+UseG1GC"]}`)); err != nil {
		t.Fatalf("updating non-mem settings with xmxMb=0 should pass: %v", err)
	}
	if _, err := reg.Do(ctx, ui, "instance.settings.set", ops.Args(`{"inst":"big","xmxMb":8192,"consoleEncoding":"utf-8"}`)); err != nil {
		t.Fatalf("updating non-mem settings with unchanged xmxMb=8192 should pass: %v", err)
	}

	// 5) 改动 xmxMb 且仍超上限（如改为 7168）被拦；preview 也拦
	if _, err := reg.Do(ctx, ui, "instance.settings.set", ops.Args(`{"inst":"big","xmxMb":7168}`)); err == nil || !strings.Contains(err.Error(), "6 GB") {
		t.Fatalf("changing xmxMb to over-cap should fail, got: %v", err)
	}
	if _, err := reg.Do(ctx, ui, "instance.settings.preview", ops.Args(`{"inst":"big","xmxMb":7168}`)); err == nil || !strings.Contains(err.Error(), "6 GB") {
		t.Fatalf("preview over-cap xmxMb should fail, got: %v", err)
	}

	// 6) 降到上限以内（6144）放行
	if _, err := reg.Do(ctx, ui, "instance.settings.set", ops.Args(`{"inst":"big","xmxMb":6144}`)); err != nil {
		t.Fatalf("lowering xmxMb to cap 6144 should pass: %v", err)
	}
}
