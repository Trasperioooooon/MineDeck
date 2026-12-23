package mcsrc

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/dl"
)

// 官方 maven-metadata.xml 兜底时的先后（复核 F-1）：那份文件里各版本的排法不一样（12-06 真机上 1.12.2 倒过来是新的在前，
// 1.16.5 倒过来却是 36.0.0 在前），不能靠文件里的先后。按构建号各段的数字排、新的在前（36.2.34 比 36.2.4 新），
// 老版本带 -1.7.10 后缀的和不带的混在一起也排得对；推荐标记照旧。界面没有推荐构建时取列表第一个，排反了就默认装最老的。
// 下载源设成「仅官方源」走兜底（不碰 BMCLAPI），两个官方地址由假的传输层给，不联网。
func TestForgeBuildsOfficialFallbackNewestFirst(t *testing.T) {
	const meta = `<?xml version="1.0" encoding="UTF-8"?>
<metadata><groupId>net.minecraftforge</groupId><artifactId>forge</artifactId><versioning><versions>
<version>1.16.5-36.0.0</version><version>1.16.5-36.2.34</version><version>1.16.5-36.2.4</version><version>1.16.5-36.1.0</version>
<version>1.12.2-14.23.5.2860</version><version>1.12.2-14.23.0.2491</version><version>1.12.2-14.23.5.2859</version>
<version>1.7.10-10.13.4.1558-1.7.10</version><version>1.7.10-10.13.2.1291</version><version>1.7.10-10.13.4.1614-1.7.10</version>
<version>1.16.4-35.1.37</version>
</versions></versioning></metadata>`
	const promos = `{"promos":{"1.16.5-recommended":"36.2.34","1.16.5-latest":"36.2.34","1.12.2-recommended":"14.23.5.2859","1.7.10-recommended":"10.13.4.1614"}}`
	old := dl.Client.Transport
	dl.Client.Transport = forgeRoundTrip(func(r *http.Request) (*http.Response, error) {
		body := ""
		switch {
		case r.URL.String() == forgePromosURL:
			body = promos
		case r.URL.String() == forgeMavenOfficial+"/maven-metadata.xml":
			body = meta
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

	for _, c := range []struct {
		mc   string
		want []string
		rec  string
	}{
		{"1.16.5", []string{"36.2.34", "36.2.4", "36.1.0", "36.0.0"}, "36.2.34"},
		{"1.12.2", []string{"14.23.5.2860", "14.23.5.2859", "14.23.0.2491"}, "14.23.5.2859"},
		{"1.7.10", []string{"10.13.4.1614-1.7.10", "10.13.4.1558-1.7.10", "10.13.2.1291"}, "10.13.4.1614-1.7.10"},
	} {
		builds, err := ForgeBuilds(context.Background(), c.mc)
		if err != nil {
			t.Fatalf("%s：%v", c.mc, err)
		}
		var ids, recs []string
		for _, b := range builds {
			ids = append(ids, b.ID)
			if b.Recommended {
				recs = append(recs, b.ID)
			}
		}
		if !slices.Equal(ids, c.want) {
			t.Errorf("%s 应新的在前：%q，实际 %q", c.mc, c.want, ids)
		}
		if wantRec := []string{c.rec}; c.rec == "" && len(recs) != 0 || c.rec != "" && !slices.Equal(recs, wantRec) {
			t.Errorf("%s 的推荐构建应只有 %q：%q", c.mc, c.rec, recs)
		}
	}
}

type forgeRoundTrip func(*http.Request) (*http.Response, error)

func (f forgeRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
