package toolbox

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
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
			case "mods/shared.jar", "config/main.toml", "kubejs/server_scripts/game.js", "variables.txt", "服务端说明.txt", "server.properties":
			case "Map/level.dat":
				if world == "" {
					t.Error("默认不带走个人存档")
				}
			default:
				t.Errorf("产物带入无关内容：%s", f.Name)
			}
		}
		for _, name := range []string{"mods/shared.jar", "config/main.toml", "kubejs/server_scripts/game.js"} {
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
