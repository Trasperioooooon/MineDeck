package catalog

// 自选模组 + 购物车的操作。

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl/dltest"
	"minedeck/internal/inst"
	"minedeck/internal/modcart"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
	"minedeck/internal/tunnel"
)

// brokenDownloads 假 Modrinth 上下载不了的文件名（测试下载失败用）。
var brokenDownloads sync.Map

// alphaVersionHits 假 Modrinth 收到几次「Alpha 有哪些版本」（看缓存、fresh 用）。
var alphaVersionHits atomic.Int64

// fakeModrinth 只有两个项目的假 Modrinth：Alpha（aaa）必装 Fabric API（fapi），都只有 fabric 1.20.1 的版本。
func fakeModrinth(t *testing.T) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	body := func(name string) []byte { return bytes.Repeat([]byte(name+";"), 400) }
	version := func(pid, fn string, deps ...map[string]any) map[string]any {
		sum := sha1.Sum(body(fn))
		if deps == nil {
			deps = []map[string]any{}
		}
		return map[string]any{"id": "v-" + pid, "project_id": pid, "version_number": "1.0", "version_type": "release",
			"date_published": "2026-01-01T00:00:00Z", "loaders": []string{"fabric"}, "game_versions": []string{"1.20.1"},
			"files":        []map[string]any{{"url": srv.URL + "/files/" + fn, "filename": fn, "primary": true, "size": len(body(fn)), "hashes": map[string]string{"sha1": hex.EncodeToString(sum[:])}}},
			"dependencies": deps}
	}
	projects := map[string]map[string]any{
		"aaa":  {"id": "aaa", "slug": "alpha", "title": "Alpha", "project_type": "mod", "server_side": "required", "license": map[string]any{"id": "MIT"}},
		"fapi": {"id": "fapi", "slug": "fabric-api", "title": "Fabric API", "project_type": "mod", "server_side": "optional", "license": map[string]any{"id": "Apache-2.0"}},
	}
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch p := r.URL.Path; {
		case p == "/search":
			reply(map[string]any{"hits": []map[string]any{{"project_id": "aaa", "slug": "alpha", "title": "Alpha", "description": "d",
				"downloads": 9, "icon_url": "", "license": "MIT", "server_side": "required", "facets": r.URL.Query().Get("facets")}}})
		case p == "/projects":
			var ids []string
			_ = json.Unmarshal([]byte(r.URL.Query().Get("ids")), &ids)
			out := []map[string]any{}
			for _, id := range ids {
				for _, pr := range projects {
					if pr["id"] == id || pr["slug"] == id {
						out = append(out, pr)
					}
				}
			}
			reply(out)
		case p == "/project/aaa/version":
			alphaVersionHits.Add(1)
			reply([]map[string]any{version("aaa", "alpha-1.0.jar", map[string]any{"project_id": "fapi", "dependency_type": "required"})})
		case p == "/project/fapi/version":
			reply([]map[string]any{version("fapi", "fabric-api-1.0.jar")})
		case p == "/version_files":
			reply(map[string]any{})
		case strings.HasPrefix(p, "/files/"):
			fn := strings.TrimPrefix(p, "/files/")
			if _, broken := brokenDownloads.Load(fn); broken {
				http.Error(w, "坏了", http.StatusBadGateway)
				return
			}
			_, _ = w.Write(body(fn))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// newCartCatalog 在 newCatalog 的基础上再放一个停着的 Fabric 1.20.1 实例「模组服」，mods 里有一个缺前置 ghost 的模组；
// 购物车接到假的 Modrinth 上。
func newCartCatalog(t *testing.T) (*ops.Registry, *inst.Manager, string, *modcart.Service) {
	t.Helper()
	newCatalog(t)
	srv := fakeModrinth(t)
	dir := filepath.Join(app.ServersDir, "s3")
	s, _ := json.Marshal(inst.Settings{Name: "模组服", Core: "fabric", MC: "1.20.1", XmxMB: 2048, XmsMB: 1024})
	if err := os.MkdirAll(filepath.Join(dir, "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	for p, b := range map[string]string{filepath.Join(dir, "instance.json"): string(s), filepath.Join(dir, "server.properties"): "server-port=25566\n"} {
		if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("fabric.mod.json")
	_, _ = w.Write([]byte(`{"id":"needy","name":"Needy","version":"1.0","depends":{"ghost":"*","minecraft":"1.20.1"}}`))
	_ = zw.Close()
	if err := os.WriteFile(filepath.Join(dir, "mods", "needy.jar"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	cart := modcart.New(filepath.Join(app.Base, "data", "modcart"), srv.URL)
	return New(Env{Mgr: mgr, Tun: tunnel.NewManager(), Port: 27333, ModCart: cart}), mgr, dir, cart
}

var cartUI = ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}

func cartDo(t *testing.T, reg *ops.Registry, c ops.Caller, name string, args map[string]any) (map[string]any, error) {
	t.Helper()
	res, err := reg.Do(context.Background(), c, name, ops.ArgsOf(args))
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(res)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m, nil
}

// 购物车的读操作：搜索可以只给核心和版本（实例还没建）；加进草稿车；查前置；参数不对时说清楚。
func TestModCartReadOps(t *testing.T) {
	reg, _, _, _ := newCartCatalog(t)
	m, err := cartDo(t, reg, cartUI, "modcart.search", map[string]any{"q": "alpha", "core": "fabric", "mc": "1.20.1"})
	if err != nil || m["type"] != "mod" || len(m["hits"].([]any)) != 1 {
		t.Fatalf("按核心和版本搜：%v %v", m, err)
	}
	for args, want := range map[string]map[string]any{
		"要给服务器名称": {"q": "x"},
		"装不了":     {"q": "x", "core": "vanilla", "mc": "1.20.1"},
		"MC 版本":   {"q": "x", "core": "fabric"},
	} {
		if _, err := cartDo(t, reg, cartUI, "modcart.search", want); err == nil || ops.CodeOf(err) != 400 || !strings.Contains(err.Error(), args) {
			t.Errorf("%v：应报 400「%s」，得到 %v", want, args, err)
		}
	}
	if _, err := cartDo(t, reg, cartUI, "modcart.search", map[string]any{"q": "x", "inst": "没有这台"}); ops.CodeOf(err) != 404 {
		t.Errorf("实例不存在应报 404：%v", err)
	}
	// 关键词对上了项目：结果带 exact；dep（报缺的前置）时第一页没有同名的，note 里说 Modrinth 上没有它（#46）
	if m, err := cartDo(t, reg, cartUI, "modcart.search", map[string]any{"q": "alpha", "core": "fabric", "mc": "1.20.1", "dep": true}); err != nil ||
		m["exact"] == nil || m["exact"].(map[string]any)["listed"] != true || m["note"] != nil {
		t.Errorf("搜 alpha：%v %v", m, err)
	}
	if m, err := cartDo(t, reg, cartUI, "modcart.search", map[string]any{"q": "zzz_lib", "core": "fabric", "mc": "1.20.1", "dep": true}); err != nil ||
		m["exact"] != nil || m["note"] == nil || !strings.Contains(fmt.Sprint(m["note"]), "Modrinth 上没有叫「zzz_lib」的模组") {
		t.Errorf("缺前置 zzz_lib：%v %v", m, err)
	}
	if m, err := cartDo(t, reg, cartUI, "modcart.list", map[string]any{"core": "fabric", "mc": "1.20.1"}); err != nil || m["max"] != float64(modcart.MaxItems) {
		t.Errorf("清单要带上限 max（#44）：%v %v", m, err)
	}

	m, err = cartDo(t, reg, cartUI, "modcart.add", map[string]any{"projectIds": []string{"alpha", "nope"}})
	if err != nil || m["count"].(float64) != 1 || len(m["skipped"].([]any)) != 1 {
		t.Fatalf("加进草稿车：%v %v", m, err)
	}
	if _, err := cartDo(t, reg, cartUI, "modcart.add", map[string]any{"projectIds": []string{}}); ops.CodeOf(err) != 400 {
		t.Errorf("空的 projectIds 应报 400：%v", err)
	}
	if m, _ = cartDo(t, reg, cartUI, "modcart.list", map[string]any{}); m["count"].(float64) != 1 {
		t.Errorf("草稿车：%v", m)
	}
	if m, _ = cartDo(t, reg, cartUI, "modcart.list", map[string]any{"inst": "模组服"}); m["count"].(float64) != 0 {
		t.Errorf("实例的车应是空的：%v", m)
	}

	m, err = cartDo(t, reg, cartUI, "modcart.deps", map[string]any{"core": "fabric", "mc": "1.20.1"})
	if err != nil {
		t.Fatal(err)
	}
	// Modrinth 上查到的版本记几分钟：再查一遍不再问；fresh（人点了「检查前置」）重新问（#45）
	hits := alphaVersionHits.Load()
	if _, err := cartDo(t, reg, cartUI, "modcart.deps", map[string]any{"core": "fabric", "mc": "1.20.1"}); err != nil || alphaVersionHits.Load() != hits {
		t.Errorf("再查一遍不该再问 Modrinth：%d → %d %v", hits, alphaVersionHits.Load(), err)
	}
	if _, err := cartDo(t, reg, cartUI, "modcart.deps", map[string]any{"core": "fabric", "mc": "1.20.1", "fresh": true}); err != nil || alphaVersionHits.Load() != hits+1 {
		t.Errorf("fresh 要重新问：%d → %d %v", hits, alphaVersionHits.Load(), err)
	}
	files := m["files"].([]any)
	if len(files) != 2 || len(m["missing"].([]any)) != 1 {
		t.Fatalf("前置：%v", m)
	}
	for _, f := range files {
		if f := f.(map[string]any); f["url"] != nil || f["sha1"] != nil || f["fileName"] == "" {
			t.Errorf("给 AI 的结果不该带下载地址和哈希：%v", f)
		}
	}

	if m, _ = cartDo(t, reg, cartUI, "modcart.remove", map[string]any{"projectId": "aaa"}); m["count"].(float64) != 0 {
		t.Errorf("拿掉以后：%v", m)
	}
	_, _ = cartDo(t, reg, cartUI, "modcart.add", map[string]any{"projectIds": []string{"alpha"}})
	if m, _ = cartDo(t, reg, cartUI, "modcart.clear", map[string]any{}); m["count"].(float64) != 0 {
		t.Errorf("清空以后：%v", m)
	}

	m, err = cartDo(t, reg, cartUI, "instance.mods.deps", map[string]any{"inst": "模组服"})
	if err != nil || m["count"].(float64) != 1 || !strings.Contains(string(mustJSON(m["missing"])), "ghost") || m["checked"].(float64) != 1 {
		t.Fatalf("本地依赖：%v %v", m, err)
	}
	if _, err := cartDo(t, reg, cartUI, "instance.mods.deps", map[string]any{"inst": "生存服"}); err != nil {
		t.Errorf("插件服读 plugins：%v", err)
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

// waitTask 等后台任务结束。
func waitTask(t *testing.T, mgr *inst.Manager, id string) tasks.Snapshot {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if tk := mgr.Tasks.Get(id); tk != nil {
			if s := tk.Snapshot(); s.Ended {
				return s
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("任务 %s 没结束", id)
	return tasks.Snapshot{}
}

// 人在界面上点「安装」：马上返回任务编号，后台装上购物车里的和必装前置，草稿车（includeDraft）一起装；
// 装上的从车里拿掉；还缺的前置写进任务的提示。同一台同时只装一批。
func TestModCartInstall(t *testing.T) {
	reg, mgr, dir, cart := newCartCatalog(t)
	if _, err := cartDo(t, reg, cartUI, "modcart.install", map[string]any{"inst": "模组服"}); ops.CodeOf(err) != 400 {
		t.Fatalf("空车应报 400：%v", err)
	}
	if _, err := cartDo(t, reg, cartUI, "modcart.add", map[string]any{"projectIds": []string{"aaa"}}); err != nil {
		t.Fatal(err)
	}
	// 刚查过前置（版本记着了），真装的那一次也要重新问 Modrinth：装的是那一刻最新的版本（#45）
	if _, err := cartDo(t, reg, cartUI, "modcart.deps", map[string]any{"inst": "模组服", "includeDraft": true}); err != nil {
		t.Fatal(err)
	}
	hits := alphaVersionHits.Load()
	m, err := cartDo(t, reg, cartUI, "modcart.install", map[string]any{"inst": "模组服", "includeDraft": true})
	if err != nil {
		t.Fatal(err)
	}
	s := waitTask(t, mgr, m["taskId"].(string))
	if s.Err != "" || s.Kind != "mods" || s.Result != "模组服" {
		t.Fatalf("任务：%+v", s)
	}
	if alphaVersionHits.Load() != hits+1 {
		t.Errorf("安装时要重新问版本：%d → %d", hits, alphaVersionHits.Load())
	}
	for _, fn := range []string{"alpha-1.0.jar", "fabric-api-1.0.jar"} {
		if _, err := os.Stat(filepath.Join(dir, "mods", fn)); err != nil {
			t.Errorf("没装上 %s", fn)
		}
	}
	ents, _ := os.ReadDir(filepath.Join(dir, "mods"))
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".download") {
			t.Errorf("留下了临时文件 %s", e.Name())
		}
	}
	var still bool
	for _, w := range s.Warnings {
		if w.Kind == "still-missing-deps" && strings.Contains(w.Items[0].Name, "ghost") && strings.Contains(w.Items[0].Name, "Needy") {
			still = true
		}
	}
	if !still {
		t.Errorf("还缺的前置应写进提示：%+v", s.Warnings)
	}
	if m, _ = cartDo(t, reg, cartUI, "modcart.list", map[string]any{}); m["count"].(float64) != 0 {
		t.Errorf("装上的应从草稿车拿掉：%v", m)
	}

	// 再装一次：服务器里已经有了，跳过，不重复下载
	_, _ = cartDo(t, reg, cartUI, "modcart.add", map[string]any{"inst": "模组服", "projectIds": []string{"aaa"}})
	m, _ = cartDo(t, reg, cartUI, "modcart.install", map[string]any{"inst": "模组服"})
	s = waitTask(t, mgr, m["taskId"].(string))
	if s.Err != "" || !strings.Contains(strings.Join(s.Log, "\n"), "跳过") {
		t.Fatalf("已有的应跳过：%+v", s)
	}

	// 同一台正在装：409
	_, _ = cartDo(t, reg, cartUI, "modcart.add", map[string]any{"inst": "模组服", "projectIds": []string{"aaa"}})
	release, err := cart.BeginInstall("模组服")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cartDo(t, reg, cartUI, "modcart.install", map[string]any{"inst": "模组服"}); ops.CodeOf(err) != 409 {
		t.Errorf("同一台正在装应报 409：%v", err)
	}
	release()
}

// AI 发起安装：生成提案，卡片上逐个列出要下载的文件（含前置和许可证），前置条件是购物车的指纹：确认前车变了，提案作废。
func TestModCartInstallProposal(t *testing.T) {
	reg, _, _, _ := newCartCatalog(t)
	ai := ops.Caller{Source: ops.SrcAssistant, Session: "s1", Local: true}
	if _, err := cartDo(t, reg, ai, "modcart.add", map[string]any{"inst": "模组服", "projectIds": []string{"alpha"}}); err != nil {
		t.Fatalf("AI 能直接加进车（读操作）：%v", err)
	}
	res, err := reg.Do(context.Background(), ai, "modcart.install", ops.ArgsOf(map[string]any{"inst": "模组服"}))
	if err != nil {
		t.Fatal(err)
	}
	p, ok := res.(*ops.Proposal)
	if !ok {
		t.Fatalf("AI 发起的安装应生成提案：%T", res)
	}
	if len(p.Plan.Changes) != 2 || !strings.Contains(p.Plan.Changes[0].After, "mods/alpha-1.0.jar") ||
		!strings.Contains(p.Plan.Changes[0].After, "MIT") || !strings.Contains(p.Plan.Changes[1].What, "前置") ||
		!strings.Contains(p.Plan.Summary, "另补 1 个必装前置") {
		t.Fatalf("提案：%+v %+v", p.Plan, p.Plan.Changes)
	}
	// 确认前车里多了东西：提案作废
	if _, err := cartDo(t, reg, cartUI, "modcart.add", map[string]any{"inst": "模组服", "projectIds": []string{"fapi"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Confirm(context.Background(), cartUI, p.ID, false); ops.CodeOf(err) != 409 {
		t.Fatalf("车变了，确认应报 409：%v", err)
	}
}

// 给 AI 的 modcart.deps 结果放得进 16 KB：一般大小的车逐个列出；满满一车（50 项各带一个前置，名字都很长）时
// 先不列车里的、再不行只给个数，JSON 始终完整。界面拿到的仍是带文件名和大小的完整结果。
func TestDepsViewForAI(t *testing.T) {
	plan := func(n int) *modcart.Plan {
		p := &modcart.Plan{Files: []modcart.File{}, Missing: []modcart.DepInfo{}, Optional: []modcart.DepInfo{},
			Conflicts: []string{}, LocalHits: []string{}, Unresolved: []modcart.Unresolved{}}
		for i := range n {
			title := fmt.Sprintf("Some Fairly Long Mod Name Number %02d (Fabric Edition)", i)
			p.Files = append(p.Files, modcart.File{ProjectID: fmt.Sprintf("P%07d", i), Slug: fmt.Sprintf("some-long-mod-%02d", i), Title: title,
				VersionID: "abcdefgh", VersionNumber: "12.1.785+fabric-1.20.1", VersionType: "release", FileName: fmt.Sprintf("some-long-mod-%02d-12.1.785+fabric-1.20.1.jar", i),
				URL: "https://cdn.modrinth.com/data/x/versions/y/file.jar", SHA1: strings.Repeat("a", 40), Size: 2 << 20, License: "LGPL-3.0-or-later"})
			dep := modcart.File{ProjectID: fmt.Sprintf("D%07d", i), Title: fmt.Sprintf("Library Dependency Number %02d API", i), VersionNumber: "0.92.2+1.20.1",
				FileName: fmt.Sprintf("library-dependency-%02d-0.92.2+1.20.1.jar", i), License: "Apache-2.0", FromDep: true, DependencyOf: title}
			p.Files = append(p.Files, dep)
			p.Missing = append(p.Missing, modcart.DepInfo{Project: dep, DependencyType: "required", DependencyOf: title})
		}
		return p
	}
	size := func(v any) int { return len(mustJSON(v)) }
	small := depsView(10, plan(10), true)
	if small["note"] != nil {
		t.Fatalf("10 项不该省略：%v", small["note"])
	}
	if got := len(mustJSONList(small["files"])); got != 20 {
		t.Fatalf("10 项应逐个列出 20 个文件：%d", got)
	}
	full := depsView(50, plan(50), true)
	if size(full) > 16<<10 || full["note"] == nil {
		t.Fatalf("满车给 AI 的结果 %d 字节，应在 16 KB 以内并注明省略：%v", size(full), full["note"])
	}
	if !strings.Contains(string(mustJSON(full["missing"])), "D0000049") {
		t.Fatal("要补的前置不能省")
	}
	if ui := depsView(50, plan(50), false); len(mustJSONList(ui["files"])) != 100 || strings.Contains(string(mustJSON(ui)), "cdn.modrinth.com") {
		t.Fatal("界面拿到的应是完整清单（不带下载地址）")
	}
}

func mustJSONList(v any) []any {
	var out []any
	_ = json.Unmarshal(mustJSON(v), &out)
	return out
}

// 复审补的：有文件没下载成功时购物车整辆不动（没下成的是 Alpha 的前置，拿掉 Alpha 下次就不会再补它）；
// 网好了再装一次，已经装上的跳过、只补没装上的，装完才拿掉。
func TestModCartInstallPartialFailure(t *testing.T) {
	dltest.FastRetry(t) // 下载失败以后三轮照走，轮与轮之间不等
	reg, mgr, dir, _ := newCartCatalog(t)
	brokenDownloads.Store("fabric-api-1.0.jar", true)
	defer brokenDownloads.Delete("fabric-api-1.0.jar")
	_, _ = cartDo(t, reg, cartUI, "modcart.add", map[string]any{"inst": "模组服", "projectIds": []string{"aaa"}})
	m, err := cartDo(t, reg, cartUI, "modcart.install", map[string]any{"inst": "模组服"})
	if err != nil {
		t.Fatal(err)
	}
	s := waitTask(t, mgr, m["taskId"].(string))
	var warned bool
	for _, w := range s.Warnings {
		warned = warned || (w.Kind == "download-failed" && strings.Contains(w.Items[0].Name, "fabric-api-1.0.jar"))
	}
	if s.Err != "" || !warned {
		t.Fatalf("前置没下载成功应是带提示的完成：%+v", s)
	}
	if _, err := os.Stat(filepath.Join(dir, "mods", "alpha-1.0.jar")); err != nil {
		t.Fatal("Alpha 本身应已装上")
	}
	if m, _ = cartDo(t, reg, cartUI, "modcart.list", map[string]any{"inst": "模组服"}); m["count"].(float64) != 1 {
		t.Fatalf("有没下载成功的，车不该动：%v", m)
	}

	brokenDownloads.Delete("fabric-api-1.0.jar")
	m, _ = cartDo(t, reg, cartUI, "modcart.install", map[string]any{"inst": "模组服"})
	s = waitTask(t, mgr, m["taskId"].(string))
	if s.Err != "" {
		t.Fatalf("再装一次：%+v", s)
	}
	if _, err := os.Stat(filepath.Join(dir, "mods", "fabric-api-1.0.jar")); err != nil {
		t.Fatal("再装一次应补上 Fabric API")
	}
	if m, _ = cartDo(t, reg, cartUI, "modcart.list", map[string]any{"inst": "模组服"}); m["count"].(float64) != 0 {
		t.Fatalf("都装上了应从车里拿掉：%v", m)
	}

	// 这时车里的都在服务器上了：AI 发起安装不出空卡片，直接说明；deps 带上草稿车一起算
	ai := ops.Caller{Source: ops.SrcAssistant, Session: "s2", Local: true}
	_, _ = cartDo(t, reg, ai, "modcart.add", map[string]any{"inst": "模组服", "projectIds": []string{"aaa"}})
	if _, err := reg.Do(context.Background(), ai, "modcart.install", ops.ArgsOf(map[string]any{"inst": "模组服"})); ops.CodeOf(err) != 400 ||
		!strings.Contains(err.Error(), "已经有了") {
		t.Fatalf("没有要下载的应报 400 并说明：%v", err)
	}
	_, _ = cartDo(t, reg, ai, "modcart.add", map[string]any{"projectIds": []string{"fapi"}})
	m, err = cartDo(t, reg, ai, "modcart.deps", map[string]any{"inst": "模组服", "includeDraft": true})
	if err != nil || m["count"].(float64) != 2 || len(m["localHits"].([]any)) != 2 {
		t.Fatalf("deps 带草稿车：%v %v", m, err)
	}
}

// cart.json 内容坏了时，toolbox.mrpack.preview 返回 503 并带 *modcart.LoadError 的 Hint；
// 修好以后不用重建服务，预览照常。
func TestToolboxMrpackPreviewReportsCorruptCart(t *testing.T) {
	reg, mgr, _, _ := newCartCatalog(t)
	if _, err := cartDo(t, reg, cartUI, "modcart.add", map[string]any{"cart": "toolbox", "projectIds": []string{"alpha"}}); err != nil {
		t.Fatal(err)
	}
	cartDir := filepath.Join(app.Base, "data", "modcart")
	cartPath := filepath.Join(cartDir, "cart.json")
	good, err := os.ReadFile(cartPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cartPath, good[:len(good)/2], 0o644); err != nil {
		t.Fatal(err)
	}

	srv := fakeModrinth(t)
	cart2 := modcart.New(cartDir, srv.URL)
	reg2 := New(Env{Mgr: mgr, Tun: tunnel.NewManager(), Port: 27333, ModCart: cart2})
	args := ops.ArgsOf(map[string]any{"source": "draft", "core": "fabric", "mc": "1.20.1", "loaderVersion": "0.16.9"})
	_, err = reg2.Do(context.Background(), cartUI, "toolbox.mrpack.preview", args)
	if ops.CodeOf(err) != 503 {
		t.Fatalf("cart.json 坏了时应回 503，实际 %d：%v", ops.CodeOf(err), err)
	}
	var le *modcart.LoadError
	if !errors.As(err, &le) || le.Hint() != (&modcart.LoadError{Corrupt: true}).Hint() {
		t.Fatalf("应带 *modcart.LoadError 的 Hint：%v", err)
	}

	if err := os.WriteFile(cartPath, good, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := reg2.Do(context.Background(), cartUI, "toolbox.mrpack.preview", args); err != nil {
		t.Fatalf("修好以后预览应成功：%v", err)
	}
}

// 草稿清单操作层记下核心版本与目标服务器，安装或清空后目标记号自动清除（A31）。
func TestModCartDraftOriginAndTarget(t *testing.T) {
	reg, mgr, _, _ := newCartCatalog(t)
	m, err := cartDo(t, reg, cartUI, "modcart.add", map[string]any{"projectIds": []string{"aaa"}, "core": "fabric", "mc": "1.20.1"})
	if err != nil {
		t.Fatal(err)
	}
	it := m["items"].([]any)[0].(map[string]any)
	if it["pickedCore"] != "fabric" || it["pickedMc"] != "1.20.1" {
		t.Fatalf("草稿清单项应带 pickedCore/pickedMc：%v", it)
	}

	instAdd, err := cartDo(t, reg, cartUI, "modcart.add", map[string]any{"inst": "模组服", "projectIds": []string{"aaa"}, "core": "fabric", "mc": "1.20.1"})
	if err != nil {
		t.Fatal(err)
	}
	instIt := instAdd["items"].([]any)[0].(map[string]any)
	if instIt["pickedCore"] != nil || instIt["pickedMc"] != nil {
		t.Fatalf("实例清单项不应带 pickedCore/pickedMc：%v", instIt)
	}
	_, _ = cartDo(t, reg, cartUI, "modcart.clear", map[string]any{"inst": "模组服"})

	m, err = cartDo(t, reg, cartUI, "modcart.draft.target", map[string]any{"inst": "模组服"})
	if err != nil || m["draftInst"] != "模组服" {
		t.Fatalf("记下草稿清单目标服务器：%v %v", m, err)
	}
	if instList, _ := cartDo(t, reg, cartUI, "modcart.list", map[string]any{"inst": "模组服"}); instList["draftInst"] != nil {
		t.Fatalf("实例清单不应返回 draftInst：%v", instList)
	}

	// 带 includeDraft 安装完成后，草稿清单与 draftInst 一并清掉
	ins, err := cartDo(t, reg, cartUI, "modcart.install", map[string]any{"inst": "模组服", "includeDraft": true})
	if err != nil {
		t.Fatal(err)
	}
	if s := waitTask(t, mgr, ins["taskId"].(string)); s.Err != "" {
		t.Fatalf("安装失败：%+v", s)
	}
	after, err := cartDo(t, reg, cartUI, "modcart.list", map[string]any{})
	if err != nil || after["count"].(float64) != 0 || after["draftInst"] != nil {
		t.Fatalf("装完后草稿清单和 draftInst 都应清掉：%v %v", after, err)
	}
}

// 草稿清单记给哪台新服务器只许人记（A31）：AI 助手和 MCP 调不了 modcart.draft.target，往 modcart.add 里夹带 draftInst
// 也不算数；modcart.add 的 projectIds 照旧必填。
func TestModCartDraftTargetHumanOnly(t *testing.T) {
	reg, _, _, cart := newCartCatalog(t)
	if _, err := cartDo(t, reg, cartUI, "modcart.add", map[string]any{"projectIds": []string{"aaa"}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(reg.Op("modcart.add").AISchema()), "draftInst") {
		t.Errorf("modcart.add 给 AI 的参数说明里不该再有 draftInst：%s", reg.Op("modcart.add").AISchema())
	}
	for _, c := range []ops.Caller{{Source: ops.SrcAssistant, Session: "s3", Local: true}, {Source: ops.SrcMCP, Actor: "外部工具", Local: true}} {
		if _, err := cartDo(t, reg, c, "modcart.draft.target", map[string]any{"inst": "模组服"}); ops.CodeOf(err) != 403 {
			t.Errorf("%s 调 modcart.draft.target 应报 403：%v", c.Source, err)
		}
		if _, err := cartDo(t, reg, c, "modcart.add", map[string]any{"projectIds": []string{"fapi"}, "draftInst": "没有这台"}); err != nil {
			t.Fatalf("%s 往草稿清单里加项目：%v", c.Source, err)
		}
	}
	if di := cart.DraftInst(); di != "" {
		t.Fatalf("AI 不该记下目标服务器：%q", di)
	}
	if _, err := cartDo(t, reg, cartUI, "modcart.add", map[string]any{"draftInst": "模组服"}); ops.CodeOf(err) != 400 {
		t.Errorf("modcart.add 不给 projectIds 应报 400：%v", err)
	}
	if _, err := cartDo(t, reg, cartUI, "modcart.draft.target", map[string]any{"inst": "  "}); ops.CodeOf(err) != 400 {
		t.Errorf("空白的服务器名称应报 400：%v", err)
	}
	if m, err := cartDo(t, reg, cartUI, "modcart.draft.target", map[string]any{"inst": "模组服"}); err != nil || m["draftInst"] != "模组服" || m["count"].(float64) != 2 {
		t.Fatalf("人在向导里记目标服务器：%v %v", m, err)
	}
}

// 删掉草稿清单记着的那台服务器，记号跟着清掉、草稿清单本身留着；删别的服务器不动记号（A31）。
// 不清的话，以后同名新建、接管或导入一台，详情页会冒出「新建时挑的 N 项还没装」。
func TestInstanceDeleteForgetsDraftTarget(t *testing.T) {
	reg, _, _, cart := newCartCatalog(t)
	if _, err := cartDo(t, reg, cartUI, "modcart.add", map[string]any{"projectIds": []string{"aaa"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := cartDo(t, reg, cartUI, "modcart.draft.target", map[string]any{"inst": "模组服"}); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Do(context.Background(), cartUI, "instance.delete", ops.ArgsOf(map[string]any{"inst": "生存服", "files": false})); err != nil {
		t.Fatalf("删除生存服：%v", err)
	}
	if di := cart.DraftInst(); di != "模组服" {
		t.Fatalf("删别的服务器不该动记号：%q", di)
	}
	if _, err := reg.Do(context.Background(), cartUI, "instance.delete", ops.ArgsOf(map[string]any{"inst": "模组服", "files": false})); err != nil {
		t.Fatalf("删除模组服：%v", err)
	}
	if di := cart.DraftInst(); di != "" {
		t.Fatalf("删掉记着的那台以后记号应清掉：%q", di)
	}
	if ids := cartIDs(cart, modcart.Draft); len(ids) != 1 || ids[0] != "aaa" {
		t.Fatalf("草稿清单本身应留着：%v", ids)
	}
}

// cart.json 读不出来时删服务器（A30）：服务器照常删、结果照旧是 ok；读出来以后（这里是下一次看草稿清单）那台的清单、
// 暂存的本地文件和指向它的记号都清掉，以后再建一台同名的看不到上一台留下的东西。连记也记不下来时服务器照样删了，
// 结果里的 note 说清这台的东西没清掉。
func TestInstanceDeleteWhileCartUnreadable(t *testing.T) {
	reg, mgr, _, _ := newCartCatalog(t)
	if _, err := cartDo(t, reg, cartUI, "modcart.add", map[string]any{"inst": "模组服", "projectIds": []string{"aaa"}}); err != nil {
		t.Fatal(err)
	}
	addLocalFile(t, reg, "模组服", "mine.jar", localJar(t, "mine", nil))
	if _, err := cartDo(t, reg, cartUI, "modcart.add", map[string]any{"projectIds": []string{"fapi"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := cartDo(t, reg, cartUI, "modcart.draft.target", map[string]any{"inst": "模组服"}); err != nil {
		t.Fatal(err)
	}
	cartDir := filepath.Join(app.Base, "data", "modcart")
	cartPath, staged := filepath.Join(cartDir, "cart.json"), filepath.Join(cartDir, "local")
	good, err := os.ReadFile(cartPath)
	if err != nil {
		t.Fatal(err)
	}
	// 换一份从坏文件起步的清单（相当于重启 MineDeck 时 cart.json 刚好坏了）
	restart := func() (*ops.Registry, *modcart.Service) {
		if err := os.WriteFile(cartPath, good[:len(good)/2], 0o644); err != nil {
			t.Fatal(err)
		}
		cart := modcart.New(cartDir, fakeModrinth(t).URL)
		return New(Env{Mgr: mgr, Tun: tunnel.NewManager(), Port: 27333, ModCart: cart}), cart
	}

	reg2, cart2 := restart()
	res, err := reg2.Do(context.Background(), cartUI, "instance.delete", ops.ArgsOf(map[string]any{"inst": "模组服", "files": false}))
	if err != nil || res != "ok" {
		t.Fatalf("读不出来时删服照常、记下来以后结果不多话：%v %v", res, err)
	}
	if countFiles(staged) != 1 {
		t.Fatalf("读不出来时暂存的本地文件不能删：%d", countFiles(staged))
	}
	if err := os.WriteFile(cartPath, good, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := cartDo(t, reg2, cartUI, "modcart.list", map[string]any{}); err != nil {
		t.Fatalf("修好以后清单照常：%v", err)
	}
	if ids, locals := cartIDs(cart2, "模组服"), localSHAs(cart2, "模组服"); len(ids) != 0 || len(locals) != 0 || countFiles(staged) != 0 {
		t.Fatalf("读出来以后删掉的那台的清单和暂存的文件应清掉：%v %v 暂存 %d 个", ids, locals, countFiles(staged))
	}
	if di := cart2.DraftInst(); di != "" {
		t.Fatalf("指向删掉的那台的记号应清掉：%q", di)
	}
	if ids := cartIDs(cart2, modcart.Draft); len(ids) != 1 || ids[0] != "fapi" {
		t.Fatalf("草稿清单本身应留着：%v", ids)
	}

	// 删服记录的位置上顶着一个文件夹：记不下来
	if err := os.Mkdir(filepath.Join(cartDir, "cart-pending-removals.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	good, err = os.ReadFile(cartPath)
	if err != nil {
		t.Fatal(err)
	}
	reg3, _ := restart()
	m, err := cartDo(t, reg3, cartUI, "instance.delete", map[string]any{"inst": "生存服", "files": false})
	if err != nil {
		t.Fatalf("记不下来也照样删服：%v", err)
	}
	if note, _ := m["note"].(string); !strings.Contains(note, "服务器已经删了") || !strings.Contains(note, "没能记下来") {
		t.Fatalf("结果里应说清这台的东西没清掉：%v", m)
	}
	if _, err := mgr.Get("生存服"); err == nil {
		t.Fatal("服务器应已删掉")
	}
}

// 往草稿清单里加时记下的核心归一成小写、去掉首尾空白（AI 传「Fabric 」不会在 Fabric 服务器上被判成对不上）；
// 认不出来的核心连同版本都不记，也不报错（A31）。
func TestModCartDraftOriginNormalizesCore(t *testing.T) {
	reg, _, _, _ := newCartCatalog(t)
	ai := ops.Caller{Source: ops.SrcAssistant, Session: "s4", Local: true}
	m, err := cartDo(t, reg, ai, "modcart.add", map[string]any{"projectIds": []string{"aaa"}, "core": "Fabric ", "mc": " 1.20.1 "})
	if err != nil {
		t.Fatal(err)
	}
	if it := m["items"].([]any)[0].(map[string]any); it["pickedCore"] != "fabric" || it["pickedMc"] != "1.20.1" {
		t.Fatalf("核心应归一成 fabric、版本去掉空白：%v", it)
	}
	if _, err := cartDo(t, reg, cartUI, "modcart.clear", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	m, err = cartDo(t, reg, ai, "modcart.add", map[string]any{"projectIds": []string{"aaa"}, "core": "spigot", "mc": "1.20.1"})
	if err != nil {
		t.Fatalf("认不出来的核心不该报错：%v", err)
	}
	if it := m["items"].([]any)[0].(map[string]any); it["pickedCore"] != nil || it["pickedMc"] != nil {
		t.Fatalf("认不出来的核心不该记，版本也不记：%v", it)
	}
}
