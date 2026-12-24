package toolbox

import (
	"archive/zip"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/modinfo"
	"minedeck/internal/modpack"
	"minedeck/internal/serverpack"
)

func TestClientZipSelectBuildReimport(t *testing.T) {
	s, file, tm := spEnv(t)
	jar := spZip(t, map[string][]byte{"fabric.mod.json": []byte(`{"schemaVersion":1,"id":"shared","version":"1.0","environment":"*"}`), "data/shared/recipes/a.json": []byte("{}")})
	const a = "整合包/.minecraft/versions/冒险/"
	const b = "整合包/.minecraft/versions/科技/"
	blob := spZip(t, map[string][]byte{
		a + "冒险.json":         []byte(`{"id":"冒险","patches":[{"id":"game","version":"1.21.1"},{"id":"fabric","version":"0.16.9"}]}`),
		a + "mods/shared.jar": jar, a + "冒险.jar": jar, a + "PCL/Setup.ini": []byte("VersionArgumentIndieV2:True"),
		a + "saves/Private/level.dat": []byte("private"), a + "saves/Map/level.dat": []byte("map"),
		a + "kubejs/server_scripts/game.js": []byte("recipe"), a + "config/main.toml": []byte("x"), a + "servers.dat": []byte("private"),
		a + "Java/bin/java.exe": []byte("ignored"), a + "hmcl.json": []byte("ignored"), a + "启动器.exe": []byte("ignored"),
		a + "tacz/gun.zip": []byte("guns"), a + "private/files.txt": []byte("ignored"),
		b + "科技.json":        []byte(`{"inheritsFrom":"1.20.1","libraries":[{"name":"net.minecraftforge:forge:1.20.1-47.4.29"}]}`),
		b + "mods/other.jar": jar, "整合包/PCL.exe": []byte("ignored"),
	})
	if err := os.WriteFile(file, blob, 0644); err != nil {
		t.Fatal(err)
	}
	start, err := s.AnalyzeServerPack(SPAnalyzeReq{Source: "upload", File: file, FileName: "客户端.zip"})
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.GetServerPack(start.Session)
	if err != nil || v.State != "select" || len(v.Candidates) != 2 || v.SourcePath != "" || start.TaskID != "" {
		t.Fatalf("候选页：%+v %v", v, err)
	}
	sel := SPSelection{Session: start.Session, Candidate: "not-listed"}
	if _, err = s.SelectServerPack(context.Background(), sel, true); err == nil {
		t.Fatal("应拒绝不存在的候选版本")
	}
	sel.Candidate = v.Candidates[0].ID
	sel.MC = "1.20.1"
	if _, err = s.SelectServerPack(context.Background(), sel, true); err == nil {
		t.Fatal("不能覆盖已识别的版本")
	}
	sel.MC = ""
	ready, err := s.SelectServerPack(context.Background(), sel, true)
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, ready.TaskID); sn.Err != "" {
		t.Fatal(sn.Err)
	}
	v, err = s.GetServerPack(start.Session)
	if err != nil || v.Info.MC != "1.21.1" || len(v.Mods) != 1 || len(v.Scan.Worlds) != 2 || v.Mods[0].File != "shared.jar" {
		t.Fatalf("%+v %v", v, err)
	}
	if !slices.Contains(v.Skipped, "private") || slices.Contains(v.Skipped, "tacz") {
		t.Errorf("客户端忽略列表错误：%v", v.Skipped)
	}
	for _, world := range []string{"", "Map"} {
		req := SPPlanReq{Session: start.Session}
		if world != "" {
			req.Options = &serverpack.Options{PromoteWorld: true, World: world}
		}
		task, err := s.BuildServerPack(req)
		if err != nil {
			t.Fatal(err)
		}
		if sn := waitTask(t, tm, task.TaskID); sn.Err != "" {
			t.Fatal(sn.Err)
		}
		target, _, _, err := s.ServerPackDownload(start.Session)
		if err != nil {
			t.Fatal(err)
		}
		p, err := modpack.Parse(target)
		if err != nil || !p.InstallCore || p.MC != "1.21.1" || p.Loader != "0.16.9" {
			t.Fatalf("回导：%+v %v", p, err)
		}
		z, err := zip.OpenReader(target)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range z.File {
			if f.FileInfo().IsDir() {
				continue
			}
			switch f.Name {
			case "mods/shared.jar", "config/main.toml", "kubejs/server_scripts/game.js", "tacz/gun.zip", "variables.txt", "服务端说明.txt", "server.properties":
			case "Map/level.dat":
				if world == "" {
					t.Error("默认不带走个人存档")
				}
			default:
				t.Errorf("产物带入无关内容：%s", f.Name)
			}
		}
		for _, name := range []string{"mods/shared.jar", "config/main.toml", "kubejs/server_scripts/game.js", "tacz/gun.zip"} {
			if r, err := z.Open(name); err != nil {
				t.Errorf("%s: %v", name, err)
			} else {
				r.Close()
			}
		}
		if world != "" {
			if r, err := z.Open("Map/level.dat"); err != nil {
				t.Fatal(err)
			} else {
				r.Close()
			}
		}
		z.Close()
	}
}

func TestMCBBSOverrides(t *testing.T) {
	s, file, tm := spEnv(t)
	blob := spZip(t, map[string][]byte{
		"mcbbs.packmeta":                          []byte(`{"name":"测试","addons":[{"id":"game","version":"1.20.1"},{"id":"fabric","version":"0.16.9"}]}`),
		"overrides/mcbbs.packmeta":                []byte(`{}`),
		"overrides/server-manifest.json":          []byte(`{}`),
		"overrides/mods/main.jar":                 validMinimalJar("main", "fabric"),
		"overrides/tacz/gun.zip":                  []byte("guns"),
		"overrides/moddata/recipes.json":          []byte("recipes"),
		"overrides/instance.json":                 []byte("{}"),
		"overrides/config/minedeck/settings.json": []byte("{}"),
		"overrides/options.txt":                   []byte("fov"),
	})
	if err := os.WriteFile(file, blob, 0o644); err != nil {
		t.Fatal(err)
	}
	start, err := s.AnalyzeServerPack(SPAnalyzeReq{Source: "upload", File: file, FileName: "pack.zip"})
	if err != nil {
		t.Fatal(err)
	}
	sn := waitTask(t, tm, start.TaskID)
	if sn.Err != "" {
		t.Fatal(sn.Err)
	}
	v, err := s.GetServerPack(start.Session)
	if err != nil {
		t.Fatal(err)
	}
	if v.Info.Format != modpack.FormatMCBBS {
		t.Fatalf("识别 MCBBS：%+v", v.Info)
	}
	controls := []string{"instance.json", "config/minedeck/settings.json"}
	for _, rel := range controls {
		if _, err := os.Lstat(filepath.Join(s.spWork(), start.Session, spStage, rel)); !os.IsNotExist(err) {
			t.Errorf("控制文件被写入工作区：%s", rel)
		}
		if !slices.Contains(v.Skipped, rel) || !strings.Contains(strings.Join(sn.Log, "\n"), rel) {
			t.Errorf("忽略列表或日志未记录 %s", rel)
		}
	}
	task, err := s.BuildServerPack(SPPlanReq{Session: start.Session})
	if err != nil {
		t.Fatal(err)
	}
	if sn := waitTask(t, tm, task.TaskID); sn.Err != "" {
		t.Fatal(sn.Err)
	}
	target, _, _, err := s.ServerPackDownload(start.Session)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(target)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	for rel, want := range map[string]string{"tacz/gun.zip": "guns", "moddata/recipes.json": "recipes"} {
		if b, err := fs.ReadFile(z, rel); err != nil || string(b) != want {
			t.Errorf("产物缺少覆盖文件或内容错误：%s", rel)
		}
	}
	for _, rel := range append(controls, "options.txt") {
		if _, err := fs.Stat(z, rel); !os.IsNotExist(err) {
			t.Errorf("产物不应包含 %s", rel)
		}
	}
	t.Run("覆盖目录根上的启动器清单", func(t *testing.T) {
		for _, rel := range []string{"mcbbs.packmeta", "server-manifest.json"} {
			if _, err := fs.Stat(z, rel); !os.IsNotExist(err) {
				t.Errorf("产物不应包含 %s", rel)
			}
		}
		p, err := modpack.Parse(target)
		if err != nil || p.Format != modpack.FormatServer {
			t.Fatalf("产物应识别为服务端包：%+v %v", p, err)
		}
	})
}

func TestClientInvalidNamesSkipped(t *testing.T) {
	s, file, tm := spEnv(t)
	blob := spZip(t, map[string][]byte{
		"X.json":               []byte(`{"patches":[{"id":"game","version":"1.20.1"},{"id":"fabric","version":"0.16.9"}]}`),
		"mods/example.jar":     validMinimalJar("example", "fabric"),
		"config/aux.txt":       []byte("bad"),
		"config/COM1/data.txt": []byte("bad"),
		"config/valid.toml":    []byte("ok"),
	})
	if err := os.WriteFile(file, blob, 0o644); err != nil {
		t.Fatal(err)
	}
	id := spReady(t, s, tm, file)
	v, err := s.GetServerPack(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Mods) != 1 {
		t.Fatalf("正常模组未保留：%+v", v.Mods)
	}
	log := strings.Join(tm.Get(v.TaskID).Snapshot().Log, "\n")
	for _, rel := range []string{"config/aux.txt", "config/COM1"} {
		if !slices.Contains(v.Skipped, rel) || !strings.Contains(log, rel) {
			t.Errorf("忽略列表或日志未记录 %s", rel)
		}
	}
	entries, err := os.ReadDir(filepath.Join(s.spWork(), id, spStage, "config"))
	if err != nil || len(entries) != 1 || entries[0].Name() != "valid.toml" {
		t.Fatalf("应仅保留正常配置：%v %v", entries, err)
	}
}

func TestInstalledHMCLVersionZip(t *testing.T) {
	const cf = `{"manifestType":"minecraftModpack","minecraft":{"version":"1.20.1","modLoaders":[{"id":"forge-47.4.29","primary":true}]},"files":[]}`
	const mr = `{"formatVersion":1,"dependencies":{"minecraft":"1.20.1","forge":"47.4.29"},"files":[]}`
	const addons = `"addons":[{"id":"game","version":"1.20.1"},{"id":"forge","version":"47.4.29"}]`
	for _, tc := range []struct{ prefix, name, index string }{
		{"科技/", "mcbbs.packmeta", `{` + addons + `,"files":[{"path":"mods/main.jar"}]}`},
		{"", "server-manifest.json", `{` + addons + `,"files":[{"type":"curse","projectID":1,"fileID":2}]}`},
		{"科技/", "manifest.json", cf},
		{"科技/", "modrinth.index.json", mr},
		{"改名/", "manifest.json", cf},
		{"改名/", "modrinth.index.json", mr},
		{"", "manifest.json", cf},
		{"", "modrinth.index.json", mr},
	} {
		t.Run(tc.prefix+tc.name, func(t *testing.T) {
			s, file, tm := spEnv(t)
			mods := "mods/"
			if tc.name == "server-manifest.json" {
				mods = "Mods/"
			}
			blob := spZip(t, map[string][]byte{
				tc.prefix + tc.name:            []byte(tc.index),
				tc.prefix + "科技.json":          []byte(`{"id":"科技","patches":[{"id":"game","version":"1.21.1"},{"id":"fabric","version":"0.16.9"}]}`),
				tc.prefix + mods + "main.jar":  validMinimalJar("main", "fabric"),
				tc.prefix + "config/main.toml": []byte("installed"),
			})
			if err := os.WriteFile(file, blob, 0o644); err != nil {
				t.Fatal(err)
			}
			id := spReady(t, s, tm, file)
			v, err := s.GetServerPack(id)
			if err != nil {
				t.Fatal(err)
			}
			if v.Info.Format != serverpack.FormatClient || v.Info.MC != "1.21.1" || v.Info.Core != "fabric" || len(v.Mods) != 1 || v.Mods[0].File != "main.jar" {
				t.Fatalf("应采用已安装版本：%+v", v.Info)
			}
			b, err := os.ReadFile(filepath.Join(s.spWork(), id, spStage, "config", "main.toml"))
			if err != nil || string(b) != "installed" {
				t.Fatalf("缺少已安装的配置：%v", err)
			}
		})
	}
}

func TestLocalSelectionCannotReadFromLAN(t *testing.T) {
	s, _, _ := spEnv(t)
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "mods"), 0755)
	os.WriteFile(filepath.Join(dir, "mods", "a.jar"), []byte("a"), 0644)
	start, err := s.AnalyzeServerPack(SPAnalyzeReq{Source: "folder", Path: dir})
	if err != nil || start.TaskID != "" {
		t.Fatalf("%+v %v", start, err)
	}
	_, err = s.SelectServerPack(context.Background(), SPSelection{Session: start.Session, Candidate: "v1"}, false)
	if errCode(err) != 403 {
		t.Fatalf("应拒绝远程选择本机内容：%v", err)
	}
	if err := s.DiscardServerPack(start.Session); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "mods", "a.jar")); err != nil {
		t.Fatal("原文件必须保留")
	}
}

func TestReviewSelectionDependencies(t *testing.T) {
	info := serverpack.PackInfo{Core: "fabric", MC: "1.21.1", Loader: "0.16.9"}
	mods := []SPMod{
		{File: "main.jar", ID: "app", Version: "1", Loader: "fabric", Deps: []modinfo.Dep{{ID: "lib", Required: true, Range: ">=2.0"}, {ID: "minecraft", Required: true, Range: ">=1.21.1"}}},
		{File: "lib.jar", ID: "lib", Version: "2.1", Loader: "fabric"},
	}
	if got := planWarnings(info, mods, nil, nil); len(got) != 0 {
		t.Fatal(got)
	}
	if got := planWarnings(info, mods, map[string]bool{"lib.jar": true}, nil); len(got) != 1 || got[0].Code != "missing-dependency" || got[0].File != "main.jar" {
		t.Fatal(got)
	}
	mods[1].Version = "1.2"
	if got := planWarnings(info, mods, nil, nil); len(got) != 1 || got[0].Code != "dependency-version" {
		t.Fatal(got)
	}
	mods[1].Version = "2.1"
	mods = append(mods, SPMod{ID: "lib", File: "copy.jar", Version: "2.1", Loader: "forge"})
	if got := planWarnings(info, mods, nil, nil); len(got) != 2 {
		t.Fatal(got)
	}
}
