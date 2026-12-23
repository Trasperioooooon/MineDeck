package modcart

import (
	"context"
	"reflect"
	"testing"
)

func TestProjectsFacts(t *testing.T) {
	f := newFakeMR(t)
	set := func(id string, fn func(*mrProject)) { p := f.projects[id]; fn(&p); f.projects[id] = p }
	set("aaa", func(p *mrProject) {
		p.Loaders, p.Downloads, p.Updated = []string{"fabric", "neoforge"}, 152925564, "2026-12-17T08:01:02.345678Z"
	})
	set("bbb", func(p *mrProject) { p.IconURL, p.Updated = "https://evil.test/icon.png", "昨天" })
	got, err := New(t.TempDir(), f.srv.URL).Projects(context.Background(), []string{"aaa", "bbb", "没有"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Project{
		"aaa": {Icon: "https://cdn.modrinth.com/data/aaa/icon.png", Loaders: []string{"fabric", "neoforge"}, Downloads: 152925564, Updated: "2026-12-17"},
		"bbb": {Loaders: []string{}}, // 图标不在 Modrinth 的 CDN 上、日期认不出来的留空
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("项目信息：\n%+v\n应为：\n%+v", got, want)
	}
}

func TestFit(t *testing.T) {
	f := newFakeMR(t)
	set := func(id string, loaders, versions []string) {
		p := f.projects[id]
		p.Loaders, p.GameVersions = loaders, versions
		f.projects[id] = p
	}
	set("aaa", []string{"fabric", "neoforge"}, []string{"1.20.1", "1.21.1"}) // 两样各自都有，却只有 fabric 1.20.1 的版本
	set("bbb", []string{"fabric", "paper", "bukkit"}, []string{"1.20.1"})
	set("client", []string{"fabric"}, []string{"1.20.1"})
	fabric, neo := []string{"fabric"}, []string{"neoforge"}
	targets := []Target{
		{Type: "mod", Loaders: fabric, MC: "1.20.1"},
		{Type: "mod", Loaders: fabric, MC: "1.21.1"},
		{Type: "mod", Loaders: neo, MC: "1.20.1"},
		{Type: "plugin", Loaders: []string{"paper", "spigot", "bukkit"}},
		{Type: "plugin", Loaders: []string{"velocity"}},
	}
	s := New(t.TempDir(), f.srv.URL)
	got, err := s.Fit(context.Background(), []string{"aaa", "bbb", "client", "没有", "aaa"}, targets)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Checked{
		"aaa":    {[]string{"fabric", "neoforge"}, []string{"", "loader-version", "loader-version", "loader", "loader"}},
		"bbb":    {[]string{"fabric", "paper", "bukkit"}, []string{"", "version", "loader", "", "loader"}},
		"client": {[]string{"fabric"}, []string{"client", "client", "client", "client", "client"}},
		"没有":     {nil, []string{"missing", "missing", "missing", "missing", "missing"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("核对结果：\n%v\n应为：\n%v", got, want)
	}
	// 看得出来的不去问版本：aaa 只问了三次，bbb 一次，client 一次没问
	for path, n := range map[string]int{"/projects": 1, "/project/aaa/version": 3, "/project/bbb/version": 1, "/project/client/version": 0} {
		if got := f.count(path); got != n {
			t.Errorf("%s 问了 %d 次，应为 %d", path, got, n)
		}
	}
	// 再打开一次菜单：都记着，不再问
	if _, err := s.Fit(context.Background(), []string{"aaa", "bbb"}, targets); err != nil || f.count("/projects") != 1 || f.count("/project/aaa/version") != 3 {
		t.Errorf("几分钟内再核对不该又问：%v", err)
	}
}

// 有一个没问到时整次报错：不能把「没问到」说成「装不上」。
func TestFitReportsUpstreamFailure(t *testing.T) {
	old := retryWait
	retryWait = 0
	t.Cleanup(func() { retryWait = old })
	f := newFakeMR(t)
	s := New(t.TempDir(), f.srv.URL)
	if _, err := s.Projects(context.Background(), []string{"aaa", "rank"}); err != nil {
		t.Fatal(err)
	}
	f.srv.Close()
	got, err := s.Fit(context.Background(), []string{"aaa", "rank"}, []Target{{Type: "mod", Loaders: []string{"fabric"}, MC: "1.20.1"}})
	if err == nil {
		t.Errorf("应报错：%v", got)
	}
}
