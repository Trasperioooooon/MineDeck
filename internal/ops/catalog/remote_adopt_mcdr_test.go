package catalog

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/ops"
)

// Linux 远程只收 imports 下一级的文件夹；选中 MCDR 根目录会被拦下、叫人改选里面的游戏文件夹。
// 这里核对放开的那一种两层写法：只有 imports/<MCDR 根目录>/<它 working_directory 指的那一层> 能过，别的两层照旧 403。
func TestRemoteAdoptMCDRGameDirUnderImports(t *testing.T) {
	forceLinuxPlatform(t)
	reg, mgr := newCatalogMgr(t)
	seedPortableJavaStub(t, 21)
	ctx := context.Background()
	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "198.51.100.12", SessionID: "s-mcdr", RemoteAdmin: true}
	importsDir := filepath.Join(app.Base, "imports")

	gameDir := func(dir string) {
		t.Helper()
		writeTestJar(t, filepath.Join(dir, "server.jar"), map[string]string{
			"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nMain-Class: net.minecraft.bundler.Main\r\n\r\n",
			"version.json":         `{"id":"1.21.1","java_version":21}`,
		})
		if err := os.WriteFile(filepath.Join(dir, "eula.txt"), []byte("eula=true\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mcdrRoot := func(root, working string) {
		t.Helper()
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
		cfg := "start_command: java -jar server.jar nogui\nhandler: vanilla_handler\nplugin_directories:\n- plugins\n"
		if working != "" {
			cfg = "working_directory: " + working + "\n" + cfg
		}
		if err := os.WriteFile(filepath.Join(root, "config.yml"), []byte(cfg), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// MCDR 根目录 mcdr1，working_directory 写明 server；mcdr2 没写，默认也是 server
	mcdrRoot(filepath.Join(importsDir, "mcdr1"), "server")
	gameDir(filepath.Join(importsDir, "mcdr1", "server"))
	if err := os.MkdirAll(filepath.Join(importsDir, "mcdr1", "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	mcdrRoot(filepath.Join(importsDir, "mcdr2"), "")
	gameDir(filepath.Join(importsDir, "mcdr2", "server"))
	// working_directory 是 . 的（游戏文件就在根目录）、指到两层下面的，都不放开第二层
	mcdrRoot(filepath.Join(importsDir, "mcdr3"), ".")
	gameDir(filepath.Join(importsDir, "mcdr3", "server"))
	mcdrRoot(filepath.Join(importsDir, "mcdr4"), "a/b")
	gameDir(filepath.Join(importsDir, "mcdr4", "a", "b"))
	// 不是 MCDR 的普通文件夹，下面也有一台服务器
	gameDir(filepath.Join(importsDir, "plain", "server"))

	for _, ok := range []struct{ in, want string }{
		{"imports/mcdr1/server", filepath.Join(importsDir, "mcdr1", "server")},
		{"imports/mcdr1/server/", filepath.Join(importsDir, "mcdr1", "server")},
		{`imports\mcdr1\server`, filepath.Join(importsDir, "mcdr1", "server")},
		{filepath.Join(importsDir, "mcdr1", "server"), filepath.Join(importsDir, "mcdr1", "server")},
		{"imports/mcdr2/server", filepath.Join(importsDir, "mcdr2", "server")},
	} {
		got, err := validateRemoteAdoptDir(ok.in)
		if err != nil {
			t.Fatalf("validateRemoteAdoptDir(%q) 应放行：%v", ok.in, err)
		}
		if got != filepath.Clean(ok.want) {
			t.Fatalf("validateRemoteAdoptDir(%q) = %q，应为 %q", ok.in, got, ok.want)
		}
	}
	for _, bad := range []string{
		"imports/mcdr1/other",           // 是 MCDR 根目录，但不是 working_directory 指的那一层
		"imports/mcdr1/Server",          // 大小写对不上
		"imports/mcdr1/server/plugins",  // 三层
		"imports/mcdr1/../mcdr1/server", // 带 ..
		"imports/mcdr1/./server",
		"imports/mcdr1//server",
		"imports/mcdr3/server",   // working_directory 是 .
		"imports/mcdr4/a",        // working_directory 在两层下面
		"imports/mcdr4/a/b",      // 三层
		"imports/plain/server",   // 上一层不是 MCDR
		"imports/missing/server", // 上一层不存在
		filepath.Join(importsDir, "plain", "server"),
		filepath.Join(importsDir, "mcdr1", "other"),
	} {
		if _, err := validateRemoteAdoptDir(bad); ops.CodeOf(err) != 403 {
			t.Errorf("validateRemoteAdoptDir(%q) 应 403：%v", bad, err)
		}
	}

	// 链接：MCDR 根目录本身是链接、游戏文件夹是链接，都不收（Windows 上这台机器没有符号链接权限，交给 Linux 上跑）
	if runtime.GOOS != "windows" {
		outside := filepath.Join(t.TempDir(), "outside-mcdr")
		mcdrRoot(outside, "server")
		gameDir(filepath.Join(outside, "server"))
		if err := os.Symlink(outside, filepath.Join(importsDir, "mcdrlink")); err != nil {
			t.Fatal(err)
		}
		mcdrRoot(filepath.Join(importsDir, "mcdr5"), "server")
		if err := os.Symlink(filepath.Join(outside, "server"), filepath.Join(importsDir, "mcdr5", "server")); err != nil {
			t.Fatal(err)
		}
		// 链接指向 imports 里面另一个合法的地方，也照样不收：单独核对「两层都不能是链接」这一条，不靠后面的「落点在 imports 内」
		if err := os.Symlink(filepath.Join(importsDir, "mcdr1"), filepath.Join(importsDir, "mcdrinner")); err != nil {
			t.Fatal(err)
		}
		mcdrRoot(filepath.Join(importsDir, "mcdr6"), "server")
		if err := os.Symlink(filepath.Join(importsDir, "mcdr1", "server"), filepath.Join(importsDir, "mcdr6", "server")); err != nil {
			t.Fatal(err)
		}
		// 名字末尾带空格的第一层：读配置时会被去掉空白、读成旁边那个 MCDR 根目录的配置，不能因此放行
		gameDir(filepath.Join(importsDir, "mcdr1 ", "server"))
		for _, bad := range []string{"imports/mcdrlink/server", "imports/mcdr5/server", "imports/mcdrinner/server", "imports/mcdr6/server", "imports/mcdr1 /server"} {
			if _, err := validateRemoteAdoptDir(bad); ops.CodeOf(err) != 403 {
				t.Errorf("validateRemoteAdoptDir(%q) 经链接或带空白的名字应 403：%v", bad, err)
			}
		}
	}

	// working_directory 写的是别的名字：放行那一层，同级的 server 不放行
	mcdrRoot(filepath.Join(importsDir, "mcdr7"), "game")
	gameDir(filepath.Join(importsDir, "mcdr7", "game"))
	gameDir(filepath.Join(importsDir, "mcdr7", "server"))
	if _, err := validateRemoteAdoptDir("imports/mcdr7/game"); err != nil {
		t.Errorf("working_directory 是 game 时 imports/mcdr7/game 应放行：%v", err)
	}
	if _, err := validateRemoteAdoptDir("imports/mcdr7/server"); ops.CodeOf(err) != 403 || !strings.Contains(err.Error(), "working_directory") {
		t.Errorf("working_directory 是 game 时 imports/mcdr7/server 应 403，并说明第二层只收哪一个：%v", err)
	}

	// 真走一遍：先选 MCDR 根目录被拦下、提示改选 server；改选 imports/mcdr1/server 能扫描、能接管
	if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt.scan", ops.ArgsOf(map[string]any{"dir": "imports/mcdr1"})); err == nil || !strings.Contains(err.Error(), "MCDReforged") {
		t.Fatalf("扫描 MCDR 根目录应被拦下并提到 MCDReforged：%v", err)
	}
	if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt.scan", ops.ArgsOf(map[string]any{"dir": "imports/mcdr1/server"})); err != nil {
		t.Fatalf("远程管理员扫描 imports/mcdr1/server 应放行：%v", err)
	}
	res, err := reg.Do(ctx, remoteAdmin, "instance.adopt", ops.ArgsOf(map[string]any{
		"dir": "imports/mcdr1/server", "name": "mcdr-adopt-ok", "core": "vanilla", "mc": "1.21.1", "launchTarget": "jar:server.jar", "port": 25569,
	}))
	if err != nil {
		t.Fatalf("远程管理员接管 imports/mcdr1/server 应放行：%v", err)
	}
	waitSecTaskDone(t, mgr, res.(map[string]string)["taskId"])
	if _, err := reg.Do(ctx, remoteAdmin, "instance.adopt.scan", ops.ArgsOf(map[string]any{"dir": "imports/mcdr1/other"})); ops.CodeOf(err) != 403 {
		t.Fatalf("远程管理员扫描 imports/mcdr1/other 应 403：%v", err)
	}
}
