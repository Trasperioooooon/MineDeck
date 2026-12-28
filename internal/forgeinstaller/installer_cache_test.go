package forgeinstaller

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/app"
)

// 测试只在临时目录中复制依赖库，复用本包的原子复制函数。
func copyTestFile(_ context.Context, src, dst string) error {
	return copyFileAtomic(src, dst)
}

func makeFakeInstallerJar(t *testing.T, path string, files map[string][]byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// 老式安装器不认 --mirror，带上就退出（2026-12-22 真机：Forge 1.7.10、1.8.9、1.9.4 都装不上）；新的照旧带。
func TestInstallerArgsMirror(t *testing.T) {
	dir := t.TempDir()
	const legacy, modern = "forge-1.7.10-10.13.4.1614-1.7.10-installer.jar", "forge-1.20.1-47.4.10-installer.jar"
	makeFakeInstallerJar(t, filepath.Join(dir, legacy), map[string][]byte{
		"install_profile.json": []byte(`{"install":{"filePath":"forge-1.7.10-10.13.4.1614-1.7.10-universal.jar","minecraft":"1.7.10"},"versionInfo":{"id":"1.7.10-Forge","libraries":[{"name":"lzma:lzma:0.0.1"}]}}`),
	})
	makeFakeInstallerJar(t, filepath.Join(dir, modern), map[string][]byte{
		"install_profile.json": []byte(`{"spec":1,"version":"1.20.1-forge-47.4.10","libraries":[]}`),
	})
	oldBase := app.Base
	app.Base = t.TempDir()
	t.Cleanup(func() {
		_, _ = app.UpdateConfig(func(c *app.Config) error { c.Source = "auto"; return nil })
		app.Base = oldBase
	})
	for _, c := range []struct {
		source, jar string
		mirror      bool
	}{{"auto", legacy, false}, {"mirror", legacy, false}, {"official", legacy, false}, {"auto", modern, true}, {"mirror", modern, true}, {"official", modern, false}} {
		if _, err := app.UpdateConfig(func(cfg *app.Config) error { cfg.Source = c.source; return nil }); err != nil {
			t.Fatal(err)
		}
		args := installerArgs(dir, c.jar)
		if want := []string{"-jar", c.jar, "--installServer", "."}; !slices.Equal(args[:4], want) {
			t.Errorf("%s 的参数应以 %q 开头，实际 %q", c.jar, want, args)
		}
		if got := slices.Contains(args, "--mirror"); got != c.mirror {
			t.Errorf("下载源 %s，%s 带 --mirror：应为 %v，实际 %q", c.source, c.jar, c.mirror, args)
		}
	}
}

func TestForgeVanillaRelPath(t *testing.T) {
	tmp := t.TempDir()

	t.Run("读取 install_profile.json 的 serverJarPath 并展开占位符", func(t *testing.T) {
		jar := filepath.Join(tmp, "forge-1.20.1.jar")
		makeFakeInstallerJar(t, jar, map[string][]byte{
			"install_profile.json": []byte(`{"serverJarPath":"{ROOT}/libraries/net/minecraft/server/{MINECRAFT_VERSION}/server-{MINECRAFT_VERSION}.jar"}`),
		})
		got := VanillaRelPath(jar, "1.20.1")
		want := filepath.Join("libraries", "net", "minecraft", "server", "1.20.1", "server-1.20.1.jar")
		if got != want {
			t.Fatalf("ForgeVanillaRelPath = %q, want %q", got, want)
		}
	})

	// 真的 Forge 1.20.1 安装器写的是 {LIBRARY_DIR}（12-05 真机：以前没展开，原版服务端放进了一个叫「{LIBRARY_DIR}」的文件夹）
	t.Run("展开 {LIBRARY_DIR}", func(t *testing.T) {
		jar := filepath.Join(tmp, "forge-1.20.1-real.jar")
		makeFakeInstallerJar(t, jar, map[string][]byte{
			"install_profile.json": []byte(`{"serverJarPath":"{LIBRARY_DIR}/net/minecraft/server/{MINECRAFT_VERSION}/server-{MINECRAFT_VERSION}.jar"}`),
		})
		got := VanillaRelPath(jar, "1.20.1")
		want := filepath.Join("libraries", "net", "minecraft", "server", "1.20.1", "server-1.20.1.jar")
		if got != want {
			t.Fatalf("ForgeVanillaRelPath = %q, want %q", got, want)
		}
	})

	t.Run("不认识的占位符回退默认路径", func(t *testing.T) {
		jar := filepath.Join(tmp, "forge-unknown-placeholder.jar")
		makeFakeInstallerJar(t, jar, map[string][]byte{
			"install_profile.json": []byte(`{"serverJarPath":"{SOMETHING}/server-{MINECRAFT_VERSION}.jar"}`),
		})
		got := VanillaRelPath(jar, "1.20.4")
		want := filepath.Join("libraries", "net", "minecraft", "server", "1.20.4", "server-1.20.4.jar")
		if got != want {
			t.Fatalf("ForgeVanillaRelPath = %q, want %q", got, want)
		}
	})

	t.Run("自定义合法相对路径", func(t *testing.T) {
		jar := filepath.Join(tmp, "forge-custom.jar")
		makeFakeInstallerJar(t, jar, map[string][]byte{
			"install_profile.json": []byte(`{"serverJarPath":"{ROOT}/custom/mc-{MINECRAFT_VERSION}.jar"}`),
		})
		got := VanillaRelPath(jar, "1.21.1")
		want := filepath.Join("custom", "mc-1.21.1.jar")
		if got != want {
			t.Fatalf("ForgeVanillaRelPath = %q, want %q", got, want)
		}
	})

	t.Run("越界路径或缺失字段时回退默认路径", func(t *testing.T) {
		jar := filepath.Join(tmp, "forge-bad.jar")
		makeFakeInstallerJar(t, jar, map[string][]byte{
			"install_profile.json": []byte(`{"serverJarPath":"../escape/server.jar"}`),
		})
		got := VanillaRelPath(jar, "1.20.4")
		want := filepath.Join("libraries", "net", "minecraft", "server", "1.20.4", "server-1.20.4.jar")
		if got != want {
			t.Fatalf("ForgeVanillaRelPath = %q, want %q", got, want)
		}
	})
}

func TestInstallerLibraryCacheHarvestAndRestore(t *testing.T) {
	oldCache := app.CacheDir
	app.CacheDir = filepath.Join(t.TempDir(), "cache")
	t.Cleanup(func() { app.CacheDir = oldCache })

	goodData := []byte("valid library bytes for forge installer")
	goodSum := sha1.Sum(goodData)
	goodSHA1 := hex.EncodeToString(goodSum[:])

	badWantSHA1 := strings.Repeat("a", 40)

	prof, _ := json.Marshal(map[string]any{
		"libraries": []map[string]any{
			{"downloads": map[string]any{"artifact": map[string]any{"path": "com/example/good/1.0/good-1.0.jar", "sha1": goodSHA1}}},
			{"downloads": map[string]any{"artifact": map[string]any{"path": "com/example/corrupt/1.0/corrupt-1.0.jar", "sha1": badWantSHA1}}},
		},
	})

	dir1 := filepath.Join(t.TempDir(), "inst1")
	if err := os.MkdirAll(filepath.Join(dir1, "libraries", "com", "example", "good", "1.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir1, "libraries", "com", "example", "corrupt", "1.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	installer1 := filepath.Join(dir1, "forge-1.20.1-installer.jar")
	makeFakeInstallerJar(t, installer1, map[string][]byte{"install_profile.json": prof})
	if err := os.WriteFile(filepath.Join(dir1, "libraries", "com", "example", "good", "1.0", "good-1.0.jar"), goodData, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir1, "libraries", "com", "example", "corrupt", "1.0", "corrupt-1.0.jar"), []byte("truncated"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 回收时只收 SHA-1 通过的库，跳过坏文件
	if n := harvestInstalledLibraries(dir1, installer1); n != 1 {
		t.Fatalf("harvestInstalledLibraries = %d, want 1", n)
	}
	if _, err := os.Stat(filepath.Join(app.CacheDir, "libraries", "com", "example", "corrupt", "1.0", "corrupt-1.0.jar")); !os.IsNotExist(err) {
		t.Fatalf("校验失败的库不应进入共享缓存")
	}

	// 模拟失败后目录被删，第二次新建从共享缓存恢复
	_ = os.RemoveAll(dir1)
	dir2 := filepath.Join(t.TempDir(), "inst2")
	if err := os.MkdirAll(dir2, 0o755); err != nil {
		t.Fatal(err)
	}
	installer2 := filepath.Join(dir2, "forge-1.20.1-installer.jar")
	makeFakeInstallerJar(t, installer2, map[string][]byte{"install_profile.json": prof})

	if n := restoreCachedLibraries(context.Background(), nil, dir2, installer2, copyTestFile); n != 1 {
		t.Fatalf("restoreCachedLibraries = %d, want 1", n)
	}
	got, err := os.ReadFile(filepath.Join(dir2, "libraries", "com", "example", "good", "1.0", "good-1.0.jar"))
	if err != nil || string(got) != string(goodData) {
		t.Fatalf("恢复后的库内容不一致: err=%v got=%q", err, string(got))
	}
}

func TestPreserveInstallerLog(t *testing.T) {
	oldBase := app.Base
	app.Base = t.TempDir()
	t.Cleanup(func() { app.Base = oldBase })

	dir := filepath.Join(t.TempDir(), "failed-inst")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	logContent := "JVM info: failed downloading library\n"
	if err := os.WriteFile(filepath.Join(dir, "forge-1.20.1-installer.jar.log"), []byte(logContent), 0o644); err != nil {
		t.Fatal(err)
	}

	saved := PreserveLog(dir, "forge-1.20.1-installer.jar")
	if saved == "" {
		t.Fatalf("expected installer log to be preserved")
	}
	if !strings.HasPrefix(saved, filepath.Join(app.Base, "logs", "installer")) {
		t.Fatalf("unexpected log path: %q", saved)
	}
	// 删除原实例目录后，保留的日志仍在
	_ = os.RemoveAll(dir)
	got, err := os.ReadFile(saved)
	if err != nil || string(got) != logContent {
		t.Fatalf("preserved log unreadable or mismatched: err=%v got=%q", err, string(got))
	}
}
