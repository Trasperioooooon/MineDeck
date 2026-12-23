package app

import (
	"net/url"
	"strings"
)

const (
	// ModrinthOfficialAPI Modrinth 官方 API 根地址。
	ModrinthOfficialAPI = "https://api.modrinth.com/v2"
	// ModrinthMirrorAPI MCIM（社区维护的 Modrinth 国内镜像）API 根地址。
	ModrinthMirrorAPI = "https://mod.mcimirror.top/modrinth/v2"
	// ModrinthOfficialCDN Modrinth 官方文件 CDN 主机名。
	ModrinthOfficialCDN = "cdn.modrinth.com"
	// ModrinthMirrorCDN MCIM 文件 CDN 主机名。
	ModrinthMirrorCDN = "mod.mcimirror.top"

	// 软件更新线路（Config.UpdateSource）。
	UpdateSourceAuto   = "auto"
	UpdateSourceSite   = "site"
	UpdateSourceGitHub = "github"
)

// ProbeCore、ProbeMods、ProbeUpdate 这一类下载要不要先测速（dl.Request.Probe，B5-39）：三条下载线路（服务端核心与 Java、
// 模组与插件、软件更新）各自选「自动」时测、按快慢排先后；「仅国内镜像」「仅官方源」「仅官网」「仅 GitHub」照用户选的，不测。
func ProbeCore() bool {
	s := GetConfig().Source
	return s != "mirror" && s != "official"
}

func ProbeMods() bool   { return ModSourceOf() == "auto" }
func ProbeUpdate() bool { return UpdateSourceOf() == UpdateSourceAuto }

// ModSourceOf 返回生效的模组与插件下载线路：auto（默认）、mirror、official。
func ModSourceOf() string {
	switch GetConfig().ModSource {
	case "mirror", "official":
		return GetConfig().ModSource
	default:
		return "auto"
	}
}

func ModMirrorFirst() bool  { return ModSourceOf() != "official" }
func ModOfficialOnly() bool { return ModSourceOf() == "official" }
func ModMirrorOnly() bool   { return ModSourceOf() == "mirror" }

// UpdateSourceOf 返回生效的软件更新线路：auto（默认）、site、github。
func UpdateSourceOf() string {
	switch GetConfig().UpdateSource {
	case UpdateSourceSite, UpdateSourceGitHub:
		return GetConfig().UpdateSource
	default:
		return UpdateSourceAuto
	}
}

// IsModrinthCDNHost 判断主机名是否为官方 Modrinth CDN 或受支持的 MCIM 镜像 CDN。
func IsModrinthCDNHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == ModrinthOfficialCDN || h == ModrinthMirrorCDN
}

// ModrinthAPIURLs 根据模组下载线路设置，把 "/search?..." 这类相对路径展开成按优先级排列的 API 候选地址。
func ModrinthAPIURLs(subpath string) []string {
	if !strings.HasPrefix(subpath, "/") {
		subpath = "/" + subpath
	}
	official := ModrinthOfficialAPI + subpath
	mirror := ModrinthMirrorAPI + subpath
	switch ModSourceOf() {
	case "official":
		return []string{official}
	case "mirror":
		return []string{mirror}
	default:
		return []string{mirror, official}
	}
}

// ModrinthCDNURLs 把 Modrinth 文件地址按模组下载线路展开成按优先级排列的候选地址；
// 非 Modrinth / MCIM CDN 地址原样返回。
func ModrinthCDNURLs(rawURL string) []string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" {
		return []string{rawURL}
	}
	host := strings.ToLower(u.Hostname())
	if host != ModrinthOfficialCDN && host != ModrinthMirrorCDN {
		return []string{rawURL}
	}
	// MCIM API 路径（/modrinth/v2/...）不视作文件 CDN
	if host == ModrinthMirrorCDN && strings.HasPrefix(u.Path, "/modrinth/") {
		return []string{rawURL}
	}
	offU := *u
	offU.Host = ModrinthOfficialCDN
	mirU := *u
	mirU.Host = ModrinthMirrorCDN
	official := offU.String()
	mirror := mirU.String()
	switch ModSourceOf() {
	case "official":
		return []string{official}
	case "mirror":
		return []string{mirror}
	default:
		return []string{mirror, official}
	}
}

// CanonicalModrinthCDN 把 MCIM 镜像文件地址还原为官方 cdn.modrinth.com 地址，
// 供导出 .mrpack 等要求写官方地址的场景使用。
func CanonicalModrinthCDN(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" {
		return rawURL
	}
	if strings.EqualFold(u.Hostname(), ModrinthMirrorCDN) && !strings.HasPrefix(u.Path, "/modrinth/") {
		u.Host = ModrinthOfficialCDN
		return u.String()
	}
	return rawURL
}

// RemoveTrustedHost 移除一条已信任的自定义下载站点（host 不分大小写，忽略尾部点；scope 为空时移除该 host 的全部作用域记录）。
func RemoveTrustedHost(host, scope string) (bool, error) {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	scope = strings.TrimSpace(scope)
	if host == "" {
		return false, nil
	}
	removed := false
	_, err := UpdateConfig(func(c *Config) error {
		kept := make([]TrustedHost, 0, len(c.TrustedHosts))
		for _, th := range c.TrustedHosts {
			matchHost := strings.EqualFold(strings.TrimSuffix(th.Host, "."), host)
			matchScope := scope == "" || th.Scope == scope
			if matchHost && matchScope {
				removed = true
				continue
			}
			kept = append(kept, th)
		}
		if !removed {
			return nil
		}
		c.TrustedHosts = kept
		return nil
	})
	return removed, err
}
