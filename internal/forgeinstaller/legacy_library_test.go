package forgeinstaller

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
)

func TestReinstallLegacyLibraries(t *testing.T) {
	root := t.TempDir()
	cache := app.CacheDir
	app.CacheDir = filepath.Join(root, "shared")
	t.Cleanup(func() { app.CacheDir = cache })
	src, dst := filepath.Join(root, "libraries"), filepath.Join(root, "stage")
	installer := filepath.Join(root, "installer.jar")
	makeFakeInstallerJar(t, filepath.Join(root, "sample.jar"), map[string][]byte{"example/Test.class": []byte("library")})
	body, err := os.ReadFile(filepath.Join(root, "sample.jar"))
	if err != nil {
		t.Fatal(err)
	}
	digest := sha1.Sum(body)
	good, bad := hex.EncodeToString(digest[:]), strings.Repeat("a", 40)
	var libs []map[string]any
	add := func(name string, need bool, sums ...string) {
		t.Helper()
		coord := "example:" + name + ":1"
		item := map[string]any{"name": coord, "serverreq": need}
		if sums != nil {
			item["checksums"] = sums
		}
		libs = append(libs, item)
		path := filepath.Join(src, mavenCoordToRelPath(coord))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		b := body
		if name == "broken" {
			b = []byte("truncated")
		}
		if err := os.WriteFile(path, b, 0644); err != nil {
			t.Fatal(err)
		}
	}
	add("one", true, good)
	add("either", true, bad, strings.ToUpper(good))
	add("plain", true)
	add("broken", true)
	add("client", false, good)
	add("different", true, bad)
	add("invalid", true, "invalid")
	add("installed", true, good)
	installed := filepath.Join(dst, "libraries", mavenCoordToRelPath("example:installed:1"))
	if err := os.MkdirAll(filepath.Dir(installed), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installed, []byte("present"), 0644); err != nil {
		t.Fatal(err)
	}
	profile, err := json.Marshal(map[string]any{"install": map[string]any{"minecraft": "1.12.2"}, "versionInfo": map[string]any{"libraries": libs}})
	if err != nil {
		t.Fatal(err)
	}
	makeFakeInstallerJar(t, installer, map[string][]byte{"install_profile.json": profile})
	if copied := CopyListedLibraries(context.Background(), src, dst, installer, copyTestFile); copied != 3 {
		t.Errorf("应复用三项，实际 %d", copied)
	}
	for _, lib := range libs {
		name := lib["name"].(string)
		data, err := os.ReadFile(filepath.Join(dst, "libraries", mavenCoordToRelPath(name)))
		switch strings.Split(name, ":")[1] {
		case "one", "either", "plain":
			if err != nil || string(data) != string(body) {
				t.Errorf("未复用 %s：%v", name, err)
			}
		case "installed":
			if string(data) != "present" {
				t.Errorf("不应替换已安装的 %s", name)
			}
		default:
			if !os.IsNotExist(err) {
				t.Errorf("不应复用 %s", name)
			}
		}
	}
	if n := harvestInstalledLibraries(dst, installer); n != 0 {
		t.Fatal("旧版安装器的新增复用范围应限于当前服务器")
	}
}
