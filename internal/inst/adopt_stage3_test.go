package inst

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/mcsrc"
)

func makePaperJarFile(t *testing.T, path string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for k, v := range map[string]string{
		"META-INF/MANIFEST.MF":   "Manifest-Version: 1.0\nMain-Class: io.papermc.paperclip.Main\n",
		"META-INF/versions.list": "0000\t1.21.4\tpaper-1.21.4.jar\n",
	} {
		w, err := zw.Create(k)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func makeFakeJavaExe(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "java"
	if runtime.GOOS == "windows" {
		name = "java.exe"
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAdoptScanMCSMNicknameAndDiskInfo(t *testing.T) {
	oldBase, oldServers := app.Base, app.ServersDir
	tmp := t.TempDir()
	app.Base = filepath.Join(tmp, "app")
	app.ServersDir = filepath.Join(app.Base, "servers")
	_ = os.MkdirAll(app.ServersDir, 0o755)
	t.Cleanup(func() { app.Base, app.ServersDir = oldBase, oldServers })

	// 构造 MCSManager 布局：InstanceData/<uuid> + InstanceConfig/<uuid>.json
	mcsmRoot := filepath.Join(tmp, "mcsm", "daemon", "data")
	uuid := "a1b2c3d4e5f6"
	srvDir := filepath.Join(mcsmRoot, "InstanceData", uuid)
	cfgDir := filepath.Join(mcsmRoot, "InstanceConfig")
	_ = os.MkdirAll(filepath.Join(srvDir, "world"), 0o755)
	_ = os.MkdirAll(cfgDir, 0o755)
	makePaperJarFile(t, filepath.Join(srvDir, "paper-1.21.4.jar"))
	_ = os.WriteFile(filepath.Join(srvDir, "server.properties"), []byte("server-port=25565\nlevel-name=world\n"), 0o644)
	_ = os.WriteFile(filepath.Join(srvDir, "eula.txt"), []byte("eula=true\n"), 0o644)
	_ = os.WriteFile(filepath.Join(srvDir, "world", "level.dat"), []byte("dummy"), 0o644)
	_ = os.WriteFile(filepath.Join(srvDir, "server-icon.png"), makeTestPNG(t, 64, 64), 0o644)
	_ = os.WriteFile(filepath.Join(cfgDir, uuid+".json"), []byte(`{"nickname":"社团二周目"}`), 0o644)

	m, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	sc, err := m.ScanAdoptWithRoot(srvDir, app.ServersDir)
	if err != nil {
		t.Fatalf("ScanAdoptWithRoot 失败: %v", err)
	}
	if sc.Name != "社团二周目" || sc.MCSMNickname != "社团二周目" {
		t.Fatalf("A3 应读取 MCSManager nickname「社团二周目」，实际 name=%q mcsm=%q", sc.Name, sc.MCSMNickname)
	}
	if !strings.HasPrefix(sc.Icon, "data:image/png;base64,") {
		t.Fatalf("应返回 server-icon.png 预览")
	}
	if len(sc.Worlds) != 1 || sc.Worlds[0].Folder != "world" {
		t.Fatalf("应识别 world 存档: %+v", sc.Worlds)
	}
	if sc.DirBytes <= 0 || sc.DiskDrive == "" {
		t.Fatalf("B3-14 应填充目录大小和盘符: dirBytes=%d drive=%q free=%d canCopy=%v", sc.DirBytes, sc.DiskDrive, sc.DiskFreeBytes, sc.CanCopy)
	}
}

func TestAdoptCopyModeLeavesSourceUntouched(t *testing.T) {
	oldBase, oldServers := app.Base, app.ServersDir
	tmp := t.TempDir()
	app.Base = filepath.Join(tmp, "app")
	app.ServersDir = filepath.Join(app.Base, "servers")
	_ = os.MkdirAll(app.ServersDir, 0o755)
	t.Cleanup(func() { app.Base, app.ServersDir = oldBase, oldServers })

	srcDir := filepath.Join(tmp, "old-server")
	_ = os.MkdirAll(filepath.Join(srcDir, "world"), 0o755)
	makePaperJarFile(t, filepath.Join(srcDir, "paper-1.21.4.jar"))
	_ = os.WriteFile(filepath.Join(srcDir, "server.properties"), []byte("server-port=25565\n"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "eula.txt"), []byte("eula=true\n"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "world", "level.dat"), []byte("world-data"), 0o644)
	fakeJava := makeFakeJavaExe(t, filepath.Join(tmp, "jdk"))

	m, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	id, err := m.AdoptAsync(AdoptReq{
		Dir:          srcDir,
		Name:         "复制接管服",
		Core:         mcsrc.CorePaper,
		MC:           "1.21.4",
		LaunchTarget: "jar:paper-1.21.4.jar",
		XmxMB:        2048,
		JavaMajor:    21,
		JavaPath:     fakeJava,
		EULA:         true,
		Place:        "copy",
	})
	if err != nil {
		t.Fatalf("AdoptAsync(copy) 失败: %v", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		sn := m.Tasks.Get(id).Snapshot()
		if sn.Ended {
			if sn.Err != "" {
				t.Fatalf("复制接管任务失败: %+v", sn)
			}
			if len(sn.Steps) != 4 || sn.Steps[0].Name != "复制服务器文件" {
				t.Fatalf("复制接管步骤不对: %+v", sn)
			}
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	got, err := m.Get("复制接管服")
	if err != nil {
		t.Fatalf("实例未登记: %v", err)
	}
	if got.Adopted {
		t.Fatal("复制接管后的实例 Adopted 应为 false（MineDeck 托管副本）")
	}
	if !CoreForeignOf(got.SettingsSnapshot()) {
		t.Fatal("复制来的核心不是 MineDeck 装的：重新安装核心时要多一句提醒（CoreForeign）")
	}
	if sameDir(realPath(got.Dir), realPath(srcDir)) {
		t.Fatalf("复制接管目录应位于 ServersDir 下而非原目录: %s", got.Dir)
	}
	if _, err := os.Stat(filepath.Join(srcDir, "instance.json")); !os.IsNotExist(err) {
		t.Fatalf("原目录不应被写入 instance.json: err=%v", err)
	}
	if b, err := os.ReadFile(filepath.Join(got.Dir, "world", "level.dat")); err != nil || string(b) != "world-data" {
		t.Fatalf("目标目录应完整复制 world/level.dat: %q, %v", string(b), err)
	}
}
