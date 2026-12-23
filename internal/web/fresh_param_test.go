package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/modcart"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/tunnel"
)

// newFreshEnv 在 newCartEnv 的基础上把假的 Modrinth 换成会数请求的，「模组服」的 mods 里放一个 jar。
// 返回的 hits 是这条路径到现在一共被问了几次。
func newFreshEnv(t *testing.T) (e *fullEnv, hits func(path string) int) {
	t.Helper()
	base, mgr, dir := newCartEnv(t)
	jar := filepath.Join(dir, "mods", "someone.jar")
	if err := os.MkdirAll(filepath.Dir(jar), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jar, []byte("不是真的 jar，只用来算 SHA-1"), 0o644); err != nil {
		t.Fatal(err)
	}
	inner := cartModrinth(t)
	var mu sync.Mutex
	count := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		count[r.URL.Path]++
		mu.Unlock()
		inner.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	tun := tunnel.NewManager()
	reg := catalog.New(catalog.Env{Mgr: mgr, Tun: tun, Port: 27333,
		ModCart: modcart.New(filepath.Join(app.Base, "data", "modcart"), srv.URL)})
	return &fullEnv{h: New(mgr, tun, reg, catalog.NewAssistant(reg, catalog.NewAI(), Token)), dials: base.dials},
		func(path string) int { mu.Lock(); defer mu.Unlock(); return count[path] }
}

// 已安装模组那一页的 fresh：不带、空的、0、false 用几分钟内记着的结果，别的都算「重新问」（人点了「刷新」）。
func TestAddonsRouteFresh(t *testing.T) {
	e, hits := newFreshEnv(t)
	const asked = "/version_files"
	list := "/api/instances/" + url.PathEscape("模组服") + "/addons"
	if d := data(t, e.call(t, "GET", list, "", 200)); d["count"].(float64) != 1 || hits(asked) != 1 {
		t.Fatalf("第一次应问一次 Modrinth：%v，问了 %d 次", d, hits(asked))
	}
	for _, c := range []struct {
		query string
		fresh bool
	}{
		{"", false}, {"?fresh=", false}, {"?fresh=0", false}, {"?fresh=false", false}, {"?updates=0", false},
		{"?fresh=1", true}, {"?fresh=true", true}, {"?updates=0&fresh=1", true},
	} {
		before, want := hits(asked), 0
		if c.fresh {
			want = 1
		}
		if d := data(t, e.call(t, "GET", list+c.query, "", 200)); d["count"].(float64) != 1 {
			t.Errorf("%q：列表不对：%v", c.query, d)
		}
		if got := hits(asked) - before; got != want {
			t.Errorf("%q：又问了 %d 次 Modrinth，应为 %d 次", c.query, got, want)
		}
	}
}

// 检查前置的 fresh：按布尔值认，写错的报 400、不当成某一种。
func TestModCartDepsRouteFresh(t *testing.T) {
	e, hits := newFreshEnv(t)
	const asked = "/project/aaa/version"
	const deps = "/api/modcart/deps?core=fabric&mc=1.20.1"
	e.call(t, "POST", "/api/modcart", `{"projectIds":["aaa"]}`, 200)
	e.call(t, "GET", deps, "", 200)
	if hits(asked) == 0 {
		t.Fatal("第一次应问过 Modrinth")
	}
	for _, c := range []struct {
		query string
		code  int
		fresh bool
	}{
		{"", 200, false}, {"&fresh=", 200, false}, {"&fresh=0", 200, false}, {"&fresh=false", 200, false},
		{"&fresh=1", 200, true}, {"&fresh=true", 200, true},
		{"&fresh=yes", 400, false}, {"&fresh=2", 400, false},
	} {
		before := hits(asked)
		e.call(t, "GET", deps+c.query, "", c.code)
		if again := hits(asked) > before; again != c.fresh {
			t.Errorf("%q：重新问了 Modrinth = %v，应为 %v", c.query, again, c.fresh)
		}
	}
}
