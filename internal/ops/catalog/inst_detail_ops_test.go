package catalog

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
	"minedeck/internal/serverprops"
)

func TestCleanPropAllowsMOTDNewlineOnly(t *testing.T) {
	k, v := cleanProp(serverprops.KV{Key: "motd", Value: "第一行\r\n第二行"})
	if k != "motd" || v != "第一行\n第二行" {
		t.Fatalf("motd 应保留规整后的换行，实际 k=%q v=%q", k, v)
	}
	k2, v2 := cleanProp(serverprops.KV{Key: "server-port", Value: "25565\nenable-rcon=true"})
	if k2 != "server-port" || v2 != "25565 enable-rcon=true" {
		t.Fatalf("非 motd 键应继续将换行替换为空格，实际 k=%q v=%q", k2, v2)
	}
}

func TestStage4BackupSaveAsOp(t *testing.T) {
	old := []string{app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir}
	t.Cleanup(func() {
		app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir = old[0], old[1], old[2], old[3], old[4]
	})
	base := t.TempDir()
	app.Base = base
	app.ServersDir = filepath.Join(base, "servers")
	app.BackupsDir = filepath.Join(base, "backups")
	app.CacheDir = filepath.Join(base, "cache")
	app.RuntimesDir = filepath.Join(base, "runtimes")
	if _, err := app.UpdateConfig(func(c *app.Config) error { *c = app.Config{Source: "auto"}; return nil }); err != nil {
		t.Fatal(err)
	}

	srvDir := filepath.Join(app.ServersDir, "测试服")
	if err := os.MkdirAll(filepath.Join(srvDir, "world"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srvDir, "world", "level.dat"), []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srvDir, "instance.json"), []byte(`{"name":"测试服","core":"paper","mc":"1.21.4","xmxMb":2048,"xmsMb":1024}`), 0o644); err != nil {
		t.Fatal(err)
	}
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	file, err := mgr.CreateBackup("测试服", "前")
	if err != nil {
		t.Fatal(err)
	}
	reg := New(Env{Mgr: mgr, Port: 27333})

	origHas, origSave := stage4HasWindow, stage4SaveFile
	t.Cleanup(func() {
		stage4HasWindow = origHas
		stage4SaveFile = origSave
	})

	local := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}

	// 0. Linux 无界面版（经 SSH 转发打开的管理页是本机）：不弹另存为，回 fallback 让前端改走浏览器下载，
	// 就算 stage4HasWindow 说有窗口也一样；备份名照样先查，坏名字 400、不存在 404
	t.Run("linux", func(t *testing.T) {
		t.Cleanup(SetForceLinuxPlatformForTest(true))
		stage4HasWindow = func() bool { return true }
		stage4SaveFile = func(string, string, func(string, ...any)) (string, error) {
			t.Fatal("Linux 上不该弹另存为对话框")
			return "", nil
		}
		res, err := reg.Do(context.Background(), local, "instance.backup.saveas", ops.ArgsOf(map[string]any{"inst": "测试服", "file": file}))
		if err != nil {
			t.Fatalf("Linux 上应回 fallback，不该报错：%v", err)
		}
		if m := res.(map[string]any); m["fallback"] != true || m["saved"] != false {
			t.Fatalf("Linux 上应返回 fallback:true，实际 %#v", m)
		}
		if _, err := reg.Do(context.Background(), local, "instance.backup.saveas", ops.ArgsOf(map[string]any{"inst": "测试服", "file": "../x.zip"})); ops.CodeOf(err) != 400 {
			t.Fatalf("Linux 上坏的备份名应 400：%v", err)
		}
		if _, err := reg.Do(context.Background(), local, "instance.backup.saveas", ops.ArgsOf(map[string]any{"inst": "测试服", "file": "nope.zip"})); ops.CodeOf(err) != 404 {
			t.Fatalf("Linux 上不存在的备份应 404：%v", err)
		}
	})

	// 以下是有桌面窗口的系统（Windows、Mac）；在 Linux 上跑时也按非无界面版来
	t.Cleanup(SetForceLinuxPlatformForTest(false))

	// 1. 非桌面窗口返回 fallback: true
	stage4HasWindow = func() bool { return false }
	stage4SaveFile = origSave
	res, err := reg.Do(context.Background(), local, "instance.backup.saveas", ops.ArgsOf(map[string]any{"inst": "测试服", "file": file}))
	if err != nil {
		t.Fatalf("fallback 调用出错: %v", err)
	}
	if m := res.(map[string]any); m["fallback"] != true {
		t.Fatalf("应返回 fallback:true，实际 %#v", m)
	}

	// 2. 桌面窗口取消返回 cancelled: true
	stage4HasWindow = func() bool { return true }
	stage4SaveFile = func(string, string, func(string, ...any)) (string, error) { return "", nil }
	res, err = reg.Do(context.Background(), local, "instance.backup.saveas", ops.ArgsOf(map[string]any{"inst": "测试服", "file": file}))
	if err != nil {
		t.Fatalf("取消调用出错: %v", err)
	}
	if m := res.(map[string]any); m["cancelled"] != true {
		t.Fatalf("应返回 cancelled:true，实际 %#v", m)
	}

	// 3. 桌面窗口选中路径，文件落盘成功
	outPath := filepath.Join(t.TempDir(), "out.zip")
	stage4SaveFile = func(string, string, func(string, ...any)) (string, error) { return outPath, nil }
	res, err = reg.Do(context.Background(), local, "instance.backup.saveas", ops.ArgsOf(map[string]any{"inst": "测试服", "file": file}))
	if err != nil {
		t.Fatalf("另存为失败: %v", err)
	}
	if m := res.(map[string]any); m["saved"] != true || m["path"] != outPath {
		t.Fatalf("另存为结果不对: %#v", m)
	}
	if st, err := os.Stat(outPath); err != nil || st.Size() == 0 {
		t.Fatalf("另存为文件未落盘: %v", err)
	}
}
