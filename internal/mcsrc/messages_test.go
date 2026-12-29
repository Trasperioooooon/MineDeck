package mcsrc

import (
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"minedeck/internal/dl"
	"minedeck/internal/errhint"
	"minedeck/internal/msg"
)

// 用传输层替身触发各来源的错误，避免依赖上游的当前版本和构建。
func TestVersionSourceErrors(t *testing.T) {
	ctx := t.Context()
	manifestSites(t, "auto", []string{""}, []string{""})
	dl.Client.Transport = forgeRoundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
	})
	check := func(err error, id, name, prefix string, hint bool) {
		t.Helper()
		m := msg.FromError(err)
		if m == nil || m.ID != id || m.Text != err.Error() || !strings.HasPrefix(err.Error(), prefix) {
			t.Fatalf("%s：错误 %v，消息 %#v", id, err, m)
		}
		if name != "" && m.Args["core"] != name {
			t.Errorf("%s：项目名应为 %q，得到 %v", id, name, m.Args)
		}
		if id != "versions.forgeVersions" {
			cause := errors.Unwrap(err)
			if hint { // 附带修复提示时最外层保留原错误。
				cause = errors.Unwrap(cause)
			}
			// 原因由 dl 附上来源消息，作为嵌套参数传给界面。
			reason, _ := m.Args["error"].(*msg.Message)
			if cause == nil || err.Error() != prefix+cause.Error() || reason == nil || reason.ID != "download.failure" ||
				reason.Text != cause.Error() || reason.Args["reason"] != "HTTP 404" || dl.HTTPStatus(err) != 404 {
				t.Errorf("%s：原因与原错误链不一致 %v，%v", id, err, m.Args)
			}
		}
		h := msg.Hint(err, errhint.FromError(err))
		if (h != nil) != hint || (h != nil && h.ID != "versions.advice") {
			t.Errorf("%s：修复提示 %#v", id, h)
		}
	}
	for _, c := range []struct {
		core Core
		name string
	}{
		{CorePaper, "paper"}, {CoreFolia, "folia"}, {CoreVelocity, "velocity"}, {CoreWaterfall, "waterfall"},
		{CoreMohist, "mohist"}, {CoreBanner, "banner"}, {CorePurpur, "Purpur"}, {CoreLeaves, "Leaves"},
	} {
		_, err := ListVersions(ctx, c.core, false)
		check(err, "versions.list", c.name, "获取 "+c.name+" 版本列表失败: ", false)
		_, err = ListBuilds(ctx, c.core, "1.21.4")
		check(err, "versions.builds", c.name, "获取 "+c.name+" 构建列表失败: ", false)
	}
	for _, c := range []Core{CorePaper, CorePurpur} {
		name := map[Core]string{CorePaper: "paper", CorePurpur: "Purpur"}[c]
		_, err := GenericArtifact(ctx, c, "1.21.4", "")
		check(err, "versions.latest", name, "获取 "+name+" 最新构建失败: ", false)
	}
	_, err := PurpurArtifact(ctx, "1.21.4", "12345")
	check(err, "versions.buildInfo", "", "获取 Purpur 构建信息失败: ", false)
	_, err = FabricMCVersions(ctx)
	check(err, "versions.list", "Fabric", "获取 Fabric 版本列表失败: ", true)
	_, err = FabricLoaders(ctx, "1.21.4")
	check(err, "versions.fabricLoaders", "", "获取 Fabric Loader 列表失败: ", true)
	_, err = FabricInstallerVersion(ctx)
	check(err, "versions.fabricInstaller", "", "获取 Fabric 安装器版本失败: ", true)
	_, err = ForgeMCVersions(ctx)
	check(err, "versions.forgeVersions", "", "无法获取 Forge 支持版本列表（镜像与官方源均失败）", true)
	_, err = ForgeBuilds(ctx, "1.21.4")
	check(err, "versions.builds", "Forge", "获取 Forge 构建列表失败: ", true)
	_, _, err = NeoBuilds(ctx, "1.21.4")
	check(err, "versions.builds", "NeoForge", "获取 NeoForge 构建列表失败: ", true)
}

// 上游回 200、内容却是网页时，解析失败这一层也要带着消息，外语句子里才不会夹中文。
func TestWebPageInsteadOfData(t *testing.T) {
	ctx := t.Context()
	manifestSites(t, "auto", []string{""}, []string{""})
	dl.Client.Transport = forgeRoundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("<!doctype html>")), Request: r}, nil
	})
	check := func(err error, original, id, host, inner string) {
		t.Helper()
		if err == nil || err.Error() != original {
			t.Errorf("%s：原文为 %v", id, err)
		}
		outer := msg.FromError(err)
		if outer == nil || outer.ID != id {
			t.Fatalf("%s：消息为 %#v", id, outer)
		}
		from, _ := outer.Args["error"].(*msg.Message)
		if from == nil || from.ID != "download.failure" || from.Args["host"] != host {
			t.Fatalf("%s：来源为 %#v", id, outer.Args["error"])
		}
		if reason, _ := from.Args["reason"].(*msg.Message); reason == nil || reason.ID != inner {
			t.Errorf("%s：原因为 %#v", id, from.Args["reason"])
		}
	}
	_, err := ListVersions(ctx, CorePaper, false)
	check(err, "获取 paper 版本列表失败: fill.papermc.io: 内容解析不了：invalid character '<' looking for beginning of value", "versions.list", "fill.papermc.io", "download.parse")
	_, err = ListBuilds(ctx, CorePurpur, "1.21.4")
	check(err, "获取 Purpur 构建列表失败: api.purpurmc.org: 内容解析不了：invalid character '<' looking for beginning of value", "versions.builds", "api.purpurmc.org", "download.parse")
	_, err = ListVersions(ctx, CoreVanilla, false)
	check(err, "获取 Minecraft 版本清单失败: piston-meta.mojang.com: 清单解析失败", "versions.fetch", "piston-meta.mojang.com", "versions.parse")
}

func TestBuildMessages(t *testing.T) {
	ctx := t.Context()
	manifestSites(t, "official", []string{""}, []string{""})
	body := "[]"
	dl.Client.Transport = forgeRoundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	check := func(err error, id, original string, args msg.Args) {
		t.Helper()
		m := msg.FromError(err)
		if m == nil || m.ID != id || m.Text != original || err.Error() != original || errors.Unwrap(err) != nil || !reflect.DeepEqual(m.Args, args) {
			t.Errorf("%s：错误 %v，消息 %#v", id, err, m)
		}
	}
	_, err := FabricLoaders(ctx, "1.21.4")
	check(err, "versions.fabricUnsupported", "MC 1.21.4 暂无 Fabric 支持", msg.Args{"version": "1.21.4"})
	_, err = FabricInstallerVersion(ctx)
	check(err, "versions.fabricEmpty", "Fabric 安装器版本列表为空", nil)
	_, err = BannerBuilds(ctx, "1.21.4")
	check(err, "versions.empty", "MC 1.21.4 暂无 banner 构建", msg.Args{"version": "1.21.4", "core": "banner"})
	_, err = MatchProxyArtifact(ctx, CoreVelocity, "3.4", "")
	check(err, "versions.unrecorded", "未记录该服务器的构建号，无法按原样重新安装", nil)
	_, err = MatchProxyArtifact(ctx, CoreVelocity, "3.4", strings.Repeat("f", 64))
	check(err, "versions.noMatch", "未找到与启动文件一致的 velocity 3.4 构建，无法按原样重新安装", msg.Args{"core": "velocity", "version": "3.4"})
	_, err = GenericArtifact(ctx, CoreFabric, "1.21.4", "")
	check(err, "versions.dedicated", "核心 fabric 不走通用下载流程", msg.Args{"core": "fabric"})
	body = `[{"id":12345}]`
	_, err = PaperArtifact(ctx, "1.21.4", "12345")
	check(err, "versions.missingDownload", "paper 构建 #12345 缺少服务端下载信息", msg.Args{"core": "paper", "build": "12345"})
	_, err = MohistArtifact(ctx, "1.21.4", "0007")
	check(err, "versions.missing", "未找到 mohist 构建 #0007", msg.Args{"core": "mohist", "build": "0007"})
	body = `{"builds":[{"build":12345}]}`
	_, err = LeavesArtifact(ctx, "1.21.4", "")
	check(err, "versions.leavesDownload", "Leaves 构建 #12345 缺少下载信息", msg.Args{"build": "12345"})
	_, err = ForgeBuilds(ctx, "1.21.4")
	m := msg.FromError(err)
	if m == nil || m.ID != "versions.builds" || !reflect.DeepEqual(m.Args["error"], msg.New("versions.officialOnly", nil, "已配置仅官方源")) {
		t.Fatalf("仅官方源时应保留嵌套原因：%#v", m)
	}
	body = "<metadata/>"
	_, _, _, err = DefaultLoaderBuild(ctx, CoreForge, "1.21.4")
	check(err, "versions.noLoader", "没有查到 Minecraft 1.21.4 可用的 forge 构建", msg.Args{"version": "1.21.4", "core": "forge"})
	_, _, err = NeoBuilds(ctx, "1.21.4")
	check(err, "versions.neoEmpty", "获取 NeoForge 构建列表失败: 该版本暂无 NeoForge 构建", nil)
}
