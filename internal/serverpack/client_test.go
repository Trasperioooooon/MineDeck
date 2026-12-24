package serverpack

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"minedeck/internal/clientpack"
)

func TestStageClientFolderParents(t *testing.T) {
	root, stage := t.TempDir(), t.TempDir()
	files := map[string]string{
		"mods/main.jar":       "jar",
		"config/a.toml":       "root",
		"config/group/a.toml": "group",
		"config/group/b.toml": "same parent",
		"config/other/a.toml": "other",
		"config/z.toml":       "back to root",
	}
	writeFiles(t, root, files)
	cs, err := clientpack.Discover(t.Context(), root, true)
	if err != nil || len(cs) != 1 {
		t.Fatalf("识别客户端：%v %v", cs, err)
	}
	if _, err := StageClient(t.Context(), ClientSource{root, true, cs[0]}, stage, StageOptions{}); err != nil {
		t.Fatal(err)
	}
	for rel, want := range files {
		if b, err := os.ReadFile(filepath.Join(stage, rel)); err != nil || string(b) != want {
			t.Errorf("父目录切换后 %s 内容错误：%q %v", rel, b, err)
		}
	}
}

func TestLiteLoaderConversion(t *testing.T) {
	const parts = `[{"id":"game","version":"1.12.2"},{"id":"liteloader","version":"1.12.2"},{"id":"forge","version":"14.23.5.2860"}]`
	only := clientpack.ParseProfile([]byte(`{"clientVersion":"1.12.2","patches":[{"id":"liteloader","version":"1.12.2"}]}`))
	if _, err := ClientInfo(clientpack.Candidate{Profile: only}, true); err == nil {
		t.Fatal("只有 LiteLoader 时不能转换")
	}
	for _, manifest := range []bool{false, true} {
		t.Run(fmt.Sprintf("manifest=%t", manifest), func(t *testing.T) {
			stage := t.TempDir()
			var skipped []string
			var err error
			if manifest {
				file := filepath.Join(t.TempDir(), "pack.zip")
				b := zipBytes(t, map[string][]byte{
					"mcbbs.packmeta":             []byte(`{"addons":` + parts + `}`),
					"overrides/mods/main.jar":    []byte("jar"),
					"overrides/mods/map.litemod": []byte("map"),
				})
				if err := os.WriteFile(file, b, 0o644); err != nil {
					t.Fatal(err)
				}
				p, info, e := InspectPack(file)
				if e != nil || info.Core != "forge" || info.Loader != "14.23.5.2860" {
					t.Fatalf("整合包加载器错误：%+v %v", info, e)
				}
				_, err = StagePack(t.Context(), p, stage, StageOptions{OnSkip: func(rel string) { skipped = append(skipped, rel) }})
			} else {
				root := t.TempDir()
				writeFiles(t, root, map[string]string{"X.json": `{"patches":` + parts + `}`, "mods/main.jar": "jar", "mods/map.litemod": "map"})
				cs, e := clientpack.Discover(t.Context(), root, true)
				if e != nil || len(cs) != 1 || cs[0].Core != "forge" || cs[0].ModCount != 1 {
					t.Fatalf("客户端加载器或模组数错误：%+v %v", cs, e)
				}
				skipped, err = StageClient(t.Context(), ClientSource{root, true, cs[0]}, stage, StageOptions{})
			}
			if err != nil || !slices.Contains(skipped, "mods/map.litemod") {
				t.Fatalf("未忽略 LiteLoader 模组：%v %v", skipped, err)
			}
			if _, err := os.Stat(filepath.Join(stage, "mods", "map.litemod")); !os.IsNotExist(err) {
				t.Errorf("不应写入 LiteLoader 模组：%v", err)
			}
			if _, err := os.Stat(filepath.Join(stage, "mods", "main.jar")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func BenchmarkStageClientFolder(b *testing.B) {
	root := b.TempDir()
	writeFiles(b, root, map[string]string{
		"X.json":     `{"patches":[{"id":"game","version":"1.20.1"},{"id":"forge","version":"47.4.29"}]}`,
		"mods/a.jar": "jar",
	})
	for i := range 100 {
		dir := filepath.Join(root, "config", "a", "b", "c", fmt.Sprint(i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		for j := range 200 {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprint(j)), []byte("x"), 0o644); err != nil {
				b.Fatal(err)
			}
		}
	}
	for b.Loop() {
		cs, err := clientpack.Discover(b.Context(), root, true)
		if err != nil || len(cs) != 1 {
			b.Fatalf("识别客户端：%v %v", cs, err)
		}
		if _, err := StageClient(b.Context(), ClientSource{root, true, cs[0]}, b.TempDir(), StageOptions{}); err != nil {
			b.Fatal(err)
		}
	}
}
