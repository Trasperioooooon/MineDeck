package mcsrc

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/dl"
)

// 建服接口说明写的是「构建号空则取推荐的」：有推荐的取推荐的，没有推荐取最新的（NeoForge 的列表把最新那个标成推荐，
// 测试版也一样，和界面的选法一致，不另挑正式版）；
// 别的核心不查，原样返回空。下载源设成「仅官方源」走官方的两份清单（不碰 BMCLAPI），由假的传输层给，不联网。
func TestDefaultLoaderBuild(t *testing.T) {
	const forgeMeta = `<?xml version="1.0" encoding="UTF-8"?>
<metadata><versioning><versions>
<version>1.16.5-36.0.0</version><version>1.16.5-36.2.39</version><version>1.16.5-36.2.34</version>
<version>1.7.10-10.13.4.1558-1.7.10</version><version>1.7.10-10.13.4.1614-1.7.10</version>
<version>1.10-12.18.0.1981-1.10.0</version><version>1.10-12.18.0.2000-1.10.0</version>
</versions></versioning></metadata>`
	const promos = `{"promos":{"1.16.5-recommended":"36.2.34","1.16.5-latest":"36.2.39",
"1.7.10-recommended":"10.13.4.1558","1.7.10-latest":"10.13.4.1614","1.10-latest":"12.18.0.2000"}}`
	const neoMeta = `<?xml version="1.0" encoding="UTF-8"?>
<metadata><versioning><versions>
<version>21.1.1</version><version>21.1.77</version><version>21.1.268</version><version>21.4.10-beta</version>
</versions></versioning></metadata>`
	old := dl.Client.Transport
	var asked []string
	dl.Client.Transport = forgeRoundTrip(func(r *http.Request) (*http.Response, error) {
		asked = append(asked, r.URL.String())
		body := ""
		switch r.URL.String() {
		case forgePromosURL:
			body = promos
		case forgeMavenOfficial + "/maven-metadata.xml":
			body = forgeMeta
		case neoMaven + "/maven-metadata.xml":
			body = neoMeta
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Status: "404 Not Found", Header: http.Header{}, Body: http.NoBody, Request: r}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)),
			ContentLength: int64(len(body)), Request: r}, nil
	})
	oldBase := app.Base
	app.Base = t.TempDir()
	t.Cleanup(func() {
		_, _ = app.UpdateConfig(func(c *app.Config) error { c.Source = "auto"; return nil })
		app.Base = oldBase
		dl.Client.Transport = old
	})
	if _, err := app.UpdateConfig(func(c *app.Config) error { c.Source = "official"; return nil }); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	for _, c := range []struct {
		core Core
		mc   string
		want string
		rec  bool
	}{
		{CoreForge, "1.16.5", "36.2.34", true},             // 有推荐的取推荐的，不是最新的 36.2.39
		{CoreForge, "1.7.10", "10.13.4.1558-1.7.10", true}, // 推荐表里写的不带分支后缀，也认得出（真的推荐是 1614，这里换成 1558 才分得出和「取最新」的区别）
		{CoreForge, "1.10", "12.18.0.2000-1.10.0", false},  // 没有推荐的取最新的
		{CoreNeoForge, "1.21.1", "21.1.268", true},         // NeoForge 取 21.1. 开头里最新的
	} {
		got, rec, _, err := DefaultLoaderBuild(ctx, c.core, c.mc)
		if err != nil {
			t.Fatalf("%s %s：%v", c.core, c.mc, err)
		}
		if got != c.want || rec != c.rec {
			t.Errorf("%s %s 默认构建应是 %q（推荐的：%v），实际 %q（%v）", c.core, c.mc, c.want, c.rec, got, rec)
		}
	}

	asked = nil
	if got, _, _, err := DefaultLoaderBuild(ctx, CoreFabric, "1.21.1"); err != nil || got != "" || len(asked) != 0 {
		t.Errorf("别的核心不该去查、应返回空：%q %v，问过 %q", got, err, asked)
	}
	if _, _, _, err := DefaultLoaderBuild(ctx, CoreForge, "1.99.9"); err == nil {
		t.Error("查不到任何构建时应报错，不该返回空构建号")
	}
}

// 镜像偶尔回缺字段的记录：构建号是空的那几条不算，推荐标记落在空记录上也不算；一条能用的都没有时不给空构建号。
func TestPickDefaultBuildSkipsEmptyIDs(t *testing.T) {
	for _, c := range []struct {
		in      []BuildInfo
		want    string
		rec, ok bool
	}{
		{[]BuildInfo{{ID: "", Recommended: true}, {ID: " 47.4.29 "}, {ID: "47.4.28"}}, "47.4.29", false, true},
		{[]BuildInfo{{ID: "  "}, {ID: "47.4.29"}, {ID: "47.4.28", Recommended: true}}, "47.4.28", true, true},
		{[]BuildInfo{{ID: ""}, {ID: " ", Recommended: true}}, "", false, false},
		{nil, "", false, false},
	} {
		id, rec, ok := pickDefaultBuild(c.in)
		if id != c.want || rec != c.rec || ok != c.ok {
			t.Errorf("%+v：得到 %q %v %v，应为 %q %v %v", c.in, id, rec, ok, c.want, c.rec, c.ok)
		}
	}
}
