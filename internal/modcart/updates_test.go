package modcart

import (
	"archive/zip"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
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
