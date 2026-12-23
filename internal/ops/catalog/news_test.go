package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/modcart"
	"minedeck/internal/news"
	"minedeck/internal/ops"
	"minedeck/internal/tunnel"
)

// 资讯的操作全部仅人工：内容是网上取来的字，不进 AI 的上下文。
func init() {
	stageLevels = append(stageLevels, map[ops.Level][]string{
		ops.HumanOnly: {"news.list", "news.refresh", "news.projects", "news.fit"},
	})
}

// newsCatalog 几种核心各一台服务器，资讯和 Modrinth 都是假的。返回注册表、待装清单和各接口被问了几次。
func newsCatalog(t *testing.T) (*ops.Registry, *modcart.Service, func(path string) int) {
	t.Helper()
	newCatalog(t)
	for dir, s := range map[string]inst.Settings{
		"n1": {Name: "模组服", Core: "fabric", MC: "1.20.1"}, "n2": {Name: "新版模组服", Core: "fabric", MC: "1.21.1"},
		"n3": {Name: "混合服", Core: "mohist", MC: "1.20.1"}, "n4": {Name: "代理", Core: "velocity", MC: "3.4.0"},
		"n5": {Name: "原版服", Core: "vanilla", MC: "1.21.4"}, "n6": {Name: "其他服", Core: "other", MC: "1.21.4"},
	} {
		b, _ := json.Marshal(s)
		if err := os.MkdirAll(filepath.Join(app.ServersDir, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(app.ServersDir, dir, "instance.json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}

	project := func(id, side string, versions, loaders []string) map[string]any {
		return map[string]any{"id": id, "slug": strings.ToLower(id), "title": id, "project_type": "mod", "server_side": side, "client_side": "optional",
			"icon_url": "https://cdn.modrinth.com/data/" + id + "/i.png", "downloads": 12345, "updated": "2026-12-17T08:00:00Z", "loaders": loaders, "game_versions": versions}
	}
	projects := []map[string]any{
		project("ModOnly1", "required", []string{"1.20.1", "1.21.1"}, []string{"fabric"}), // 两样各自都有，却没有 fabric 1.21.1 的版本
		project("BothSide", "optional", []string{"1.20.1", "1.21.1"}, []string{"fabric", "forge", "paper", "velocity"}),
		project("PlugOnly", "required", []string{"1.21.4"}, []string{"paper", "spigot"}),
		project("ClientOn", "unsupported", []string{"1.20.1"}, []string{"fabric"}),
		project("PackOnly", "required", []string{"1.20.1"}, []string{"fabric", "paper", "velocity"}),
	}
	projects[4]["project_type"] = "resourcepack" // 收录错了的：不是模组也不是插件
	projects = append(projects,
		project("NoType00", "required", []string{"1.20.1"}, []string{"fabric", "paper"}),    // 上游没给类型
		project("ClientPp", "unsupported", []string{"1.20.1"}, []string{"fabric", "paper"})) // 仅客户端，却写着支持 paper
	projects[5]["project_type"] = ""
	hits := make(chan string, 200)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits <- r.URL.Path
		q := r.URL.Query()
		switch p := r.URL.Path; {
		case p == "/feed":
			item := func(id, kind, mr string) map[string]any {
				return map[string]any{"id": id, "kind": kind, "title": id, "summary": "说明", "updated": "2026-12-23", "modrinth": mr, "body": "正文"}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"schema": 1, "items": []map[string]any{
				{"id": "set", "kind": "topic", "title": "专题", "summary": "说明", "updated": "2026-12-23", "fit": "Fabric", "members": []string{"mod", "both", "client"}, "body": "正文"},
				item("mod", "mod", "ModOnly1"), item("both", "modplugin", "BothSide"), item("plug", "plugin", "PlugOnly"), item("client", "mod", "ClientOn"), item("gone", "mod", "Gone0000"), item("pack", "mod", "PackOnly"),
				item("untyped", "mod", "NoType00"), item("clientpaper", "mod", "ClientPp"),
				{"id": "guide", "kind": "guide", "title": "教程", "summary": "说明", "updated": "2026-12-23", "url": "https://docs.test/", "lang": "zh", "body": "正文"},
			}})
		case p == "/projects":
			out := []map[string]any{}
			for _, x := range projects {
				if strings.Contains(q.Get("ids"), `"`+x["id"].(string)+`"`) {
					out = append(out, x)
				}
			}
			_ = json.NewEncoder(w).Encode(out)
		case strings.HasSuffix(p, "/version"):
			out := []map[string]any{}
			if !(strings.Contains(p, "ModOnly1") && strings.Contains(q.Get("game_versions"), "1.21.1")) {
				var loaders, mc []string
				_ = json.Unmarshal([]byte(q.Get("loaders")), &loaders)
				_ = json.Unmarshal([]byte(q.Get("game_versions")), &mc)
				out = append(out, map[string]any{"id": "v", "loaders": loaders, "game_versions": mc, "version_type": "release", "files": []map[string]any{{"filename": "a.jar"}}})
			}
			_ = json.NewEncoder(w).Encode(out)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	feed := news.New(news.Options{Dir: filepath.Join(app.Base, "data", "news"), Version: "3.5.0", URLs: []string{srv.URL + "/feed"}, Client: &http.Client{}})
	cart := modcart.New(filepath.Join(app.Base, "data", "modcart"), srv.URL)
	reg := New(Env{Mgr: mgr, Tun: tunnel.NewManager(), Port: 27333, ModCart: cart, News: feed})
	if st := feed.Get(context.Background(), true); len(st.Items) != 10 {
		t.Fatalf("假的资讯没取到：%+v", st)
	}
	seen := map[string]int{}
	return reg, cart, func(path string) int {
		for len(hits) > 0 {
			seen[<-hits]++
		}
		return seen[path]
	}
}

var uiCaller = ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}

// fits 核对一条，结果写成「服务器 → 各成员的结论」。
func fits(t *testing.T, reg *ops.Registry, id string) map[string]string {
	t.Helper()
	res, err := reg.Do(context.Background(), uiCaller, "news.fit", ops.ArgsOf(map[string]any{"id": id}))
	if err != nil {
		t.Fatalf("核对 %s：%v", id, err)
	}
	var v struct {
		Servers []newsServer `json:"servers"`
	}
	b, _ := json.Marshal(res)
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, s := range v.Servers {
		var one []string
		for _, it := range s.Items {
			one = append(one, it.ID+"="+it.Fit)
		}
		out[s.Name] = strings.Join(one, " ")
	}
	return out
}

func TestNewsFit(t *testing.T) {
	reg, _, hits := newsCatalog(t)
	check := func(id string, want map[string]string) {
		t.Helper()
		got := fits(t, reg, id)
		if len(got) != 7 {
			t.Fatalf("应有 7 台：%v", got)
		}
		for name, w := range want {
			if got[name] != w {
				t.Errorf("%s 装到「%s」：%s，应为 %s", id, name, got[name], w)
			}
		}
	}
	check("mod", map[string]string{"模组服": "mod=ok", "新版模组服": "mod=loader-version", "混合服": "mod=loader", "生存服": "mod=plugin-only",
		"代理": "mod=proxy", "原版服": "mod=vanilla", "其他服": "mod=other"})
	check("both", map[string]string{"模组服": "both=ok", "混合服": "both=ok", "生存服": "both=ok", "代理": "both=ok"})
	check("plug", map[string]string{"模组服": "plug=mod-only", "生存服": "plug=ok", "代理": "plug=proxy"})
	check("client", map[string]string{"模组服": "client=client", "生存服": "client=client"})
	check("pack", map[string]string{"模组服": "pack=type", "生存服": "pack=type", "代理": "pack=type"})
	check("untyped", map[string]string{"模组服": "untyped=type", "生存服": "untyped=type"})
	check("clientpaper", map[string]string{"模组服": "clientpaper=client", "生存服": "clientpaper=client"})
	check("gone", map[string]string{"模组服": "gone=missing", "生存服": "gone=missing", "原版服": "gone=vanilla"})
	check("set", map[string]string{"模组服": "mod=ok both=ok client=client", "生存服": "mod=plugin-only both=ok client=client"})
	if n := hits("/project/ModOnly1/version"); n != 2 { // fabric 的两个版本各一次，专题里又核对时用记着的
		t.Errorf("同样的加载器和版本只该问一次，ModOnly1 问了 %d 次", n)
	}
}

// 已经在清单里的说「已在清单中」；能装的加进去以后，再核对就变成在清单里。
func TestNewsFitFollowsCart(t *testing.T) {
	reg, _, _ := newsCatalog(t)
	if _, err := reg.Do(context.Background(), uiCaller, "modcart.add", ops.ArgsOf(map[string]any{"inst": "模组服", "projectIds": []string{"ModOnly1"}})); err != nil {
		t.Fatal(err)
	}
	if got := fits(t, reg, "set"); got["模组服"] != "mod=cart both=ok client=client" || got["新版模组服"] != "mod=loader-version both=ok client=client" {
		t.Errorf("核对结果：%v", got)
	}
}

// 核对和加入要说一样的话：说能装的一定加得进去，说仅客户端、不是模组、查不到的一定加不进去。
func TestNewsFitAgreesWithAdd(t *testing.T) {
	reg, _, _ := newsCatalog(t)
	ids := map[string]string{"mod": "ModOnly1", "both": "BothSide", "plug": "PlugOnly", "client": "ClientOn", "gone": "Gone0000", "pack": "PackOnly",
		"untyped": "NoType00", "clientpaper": "ClientPp"}
	n := 0
	for id, project := range ids {
		for server, got := range fits(t, reg, id) {
			fit := strings.TrimPrefix(got, id+"=")
			_, err := reg.Do(context.Background(), uiCaller, "modcart.add", ops.ArgsOf(map[string]any{"inst": server, "projectIds": []string{project}}))
			switch fit {
			case fitOK:
				n++
				if err != nil {
					t.Errorf("%s 说能装到「%s」，却加不进去：%v", id, server, err)
				}
			case "client", "type", "missing":
				if err == nil {
					t.Errorf("%s 说不能放进「%s」（%s），却加进去了", id, server, fit)
				}
			}
		}
	}
	if n < 6 {
		t.Errorf("能装的只核对了 %d 次，用例没起作用", n)
	}
}

func TestNewsFitErrors(t *testing.T) {
	reg, _, _ := newsCatalog(t)
	for _, id := range []string{"guide", "没有这一条"} {
		if _, err := reg.Do(context.Background(), uiCaller, "news.fit", ops.ArgsOf(map[string]any{"id": id})); ops.CodeOf(err) != 404 {
			t.Errorf("%s 不能加入待装清单，应 404：%v", id, err)
		}
	}
	// 待装清单的存档读不出来：加不进去，如实报错，不说「能装」
	path := filepath.Join(app.Base, "data", "modcart", "cart.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{坏了"), 0o644); err != nil {
		t.Fatal(err)
	}
	broken := New(Env{Mgr: mustManager(t), Tun: tunnel.NewManager(), Port: 27333, ModCart: modcart.New(filepath.Dir(path), "http://127.0.0.1:1"),
		News: cachedNews(t)})
	if _, err := broken.Do(context.Background(), uiCaller, "news.fit", ops.ArgsOf(map[string]any{"id": "mod"})); ops.CodeOf(err) != 503 {
		t.Errorf("清单读不出来应 503：%v", err)
	}
}

func mustManager(t *testing.T) *inst.Manager {
	t.Helper()
	m, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// cachedNews 用 newsCatalog 已经存下的缓存，不再联网。
func cachedNews(t *testing.T) *news.Service {
	t.Helper()
	return news.New(news.Options{Dir: filepath.Join(app.Base, "data", "news"), Version: "3.5.0", URLs: []string{"http://127.0.0.1:1"}, Client: &http.Client{}})
}

func TestNewsProjects(t *testing.T) {
	reg, _, _ := newsCatalog(t)
	res, err := reg.Do(context.Background(), uiCaller, "news.projects", nil)
	if err != nil {
		t.Fatal(err)
	}
	ps := res.(map[string]any)["projects"].(map[string]modcart.Project)
	if p := ps["BothSide"]; len(ps) != 7 || p.Downloads != 12345 || p.Updated != "2026-12-17" || p.Icon == "" || len(p.Loaders) != 4 {
		t.Errorf("项目信息：%+v", ps)
	}
}

// AI 助手、MCP、定时任务、游戏内 AI 都调不了，工具清单里也没有；局域网设备和远程管理员可以。
func TestNewsHumanOnly(t *testing.T) {
	reg, _, _ := newsCatalog(t)
	names := []string{"news.list", "news.refresh", "news.projects", "news.fit"}
	for _, src := range []ops.Source{ops.SrcAssistant, ops.SrcMCP, ops.SrcGameChat, ops.SrcCompanion, ops.SrcSchedule} {
		c := ops.Caller{Source: src, Local: true}
		for _, op := range reg.Available(c) {
			if slices.Contains(names, op.Name) {
				t.Errorf("%s 的工具清单里不该有 %s", src, op.Name)
			}
		}
		for _, n := range names {
			if _, err := reg.Do(context.Background(), c, n, ops.ArgsOf(map[string]any{"id": "mod"})); ops.CodeOf(err) != 403 {
				t.Errorf("%s 调 %s 应 403：%v", src, n, err)
			}
		}
	}
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.5", RemoteAdmin: true}
	for _, n := range names[:3] {
		if _, err := reg.Do(context.Background(), lan, n, nil); err != nil {
			t.Errorf("局域网设备应能调 %s：%v", n, err)
		}
	}
	if recs, _ := reg.Log.Query(ops.Query{Op: "news."}); len(recs) != 0 {
		t.Errorf("只看不改，不该写操作记录：%d 条", len(recs))
	}
}
