package modcart

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
)

func writeFakeFabricJar(t *testing.T, path, modID, name, ver string, depIDs []string) string {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("fabric.mod.json")
	if err != nil {
		t.Fatal(err)
	}
	deps := map[string]string{"minecraft": "1.20.1"}
	for _, d := range depIDs {
		deps[d] = "*"
	}
	meta := map[string]any{
		"schemaVersion": 1,
		"id":            modID,
		"name":          name,
		"version":       ver,
		"depends":       deps,
	}
	if err := json.NewEncoder(w).Encode(meta); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum(b)
	return hex.EncodeToString(sum[:])
}

func TestInspectInstalledAndPlanLinkedUpdates(t *testing.T) {
	dir := t.TempDir()
	modsDir := filepath.Join(dir, "mods")
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 三个模组：lib（前置库，启用）、core（依赖 lib，启用）、addon（依赖 core，停用 .jar.disabled）
	hLib := writeFakeFabricJar(t, filepath.Join(modsDir, "lib-1.0.jar"), "mylib", "MyLib", "1.0.0", nil)
	hCore := writeFakeFabricJar(t, filepath.Join(modsDir, "core-1.0.jar"), "mycore", "MyCore", "1.0.0", []string{"mylib"})
	hAddon := writeFakeFabricJar(t, filepath.Join(modsDir, "addon-1.0.jar.disabled"), "myaddon", "MyAddon", "1.0.0", []string{"mycore"})

	const (
		newLibSHA1   = "1111111111111111111111111111111111111111"
		newCoreSHA1  = "2222222222222222222222222222222222222222"
		newAddonSHA1 = "3333333333333333333333333333333333333333"
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/version_files":
			_ = json.NewEncoder(w).Encode(map[string]any{
				hLib:   map[string]any{"id": "v-lib-1", "project_id": "plib", "version_number": "1.0.0", "loaders": []string{"fabric"}, "game_versions": []string{"1.20.1"}, "files": []any{map[string]any{"filename": "lib-1.0.jar", "primary": true, "hashes": map[string]string{"sha1": hLib}}}},
				hCore:  map[string]any{"id": "v-core-1", "project_id": "pcore", "version_number": "1.0.0", "loaders": []string{"fabric"}, "game_versions": []string{"1.20.1"}, "dependencies": []any{map[string]any{"project_id": "plib", "dependency_type": "required"}}, "files": []any{map[string]any{"filename": "core-1.0.jar", "primary": true, "hashes": map[string]string{"sha1": hCore}}}},
				hAddon: map[string]any{"id": "v-addon-1", "project_id": "paddon", "version_number": "1.0.0", "loaders": []string{"fabric"}, "game_versions": []string{"1.20.1"}, "dependencies": []any{map[string]any{"project_id": "pcore", "dependency_type": "required"}}, "files": []any{map[string]any{"filename": "addon-1.0.jar", "primary": true, "hashes": map[string]string{"sha1": hAddon}}}},
			})
		case r.URL.Path == "/projects":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "plib", "slug": "mylib", "title": "MyLib", "project_type": "mod"},
				{"id": "pcore", "slug": "mycore", "title": "MyCore", "project_type": "mod"},
				{"id": "paddon", "slug": "myaddon", "title": "MyAddon", "project_type": "mod"},
			})
		case r.URL.Path == "/project/plib/version":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "v-lib-2", "project_id": "plib", "version_number": "2.0.0", "version_type": "release", "date_published": "2026-11-01T00:00:00Z", "loaders": []string{"fabric"}, "game_versions": []string{"1.20.1"}, "files": []any{map[string]any{"filename": "lib-2.0.jar", "url": "http://example.invalid/lib-2.0.jar", "primary": true, "size": 100, "hashes": map[string]string{"sha1": newLibSHA1}}}},
			})
		case r.URL.Path == "/project/pcore/version":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "v-core-2", "project_id": "pcore", "version_number": "2.0.0", "version_type": "release", "date_published": "2026-11-01T00:00:00Z", "loaders": []string{"fabric"}, "game_versions": []string{"1.20.1"}, "dependencies": []any{map[string]any{"project_id": "plib", "dependency_type": "required"}}, "files": []any{map[string]any{"filename": "core-2.0.jar", "url": "http://example.invalid/core-2.0.jar", "primary": true, "size": 100, "hashes": map[string]string{"sha1": newCoreSHA1}}}},
			})
		case r.URL.Path == "/project/paddon/version":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "v-addon-2", "project_id": "paddon", "version_number": "2.0.0", "version_type": "release", "date_published": "2026-11-01T00:00:00Z", "loaders": []string{"fabric"}, "game_versions": []string{"1.20.1"}, "dependencies": []any{map[string]any{"project_id": "pcore", "dependency_type": "required"}}, "files": []any{map[string]any{"filename": "addon-2.0.jar", "url": "http://example.invalid/addon-2.0.jar", "primary": true, "size": 100, "hashes": map[string]string{"sha1": newAddonSHA1}}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := New(dir, srv.URL)
	items, _, err := svc.InspectInstalled(context.Background(), modsDir, "mod", []string{"fabric"}, "1.20.1", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("期望 3 项，实际 %d", len(items))
	}

	// 只点更新中间的 core-1.0.jar，应双向联动拉入前置 lib-1.0.jar（pre）和下游停用项 addon-1.0.jar.disabled（dep）
	plan := PlanAddonUpdates(items, []string{"core-1.0.jar"})
	if len(plan) != 3 {
		t.Fatalf("期望双向联动计划含 3 项，实际 %d：%+v", len(plan), plan)
	}
	byOld := map[string]AddonUpdateItem{}
	for _, it := range plan {
		byOld[it.OldFile] = it
	}
	if byOld["lib-1.0.jar"].Reason != "pre" || byOld["lib-1.0.jar"].DestFile != "lib-2.0.jar" {
		t.Fatalf("前置联动不对：%+v", byOld["lib-1.0.jar"])
	}
	if byOld["core-1.0.jar"].Reason != "" || byOld["core-1.0.jar"].DestFile != "core-2.0.jar" {
		t.Fatalf("直接更新项不对：%+v", byOld["core-1.0.jar"])
	}
	if byOld["addon-1.0.jar.disabled"].Reason != "dep" || !byOld["addon-1.0.jar.disabled"].Disabled || byOld["addon-1.0.jar.disabled"].DestFile != "addon-2.0.jar.disabled" {
		t.Fatalf("停用项联动与 .disabled 后缀保留不对：%+v", byOld["addon-1.0.jar.disabled"])
	}
}

func TestInspectInstalledOfflineGraceful(t *testing.T) {
	dir := t.TempDir()
	modsDir := filepath.Join(dir, "mods")
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeFabricJar(t, filepath.Join(modsDir, "solo-1.0.jar"), "solo", "SoloMod", "1.0.0", []string{"missing_lib"})

	origWait := retryWait
	retryWait = 0
	defer func() { retryWait = origWait }()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	svc := New(dir, srv.URL)
	items, _, err := svc.InspectInstalled(context.Background(), modsDir, "mod", []string{"fabric"}, "1.20.1", true)
	if err != nil {
		t.Fatalf("离线降级不应返回错误：%v", err)
	}
	if len(items) != 1 || items[0].Name != "SoloMod" || items[0].Recognized || items[0].Update != nil {
		t.Fatalf("离线结果异常：%+v", items)
	}
	if len(items[0].MissingDeps) != 1 || items[0].MissingDeps[0] != "missing_lib" {
		t.Fatalf("离线仍应返回本地缺失前置：%+v", items[0].MissingDeps)
	}
}

func writeFakePluginJar(t *testing.T, path, name, ver string) string {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("plugin.yml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("name: " + name + "\nversion: " + ver + "\nmain: test.Main\n")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum(b)
	return hex.EncodeToString(sum[:])
}

func TestInspectInstalledPluginMCMajorAndNewerCheck(t *testing.T) {
	dir := t.TempDir()
	pluginsDir := filepath.Join(dir, "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	hOnly21 := writeFakePluginJar(t, filepath.Join(pluginsDir, "only21-1.0.jar"), "Only21", "1.0.0")
	hMatch16 := writeFakePluginJar(t, filepath.Join(pluginsDir, "match16-1.0.jar"), "Match16", "1.0.0")
	hNewerBeta := writeFakePluginJar(t, filepath.Join(pluginsDir, "newerbeta-2.1.0-beta.1.jar"), "NewerBeta", "2.1.0-beta.1")
	hSameBeta := writeFakePluginJar(t, filepath.Join(pluginsDir, "samebeta-2.0.0-beta.1.jar"), "SameBeta", "2.0.0-beta.1")
	hBackport := writeFakePluginJar(t, filepath.Join(pluginsDir, "backport-2.0.0.jar"), "Backport", "2.0.0")

	const (
		shaOnly21    = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		shaMatch16Ok = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		shaMatch16Hi = "cccccccccccccccccccccccccccccccccccccccc"
		shaNewerOld  = "dddddddddddddddddddddddddddddddddddddddd"
		shaSameRel   = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
		shaBackport  = "ffffffffffffffffffffffffffffffffffffffff"
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/version_files":
			_ = json.NewEncoder(w).Encode(map[string]any{
				hOnly21:    map[string]any{"id": "v-o1", "project_id": "ponly21", "version_number": "1.0.0", "date_published": "2024-01-01T00:00:00Z", "loaders": []string{"paper"}, "game_versions": []string{"1.16.5"}, "files": []any{map[string]any{"filename": "only21-1.0.jar", "primary": true, "hashes": map[string]string{"sha1": hOnly21}}}},
				hMatch16:   map[string]any{"id": "v-m1", "project_id": "pmatch16", "version_number": "1.0.0", "date_published": "2024-01-01T00:00:00Z", "loaders": []string{"paper"}, "game_versions": []string{"1.16.5"}, "files": []any{map[string]any{"filename": "match16-1.0.jar", "primary": true, "hashes": map[string]string{"sha1": hMatch16}}}},
				hNewerBeta: map[string]any{"id": "v-nb1", "project_id": "pnewerbeta", "version_number": "2.1.0-beta.1", "version_type": "beta", "date_published": "2026-10-01T00:00:00Z", "loaders": []string{"paper"}, "game_versions": []string{"1.16.5"}, "files": []any{map[string]any{"filename": "newerbeta-2.1.0-beta.1.jar", "primary": true, "hashes": map[string]string{"sha1": hNewerBeta}}}},
				hSameBeta:  map[string]any{"id": "v-sb1", "project_id": "psamebeta", "version_number": "2.0.0-beta.1", "version_type": "beta", "date_published": "2026-10-01T00:00:00Z", "loaders": []string{"paper"}, "game_versions": []string{"1.16.5"}, "files": []any{map[string]any{"filename": "samebeta-2.0.0-beta.1.jar", "primary": true, "hashes": map[string]string{"sha1": hSameBeta}}}},
				hBackport:  map[string]any{"id": "v-bp1", "project_id": "pbackport", "version_number": "2.0.0", "version_type": "release", "date_published": "2026-09-01T00:00:00Z", "loaders": []string{"paper"}, "game_versions": []string{"1.16.5"}, "files": []any{map[string]any{"filename": "backport-2.0.0.jar", "primary": true, "hashes": map[string]string{"sha1": hBackport}}}},
			})
		case r.URL.Path == "/projects":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "ponly21", "slug": "only21", "title": "Only21", "project_type": "plugin"},
				{"id": "pmatch16", "slug": "match16", "title": "Match16", "project_type": "plugin"},
				{"id": "pnewerbeta", "slug": "newerbeta", "title": "NewerBeta", "project_type": "plugin"},
				{"id": "psamebeta", "slug": "samebeta", "title": "SameBeta", "project_type": "plugin"},
				{"id": "pbackport", "slug": "backport", "title": "Backport", "project_type": "plugin"},
			})
		case r.URL.Path == "/project/ponly21/version":
			if r.URL.Query().Get("game_versions") != "" {
				t.Errorf("插件查询版本不应按精确 game_versions 过滤，实际 query=%q", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "v-o2", "project_id": "ponly21", "version_number": "2.0.0", "version_type": "release", "date_published": "2026-11-01T00:00:00Z", "loaders": []string{"paper"}, "game_versions": []string{"1.21", "1.21.4"}, "files": []any{map[string]any{"filename": "only21-2.0.jar", "url": "http://example.invalid/only21-2.0.jar", "primary": true, "size": 100, "hashes": map[string]string{"sha1": shaOnly21}}}},
			})
		case r.URL.Path == "/project/pmatch16/version":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "v-m3", "project_id": "pmatch16", "version_number": "3.0.0", "version_type": "release", "date_published": "2026-11-10T00:00:00Z", "loaders": []string{"paper"}, "game_versions": []string{"1.21.4"}, "files": []any{map[string]any{"filename": "match16-3.0.jar", "url": "http://example.invalid/match16-3.0.jar", "primary": true, "size": 100, "hashes": map[string]string{"sha1": shaMatch16Hi}}}},
				{"id": "v-m2", "project_id": "pmatch16", "version_number": "1.5.0", "version_type": "release", "date_published": "2026-11-01T00:00:00Z", "loaders": []string{"paper"}, "game_versions": []string{"1.16", "1.16.4"}, "files": []any{map[string]any{"filename": "match16-1.5.jar", "url": "http://example.invalid/match16-1.5.jar", "primary": true, "size": 100, "hashes": map[string]string{"sha1": shaMatch16Ok}}}},
			})
		case r.URL.Path == "/project/pnewerbeta/version":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "v-nb-old", "project_id": "pnewerbeta", "version_number": "2.0.0", "version_type": "release", "date_published": "2026-09-01T00:00:00Z", "loaders": []string{"paper"}, "game_versions": []string{"1.16.5"}, "files": []any{map[string]any{"filename": "newerbeta-2.0.0.jar", "url": "http://example.invalid/newerbeta-2.0.0.jar", "primary": true, "size": 100, "hashes": map[string]string{"sha1": shaNewerOld}}}},
			})
		case r.URL.Path == "/project/psamebeta/version":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "v-sb-rel", "project_id": "psamebeta", "version_number": "2.0.0", "version_type": "release", "date_published": "2026-10-15T00:00:00Z", "loaders": []string{"paper"}, "game_versions": []string{"1.16.5"}, "files": []any{map[string]any{"filename": "samebeta-2.0.0.jar", "url": "http://example.invalid/samebeta-2.0.0.jar", "primary": true, "size": 100, "hashes": map[string]string{"sha1": shaSameRel}}}},
			})
		case r.URL.Path == "/project/pbackport/version":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "v-bp-old", "project_id": "pbackport", "version_number": "1.9.5", "version_type": "release", "date_published": "2026-11-20T00:00:00Z", "loaders": []string{"paper"}, "game_versions": []string{"1.16.5"}, "files": []any{map[string]any{"filename": "backport-1.9.5.jar", "url": "http://example.invalid/backport-1.9.5.jar", "primary": true, "size": 100, "hashes": map[string]string{"sha1": shaBackport}}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := New(dir, srv.URL)
	items, _, err := svc.InspectInstalled(context.Background(), pluginsDir, "plugin", []string{"paper", "spigot", "bukkit"}, "1.16.5", true)
	if err != nil {
		t.Fatal(err)
	}
	byFile := map[string]InstalledAddon{}
	for _, it := range items {
		byFile[it.File] = it
	}

	if u := byFile["only21-1.0.jar"].Update; u != nil {
		t.Fatalf("1.16.5 服务器面对只声明 1.21 的插件不应提示更新，实际：%+v", u)
	}
	if u := byFile["match16-1.0.jar"].Update; u == nil || u.To != "1.5.0" || u.FileName != "match16-1.5.jar" {
		t.Fatalf("1.16.5 服务器应选出同大版本 1.16.x 的 1.5.0 更新，实际：%+v", u)
	}
	if u := byFile["newerbeta-2.1.0-beta.1.jar"].Update; u != nil {
		t.Fatalf("已装更新的测试版 2.1.0-beta.1 面对 2.0.0 不应提示更新，实际：%+v", u)
	}
	if u := byFile["samebeta-2.0.0-beta.1.jar"].Update; u == nil || u.To != "2.0.0" {
		t.Fatalf("已装 2.0.0-beta.1 面对同版本正式版 2.0.0 应提示更新，实际：%+v", u)
	}
	if u := byFile["backport-2.0.0.jar"].Update; u != nil {
		t.Fatalf("已装 2.0.0 面对晚发布的旧分支维护版 1.9.5 不应提示回退更新，实际：%+v", u)
	}
}

func TestCompareAddonVersion(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"2.0.0", "2.0.0-beta.1", 1},
		{"2.1.0-beta.1", "2.0.0", 1},
		{"2.0.0-rc.1", "2.0.0-beta.2", 1},
		{"2.0.0-beta.10", "2.0.0-beta.2", 1},
		{"2.0.0-paper", "2.0.0", 0},
		{"1.9.5", "2.0.0", -1},
		{"1.20.1-2.5.27", "1.20.1-2.5.26", 1},
		{"v2.0", "2.0.0", 0},
	}
	for _, tc := range cases {
		got, ok := compareAddonVersion(tc.a, tc.b)
		if !ok || got != tc.want {
			t.Errorf("compareAddonVersion(%q, %q) = (%d, %v), want (%d, true)", tc.a, tc.b, got, ok, tc.want)
		}
	}
}

func TestMCMajorLinePrerelease(t *testing.T) {
	cases := []struct {
		in   string
		line string
		num  bool
	}{
		{"1.16.5", "1.16", true},
		{"1.21-pre1", "1.21", true},
		{"1.21-rc1", "1.21", true},
		{"1.21+build.1", "1.21", true},
		{"26.1-snapshot-2", "26.1", true},
		{"26.1.2", "26.1", true},
		{"24w14a", "24w14a", false},
		{"", "", false},
	}
	for _, tc := range cases {
		line, num := mcMajorLine(tc.in)
		if line != tc.line || num != tc.num {
			t.Errorf("mcMajorLine(%q) = (%q, %v), want (%q, %v)", tc.in, line, num, tc.line, tc.num)
		}
	}
}

func TestInspectInstalledProxyEmptyMCAndPrereleaseMC(t *testing.T) {
	const newSHA1 = "1212121212121212121212121212121212121212"

	runCase := func(t *testing.T, loaders []string, serverMC string, candGVs []string, wantUpdate bool) {
		t.Helper()
		dir := t.TempDir()
		pluginsDir := filepath.Join(dir, "plugins")
		if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		hJar := writeFakePluginJar(t, filepath.Join(pluginsDir, "demo-1.0.jar"), "DemoPlugin", "1.0.0")
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/version_files":
				_ = json.NewEncoder(w).Encode(map[string]any{
					hJar: map[string]any{
						"id": "v-cur", "project_id": "pdemo", "version_number": "1.0.0",
						"date_published": "2026-01-01T00:00:00Z", "loaders": loaders, "game_versions": []string{"1.20.4"},
						"files": []any{map[string]any{"filename": "demo-1.0.jar", "primary": true, "hashes": map[string]string{"sha1": hJar}}},
					},
				})
			case r.URL.Path == "/projects":
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{"id": "pdemo", "slug": "demo", "title": "DemoPlugin", "project_type": "plugin"},
				})
			case r.URL.Path == "/project/pdemo/version":
				if r.URL.Query().Get("game_versions") != "" {
					t.Errorf("插件更新查询不应带 game_versions 参数，实际 query=%q", r.URL.RawQuery)
				}
				_ = json.NewEncoder(w).Encode([]map[string]any{
					{
						"id": "v-new", "project_id": "pdemo", "version_number": "2.0.0", "version_type": "release",
						"date_published": "2026-11-01T00:00:00Z", "loaders": loaders, "game_versions": candGVs,
						"files": []any{map[string]any{
							"filename": "demo-2.0.jar", "url": "http://example.invalid/demo-2.0.jar",
							"primary": true, "size": 100, "hashes": map[string]string{"sha1": newSHA1},
						}},
					},
				})
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		svc := New(dir, srv.URL)
		items, _, err := svc.InspectInstalled(context.Background(), pluginsDir, "plugin", loaders, serverMC, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 1 {
			t.Fatalf("期望 1 项，实际 %d", len(items))
		}
		got := items[0].Update != nil
		if got != wantUpdate {
			t.Fatalf("serverMC=%q candGVs=%v: Update!=nil 为 %v，期望 %v（update=%+v）", serverMC, candGVs, got, wantUpdate, items[0].Update)
		}
	}

	t.Run("代理端mc为空时保留插件更新候选", func(t *testing.T) {
		runCase(t, []string{"velocity"}, "", []string{"1.20.4", "1.21.4"}, true)
	})
	t.Run("两段式预发布1.21-pre1匹配1.21.x", func(t *testing.T) {
		runCase(t, []string{"paper"}, "1.21-pre1", []string{"1.21.4"}, true)
	})
	t.Run("两段式快照26.1-snapshot-2匹配26.1", func(t *testing.T) {
		runCase(t, []string{"paper"}, "26.1-snapshot-2", []string{"26.1"}, true)
	})
	t.Run("1.16.5不匹配1.21-pre1", func(t *testing.T) {
		runCase(t, []string{"paper"}, "1.16.5", []string{"1.21-pre1"}, false)
	})
}

func TestInspectInstalledNoCandidateDepsWhenUpdateNil(t *testing.T) {
	dir := t.TempDir()
	pluginsDir := filepath.Join(dir, "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	hCur := writeFakePluginJar(t, filepath.Join(pluginsDir, "cur-2.0.jar"), "CurPlug", "2.0.0")
	const oldCandSHA1 = "abababababababababababababababababababab"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/version_files":
			_ = json.NewEncoder(w).Encode(map[string]any{
				hCur: map[string]any{
					"id": "v-200", "project_id": "pcur", "version_number": "2.0.0",
					"date_published": "2026-10-01T00:00:00Z", "loaders": []string{"paper"}, "game_versions": []string{"1.21.4"},
					"files": []any{map[string]any{"filename": "cur-2.0.jar", "primary": true, "hashes": map[string]string{"sha1": hCur}}},
				},
			})
		case r.URL.Path == "/projects":
			ids := r.URL.Query().Get("ids")
			if strings.Contains(ids, "pghostdep") {
				t.Errorf("it.Update 为空时不应收集候选版本依赖，却查询了 %q", ids)
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "pcur", "slug": "cur", "title": "CurPlug", "project_type": "plugin"},
			})
		case r.URL.Path == "/project/pcur/version":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": "v-195", "project_id": "pcur", "version_number": "1.9.5", "version_type": "release",
					"date_published": "2026-11-20T00:00:00Z", "loaders": []string{"paper"}, "game_versions": []string{"1.21.4"},
					"dependencies": []any{map[string]any{"project_id": "pghostdep", "dependency_type": "required"}},
					"files": []any{map[string]any{
						"filename": "cur-1.9.5.jar", "url": "http://example.invalid/cur-1.9.5.jar",
						"primary": true, "size": 100, "hashes": map[string]string{"sha1": oldCandSHA1},
					}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := New(dir, srv.URL)
	items, _, err := svc.InspectInstalled(context.Background(), pluginsDir, "plugin", []string{"paper"}, "1.21.4", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("期望 1 项，实际 %d", len(items))
	}
	if items[0].Update != nil {
		t.Fatalf("已装 2.0.0 不应提示降级到 1.9.5：%+v", items[0].Update)
	}
	if len(items[0].MissingDeps) != 0 || len(items[0].Needs) != 0 {
		t.Fatalf("未提示升级时不应混入候选版本依赖：missing=%v needs=%v", items[0].MissingDeps, items[0].Needs)
	}
}

// 已装模组的在线更新和待装清单一样（复审 5-2）：真的 Modrinth 时文件地址展开成国内镜像和官方两个候选，线路选「自动」时先测速；
// 版本信息是从 MCIM 拿的、文件地址是镜像域名的也认（以前只认 cdn.modrinth.com，直接报「下载地址不对」）。
// 两个域名都由本机的假服务器顶替（换掉 dl.Client 的传输层），不连外网。镜像对什么请求都回 503：文件只能从展开出来的官方地址下到；
// 这样的测速结果不记，每次都会再测，同一个进程里多跑几遍也测得到。
func TestDownloadToTempUsesBothRoutes(t *testing.T) {
	data := []byte(strings.Repeat("update-jar ", 300))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "x.jar", time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()
	target, _ := url.Parse(srv.URL)
	var mu sync.Mutex
	var mirror []string // 镜像收到的请求的 Range
	old := dl.Client.Transport
	dl.Client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Hostname() == app.ModrinthMirrorCDN {
			mu.Lock()
			mirror = append(mirror, req.Header.Get("Range"))
			mu.Unlock()
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Status: "503 Service Unavailable", Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
				Header: http.Header{}, Body: http.NoBody, Request: req}, nil
		}
		r := req.Clone(req.Context())
		r.URL.Scheme, r.URL.Host, r.Host = target.Scheme, target.Host, target.Host
		return http.DefaultTransport.RoundTrip(r)
	})
	t.Cleanup(func() { dl.Client.Transport = old })

	s := New(t.TempDir(), "") // 真的 Modrinth
	if !app.ProbeMods() {
		t.Fatal("用例假定模组线路是默认的「自动」")
	}
	u := UpdateInfo{FileName: "x.jar", URL: "https://" + app.ModrinthMirrorCDN + "/data/AABBCCDD/versions/EEFFGGHH/x.jar", SHA1: sha1Hex(data), Size: int64(len(data))}
	tmp, err := s.DownloadToTemp(context.Background(), u, t.TempDir(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmp)
	if b, _ := os.ReadFile(tmp); !bytes.Equal(b, data) {
		t.Fatal("下载下来的内容不对")
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Contains(mirror, "bytes=0-65535") {
		t.Errorf("「自动」时下载之前应先测一下镜像的速度：镜像收到的 %q", mirror)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// 在线更新下到一半取消（复核 R2-2）：带校验值的下载取消、失败时，dl.Fetch 留着续传用的 .part；临时文件每次是新的随机名字，
// 这个残片下次用不上，以前就一直留在 mods 里。取消（和下载失败走的是同一处清理）以后文件夹里什么都不剩。
func TestDownloadToTempCancelLeavesNothing(t *testing.T) {
	data := bytes.Repeat([]byte("update-jar "), 20000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data[:len(data)/2])
		w.(http.Flusher).Flush()
		<-r.Context().Done() // 后一半不给，等那头取消
	}))
	defer srv.Close()
	s := New(t.TempDir(), srv.URL) // API 指到本机：不是真的 Modrinth，下载地址照给的用
	mods := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	u := UpdateInfo{FileName: "x.jar", URL: srv.URL + "/x.jar", SHA1: sha1Hex(data), Size: int64(len(data))}
	done := make(chan error, 1)
	go func() {
		_, err := s.DownloadToTemp(ctx, u, mods, nil, nil)
		done <- err
	}()
	waitForPart(t, mods)
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("取消了应报错")
		}
	case <-time.After(30 * time.Second):
		t.Fatal("取消以后没有返回")
	}
	if ents, _ := os.ReadDir(mods); len(ents) != 0 {
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		t.Errorf("取消以后 mods 里不该剩下临时文件：%q", names)
	}
}

// waitForPart 等 dir 里出现续传残片（*.part）：下载已经开始写盘了。
func waitForPart(t *testing.T, dir string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		if m, _ := filepath.Glob(filepath.Join(dir, "*.part")); len(m) > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("等不到下载写盘（没有 .part）")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
