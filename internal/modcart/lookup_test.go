package modcart

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// 搜索用的假 Modrinth（issue #46）：比 fake_test.go 里那个像真的一些。项目、加载器、版本、server_side 照 2026-12 实测的写，
//   - 全文搜索：关键词按空白和连字符拆成词，每个词都要是标题或 slug 里某个词的开头才算搜到（同真的：fabric_api、kotlinforforge 搜不到，
//     fabric api、kotlin for forge 搜得到）；
//   - facets 按版本算（同真的：有 NeoForge 版、有 1.20.1 版，没有 NeoForge 1.20.1 版的，两样一起筛就筛掉了）；
//     认 project_type、categories、versions、server_side!=unsupported、project_id；
//   - /projects?ids= 按 ID 或 slug 查，带上所有版本合起来的 loaders 和 game_versions。插件的 project_type 回 mod（同真的）。
type searchFake struct {
	srv  *httptest.Server
	mods []fakeMod

	mu       sync.Mutex
	searches []url2 // 收到的 /search：query 和 facets
	projects int    // 收到几次 /projects
	down     string // 这个路径一律回 500
}

type url2 struct{ query, facets string }

type fakeMod struct {
	id, slug, title, kind, side string // kind：mod / plugin / resourcepack
	downloads                   int
	vers                        [][2]string // {加载器, MC 版本}
}

func newSearchFake(t *testing.T) *searchFake {
	t.Helper()
	f := &searchFake{mods: []fakeMod{
		{"P7dR8mSH", "fabric-api", "Fabric API", "mod", "optional", 100, [][2]string{{"fabric", "1.20.1"}, {"fabric", "1.21.1"}}},
		{"9s6osm5g", "cloth-config", "Cloth Config API", "mod", "optional", 50, [][2]string{{"fabric", "1.20.1"}, {"forge", "1.20.1"}, {"neoforge", "1.21.1"}}},
		{"ordsPcFz", "kotlin-for-forge", "Kotlin for Forge", "mod", "optional", 30, [][2]string{{"forge", "1.20.1"}, {"neoforge", "1.21.1"}}},
		{"QAGBst4M", "puzzles-lib", "Puzzles Lib", "mod", "optional", 20, [][2]string{{"fabric", "1.20.1"}, {"forge", "1.20.1"}}},
		{"smcorelb", "supermartijn642s-core-lib", "SuperMartijn642's Core Lib", "mod", "required", 15, [][2]string{{"forge", "1.20.1"}}},
		{"8BmcQJ2H", "geckolib", "Geckolib", "mod", "optional", 40, [][2]string{{"forge", "1.20.1"}, {"neoforge", "1.21.1"}}},
		{"sodiumxx", "sodium-extra", "Sodium Extra", "mod", "unsupported", 95, [][2]string{{"fabric", "1.20.1"}}},
		{"AANobbMI", "sodium", "Sodium", "mod", "unsupported", 90, [][2]string{{"fabric", "1.20.1"}, {"neoforge", "1.21.1"}}},
		{"cfsodfix", "create-fabric-sodium-fix", "Create Fabric Sodium Fix", "mod", "optional", 5, [][2]string{{"fabric", "1.20.1"}}},
		{"YL57xq9U", "iris", "Iris Shaders", "mod", "unsupported", 80, [][2]string{{"fabric", "1.20.1"}}},
		{"faith32x", "faithful-32x", "Faithful 32x", "resourcepack", "unsupported", 70, [][2]string{{"minecraft", "1.20.1"}}},
		{"vaultunl", "vaultunlocked", "VaultUnlocked", "plugin", "required", 3, [][2]string{{"paper", "1.20.1"}, {"spigot", "1.20.1"}}},
		{"vaultsxx", "axvaults", "AxVaults", "plugin", "required", 2, [][2]string{{"paper", "1.20.1"}}},
	}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

// words 标题、slug 拆成的词（小写，按非字母数字拆）。
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') })
}

func (m fakeMod) textMatch(q string) bool {
	have := append(words(m.title), words(m.slug)...)
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return r == ' ' || r == '-' }) {
		if !slices.ContainsFunc(have, func(h string) bool { return strings.HasPrefix(h, w) }) {
			return false
		}
	}
	return true
}

// facetMatch 一组 facets（组内或、组间且）。加载器和 MC 版本按版本算：得有一个版本两样都满足。
func (m fakeMod) facetMatch(groups [][]string) bool {
	project := func(cond string) (ok, known bool) {
		switch {
		case strings.HasPrefix(cond, "project_type:"):
			return strings.TrimPrefix(cond, "project_type:") == m.kind, true
		case cond == "server_side!=unsupported":
			return m.side != "unsupported", true
		case strings.HasPrefix(cond, "project_id:"):
			return strings.TrimPrefix(cond, "project_id:") == m.id, true
		}
		return false, false
	}
	var verGroups [][]string
	for _, g := range groups {
		if len(g) == 0 {
			continue
		}
		if _, known := project(g[0]); known {
			if !slices.ContainsFunc(g, func(c string) bool { ok, _ := project(c); return ok }) {
				return false
			}
			continue
		}
		verGroups = append(verGroups, g)
	}
	return slices.ContainsFunc(m.vers, func(v [2]string) bool {
		for _, g := range verGroups {
			if !slices.ContainsFunc(g, func(c string) bool { return c == "categories:"+v[0] || c == "versions:"+v[1] }) {
				return false
			}
		}
		return true
	})
}

func (m fakeMod) project() mrProject {
	typ := m.kind
	if typ == "plugin" {
		typ = "mod" // 同真的 Modrinth：插件的 project_type 也是 mod
	}
	p := mrProject{ID: m.id, Slug: m.slug, Title: m.title, ProjectType: typ, ServerSide: m.side}
	for _, v := range m.vers {
		if !slices.Contains(p.Loaders, v[0]) {
			p.Loaders = append(p.Loaders, v[0])
		}
		if !slices.Contains(p.GameVersions, v[1]) {
			p.GameVersions = append(p.GameVersions, v[1])
		}
	}
	return p
}

func (f *searchFake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	down := f.down == r.URL.Path
	f.mu.Unlock()
	if down {
		http.Error(w, "坏了", http.StatusInternalServerError)
		return
	}
	q := r.URL.Query()
	switch r.URL.Path {
	case "/projects":
		f.mu.Lock()
		f.projects++
		f.mu.Unlock()
		var ids []string
		_ = json.Unmarshal([]byte(q.Get("ids")), &ids)
		out := []mrProject{}
		for _, m := range f.mods {
			if slices.Contains(ids, m.id) || slices.Contains(ids, m.slug) {
				out = append(out, m.project())
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	case "/search":
		f.mu.Lock()
		f.searches = append(f.searches, url2{q.Get("query"), q.Get("facets")})
		f.mu.Unlock()
		var groups [][]string
		_ = json.Unmarshal([]byte(q.Get("facets")), &groups)
		var all []fakeMod
		for _, m := range f.mods {
			if m.textMatch(q.Get("query")) && m.facetMatch(groups) {
				all = append(all, m)
			}
		}
		slices.SortFunc(all, func(a, b fakeMod) int { return b.downloads - a.downloads })
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		page := all[min(offset, len(all)):]
		page = page[:min(limit, len(page))]
		hits := []map[string]any{}
		for _, m := range page {
			p := m.project()
			hits = append(hits, map[string]any{"project_id": m.id, "slug": m.slug, "project_type": p.ProjectType, "title": m.title,
				"description": "d", "downloads": m.downloads, "server_side": m.side})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"hits": hits, "total_hits": len(all)})
	default:
		http.NotFound(w, r)
	}
}

// first 收到的第一个 /search：主搜索（推 slug、再问一次都在它之后）。
func (f *searchFake) first() url2 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.searches) == 0 {
		return url2{}
	}
	return f.searches[0]
}

func (f *searchFake) setDown(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = path
}

func (f *searchFake) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.searches, f.projects = nil, 0
}

func ids(hits []Hit) []string {
	out := []string{}
	for _, h := range hits {
		out = append(out, h.Slug)
	}
	return out
}

var (
	qFabric   = SearchQuery{Type: "mod", Loaders: []string{"fabric"}, MC: "1.20.1"}
	qForge    = SearchQuery{Type: "mod", Loaders: []string{"forge"}, MC: "1.20.1"}
	qNeo1201  = SearchQuery{Type: "mod", Loaders: []string{"neoforge"}, MC: "1.20.1"}
	qNeo1211  = SearchQuery{Type: "mod", Loaders: []string{"neoforge"}, MC: "1.21.1"}
	qPaper    = SearchQuery{Type: "plugin", Loaders: []string{"paper", "spigot", "bukkit"}}
	qToolFab  = SearchQuery{Type: "mod", Loaders: []string{"fabric"}, MC: "1.20.1", ClientOK: true}
	qFabric19 = SearchQuery{Type: "mod", Loaders: []string{"fabric"}, MC: "1.19.2"}
)

func search(t *testing.T, s *Service, base SearchQuery, q string) *SearchResult {
	t.Helper()
	base.Q = q
	res, err := s.Search(context.Background(), base)
	if err != nil {
		t.Fatalf("搜 %q：%v", q, err)
	}
	return res
}

// 模组 ID（下划线、连写）、文件名都能搜到对应的项目，排在第一个；Modrinth 那边收到的是整理过的关键词。
func TestSearchFindsModIDs(t *testing.T) {
	f := newSearchFake(t)
	s := New(t.TempDir(), f.srv.URL)
	cases := []struct {
		q, slug, text string
		base          SearchQuery
	}{
		{"fabric_api", "fabric-api", "fabric api", qFabric},                           // 下划线：原样搜是 0 条
		{"cloth_config", "cloth-config", "cloth config", qFabric},                     // 同上
		{"kotlinforforge", "kotlin-for-forge", "kotlinforforge", qForge},              // 连写：全文搜不到，靠推出来的 slug
		{"puzzleslib", "puzzles-lib", "puzzleslib", qForge},                           // 同上
		{"supermartijn642corelib", "supermartijn642s-core-lib", "", qForge},           // 推不出来的，查表
		{"fabric", "fabric-api", "fabric", qFabric},                                   // Fabric API 老的模组 ID
		{"fabric-networking-api-v1", "fabric-api", "", qFabric},                       // Fabric API 拆开的模块
		{"fabric-api-0.92.2+1.20.1.jar", "fabric-api", "fabric api", qFabric},         // 文件名：去掉版本号
		{"geckolib-neoforge-1.21.1-4.6.6.jar", "geckolib", "geckolib", qNeo1211},      // 再去掉加载器字样
		{"geckolib3", "geckolib", "geckolib3", qForge},                                // 末尾的版本数字
		{"Kotlin for Forge", "kotlin-for-forge", "Kotlin for Forge", qForge},          // 照标题搜，照旧
		{"[1.20.1]cloth-config-11.1.106.jar", "cloth-config", "cloth config", qForge}, // 开头带 [版本]
	}
	for _, c := range cases {
		f.reset()
		res := search(t, s, c.base, c.q)
		if len(res.Hits) == 0 || res.Hits[0].Slug != c.slug || res.Exact == nil || !res.Exact.Listed || res.Exact.Slug != c.slug || res.Note != nil {
			t.Errorf("搜 %q 应把 %s 排第一个：hits=%v exact=%+v note=%+v", c.q, c.slug, ids(res.Hits), res.Exact, res.Note)
			continue
		}
		if c.text != "" && f.first().query != c.text {
			t.Errorf("搜 %q 时交给 Modrinth 全文搜索的应是 %q：%q", c.q, c.text, f.first().query)
		}
		if res.Hits[0].ProjectURL == "" {
			t.Errorf("搜 %q：排上来的那一条也要有项目页地址：%+v", c.q, res.Hits[0])
		}
	}
}

// 只在客户端用的前置：服务器上不列，说明「只在客户端用」；工具箱（给客户端挑）照常列，而且排第一个。
func TestSearchExplainsClientOnly(t *testing.T) {
	f := newSearchFake(t)
	s := New(t.TempDir(), f.srv.URL)
	res := search(t, s, qFabric, "sodium")
	if slices.Contains(ids(res.Hits), "sodium") || res.Exact == nil || res.Exact.Listed || res.Exact.Reason != "client" ||
		res.Note == nil || !strings.Contains(res.Note.Why, "「Sodium」只在客户端用") || res.Note.Next == "" {
		t.Fatalf("服务器上搜 sodium：hits=%v exact=%+v note=%+v", ids(res.Hits), res.Exact, res.Note)
	}
	if !slices.Contains(ids(res.Hits), "create-fabric-sodium-fix") {
		t.Fatalf("别的搜到的照常列：%v", ids(res.Hits))
	}
	if res.Exact.ProjectURL != "https://modrinth.com/mod/sodium" {
		t.Fatalf("没列出来的也要给项目页：%+v", res.Exact)
	}
	tool := search(t, s, qToolFab, "sodium")
	if got := ids(tool.Hits); len(got) < 2 || got[0] != "sodium" || got[1] != "sodium-extra" || tool.Note != nil {
		t.Fatalf("工具箱里 Sodium 应排在下载量更高的 Sodium Extra 前面：%v note=%+v", got, tool.Note)
	}
	// Iris 要的 Sodium：从「缺前置」点过来（Dep）也是同一句
	dep := qFabric
	dep.Dep = true
	if r := search(t, s, dep, "sodium"); r.Note == nil || !strings.Contains(r.Note.Why, "只在客户端用") {
		t.Fatalf("Dep 时：%+v", r.Note)
	}
}

// 加载器、Minecraft 版本对不上：说清是哪一样；NeoForge 1.20.1 上有 Forge 1.20.1 版的，提一句可以装 Forge 版。
func TestSearchExplainsLoaderAndVersion(t *testing.T) {
	f := newSearchFake(t)
	s := New(t.TempDir(), f.srv.URL)
	cases := []struct {
		base         SearchQuery
		q, reason    string
		why, nextHas string
	}{
		{qNeo1201, "cloth_config", "loader-version", "「Cloth Config API」没有 NeoForge 1.20.1 的版本。", "Forge 版"},
		{qFabric, "kotlinforforge", "loader", "「Kotlin for Forge」没有 Fabric 版本。", ""},
		{qFabric19, "fabric_api", "version", "「Fabric API」没有 Minecraft 1.19.2 的版本。", ""},
		{qPaper, "fabric-api", "loader", "「Fabric API」没有能装在插件服上的版本。", ""},
		{qFabric, "faithful-32x", "type", "「Faithful 32x」是资源包，不是模组或插件，装不进服务器。", ""},
	}
	for _, c := range cases {
		res := search(t, s, c.base, c.q)
		if res.Exact == nil || res.Exact.Listed || res.Exact.Reason != c.reason || res.Note == nil || res.Note.Why != c.why ||
			(c.nextHas == "" && res.Note.Next != "") || (c.nextHas != "" && !strings.Contains(res.Note.Next, c.nextHas)) {
			t.Errorf("搜 %q（%v %s）：exact=%+v note=%+v", c.q, c.base.Loaders, c.base.MC, res.Exact, res.Note)
		}
		if slices.Contains(ids(res.Hits), res.Exact.Slug) {
			t.Errorf("搜 %q：装不了的不该列出来：%v", c.q, ids(res.Hits))
		}
	}
	// 有 Forge 1.20.1 版、没有 NeoForge 1.20.1 版的：只有按版本一起筛才看得出来，要再问一次 Modrinth
	f.reset()
	search(t, s, qNeo1201, "cloth_config")
	if f.first().facets == "" || !slices.ContainsFunc(f.searches, func(u url2) bool { return strings.Contains(u.facets, "project_id:9s6osm5g") }) {
		t.Fatalf("应带上 project_id 按同样的条件问一次：%+v", f.searches)
	}
}

// Modrinth 上没有的（Vault、ProtocolLib）：一条都没有时说「搜不到」和下一步；从「缺前置」点过来、搜到的是别的，也说没有它。
// 搜得到、但都装不进这台服务器的，说「都不适合」。
func TestSearchExplainsNotOnModrinth(t *testing.T) {
	f := newSearchFake(t)
	s := New(t.TempDir(), f.srv.URL)
	res := search(t, s, qPaper, "ProtocolLib")
	if len(res.Hits) != 0 || res.Exact != nil || res.Note == nil || res.Note.Why != "Modrinth 上搜不到「ProtocolLib」。" ||
		!strings.Contains(res.Note.Next, "SpigotMC") || !strings.Contains(res.Note.Next, "待装清单") {
		t.Fatalf("搜 ProtocolLib：%+v", res)
	}
	if r := search(t, s, qForge, "somethingnotthere"); r.Note == nil || !strings.Contains(r.Note.Next, "CurseForge") {
		t.Fatalf("模组的下一步说 CurseForge：%+v", r.Note)
	}
	// 搜 Vault 能搜到 VaultUnlocked、AxVaults：平时就是普通的搜索结果，不多说
	plain := search(t, s, qPaper, "Vault")
	if len(plain.Hits) == 0 || plain.Note != nil || plain.Exact != nil {
		t.Fatalf("平时搜 Vault：%v exact=%+v note=%+v", ids(plain.Hits), plain.Exact, plain.Note)
	}
	dep := qPaper
	dep.Dep = true
	vault := search(t, s, dep, "Vault")
	if len(vault.Hits) == 0 || vault.Note == nil || vault.Note.Why != "Modrinth 上没有叫「Vault」的插件。" || !strings.Contains(vault.Note.Next, "SpigotMC") {
		t.Fatalf("缺前置 Vault：%v note=%+v", ids(vault.Hits), vault.Note)
	}
	// 「shaders」在插件服上：搜得到 Iris Shaders，但它不是插件
	some := search(t, s, qPaper, "shaders")
	if len(some.Hits) != 0 || some.Note == nil || !strings.Contains(some.Note.Why, "都不适合插件服") || strings.Contains(some.Note.Why, "客户端") {
		t.Fatalf("搜得到但都不适合：%+v", some.Note)
	}
	if some2 := search(t, s, qForge, "shaders"); some2.Note == nil || !strings.Contains(some2.Note.Why, "都不适合 Forge 1.20.1") || !strings.Contains(some2.Note.Why, "只在客户端用") {
		t.Fatalf("模组服上：%+v", some2.Note)
	}
}

// 多出来的请求只在第一页、带关键词、没选类别时才有；中文这种推不出 slug 的不去查；推 slug 那一下失败了照常返回搜索结果。
func TestSearchLookupOnlyWhenUseful(t *testing.T) {
	f := newSearchFake(t)
	s := New(t.TempDir(), f.srv.URL)
	ctx := context.Background()
	for _, q := range []SearchQuery{
		{Q: "fabric_api", Type: "mod", Loaders: fabric, MC: "1.20.1", Offset: 20},
		{Q: "fabric_api", Type: "mod", Loaders: fabric, MC: "1.20.1", Category: "library"},
		{Type: "mod", Loaders: fabric, MC: "1.20.1"},
		{Q: "小地图", Type: "mod", Loaders: fabric, MC: "1.20.1"},
	} {
		f.reset()
		res, err := s.Search(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if f.projects != 0 || res.Exact != nil {
			t.Errorf("%+v 不该去推 slug：/projects %d 次，exact=%+v", q, f.projects, res.Exact)
		}
	}
	f.reset()
	origWait := retryWait
	retryWait = 0
	defer func() { retryWait = origWait }()
	f.setDown("/projects")
	res := search(t, s, qForge, "kotlinforforge")
	if res.Exact != nil || len(res.Hits) != 0 || res.Note == nil {
		t.Fatalf("推 slug 失败时照常返回、只是认不出：%+v", res)
	}
	f.setDown("")
	// 关键词就是排第一的那个：不再多问
	f.reset()
	res = search(t, s, qFabric, "fabric-api")
	if len(f.searches) != 1 || res.Exact == nil || !res.Exact.Listed {
		t.Fatalf("第一页里就有，不用再问：%d 次 /search，exact=%+v", len(f.searches), res.Exact)
	}
}

// 关键词怎么整理、推出哪些 slug。
func TestParseNameAndCandidates(t *testing.T) {
	cases := []struct {
		q, text string
		want    []string // 必须在候选里的
	}{
		{"fabric_api", "fabric api", []string{"fabric_api", "fabric-api"}},
		{"kotlinforforge", "kotlinforforge", []string{"kotlinforforge", "kotlin-for-forge"}},
		{"forgeconfigapiport", "forgeconfigapiport", []string{"forge-config-api-port"}},
		{"cristellib", "cristellib", []string{"cristel-lib"}},
		{"yungsapi", "yungsapi", []string{"yungs-api"}},
		{"resourcefulconfig", "resourcefulconfig", []string{"resourceful-config"}},
		{"architectury", "architectury", []string{"architectury", "architectury-api"}},
		{"cloth-config2", "cloth config2", []string{"cloth-config"}},
		{"Xaeros_Minimap_24.0.3_Forge_1.20.jar", "Xaeros Minimap", []string{"xaeros-minimap"}},
		{"jei-1.20.1-forge-15.3.0.4.jar", "jei", []string{"jei"}},
		{"sodium-fabric-0.5.8+mc1.20.1.jar.disabled", "sodium", []string{"sodium-fabric", "sodium"}},
		{"kotlin-for-forge-4.10.0.jar", "kotlin for", []string{"kotlin-for-forge"}},
		{"yet_another_config_lib_v3", "yet another config lib v3", []string{"yacl"}},
		{"Botania 2", "Botania 2", []string{"botania-2"}}, // 不是文件名：单独的数字不当版本号拆掉
		{"somemod-2.jar", "somemod", []string{"somemod"}}, // 文件名里的才拆
	}
	for _, c := range cases {
		p := parseName(c.q)
		cands, _ := slugCandidates(p)
		if p.text != c.text {
			t.Errorf("%q 交给全文搜索的应是 %q：%q", c.q, c.text, p.text)
		}
		for _, w := range c.want {
			if !slices.Contains(cands, w) {
				t.Errorf("%q 的候选里应有 %q：%v", c.q, w, cands)
			}
		}
		if len(cands) > 12 {
			t.Errorf("%q 候选太多：%v", c.q, cands)
		}
	}
	if cands, _ := slugCandidates(parseName("ae")); len(cands) != 0 {
		t.Errorf("不到 3 个字符的不当 slug 去问：%v", cands)
	}
}

// 已安装列表的「缺前置」：本地读出来的模组 ID 和 Modrinth 上写的前置是同一个时合成一条、记上 slug（点了拿 slug 去搜，一定搜得到）；
// 只有 Modrinth 上写了的，名字用标题、同样记上 slug。只在客户端加载的模组（Fabric environment=client）要的前置不算服务器缺的，
// 本地核对（CheckLocal）也一样。
func TestInstalledMissingDepsCarrySlugs(t *testing.T) {
	dir := t.TempDir()
	mods := filepath.Join(dir, "mods")
	fabricMod := func(file, id, env string, deps ...string) string {
		dm := map[string]string{"minecraft": "*"}
		for _, d := range deps {
			dm[d] = "*"
		}
		meta := map[string]any{"schemaVersion": 1, "id": id, "name": id, "version": "1.0", "depends": dm}
		if env != "" {
			meta["environment"] = env
		}
		b, _ := json.Marshal(meta)
		p := writeJar(t, mods, file, map[string]string{"fabric.mod.json": string(b)})
		body, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return sha1Hex(body)
	}
	hNeedy := fabricMod("needy-1.0.jar", "needy", "", "kotlinforforge", "cloth_config")
	hIris := fabricMod("iris-1.0.jar", "iris", "client", "sodium")
	req := func(pid string) map[string]any {
		return map[string]any{"project_id": pid, "dependency_type": "required"}
	}
	ver := func(id, pid string, deps ...map[string]any) map[string]any {
		return map[string]any{"id": id, "project_id": pid, "version_number": "1.0", "loaders": []string{"fabric"}, "game_versions": []string{"1.20.1"},
			"dependencies": deps, "files": []any{map[string]any{"filename": pid + ".jar", "primary": true}}}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/version_files":
			_ = json.NewEncoder(w).Encode(map[string]any{
				hNeedy: ver("v-needy", "pneedy", req("ordsPcFz"), req("9s6osm5g"), req("pextra")),
				hIris:  ver("v-iris", "YL57xq9U", req("AANobbMI")),
			})
		case r.URL.Path == "/projects":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "pneedy", "slug": "needy", "title": "Needy", "project_type": "mod"},
				{"id": "YL57xq9U", "slug": "iris", "title": "Iris Shaders", "project_type": "mod", "server_side": "unsupported"},
				{"id": "ordsPcFz", "slug": "kotlin-for-forge", "title": "Kotlin for Forge", "project_type": "mod"},
				{"id": "9s6osm5g", "slug": "cloth-config", "title": "Cloth Config API", "project_type": "mod"},
				{"id": "pextra", "slug": "extra-lib", "title": "Extra Lib", "project_type": "mod"},
				{"id": "AANobbMI", "slug": "sodium", "title": "Sodium", "project_type": "mod", "server_side": "unsupported"},
			})
		default:
			_ = json.NewEncoder(w).Encode([]any{})
		}
	}))
	t.Cleanup(srv.Close)
	items, _, err := New(t.TempDir(), srv.URL).InspectInstalled(context.Background(), mods, "mod", fabric, "1.20.1", false)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]InstalledAddon{}
	for _, it := range items {
		by[it.File] = it
	}
	needy, iris := by["needy-1.0.jar"], by["iris-1.0.jar"]
	if got := strings.Join(needy.MissingDeps, ","); got != "cloth_config,kotlinforforge,Extra Lib" {
		t.Fatalf("缺前置（本地的留模组 ID，只在 Modrinth 上写了的用标题）：%q", got)
	}
	want := map[string]string{"kotlinforforge": "kotlin-for-forge", "cloth_config": "cloth-config", "Extra Lib": "extra-lib"}
	if !maps.Equal(needy.MissingSlugs, want) {
		t.Fatalf("缺前置对应的 slug：%v", needy.MissingSlugs)
	}
	if len(iris.MissingDeps) != 0 || len(iris.MissingSlugs) != 0 {
		t.Fatalf("只在客户端加载的 Iris 要的 Sodium 不算服务器缺的：%+v", iris)
	}
	missing, _, checked, err := CheckLocal(mods)
	if err != nil || checked != 1 || len(missing) != 2 || slices.ContainsFunc(missing, func(m MissingMod) bool { return m.ID == "sodium" }) {
		t.Fatalf("本地核对：%+v checked=%d %v", missing, checked, err)
	}
}
