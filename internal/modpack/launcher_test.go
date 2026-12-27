package modpack

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/diskguard"
)

func TestLauncherManifests(t *testing.T) {
	const addons = `[{"id":"game","version":"1.20.1"},{"id":"forge","version":"47.4.29"}]`
	const meta = `{"manifestType":"minecraftModpack","name":"测试","addons":` + addons + `,"files":[{"type":"addon","path":"mods/a.jar","hash":"86f7e437faa5a7fce15d1ddcb9eaeaea377667b8"},{"type":"curse","projectID":1,"fileID":11}]}`
	for _, tc := range []struct {
		name, format string
		files        map[string]string
	}{
		{"MCBBS", FormatMCBBS, map[string]string{"mcbbs.packmeta": meta, "overrides/mods/a.jar": "a"}},
		{"兼容清单", FormatMCBBS, map[string]string{"中文包/mcbbs.packmeta": meta, "中文包/manifest.json": cfManifest("1.20.1", "forge-47.4.29"), "中文包/overrides/mods/a.jar": "a"}},
		{"旧 MCBBS", FormatMCBBS, map[string]string{"manifest.json": meta, "overrides/mods/a.jar": "a"}},
		{"HMCL", FormatHMCL, map[string]string{"modpack.json": `{"name":"测试"}`, "minecraft/pack.json": `{"jar":"1.20.1","libraries":[{"name":"net.minecraftforge:forge:1.20.1-47.4.29"}]}`, "minecraft/mods/a.jar": "a"}},
		{"HMCL 更新包", FormatHMCLServer, map[string]string{"server-manifest.json": `{"addons":` + addons + `,"files":[{"path":"mods/a.jar"}]}`, "overrides/mods/a.jar": "a"}},
		{"更新清单不充当版本描述", FormatHMCLServer, map[string]string{"server-manifest.json": `{"addons":` + addons + `,"files":[{"path":"mods/a.jar"}]}`, "overrides/mods/a.jar": "a", "mods/b.jar": "b"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Parse(mkZip(t, tc.files))
			if err != nil || !p.NeedsConversion() || p.Format != tc.format || p.MC != "1.20.1" || p.Loader != "47.4.29" || overridesOf(t, p)["mods/a.jar"] != "a" {
				t.Fatalf("%+v %v", p, err)
			}
			if tc.format == FormatMCBBS && len(p.CFRefs) != 1 {
				t.Fatalf("重复或遗漏引用：%+v", p.CFRefs)
			}
		})
	}
	if _, err := Parse(mkZip(t, map[string]string{"mcbbs.packmeta": meta, "manifest.json": cfManifest("1.19.2", "forge-43.2.1"), "overrides/mods/a.jar": "a"})); err == nil || !strings.Contains(err.Error(), "不一致") {
		t.Fatalf("应当拒绝冲突：%v", err)
	}
	p, err := Parse(mkZip(t, map[string]string{"mcbbs.packmeta": meta, "overrides/mods/a.jar": "bad"}))
	if err != nil {
		t.Fatal(err)
	}
	if err := ExtractOverrides(p, "", func(string, io.Reader) error { return nil }); err == nil {
		t.Fatal("应当发现完整性错误")
	}
}

func TestManifestNeedsInstalledVersion(t *testing.T) {
	for _, tc := range []struct {
		name, profile, body, mod string
		client                   bool
	}{
		{"没有同层模组", "X.json", `{"clientVersion":"1.20.1"}`, "overrides/mods/a.jar", false},
		{"描述文件不同名", "other.json", `{"clientVersion":"1.20.1"}`, "mods/a.jar", true},
		{"模组目录大小写", "X.json", `{"clientVersion":"1.20.1"}`, "MODS/a.jar", true},
		{"普通配置", "X.json", `{"enabled":true}`, "mods/a.jar", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Parse(mkZip(t, map[string]string{
				"X/manifest.json": cfManifest("1.20.1", "forge-47.4.29"),
				"X/" + tc.profile: tc.body,
				"X/" + tc.mod:     "jar",
			}))
			if tc.client {
				if !MayBeClient(err) {
					t.Fatalf("应继续识别客户端版本：%+v %v", p, err)
				}
			} else if err != nil || p.Format != FormatCurseForge {
				t.Fatalf("应识别为原始整合包：%+v %v", p, err)
			}
		})
	}
}

func TestUnwrapLauncherDiskSpace(t *testing.T) {
	body := strings.Repeat("a", 4096)
	name := mkZip(t, map[string]string{"modpack.zip": body})
	before, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := unwrapLauncher(name, func(string) (int64, error) { return diskguard.Reserve + int64(len(body)) - 1, nil })
	var space *diskguard.NoSpace
	if ok || !errors.As(err, &space) || space.Need != diskguard.Reserve+int64(len(body)) {
		t.Fatalf("应按解开后的大小检查余量：%v %v", ok, err)
	}
	after, err := os.ReadFile(name)
	if err != nil || string(after) != string(before) {
		t.Fatalf("空间不足时不应替换原文件：%v", err)
	}
	if files, err := filepath.Glob(filepath.Join(filepath.Dir(name), "nested-*.zip")); err != nil || len(files) != 0 {
		t.Fatalf("临时文件：%v %v", files, err)
	}
	if ok, err := unwrapLauncher(name, func(string) (int64, error) { return 0, errors.New("无法查询") }); !ok || err != nil {
		t.Fatalf("查不到余量时应允许解包：%v %v", ok, err)
	}
}

func TestNestedLauncherOnlyOneLayer(t *testing.T) {
	name := mkZip(t, map[string]string{"分发/modpack.zip": jarOf(t, map[string]string{"manifest.json": cfManifest("1.20.1", "forge-47.4.29")}), "分发/PCL.exe": "dummy"})
	if ok, err := UnwrapLauncher(name); !ok || err != nil {
		t.Fatal(err)
	}
	if p, err := Parse(name); err != nil || p.Format != FormatCurseForge {
		t.Fatal(p, err)
	}
	if ok, err := UnwrapLauncher(mkZip(t, map[string]string{"mods/modpack.zip": "x"})); ok || err != nil {
		t.Fatal("不能拆模组内容")
	}
}
