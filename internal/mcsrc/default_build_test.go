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

// 建服接口说明写的是「构建号空则取推荐的」：Forge 有推荐的取推荐的，没有推荐取最新的；NeoForge 取最新的正式版；
// 别的核心不查，原样返回空。下载源设成「仅官方源」走官方的两份清单（不碰 BMCLAPI），由假的传输层给，不联网。
func TestDefaultLoaderBuild(t *testing.T) {
	const forgeMeta = `<?xml version="1.0" encoding="UTF-8"?>
<metadata><versioning><versions>
<version>1.16.5-36.0.0</version><version>1.16.5-36.2.39</version><version>1.16.5-36.2.34</version>
<version>1.7.10-10.13.4.1558-1.7.10</version><version>1.7.10-10.13.4.1614-1.7.10</version>
</versions></versioning></metadata>`
	const promos = `{"promos":{"1.16.5-recommended":"36.2.34","1.16.5-latest":"36.2.39"}}`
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
	}{
		{CoreForge, "1.16.5", "36.2.34"},             // 有推荐的取推荐的，不是最新的 36.2.39
		{CoreForge, "1.7.10", "10.13.4.1614-1.7.10"}, // 没有推荐的取最新的
		{CoreNeoForge, "1.21.1", "21.1.268"},         // NeoForge 取 21.1. 开头里最新的
	} {
		got, err := DefaultLoaderBuild(ctx, c.core, c.mc)
		if err != nil {
			t.Fatalf("%s %s：%v", c.core, c.mc, err)
		}
		if got != c.want {
			t.Errorf("%s %s 默认构建应是 %q，实际 %q", c.core, c.mc, c.want, got)
		}
	}

	asked = nil
	if got, err := DefaultLoaderBuild(ctx, CoreFabric, "1.21.1"); err != nil || got != "" || len(asked) != 0 {
		t.Errorf("别的核心不该去查、应返回空：%q %v，问过 %q", got, err, asked)
	}
	if _, err := DefaultLoaderBuild(ctx, CoreForge, "1.99.9"); err == nil {
		t.Error("查不到任何构建时应报错，不该返回空构建号")
	}
}
