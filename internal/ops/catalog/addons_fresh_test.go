package catalog

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/modcart"
	"minedeck/internal/ops"
	"minedeck/internal/tunnel"
)

// instance.addons.list 的 fresh：默认用几分钟内记着的 Modrinth 结果；为 true 时认文件、查项目、查更新三步都重新问，
// 问回来的新结果照样记下，再查一遍又不问了。
func TestAddonsListFresh(t *testing.T) {
	_, mgr, dir, _ := newCartCatalog(t)
	b, err := os.ReadFile(filepath.Join(dir, "mods", "needy.jar"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum(b)
	inner := fakeModrinth(t)
	var mu sync.Mutex
	count := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		count[r.URL.Path]++
		mu.Unlock()
		if r.URL.Path == "/version_files" { // 把 mods 里那个 jar 认成 Alpha 的一个版本，后面两步才有得问
			_ = json.NewEncoder(w).Encode(map[string]any{hex.EncodeToString(sum[:]): map[string]any{
				"id": "v-old", "project_id": "aaa", "version_number": "0.9", "loaders": []string{"fabric"}, "game_versions": []string{"1.20.1"}}})
			return
		}
		inner.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	reg := New(Env{Mgr: mgr, Tun: tunnel.NewManager(), Port: 27333, ModCart: modcart.New(filepath.Join(app.Base, "data", "fresh"), srv.URL)})

	steps := []string{"/version_files", "/projects", "/project/aaa/version"}
	snapshot := func() [3]int {
		mu.Lock()
		defer mu.Unlock()
		return [3]int{count[steps[0]], count[steps[1]], count[steps[2]]}
	}
	list := func(args map[string]any) {
		t.Helper()
		args["inst"] = "模组服"
		m, err := cartDo(t, reg, cartUI, "instance.addons.list", args)
		if err != nil || m["count"].(float64) != 1 || m["updatable"].(float64) != 1 {
			t.Fatalf("%v：应认出一个、有更新：%v %v", args, m, err)
		}
	}
	list(map[string]any{})
	first := snapshot()
	for i, n := range first {
		if n == 0 {
			t.Fatalf("第一次应问过 %s", steps[i])
		}
	}
	for _, args := range []map[string]any{{}, {"fresh": false}} {
		if list(args); snapshot() != first {
			t.Errorf("%v：不该再问 Modrinth：%v → %v", args, first, snapshot())
		}
	}
	list(map[string]any{"fresh": true})
	second := snapshot()
	for i := range second {
		if second[i] <= first[i] {
			t.Errorf("fresh 应重新问 %s：%d → %d", steps[i], first[i], second[i])
		}
	}
	if list(map[string]any{}); snapshot() != second {
		t.Errorf("fresh 以后再查不该又问：%v → %v", second, snapshot())
	}
	if _, err := cartDo(t, reg, cartUI, "instance.addons.list", map[string]any{"inst": "模组服", "fresh": "yes"}); ops.CodeOf(err) != 400 {
		t.Errorf("fresh 不是布尔值应报 400：%v", err)
	}
}
