package mcsrc

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/errhint"
	"minedeck/internal/msg"
)

const (
	forgeBMCL          = "https://bmclapi2.bangbang93.com/forge"
	forgeMavenOfficial = "https://maven.minecraftforge.net/net/minecraftforge/forge"
	forgePromosURL     = "https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json"
)

// forgeBuild 镜像构建列表里的一条。老版本（1.7.2 到 1.12.2）的一部分构建，官方的号后面还带一段分支后缀
// （1.7.10-10.13.4.1614-1.7.10），镜像把它单独放在 Branch 里，没有的是空串或 null。
type forgeBuild struct {
	Build     int64  `json:"build"`
	Version   string `json:"version"`
	Branch    string `json:"branch"`
	McVersion string `json:"mcversion"`
	Files     []struct {
		Format   string `json:"format"`
		Category string `json:"category"`
		Hash     string `json:"hash"`
	} `json:"files"`
}

// id 官方写法的构建号，和官方 maven-metadata.xml 里去掉「<mc>-」以后的一样：有分支的带上后缀（10.13.4.1614-1.7.10）。
// 分支照镜像给的原样用，它不总等于 Minecraft 版本（1.7.10 有 new、1710ls，1.10 是 1.10.0）。
func (b forgeBuild) id() string {
	if b.Version == "" || b.Branch == "" {
		return b.Version
	}
	return b.Version + "-" + b.Branch
}

// ForgeBuildNumber Forge 构建号里数字的那一段，不带分支后缀（10.13.4.1614-1.7.10 → 10.13.4.1614）。
// 官方的推荐表、整合包清单、别的启动器写的都是这一段。同一个 Minecraft 版本里它不会重复（2026-12-22 拿官方全部 5133 个版本核过）。
func ForgeBuildNumber(build string) string {
	n, _, _ := strings.Cut(build, "-")
	return n
}

// reForgeBranched 哪些 Minecraft 版本的 Forge 构建号可能带分支后缀。1.12.2 以后官方没有再出过带后缀的（2026-12-22 核过）。
var reForgeBranched = regexp.MustCompile(`^1\.(?:7|8|9|10|11|12)(?:\.|$)`)

// ForgeFullBuild 把不带分支后缀的 Forge 构建号补成官方的写法（1.7.10 的 10.13.4.1614 → 10.13.4.1614-1.7.10）。
// 整合包清单、接管来的服务器、以前的交接包、AI 助手给的通常不带。已经带着的、不会有后缀的版本、本来就没有后缀的原样返回；
// 查不到（没联网、列表里没有）也原样返回，不报错。
func ForgeFullBuild(ctx context.Context, mc, build string) string {
	if build == "" || strings.Contains(build, "-") || !reForgeBranched.MatchString(mc) {
		return build
	}
	full, _ := resolveForgeBuild(ctx, mc, build)
	return full
}

// resolveForgeBuild 认构建号 build（带不带后缀都行）是哪个构建，返回官方写法的号和镜像列表里的那一条（校验值在里面）。
// 镜像列表里没有时，不带后缀的再到官方 maven-metadata.xml 里找；都找不到就原样返回，那一条是空的。
func resolveForgeBuild(ctx context.Context, mc, build string) (string, forgeBuild) {
	if build == "" {
		return build, forgeBuild{}
	}
	if builds, err := forgeBuildList(ctx, mc); err == nil {
		for _, b := range builds {
			if b.id() == build || b.Version == build {
				return b.id(), b
			}
		}
	}
	if !strings.Contains(build, "-") && reForgeBranched.MatchString(mc) {
		if vers, err := forgeMavenVersions(ctx, mc); err == nil {
			for _, v := range vers {
				if ForgeBuildNumber(v) == build {
					return v, forgeBuild{}
				}
			}
		}
	}
	return build, forgeBuild{}
}

// forgePromos 获取官方推荐/最新版本映射（best-effort，失败返回空表）。
func forgePromos(ctx context.Context) map[string]string {
	var p struct {
		Promos map[string]string `json:"promos"`
	}
	if err := dl.FetchJSON(ctx, []string{forgePromosURL}, &p); err != nil {
		return map[string]string{}
	}
	return p.Promos
}

// ForgeMCVersions 列出 Forge 支持的 MC 版本（镜像优先，官方 promotions 兜底）。
func ForgeMCVersions(ctx context.Context) ([]string, error) {
	var ids []string
	if !app.OfficialOnly() {
		if err := dl.FetchJSON(ctx, []string{forgeBMCL + "/minecraft"}, &ids); err != nil {
			ids = nil
		}
	}
	if len(ids) == 0 {
		promos := forgePromos(ctx)
		if len(promos) == 0 {
			return nil, errhint.WrapMessage(msg.Errorf("versions.forgeVersions", nil, "无法获取 Forge 支持版本列表（镜像与官方源均失败）"), mcsrcFetchHint())
		}
		seen := map[string]bool{}
		for k := range promos {
			id := strings.TrimSuffix(strings.TrimSuffix(k, "-latest"), "-recommended")
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	return orderAndFloor(ctx, ids)
}

// ForgeBuilds 列出某 MC 版本的全部 Forge 构建（新在前）。构建号是官方的写法，有分支后缀的带着，镜像和官方两条路给出的一样；
// 推荐表里写的不带后缀，按数字的那一段比。
func ForgeBuilds(ctx context.Context, mc string) ([]BuildInfo, error) {
	recommended := ForgeBuildNumber(forgePromos(ctx)[mc+"-recommended"])
	info := func(id string) BuildInfo {
		return BuildInfo{ID: id, Recommended: recommended != "" && ForgeBuildNumber(id) == recommended}
	}
	builds, err := forgeBuildList(ctx, mc)
	if err == nil && len(builds) > 0 {
		sort.Slice(builds, func(a, b int) bool { return builds[a].Build > builds[b].Build })
		out := make([]BuildInfo, 0, len(builds))
		for _, b := range builds {
			out = append(out, info(b.id()))
		}
		return out, nil
	}
	// 官方 maven-metadata.xml 兜底
	vers, merr := forgeMavenVersions(ctx, mc)
	if merr != nil {
		if err == nil {
			err = merr
		}
		return nil, errhint.WrapMessage(buildListError("Forge", err), mcsrcFetchHint())
	}
	// 不靠文件里的先后：各个 Minecraft 版本排法不一样（1.12.2 是旧的在前，1.16.5 不是），按构建号的数字排、新的在前
	sort.SliceStable(vers, func(a, b int) bool { return forgeBuildNewer(vers[a], vers[b]) })
	out := make([]BuildInfo, 0, len(vers))
	for _, v := range vers {
		out = append(out, info(v))
	}
	return out, nil
}

// DefaultLoaderBuild Forge / NeoForge 没指定构建时用哪一个：有推荐的取推荐的，没有就取列表第一个（新的在前，也就是最新的）；
// recommended 说的是选中的是不是推荐的那个。和界面建服时先查好带上的那一个同一个选法（core-picker.js 的 fetchLatestBuild）。
// 建服接口的说明写的是「空则取推荐的」，AI 助手、MCP、直接调接口的不一定带构建号；别的核心不查，原样返回空。
// neoPaths 是 NeoForge 构建列表里顺带的安装器地址（见 NeoBuilds），接着下安装器要用，给出来就不用再查一遍列表；Forge 是 nil。
func DefaultLoaderBuild(ctx context.Context, core Core, mc string) (id string, recommended bool, neoPaths map[string]string, err error) {
	var builds []BuildInfo
	switch core {
	case CoreForge:
		builds, err = ForgeBuilds(ctx, mc)
	case CoreNeoForge:
		builds, neoPaths, err = NeoBuilds(ctx, mc)
	default:
		return "", false, nil, nil
	}
	if err != nil {
		return "", false, nil, err
	}
	id, recommended, ok := pickDefaultBuild(builds)
	if !ok {
		return "", false, nil, msg.Errorf("versions.noLoader", msg.Args{"version": msg.ID(mc), "core": msg.ID(core)}, "没有查到 Minecraft %s 可用的 %s 构建", mc, core)
	}
	return id, recommended, neoPaths, nil
}

// pickDefaultBuild 从构建列表（新的在前）里挑：有推荐的取推荐的，没有就取第一个。构建号是空的那几条不算
// （镜像偶尔回缺字段的记录），一条能用的都没有时 ok 为 false，别拿空构建号去拼安装器的文件名。
func pickDefaultBuild(builds []BuildInfo) (id string, recommended, ok bool) {
	for _, b := range builds {
		bid := strings.TrimSpace(b.ID)
		if bid == "" {
			continue
		}
		if b.Recommended {
			return bid, true, true
		}
		if id == "" {
			id = bid
		}
	}
	return id, false, id != ""
}

// forgeBuildNewer Forge 构建号 a 是不是比 b 新：按里面的数字一段一段比（36.2.34 比 36.2.4 新；14.23.5.2860 这样四段的；
// 老版本带「-1.7.10」后缀的和不带的混在一起，后缀前面那几段就分出了先后）。数字都一样时按原文比，排出来的先后是确定的。
func forgeBuildNewer(a, b string) bool {
	na, nb := digitRuns(a), digitRuns(b)
	for i := 0; i < len(na) && i < len(nb); i++ {
		if c := cmpDigits(na[i], nb[i]); c != 0 {
			return c > 0
		}
	}
	if len(na) != len(nb) {
		return len(na) > len(nb)
	}
	return a > b
}

// digitRuns 字符串里连续的数字，一段一段取出来（"10.13.4.1614-1.7.10" → 10 13 4 1614 1 7 10）。
func digitRuns(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r < '0' || r > '9' })
}

// cmpDigits 按数值比两串数字（不转成整数，多长都不会溢出）。
func cmpDigits(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

func forgeBuildList(ctx context.Context, mc string) ([]forgeBuild, error) {
	if app.OfficialOnly() {
		return nil, msg.Errorf("versions.officialOnly", nil, "已配置仅官方源")
	}
	var builds []forgeBuild
	err := dl.FetchJSON(ctx, []string{forgeBMCL + "/minecraft/" + url.PathEscape(mc)}, &builds)
	return builds, err
}

func forgeMavenVersions(ctx context.Context, mc string) ([]string, error) {
	b, err := dl.FetchBytes(ctx, []string{forgeMavenOfficial + "/maven-metadata.xml"})
	if err != nil {
		return nil, err
	}
	var meta struct {
		Versioning struct {
			Versions struct {
				Version []string `xml:"version"`
			} `xml:"versions"`
		} `xml:"versioning"`
	}
	if err := xml.Unmarshal(b, &meta); err != nil {
		return nil, err
	}
	prefix := mc + "-"
	var out []string
	for _, v := range meta.Versioning.Versions.Version {
		if strings.HasPrefix(v, prefix) {
			out = append(out, strings.TrimPrefix(v, prefix))
		}
	}
	return out, nil
}

// ForgeInstallerArtifact 解析 Forge 安装器下载信息（含 SHA-1，如镜像列表可用）。ver 带不带分支后缀都行，下载地址一律按官方的写法；
// 存下来的文件名照传进来的 ver 拼，调用方自己拼的那几份（inst 的 installerFile）才对得上。
func ForgeInstallerArtifact(ctx context.Context, mc, ver string) Artifact {
	full, hit := resolveForgeBuild(ctx, mc, ver)
	sha1 := ""
	for _, f := range hit.Files {
		if f.Category == "installer" && f.Format == "jar" {
			sha1 = f.Hash
		}
	}
	official := fmt.Sprintf("%s/%s-%s/forge-%s-%s-installer.jar", forgeMavenOfficial, mc, full, mc, full)
	number, branch, _ := strings.Cut(full, "-")
	mirror := fmt.Sprintf("%s/download?mcversion=%s&version=%s&category=installer&format=jar",
		forgeBMCL, url.QueryEscape(mc), url.QueryEscape(number))
	if branch != "" { // 带分支的构建不写这一项，镜像回 404
		mirror += "&branch=" + url.QueryEscape(branch)
	}
	return Artifact{
		URLs:     Order2(mirror, official),
		SHA1:     sha1,
		FileName: fmt.Sprintf("forge-%s-%s-installer.jar", mc, ver),
		MinSize:  512 * 1024,
	}
}
