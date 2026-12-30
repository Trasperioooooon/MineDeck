package forgeinstaller

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	add("omitted", true)
	delete(libs[len(libs)-1], "serverreq")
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
	for _, name := range []string{"one", "plain"} {
		rel := mavenCoordToRelPath("example:" + name + ":1")
		if err := copyTestFile(t.Context(), filepath.Join(src, rel), filepath.Join(sharedLibCacheRoot(), rel)); err != nil {
			t.Fatal(err)
		}
	}
	if n := restoreCachedLibraries(t.Context(), nil, t.TempDir(), installer, copyTestFile); n != 0 {
		t.Errorf("新建服务器不应从共享缓存取出旧版依赖：%d", n)
	}
	app.CacheDir = filepath.Join(root, "empty-cache")
	if n := harvestInstalledLibraries(dst, installer); n != 0 {
		t.Fatal("旧版安装器的新增复用范围应限于当前服务器")
	}
}

func legacyFixture(t *testing.T, libs string) (installer, src string) {
	t.Helper()
	root := t.TempDir()
	installer = filepath.Join(root, "installer.jar")
	profile := []byte(`{"versionInfo":{"libraries":[` + libs + `]}}`)
	if !json.Valid(profile) {
		t.Fatal("清单格式错误")
	}
	makeFakeInstallerJar(t, installer, map[string][]byte{"install_profile.json": profile})
	return installer, filepath.Join(root, "libraries")
}

func putTestLibrary(t *testing.T, dir, coord string) string {
	t.Helper()
	path := filepath.Join(dir, mavenCoordToRelPath(coord))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	makeFakeInstallerJar(t, path, map[string][]byte{"Test.class": []byte("file data")})
	return path
}

func TestLegacyReinstallRejectsBrokenJars(t *testing.T) {
	installer, src := legacyFixture(t, `{"name":"a:empty:1","serverreq":true},{"name":"a:broken:1","serverreq":true}`)
	makeFakeInstallerJar(t, putTestLibrary(t, src, "a:empty:1"), nil)
	path := putTestLibrary(t, src, "a:broken:1")
	// 只破坏条目的内容，ZIP 文件目录仍可读取。
	var data bytes.Buffer
	w := zip.NewWriter(&data)
	f, err := w.CreateHeader(&zip.FileHeader{Name: "Test.class", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	const content = "unchanged entry"
	if _, err := f.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(data.Bytes(), []byte(content))
	if at < 0 {
		t.Fatal("找不到测试条目")
	}
	data.Bytes()[at] ^= 1
	if err := os.WriteFile(path, data.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	if n := CopyListedLibraries(t.Context(), src, t.TempDir(), installer, copyTestFile); n != 0 {
		t.Fatalf("空包和条目校验失败的包都应重新下载，实际复用 %d 项", n)
	}
}

func TestLegacyReinstallKeepsChecksums(t *testing.T) {
	const coord = "example:lib:1"
	root := t.TempDir()
	path := putTestLibrary(t, root, coord)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum(b)
	good, bad := strings.ToUpper(hex.EncodeToString(sum[:])), strings.Repeat("a", 40)
	entry := func(digest string) string {
		if digest == "" {
			return `{"name":"example:lib:1","serverreq":true}`
		}
		return `{"name":"example:lib:1","serverreq":true,"checksums":["` + digest + `"]}`
	}
	for _, tc := range []struct {
		name, first, second string
		want                int
	}{
		{"有校验值后又省略", bad, "", 0},
		{"省略后有校验值", "", bad, 0},
		{"校验值全无效", "invalid", "", 0},
		{"一条记录损坏", good, "invalid", 0},
		{"第一项匹配", good, bad, 1},
		{"第二项匹配", bad, good, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			installer, _ := legacyFixture(t, entry(tc.first)+","+entry(tc.second))
			if n := CopyListedLibraries(t.Context(), root, t.TempDir(), installer, copyTestFile); n != tc.want {
				t.Fatalf("复用 %d 项，预期 %d 项", n, tc.want)
			}
		})
	}
}

func TestLegacyReinstallSkipsLinkedDirectories(t *testing.T) {
	installer, src := legacyFixture(t, `{"name":"example:lib:1","serverreq":true}`)
	if err := os.MkdirAll(src, 0755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	putTestLibrary(t, outside, "example:lib:1")
	link, target := filepath.Join(src, "example"), filepath.Join(outside, "example")
	if runtime.GOOS == "windows" {
		if b, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("建目录联接失败：%v %s", err, b)
		}
	} else if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if n := CopyListedLibraries(t.Context(), src, t.TempDir(), installer, copyTestFile); n != 0 {
		t.Fatal("不能把其他文件夹里的依赖当作本服务器的库")
	}
}

func TestLegacyReinstallLibraryScope(t *testing.T) {
	installer, src := legacyFixture(t, `{"name":"net.minecraft:server:1.12.2","serverreq":true},
		{"name":"example:..:1","serverreq":true},
		{"name":"example:sub/dir:1","serverreq":true},
		{"name":"example:sub\\dir:1","serverreq":true}`)
	if list := parseInstallerLibraries(installer, true); len(list) != 1 || list[0].rel != "net/minecraft/server/1.12.2/server-1.12.2.jar" {
		t.Errorf("不应将异常坐标解析成依赖路径：%+v", list)
	}
	putTestLibrary(t, src, "net.minecraft:server:1.12.2")
	if n := CopyListedLibraries(t.Context(), src, t.TempDir(), installer, copyTestFile); n != 0 {
		t.Error("不应复用原版服务端")
	}
	makeFakeInstallerJar(t, installer, map[string][]byte{"install_profile.json": []byte(`{"libraries":[{"name":"example:new:1"}],"versionInfo":{"libraries":[{"name":"example:old:1","serverreq":true}]}}`)})
	if list := parseInstallerLibraries(installer, true); len(list) != 1 || list[0].rel != "example/new/1/new-1.jar" {
		t.Errorf("已有新版清单，不应再合入旧版依赖：%+v", list)
	}
}
