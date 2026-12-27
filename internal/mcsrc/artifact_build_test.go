package mcsrc

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"minedeck/internal/dl"
)

// 没指定构建时，通用 jar 型核心要说清实际选中的是哪个构建；拿这个构建号再要一次，得到的是同一个文件（重新安装核心靠它）。
func TestGenericArtifactReportsBuild(t *testing.T) {
	fill := func(id string) string {
		return `{"id":` + id + `,"channel":"STABLE","downloads":{"server:default":{"name":"core-` + id + `.jar","url":"https://fill-data.example/core-` + id + `.jar"}}}`
	}
	const leaves = `{"builds":[{"build":7,"downloads":{"application":{"name":"leaves-7.jar"}}},{"build":9,"downloads":{"application":{"name":"leaves-9.jar"}}}]}`
	replies := map[string]string{
		purpurBase + "/1.20.1":                 `{"builds":{"latest":"2062","all":["2061","2062"]}}`,
		purpurBase + "/1.20.1/2062":            `{"md5":"d41d8cd98f00b204e9800998ecf8427e"}`,
		leavesRoot + "/versions/1.20.1/builds": leaves,
		mohistAPI + "mohist/1.20.1/builds":     `[{"id":11},{"id":12}]`,
		mohistAPI + "banner/1.20.1/builds":     `[{"id":21},{"id":22}]`,
	}
	for _, p := range []string{"paper", "folia", "velocity", "waterfall"} {
		replies[fillRoot+p+"/versions/1.20.1/builds"] = "[" + fill("195") + "," + fill("196") + "]"
		replies[fillRoot+p+"/versions/1.20.1/builds/latest"] = fill("196")
	}
	old := dl.Client.Transport
	t.Cleanup(func() { dl.Client.Transport = old })
	dl.Client.Transport = forgeRoundTrip(func(r *http.Request) (*http.Response, error) {
		body, ok := replies[r.URL.String()]
		if !ok {
			return &http.Response{StatusCode: http.StatusNotFound, Status: "404 Not Found", Header: http.Header{}, Body: http.NoBody, Request: r}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)),
			ContentLength: int64(len(body)), Request: r}, nil
	})
	ctx := context.Background()
	for core, want := range map[Core]string{
		CorePaper: "196", CoreFolia: "196", CoreVelocity: "196", CoreWaterfall: "196",
		CorePurpur: "2062", CoreLeaves: "9", CoreMohist: "12", CoreBanner: "22",
	} {
		for _, asked := range []string{"", "latest"} {
			art, err := GenericArtifact(ctx, core, "1.20.1", asked)
			if err != nil {
				t.Errorf("%s（构建 %q）：%v", core, asked, err)
				continue
			}
			if art.Build != want {
				t.Errorf("%s（构建 %q）：选中的构建应是 %q，实际 %q", core, asked, want, art.Build)
				continue
			}
			again, err := GenericArtifact(ctx, core, "1.20.1", art.Build)
			if err != nil || again.Build != want || again.FileName != art.FileName || again.URLs[0] != art.URLs[0] {
				t.Errorf("%s：按记下的 %s 再要一次应是同一个文件：%+v %v，应为 %+v", core, want, again, err, art)
			}
		}
	}
}

func TestMatchProxyArtifact(t *testing.T) {
	sum := strings.Repeat("a", 64)
	other := strings.Repeat("b", 64)
	old := dl.Client.Transport
	t.Cleanup(func() { dl.Client.Transport = old })
	reply := func(id, hash string) string {
		return `{"id":` + id + `,"downloads":{"server:default":{"name":"proxy-` + id + `.jar","url":"https://files.example/proxy.jar","checksums":{"sha256":"` + hash + `"}}}}`
	}
	list := "[" + reply("10", other) + "," + reply("9", sum) + "]"
	dl.Client.Transport = forgeRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != fillRoot+"velocity/versions/3.4.0/builds" {
			t.Errorf("非预期请求：%s", r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(list)), Request: r}, nil
	})
	a, err := MatchProxyArtifact(t.Context(), CoreVelocity, "3.4.0", sum)
	if err != nil || a.Build != "9" || a.SHA256 != sum || a.FileName != "proxy-9.jar" {
		t.Fatalf("应按摘要匹配较早的构建：%+v %v", a, err)
	}
	list = "[" + reply("10", sum) + "," + reply("9", sum) + "]"
	if _, err := MatchProxyArtifact(t.Context(), CoreVelocity, "3.4.0", sum); err == nil {
		t.Fatal("不能猜测对应多个构建号的摘要")
	}
}
