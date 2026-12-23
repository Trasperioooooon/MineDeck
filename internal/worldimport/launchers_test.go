package worldimport

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/worldimport/worldtest"
)

func makeLauncherIconPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	img.Set(0, 0, color.RGBA{R: 60, G: 180, B: 80, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeTestSave(t *testing.T, dir, levelName, mcVer string, lastPlayed int64, withIcon bool) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	opts := worldtest.LevelOpts{
		LevelName:   levelName,
		VersionName: mcVer,
		DataVersion: 4189,
	}
	if lastPlayed > 0 {
		opts.DataExtra = worldtest.Compound{
			{Name: "LastPlayed", Value: worldtest.Long(lastPlayed)},
		}
	}
	if err := worldtest.WriteLevelDat(filepath.Join(dir, "level.dat"), opts); err != nil {
		t.Fatal(err)
	}
	if withIcon {
		if err := os.WriteFile(filepath.Join(dir, "icon.png"), makeLauncherIconPNG(t), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestScanLaunchersOfficialProfilesAndIsolated(t *testing.T) {
	tmp := t.TempDir()
	official := filepath.Join(tmp, "official", ".minecraft")
	profDir := filepath.Join(tmp, "profile-modded")
	hmclDir := filepath.Join(tmp, "HMCL", ".minecraft")

	// 1. 官方默认 saves：正常存档（带 icon + LastPlayed）与坏存档（无 level.dat）
	writeTestSave(t, filepath.Join(official, "saves", "Survival"), "我的生存档", "1.21.4", 1730000000000, true)
	if err := os.MkdirAll(filepath.Join(official, "saves", "BrokenWorld"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 2. launcher_profiles.json 里的自定义 gameDir（含超前版本存档 newer）
	writeTestSave(t, filepath.Join(profDir, "saves", "FutureWorld"), "未来快照", "26.9", 1740000000000, false)
	profDoc := map[string]any{
		"profiles": map[string]any{
			"p1": map[string]any{"name": "测试配置", "gameDir": profDir},
		},
	}
	pb, _ := json.Marshal(profDoc)
	if err := os.WriteFile(filepath.Join(official, "launcher_profiles.json"), pb, 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. HMCL 版本隔离（versions/<ver>/saves）且 LastPlayed 更晚
	writeTestSave(t, filepath.Join(hmclDir, "versions", "1.21.4-Fabric", "saves", "SkyBlock"), "空岛联机", "1.21.4", 1750000000000, false)

	oldDef := defaultMinecraftDir
	defaultMinecraftDir = func() string { return official }
	t.Cleanup(func() { defaultMinecraftDir = oldDef })

	resp := ScanLaunchers([]string{hmclDir}, "1.21.11", nil)
	if len(resp.Saves) != 4 {
		t.Fatalf("应发现 4 个存档，实际 %d: %+v", len(resp.Saves), resp.Saves)
	}
	// 可选的应排在禁用前面，且 LastPlayed 更新的排第一
	if resp.Saves[0].Name != "空岛联机" || resp.Saves[0].DisabledReason != "" {
		t.Fatalf("第 1 项应为最新游玩的「空岛联机」，实际 %+v", resp.Saves[0])
	}
	if resp.Saves[1].Name != "我的生存档" || !strings.HasPrefix(resp.Saves[1].Icon, "data:image/png;base64,") {
		t.Fatalf("第 2 项应为带图标的「我的生存档」，实际 %+v", resp.Saves[1])
	}
	reasons := map[string]string{}
	for _, s := range resp.Saves {
		reasons[s.Folder] = s.DisabledReason
	}
	if reasons["BrokenWorld"] != "broken" {
		t.Fatalf("BrokenWorld 应标 broken，实际 %q", reasons["BrokenWorld"])
	}
	if reasons["FutureWorld"] != "newer" {
		t.Fatalf("FutureWorld 应标 newer，实际 %q", reasons["FutureWorld"])
	}

	// NormalizeLauncherDir 拒绝相对路径和不存在的路径
	if _, err := NormalizeLauncherDir("relative/path"); err == nil {
		t.Fatal("相对路径应拒绝")
	}
	if got, err := NormalizeLauncherDir(hmclDir); err != nil || got != filepath.Clean(hmclDir) {
		t.Fatalf("合法目录应通过: %q, %v", got, err)
	}
}

// 启动器文件夹经目录联接又加了一遍（.minecraft 挪到别的盘、原位置留个联接）：同一张存档只列一次。
func TestScanLaunchersJunctionDedupe(t *testing.T) {
	tmp := t.TempDir()
	mc, link := filepath.Join(tmp, "game", ".minecraft"), filepath.Join(tmp, "link")
	writeTestSave(t, filepath.Join(mc, "saves", "Survival"), "生存档", "1.21.4", 1730000000000, false)
	mkJunction(t, link, mc)
	oldDef := defaultMinecraftDir
	official := ""
	defaultMinecraftDir = func() string { return official }
	t.Cleanup(func() { defaultMinecraftDir = oldDef })
	for _, c := range []struct {
		name, official string
		custom         []string
		roots          []string // 列出来的文件夹
	}{
		{"两条都是自己加的", "", []string{mc, link}, []string{mc, link}},
		{"只加了联接", "", []string{link}, []string{link}},
		{"官方位置是联接，又加了真文件夹：加的那条要列出来，不然没处移除", link, []string{mc}, []string{link, mc}},
		{"写法一样的只列一次", mc, []string{mc}, []string{mc}},
	} {
		official = c.official
		resp := ScanLaunchers(c.custom, "1.21.11", nil)
		var roots []string
		for _, r := range resp.Roots {
			roots = append(roots, r.Path)
		}
		if len(resp.Saves) != 1 || !slices.Equal(roots, c.roots) {
			t.Errorf("%s：%d 个存档（应为 1），文件夹 %q，应为 %q", c.name, len(resp.Saves), roots, c.roots)
		}
	}
	// 官方启动器的配置里又指到同一个文件夹（不是用户在这里加的）：不重复列
	official = mc
	doc, _ := json.Marshal(map[string]any{"profiles": map[string]any{"p": map[string]any{"name": "配置", "gameDir": link}}})
	write(t, mc, map[string]string{"launcher_profiles.json": string(doc)})
	if resp := ScanLaunchers(nil, "1.21.11", nil); len(resp.Saves) != 1 || len(resp.Roots) != 1 {
		t.Errorf("官方启动器的配置指到同一个文件夹时应只列一次：%d 个存档、%d 个文件夹", len(resp.Saves), len(resp.Roots))
	}
}
