package clientpack

import (
	"archive/zip"
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func fixture(t *testing.T, files map[string]string, gbk bool) (string, string) {
	t.Helper()
	dir := t.TempDir()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, b := range files {
		if !strings.Contains(name, "..") {
			p := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(b), 0644); err != nil {
				t.Fatal(err)
			}
		}
		if gbk {
			var err error
			name, err = simplifiedchinese.GBK.NewEncoder().String(name)
			if err != nil {
				t.Fatal(err)
			}
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, NonUTF8: gbk})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(b)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "游戏.zip")
	if err := os.WriteFile(file, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	return dir, file
}

func TestMultipleNestedArchives(t *testing.T) {
	for _, tc := range []struct {
		name, second, want string
	}{
		{"多份分发包", "乙.mrpack", "多份内层"},
		{"包装目录", "分发/乙.ZIP", "多份内层"},
		{"资源包不计入", "resourcepacks/乙.zip", "未找到已启用"},
		{"模组目录不计入", "mods/乙.zip", "未找到已启用"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{"versions/A/A.json": "{}", "甲.zip": "a", tc.second: "b"}
			dir, file := fixture(t, files, false)
			if _, err := Discover(t.Context(), file, false); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("压缩包应提示 %s，得到 %v", tc.want, err)
			}
			if _, err := Discover(t.Context(), dir, true); err == nil || !strings.Contains(err.Error(), "未找到已启用") {
				t.Fatalf("本机文件夹不检查内层压缩包：%v", err)
			}
			files["mods/enabled.jar"] = "mod"
			_, file = fixture(t, files, false)
			if found, err := Discover(t.Context(), file, false); err != nil || len(found) != 1 {
				t.Fatalf("可用的客户端应优先：%v %v", found, err)
			}
		})
	}
}

func TestLauncherVersionMatrix(t *testing.T) {
	for _, tc := range []struct{ label, json, mc, core, build string }{
		{"PCL Forge", `{"id":"生存 3.2.1","arguments":{"game":["--fml.mcVersion","1.20.1","--fml.forgeVersion","47.4.29"]}}`, "1.20.1", "forge", "47.4.29"},
		{"PCL NeoForge", `{"id":"科技","arguments":{"game":["--fml.neoForgeVersion","21.1.39","--fml.mcVersion","1.21.1"]},"libraries":[{"name":"net.neoforged:neoforge:21.1.39"}]}`, "1.21.1", "neoforge", "21.1.39"},
		{"Fabric", `{"libraries":[{"name":"net.fabricmc:intermediary:1.21.1"},{"name":"net.fabricmc:fabric-loader:0.16.9"}]}`, "1.21.1", "fabric", "0.16.9"},
		{"HMCL", `{"patches":[{"id":"game","version":"1.20.1"},{"id":"forge","version":"47.3.0"}]}`, "1.20.1", "forge", "47.3.0"},
		{"HMCL 组件", `{"patches":[{"id":"game","version":"1.21.1"},{"id":"neoforge","version":"21.1.7"}]}`, "1.21.1", "neoforge", "21.1.7"},
		{"旧 Forge", `{"libraries":[{"name":"net.minecraftforge:forge:1.12.2-14.23.5.2860"}]}`, "1.12.2", "forge", "14.23.5.2860"},
		{"Forge 加 LiteLoader", `{"patches":[{"id":"game","version":"1.12.2"},{"id":"forge","version":"14.23.5.2860"},{"id":"liteloader","version":"1.12.2"}]}`, "1.12.2", "forge", "14.23.5.2860"},
		{"先声明 LiteLoader", `{"patches":[{"id":"liteloader","version":"1.7.10"}],"libraries":[{"name":"net.minecraftforge:forge:1.7.10-10.13.4.1614"}]}`, "1.7.10", "forge", "10.13.4.1614"},
		{"只有 LiteLoader", `{"clientVersion":"1.12.2","patches":[{"id":"liteloader","version":"1.12.2"}]}`, "1.12.2", "liteloader", "1.12.2"},
		{"版本名不是游戏版本", `{"id":"养老 3.2.1","libraries":[{"name":"net.fabricmc:fabric-loader:0.16.9"}]}`, "", "fabric", "0.16.9"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			p := ParseProfile([]byte("\ufeff" + tc.json))
			if p.MC != tc.mc || string(p.Core) != tc.core || p.Loader != tc.build || p.Conflict != "" {
				t.Fatalf("%+v", p)
			}
		})
	}
}

func TestCloudClientFiles(t *testing.T) {
	tree := fstest.MapFS{
		"mods":                  {Mode: fs.ModeDir | fs.ModeIrregular},
		"mods/a.jar":            {Mode: fs.ModeIrregular | 0o644},
		"mods/b.jar.disabled":   {Mode: fs.ModeIrregular},
		"mods/link.jar":         {Mode: fs.ModeSymlink},
		"mods/device.jar":       {Mode: fs.ModeDevice},
		"saves/Map/level.dat":   {Mode: fs.ModeIrregular},
		"saves/Other/level.dat": {Mode: fs.ModeDir | fs.ModeIrregular},
	}
	sc := scanner{Source: &Source{tree: tree}, ctx: t.Context()}
	sc.search(".", 0)
	if len(sc.found) != 1 || sc.found[0].ModCount != 1 || sc.found[0].DisabledCount != 1 || sc.found[0].WorldCount != 1 {
		t.Fatalf("云同步文件的模组或存档计数错误：%+v", sc.found)
	}
}

func TestIsolatedAndShared(t *testing.T) {
	dir, file := fixture(t, map[string]string{
		".minecraft/versions/A/A.json":               `{"id":"1.19.2","mainClass":"net.minecraft.client.main.Main"}`,
		".minecraft/versions/B/B.json":               `{"id":"冒险 3.2.1","libraries":[{"name":"net.minecraftforge:forge:1.20.1-47.4.29"}]}`,
		".minecraft/versions/B/PCL/Setup.ini":        "VersionArgumentIndieV2:False",
		".minecraft/versions/科技/科技.json":             `{"patches":[{"id":"game","version":"1.21.1"},{"id":"fabric","version":"0.16.9"}]}`,
		".minecraft/versions/科技/mods/a.jar":          "isolated",
		".minecraft/versions/科技/mods/x.jar.disabled": "disabled",
		".minecraft/versions/科技/saves/存档/level.dat":  "lv",
		".minecraft/mods/b.jar":                      "shared",
	}, true)
	for _, input := range []string{dir, file} {
		got, err := Discover(context.Background(), input, input == dir)
		if err != nil || len(got) != 2 {
			t.Fatalf("候选版本：%v %+v", err, got)
		}
		if got[0].Name != "B" || got[0].Isolated || got[0].MC != "1.20.1" || got[0].ModCount != 1 || got[1].Name != "科技" || !got[1].Isolated || got[1].DisabledCount != 1 || got[1].WorldCount != 1 {
			t.Fatalf("版本或目录串用了：%+v", got)
		}
	}
}

func TestHMCLGameDirectories(t *testing.T) {
	const root = ".minecraft"
	const version = root + "/versions/X"
	const global = `{"usesGlobal":true,"gameDirType":0}`
	for _, tc := range []struct {
		name, cfg     string
		local, shared bool
		want          []string
	}{
		{"仅版本目录", global, true, false, []string{version}},
		{"仅共享目录", global, false, true, []string{root}},
		{"两处都有模组", global, true, true, []string{version, root}},
		{"忽略隔离设置", `{"usesGlobal":true,"gameDirType":"VERSION_FOLDER"}`, false, true, []string{root}},
		{"忽略自定义目录", `{"usesGlobal":true,"gameDirType":2,"gameDir":"other"}`, true, false, []string{version}},
		{"明确共享", `{"usesGlobal":false,"gameDirType":0}`, true, true, []string{root}},
		{"旧版明确共享", `{"gameDirType":"ROOT_FOLDER"}`, true, true, []string{root}},
		{"明确隔离", `{"usesGlobal":false,"gameDirType":1}`, true, false, []string{version}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{
				version + "/hmclversion.cfg": tc.cfg,
				version + "/X.json":          `{"patches":[{"id":"game","version":"1.20.1"},{"id":"forge","version":"47.4.29"}]}`,
			}
			if tc.local {
				files[version+"/mods/local.jar"] = "local"
			}
			if tc.shared {
				files[root+"/mods/shared.jar"] = "shared"
			}
			dir, file := fixture(t, files, false)
			for _, input := range []string{dir, file} {
				got, err := Discover(t.Context(), input, input == dir)
				if err != nil || len(got) != len(tc.want) {
					t.Fatalf("候选版本：%+v %v", got, err)
				}
				for i, c := range got {
					if c.Name != "X" || c.Game != tc.want[i] || c.Isolated != (c.Game == version) || c.Launcher != "HMCL" || c.MC != "1.20.1" || c.Loader != "47.4.29" || c.ModCount != 1 {
						t.Errorf("候选目录或版本错误：%+v", c)
					}
				}
				if len(got) == 2 && got[0].ID == got[1].ID {
					t.Errorf("无法区分两个候选：%+v", got)
				}
			}
		})
	}
}

func TestExplicitParentAndConflict(t *testing.T) {
	_, file := fixture(t, map[string]string{"versions/父/父.json": `{"clientVersion":"1.21.1"}`,
		"versions/子/子.json": `{"inheritsFrom":"父","libraries":[{"name":"net.fabricmc:fabric-loader:0.16.9"}]}`, "versions/子/mods/a.jar": "a"}, false)
	got, err := Discover(context.Background(), file, false)
	if err != nil || len(got) != 1 || got[0].MC != "1.21.1" {
		t.Fatalf("%+v %v", got, err)
	}
	p := ParseProfile([]byte(`{"clientVersion":"1.20.1","libraries":[{"name":"net.minecraftforge:forge:1.19.2-43.1.0"}]}`))
	if p.Conflict == "" {
		t.Fatal("不能静默混用冲突声明")
	}
	p = ParseProfile([]byte(`{"patches":[{"id":"forge"},{"id":"liteloader"},{"id":"fabric"}]}`))
	if p.Conflict == "" {
		t.Fatal("LiteLoader 不能掩盖主加载器之间的冲突")
	}
}

func TestBrokenClientPaths(t *testing.T) {
	_, file := fixture(t, map[string]string{"mods/../other/a.jar": "x", "mods/a.jar": "m"}, false)
	if _, err := Discover(context.Background(), file, false); err == nil {
		t.Fatal("不应接受非法路径")
	}
}
