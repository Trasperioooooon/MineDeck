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

// 老版本 Forge 的一部分构建，官方的号带分支后缀（1.7.10-10.13.4.1614-1.7.10），镜像的列表把后缀单独放在 branch 里。
// 2026-12-22 以前没读这个字段：列表里的构建号少了后缀，拼出来的两个下载地址都是 404，Forge 1.7.10 建不成。
// 下面的数据照真的列表抄（有的没有 branch 这一项、有的是 null），联网的部分由假的传输层给。

const branchListURL = forgeBMCL + "/minecraft/"

var branchLists = map[string]string{
	"1.7.10": `[
{"build":1291,"version":"10.13.2.1291","mcversion":"1.7.10","files":[{"format":"jar","category":"installer","hash":"sha-1291"}]},
{"build":1614,"version":"10.13.4.1614","mcversion":"1.7.10","branch":"1.7.10","files":[{"format":"jar","category":"universal","hash":"sha-uni"},{"format":"jar","category":"installer","hash":"sha-1614"}]},
{"build":1389,"version":"10.13.3.1389","mcversion":"1.7.10","branch":"1710ls","files":[{"format":"jar","category":"installer","hash":"sha-1389"}]},
{"build":1210,"version":"10.13.1.1210","mcversion":"1.7.10","branch":"new","files":[{"format":"jar","category":"installer","hash":"sha-1210"}]},
{"build":1230,"version":"10.13.2.1230","mcversion":"1.7.10","branch":null,"files":[]}]`,
	"1.10":   `[{"build":2000,"version":"12.18.0.2000","mcversion":"1.10","branch":"1.10.0","files":[{"format":"jar","category":"installer","hash":"sha-2000"}]}]`,
	"1.20.1": `[{"build":10,"version":"47.4.10","mcversion":"1.20.1","files":[{"format":"jar","category":"installer","hash":"sha-47"}]},{"build":1,"version":"47.4.1","mcversion":"1.20.1","files":[]}]`,
}

const branchMeta = `<?xml version="1.0" encoding="UTF-8"?>
<metadata><versioning><versions>
<version>1.7.10-10.13.2.1291</version><version>1.7.10-10.13.4.1614-1.7.10</version><version>1.7.10-10.13.3.1389-1710ls</version>
<version>1.7.10-10.13.1.1210-new</version><version>1.7.10-10.13.2.1230</version><version>1.10-12.18.0.2000-1.10.0</version>
<version>1.20.1-47.4.1</version><version>1.20.1-47.4.10</version>
</versions></versioning></metadata>`

// fakeForgeSites 镜像（mirrorUp 为 false 时回 404）、官方版本表、推荐表都由假的传输层给，返回问过的地址。source 是下载源的设置。
func fakeForgeSites(t *testing.T, source string, mirrorUp bool) *[]string {
	t.Helper()
	asked := &[]string{}
	old, oldBase := dl.Client.Transport, app.Base
	dl.Client.Transport = forgeRoundTrip(func(r *http.Request) (*http.Response, error) {
		u := r.URL.String()
		*asked = append(*asked, u)
		body := ""
		switch {
		case u == forgePromosURL:
			body = `{"promos":{"1.7.10-latest":"10.13.4.1614","1.7.10-recommended":"10.13.4.1614","1.10-latest":"12.18.0.2000","1.20.1-recommended":"47.4.1"}}`
		case u == forgeMavenOfficial+"/maven-metadata.xml":
			body = branchMeta
		case mirrorUp && strings.HasPrefix(u, branchListURL):
			body = branchLists[strings.TrimPrefix(u, branchListURL)]
		}
		if body == "" {
			return &http.Response{StatusCode: http.StatusNotFound, Status: "404 Not Found", Header: http.Header{}, Body: http.NoBody, Request: r}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)),
			ContentLength: int64(len(body)), Request: r}, nil
	})
	app.Base = t.TempDir()
	t.Cleanup(func() {
		_, _ = app.UpdateConfig(func(c *app.Config) error { c.Source = "auto"; return nil })
		app.Base = oldBase
		dl.Client.Transport = old
	})
	if _, err := app.UpdateConfig(func(c *app.Config) error { c.Source = source; return nil }); err != nil {
		t.Fatal(err)
	}
	return asked
}

// 镜像和官方两条路列出来的构建号、先后、推荐标记都一样；分支照镜像给的原样接在后面。推荐表写的不带后缀，也要认得出。
func TestForgeBuildsBranchSuffix(t *testing.T) {
	want := map[string][]BuildInfo{
		"1.7.10": {{ID: "10.13.4.1614-1.7.10", Recommended: true}, {ID: "10.13.3.1389-1710ls"}, {ID: "10.13.2.1291"}, {ID: "10.13.2.1230"}, {ID: "10.13.1.1210-new"}},
		"1.10":   {{ID: "12.18.0.2000-1.10.0"}},                        // 只有 latest、没有推荐的
		"1.20.1": {{ID: "47.4.10"}, {ID: "47.4.1", Recommended: true}}, // 47.4.10 不能因为前几个字一样就算成推荐的
	}
	for _, c := range []struct {
		name, source string
		mirrorUp     bool
	}{{"镜像列表", "auto", true}, {"镜像连不上，走官方", "auto", false}, {"仅官方源", "official", true}} {
		t.Run(c.name, func(t *testing.T) {
			fakeForgeSites(t, c.source, c.mirrorUp)
			for mc, w := range want {
				got, err := ForgeBuilds(context.Background(), mc)
				if err != nil || !slices.Equal(got, w) {
					t.Errorf("%s 应是 %+v，实际 %+v %v", mc, w, got, err)
				}
			}
		})
	}
}

// 下载地址：官方的文件名带后缀，镜像的接口要另外带上 branch（不带回 404）；没有分支的不多写这一项。
// 整合包清单、接管来的服务器给的构建号不带后缀，要补得上。存下来的文件名照传进来的写法，和调用方自己拼的那几份对得上。
func TestForgeInstallerArtifactBranch(t *testing.T) {
	const q = "&category=installer&format=jar"
	for _, c := range []struct {
		name, source string
		mirrorUp     bool
		mc, ver      string
		full         string // 官方地址里的构建号
		mirror       string // 镜像地址问号后面的部分；空串是不该有镜像地址
		sha1         string
	}{
		{"带后缀", "auto", true, "1.7.10", "10.13.4.1614-1.7.10", "10.13.4.1614-1.7.10", "mcversion=1.7.10&version=10.13.4.1614" + q + "&branch=1.7.10", "sha-1614"},
		{"不带后缀的补上", "auto", true, "1.7.10", "10.13.4.1614", "10.13.4.1614-1.7.10", "mcversion=1.7.10&version=10.13.4.1614" + q + "&branch=1.7.10", "sha-1614"},
		{"分支不是 Minecraft 版本", "auto", true, "1.10", "12.18.0.2000", "12.18.0.2000-1.10.0", "mcversion=1.10&version=12.18.0.2000" + q + "&branch=1.10.0", "sha-2000"},
		{"本来就没有后缀的老构建", "auto", true, "1.7.10", "10.13.2.1291", "10.13.2.1291", "mcversion=1.7.10&version=10.13.2.1291" + q, "sha-1291"},
		{"新版本", "auto", true, "1.20.1", "47.4.10", "47.4.10", "mcversion=1.20.1&version=47.4.10" + q, "sha-47"},
		{"镜像列表拿不到：带后缀的拆开用", "auto", false, "1.7.10", "10.13.4.1614-1.7.10", "10.13.4.1614-1.7.10", "mcversion=1.7.10&version=10.13.4.1614" + q + "&branch=1.7.10", ""},
		{"镜像列表拿不到：不带后缀的到官方版本表里补", "auto", false, "1.7.10", "10.13.3.1389", "10.13.3.1389-1710ls", "mcversion=1.7.10&version=10.13.3.1389" + q + "&branch=1710ls", ""},
		{"仅官方源，不带后缀", "official", true, "1.7.10", "10.13.4.1614", "10.13.4.1614-1.7.10", "", ""},
		{"哪边都没有的原样用", "auto", true, "1.7.10", "10.13.9.9999", "10.13.9.9999", "mcversion=1.7.10&version=10.13.9.9999" + q, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeForgeSites(t, c.source, c.mirrorUp)
			art := ForgeInstallerArtifact(context.Background(), c.mc, c.ver)
			want := []string{forgeMavenOfficial + "/" + c.mc + "-" + c.full + "/forge-" + c.mc + "-" + c.full + "-installer.jar"}
			if c.mirror != "" {
				want = append(want, forgeBMCL+"/download?"+c.mirror)
			}
			got := slices.Clone(art.URLs)
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("下载地址应是 %q，实际 %q", want, got)
			}
			if art.SHA1 != c.sha1 {
				t.Errorf("SHA-1 应是 %q，实际 %q", c.sha1, art.SHA1)
			}
			if name := "forge-" + c.mc + "-" + c.ver + "-installer.jar"; art.FileName != name {
				t.Errorf("文件名应是 %s，实际 %s", name, art.FileName)
			}
		})
	}
}

// 记进 instance.json 以前补全构建号。已经带着的、不会有后缀的版本不联网；查不到时原样返回。
func TestForgeFullBuild(t *testing.T) {
	asked := fakeForgeSites(t, "auto", true)
	for _, c := range []struct {
		mc, build, want string
		online          bool
	}{
		{"1.7.10", "10.13.4.1614", "10.13.4.1614-1.7.10", true},
		{"1.7.10", "10.13.1.1210", "10.13.1.1210-new", true},
		{"1.7.10", "10.13.2.1291", "10.13.2.1291", true},
		{"1.10", "12.18.0.2000", "12.18.0.2000-1.10.0", true},
		{"1.7.10", "10.13.9.9999", "10.13.9.9999", true},
		{"1.7.10", "10.13.4.1614-1.7.10", "10.13.4.1614-1.7.10", false},
		{"1.16.5", "36.2.39", "36.2.39", false},
		{"1.20.1", "47.4.10", "47.4.10", false},
		{"26.1", "60.0.1", "60.0.1", false},
		{"1.7.10", "", "", false},
	} {
		*asked = nil
		if got := ForgeFullBuild(context.Background(), c.mc, c.build); got != c.want {
			t.Errorf("%s 的 %q 应是 %q，实际 %q", c.mc, c.build, c.want, got)
		}
		if online := len(*asked) > 0; online != c.online {
			t.Errorf("%s 的 %q 联网查：应为 %v，实际问了 %q", c.mc, c.build, c.online, *asked)
		}
	}
}
