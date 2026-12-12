package modcart

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// ---- 关键词就是某个项目：模组 ID、文件名也搜得到 ----
//
// MineDeck 自己报的「缺前置 X」，X 多半是 jar 里写的模组 ID（fabric_api、kotlinforforge），有时是文件名
// （fabric-api-0.92.2+1.20.1.jar），而 Modrinth 的搜索认的是标题和 slug：2026-12 实测原样搜这些都是 0 条，
// 换成 slug（fabric-api、kotlin-for-forge）才排第一。所以带关键词的搜索另做几件事（Search 调）：
//   - 文件名去掉 .jar、版本号和版本号前面的加载器名，下划线换成空格，再交给 Modrinth 的全文搜索（parseName）；
//   - 第一页（offset 0、没选类别）时，从关键词推几个可能的 slug（slugCandidates），和全文搜索同时用 /projects 一次查掉，
//     名字对得上的那个算「就是它」（Exact）；第一页里标题或 slug 和关键词对得上的也算。
//     它在第一页里就挪到第一个；不在（按下载量排在后面了，或者全文搜索根本搜不到它）就带上 project_id 按同样的条件再问一次，
//     能装就排在第一个；不能装（只在客户端用、不是模组或插件、没有这个加载器或 Minecraft 版本）就不列，在 Note 里说清楚为什么；
//   - 一条都没搜到、也没认出是哪个项目：再不带筛选问一次，分清「Modrinth 上搜不到」和「搜得到，但都不适合这台服务器」；
//   - Dep（从「缺前置」点过来的）时，搜到了别的、却没有同名的，也在 Note 里说「Modrinth 上没有它」和下一步。
//
// 多出来的请求只在第一页、带关键词时才有；这几步出错都只是少一句说明，不让整次搜索失败。

// Exact 关键词对上的那个项目（见本节开头）。
type Exact struct {
	ProjectID   string `json:"project_id"`
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	ProjectType string `json:"project_type,omitempty"`
	ProjectURL  string `json:"project_url,omitempty"`
	Listed      bool   `json:"listed"` // 列在 hits 的第一个
	// Reason 没列出来的原因：type（不是模组或插件）、client（只在客户端用）、loader（没有这个加载器的版本）、
	// version（没有这个 Minecraft 版本）、loader-version（两样都有，但没有这个加载器的这个版本）
	Reason string `json:"reason,omitempty"`
}

// Note 给人看的说明：Why 是一句结论，Next 是下一步（可以没有）。
type Note struct {
	Why  string `json:"why"`
	Next string `json:"next,omitempty"`
}

// slugAliases 推不出来的模组 ID → Modrinth 上的 slug。只收常见、2026-12 对着 Modrinth 核对过的。
var slugAliases = map[string]string{
	"fabric":                    "fabric-api", // Fabric API 老版本的模组 ID
	"supermartijn642corelib":    "supermartijn642s-core-lib",
	"supermartijn642configlib":  "supermartijn642s-config-lib",
	"yet_another_config_lib":    "yacl",
	"yet_another_config_lib_v3": "yacl",
}

// fabricModule Fabric API 拆开的各个模块（fabric-networking-api-v1、fabric-api-base 这种）：模组依赖它们，装的是 Fabric API。
var fabricModule = regexp.MustCompile(`^fabric-(?:api-[a-z0-9-]+|[a-z0-9-]+-v\d+)$`)

// peelWords 连写的模组 ID 末尾常见的词（长的在前）：puzzleslib → puzzles-lib、kotlinforforge → kotlin-for-forge。
var peelWords = []string{"library", "config", "common", "forge", "fabric", "core", "port", "api", "lib", "for"}

// fileLoaderWords 文件名里跟在名字后面、版本号前面的加载器这类字样：geckolib-neoforge-1.21.1-4.6.6.jar 搜的是 geckolib。
var fileLoaderWords = []string{"fabric", "forge", "neoforge", "quilt", "paper", "spigot", "bukkit", "folia", "purpur",
	"velocity", "waterfall", "bungee", "bungeecord", "mc", "universal", "all", "server"}

// versionTok 文件名里的版本号：1.20.1、0.92.2、mc1.20.1、v2.0。单独的数字只在以 .jar 结尾的名字里算（Botania 2 这种不拆）。
var (
	versionTok = regexp.MustCompile(`^(?:v|mc)?\d+(?:\.\w+)+$`)
	digitsTok  = regexp.MustCompile(`^\d+$`)
)

// bracketHead 文件名开头的「[1.20.1]」这种标记。
var bracketHead = regexp.MustCompile(`^\[[^\]]*\]\s*`)

// parsedName 关键词整理以后的样子。
type parsedName struct {
	text  string   // 交给 Modrinth 全文搜索的
	names []string // 推 slug、比名字用的几种写法（小写、去重）：原样的、连字符连起来的、文件名去掉加载器字样的
}

// parseName 整理搜索框里的字（见本节开头）。不像文件名的只把下划线换成空格；中文等原样。
func parseName(q string) parsedName {
	s := strings.TrimSpace(q)
	low := strings.ToLower(s)
	file := false
	if strings.HasSuffix(low, ".disabled") {
		s, low = s[:len(s)-len(".disabled")], low[:len(low)-len(".disabled")]
	}
	if strings.HasSuffix(low, ".jar") {
		s, low, file = s[:len(s)-len(".jar")], low[:len(low)-len(".jar")], true
	}
	if m := bracketHead.FindString(s); m != "" {
		s, low = s[len(m):], low[len(m):]
	}
	sep := func(r rune) bool { return r == '-' || r == '_' || r == '+' || r == ' ' }
	toks := strings.FieldsFunc(s, sep)
	for i := 1; i < len(toks); i++ {
		if t := strings.ToLower(toks[i]); versionTok.MatchString(t) || file && digitsTok.MatchString(t) {
			toks, file = toks[:i], true
			break
		}
	}
	full := slices.Clone(toks)
	if file { // 去掉名字后面的加载器字样，至少留一个
		for len(toks) > 1 && slices.Contains(fileLoaderWords, strings.ToLower(toks[len(toks)-1])) {
			toks = toks[:len(toks)-1]
		}
	}
	p := parsedName{text: strings.Join(toks, " ")}
	if p.text == "" {
		p.text = s
	}
	add := func(v string) {
		if v = strings.ToLower(v); v != "" && !slices.Contains(p.names, v) {
			p.names = append(p.names, v)
		}
	}
	if !file {
		add(strings.Join(strings.Fields(low), "-")) // 原样（下划线留着：slug 里也可以有）
	}
	add(strings.Join(full, "-"))
	add(strings.Join(toks, "-"))
	return p
}

// validSlug 能不能当 slug 去问：Modrinth 的 slug 至少 3 个字符。
func validSlug(s string) bool { return len(s) >= 3 && len(s) <= 64 && validID(s) }

// peel 把连写的 ID 按 peelWords 从后往前拆开，前面至少留 3 个字符：kotlinforforge → kotlin-for-forge。拆不动的原样返回。
func peel(s string) string {
	var tail []string
	head := s
	for {
		found := false
		for _, w := range peelWords {
			if strings.HasSuffix(head, w) && len(head)-len(w) >= 3 {
				tail = append([]string{w}, tail...)
				head = head[:len(head)-len(w)]
				found = true
				break
			}
		}
		if !found {
			break
		}
	}
	if len(tail) == 0 {
		return s
	}
	return head + "-" + strings.Join(tail, "-")
}

// trimVersionDigits 去掉末尾的版本数字（geckolib3 → geckolib、cloth-config2 → cloth-config），剩下的至少 3 个字符。
func trimVersionDigits(s string) string {
	t := strings.TrimRight(s, "0123456789")
	t = strings.TrimRight(t, "-_")
	if t == s || len(t) < 3 {
		return s
	}
	return t
}

// slugCandidates 从关键词推出几个可能的 slug（最多 12 个，按可信的先后排）；aliased 里的是查表得来的，查到了就认，不再比名字。
func slugCandidates(p parsedName) (cands []string, aliased map[string]bool) {
	aliased = map[string]bool{}
	add := func(s string, alias bool) {
		if len(cands) < 12 && validSlug(s) && !slices.Contains(cands, s) {
			cands = append(cands, s)
			if alias {
				aliased[s] = true
			}
		}
	}
	for _, n := range p.names {
		if a, ok := slugAliases[n]; ok {
			add(a, true)
		}
		if a, ok := slugAliases[strings.ReplaceAll(n, "-", "_")]; ok {
			add(a, true)
		}
		if fabricModule.MatchString(strings.ReplaceAll(n, "_", "-")) {
			add("fabric-api", true)
		}
	}
	for _, n := range p.names {
		add(n, false)
		add(strings.ReplaceAll(n, "_", "-"), false)
	}
	for _, n := range p.names {
		h := strings.ReplaceAll(n, "_", "-")
		t := trimVersionDigits(h)
		add(t, false)
		if !strings.Contains(t, "-") {
			add(peel(t), false)
		}
	}
	for _, n := range p.names { // 模组 ID 是 architectury、owo，slug 是 architectury-api、owo-lib 这种
		if h := strings.ReplaceAll(n, "_", "-"); !strings.Contains(h, "-") && len(h) >= 3 {
			add(h+"-api", false)
			add(h+"-lib", false)
		}
	}
	return cands, aliased
}

// nameKeys 比名字用的几种写法：只留字母数字的小写，再去掉末尾的 api、lib 和版本数字。
func nameKeys(s string) []string {
	k := strictKey(s)
	if k == "" {
		return nil
	}
	out := []string{k}
	for _, suf := range []string{"api", "lib"} {
		if t := strings.TrimSuffix(k, suf); t != k && len(t) >= 3 {
			out = append(out, t)
		}
	}
	if t := strings.TrimRight(k, "0123456789"); t != k && len(t) >= 3 {
		out = append(out, t)
	}
	return out
}

// sameName 两个名字（模组 ID、slug、标题）按 nameKeys 看是不是同一个：geckolib3 和 geckolib、cloth_config 和 cloth-config-api。
func sameName(a, b string) bool {
	ka := nameKeys(a)
	return slices.ContainsFunc(nameKeys(b), func(k string) bool { return slices.Contains(ka, k) })
}

// nameMatches 关键词的几种写法里有一种和项目的 slug 或标题对得上。
func (p parsedName) nameMatches(slug, title string) bool {
	var want []string
	for _, n := range p.names {
		want = append(want, nameKeys(n)...)
	}
	for _, have := range [][]string{nameKeys(slug), nameKeys(title)} {
		if slices.ContainsFunc(have, func(k string) bool { return slices.Contains(want, k) }) {
			return true
		}
	}
	return false
}

// pickExact 关键词就是哪个项目：先看推出来的 slug（按先后），再看第一页里标题或 slug 对得上的。
func pickExact(p parsedName, cands []string, aliased map[string]bool, ps projectSet, hits []Hit) (mrProject, bool) {
	for _, c := range cands {
		if pr, ok := ps.find(c); ok && (aliased[c] || p.nameMatches(pr.Slug, pr.Title)) {
			return pr, true
		}
	}
	for _, h := range hits {
		if p.nameMatches(h.Slug, h.Title) {
			return mrProject{ID: h.ProjectID, Slug: h.Slug, Title: h.Title, ProjectType: h.ProjectType}, true
		}
	}
	return mrProject{}, false
}

// lookup 第一页带关键词时：认出关键词是哪个项目、排到第一个，或者说明为什么没列出来（见本节开头）。
// ps 是推出来的 slug 查到的项目（没查或查失败是 nil）。
func (s *Service) lookup(ctx context.Context, q SearchQuery, p parsedName, facets []any, cands []string, aliased map[string]bool, ps projectSet, res *SearchResult) {
	if pr, ok := pickExact(p, cands, aliased, ps, res.Hits); ok {
		s.placeExact(ctx, q, facets, pr, res)
	}
	if res.Exact != nil {
		return
	}
	if len(res.Hits) == 0 {
		// 不带任何筛选再问一次：分清「搜不到」和「搜得到，但都不适合」
		_, total, err := s.searchRaw(ctx, p.text, nil, 0, 1)
		if err != nil {
			return
		}
		res.Note = notFoundNote(q, total > 0, false)
		return
	}
	if q.Dep {
		res.Note = notFoundNote(q, false, true)
	}
}

// placeExact 对上的项目 pr：在第一页里就挪到第一个；不在就按同样的条件带上 project_id 问一次，能装就排在第一个，
// 不能装就记下原因和说明。问不出来（网络出错）时什么也不说：不知道的不乱讲。
func (s *Service) placeExact(ctx context.Context, q SearchQuery, facets []any, pr mrProject, res *SearchResult) {
	ex := &Exact{ProjectID: pr.ID, Slug: pr.Slug, Title: pr.Title, ProjectType: pr.ProjectType, ProjectURL: ProjectPageURL(pr.ProjectType, pr.Slug)}
	if i := slices.IndexFunc(res.Hits, func(h Hit) bool { return h.ProjectID == pr.ID }); i >= 0 {
		h := res.Hits[i]
		res.Hits = append([]Hit{h}, slices.Delete(slices.Clone(res.Hits), i, i+1)...)
		ex.Listed = true
		res.Exact = ex
		return
	}
	if reason := projectReason(pr, q); reason != "" {
		ex.Reason = reason
		res.Exact, res.Note = ex, exactNote(pr, q, reason)
		return
	}
	hits, _, err := s.searchRaw(ctx, "", append(slices.Clone(facets), []string{"project_id:" + pr.ID}), 0, 1)
	if err != nil {
		return
	}
	hits = s.keepHits(hits, q)
	if len(hits) > 0 && hits[0].ProjectID == pr.ID {
		res.Hits = append([]Hit{hits[0]}, res.Hits...)
		ex.Listed = true
		res.Exact = ex
		return
	}
	ex.Reason = "loader"
	if q.MC != "" {
		ex.Reason = "loader-version"
	}
	res.Exact, res.Note = ex, exactNote(pr, q, ex.Reason)
}

// projectReason 按项目自己的说明（类型、server_side、有哪些加载器和 Minecraft 版本）看它为什么不会出现在这次的结果里；
// 看不出来返回空串（要再问一次 Modrinth）。插件在 Modrinth 上的 project_type 也是 mod，模组和插件靠加载器分。
func projectReason(p mrProject, q SearchQuery) string {
	switch {
	case p.ProjectType != "" && p.ProjectType != "mod" && p.ProjectType != "plugin":
		return "type"
	case q.Type == "mod" && !q.ClientOK && p.ServerSide == "unsupported":
		return "client"
	case len(p.Loaders) > 0 && len(q.Loaders) > 0 && !slices.ContainsFunc(p.Loaders, func(l string) bool { return slices.Contains(q.Loaders, l) }):
		return "loader"
	case q.MC != "" && len(p.GameVersions) > 0 && !slices.Contains(p.GameVersions, q.MC):
		return "version"
	}
	return ""
}

// quoted 「名字」：太长的截断。
func quoted(s string) string {
	if utf8.RuneCountInString(s) > 40 {
		s = string([]rune(s)[:40]) + "…"
	}
	return "「" + s + "」"
}

// searchNoun 这次搜的是模组还是插件（说明里用）。
func searchNoun(q SearchQuery) string {
	if q.Type == "plugin" {
		return "插件"
	}
	return "模组"
}

// target 「Fabric 1.20.1」「插件服」这样的说法：这次按什么筛的。拼在中文后面时用 spaced 补空格。
func target(q SearchQuery) string {
	if len(q.Loaders) == 0 {
		return "这台服务器"
	}
	t := serverName(q.Loaders)
	if isModLoaders(q.Loaders) && q.MC != "" {
		t += " " + q.MC
	}
	return t
}

// spaced 以英文字母开头的（Forge 1.20.1、Velocity 代理端）两边补空格，中文的原样：拼进中文句子里用。
func spaced(t string) string {
	if t != "" && (t[0] >= 'A' && t[0] <= 'Z' || t[0] >= 'a' && t[0] <= 'z') {
		return " " + t + " "
	}
	return t
}

// exactNote 对上的项目没列出来时的说明，reason 同 Exact.Reason。
func exactNote(p mrProject, q SearchQuery, reason string) *Note {
	name := quoted(orID(p.Title, p.Slug))
	mods := isModLoaders(q.Loaders)
	switch reason {
	case "type":
		return &Note{Why: name + "是" + kindName(p.ProjectType) + "，不是模组或插件，装不进服务器。"}
	case "client":
		return &Note{Why: name + "只在客户端用，服务器上不用装。", Next: "报缺它的模组多半也只在客户端用，可以在服务器上停用那个模组。"}
	case "version":
		return &Note{Why: name + "没有 Minecraft " + q.MC + " 的版本。"}
	}
	if !mods {
		return &Note{Why: name + "没有能装在" + spaced(target(q)) + "上的版本。"}
	}
	n := &Note{Why: name + "没有 " + target(q) + " 的版本。"}
	if reason == "loader" {
		n.Why = name + "没有 " + loaderName(q.Loaders[0]) + " 版本。"
	}
	// NeoForge 1.20.1 是从 Forge 1.20.1 分出来的，一般也能装 Forge 1.20.1 的模组；搜索只按 neoforge 筛，所以这里提一句
	if slices.Equal(q.Loaders, []string{"neoforge"}) && q.MC == "1.20.1" && slices.Contains(p.Loaders, "forge") {
		n.Next = "NeoForge 1.20.1 一般也能装 Forge 1.20.1 版的模组：可以到它的 Modrinth 页面下载 Forge 版的 jar，再拖进待装清单。"
	}
	return n
}

// notFoundNote 没认出关键词是哪个项目时的说明。some：不带筛选能搜到东西（只是都不适合）；dep：从「缺前置」点过来、第一页有别的结果。
func notFoundNote(q SearchQuery, some, dep bool) *Note {
	name, noun := quoted(strings.TrimSpace(q.Q)), searchNoun(q)
	site := "CurseForge"
	if noun == "插件" {
		site = "SpigotMC"
	}
	next := "不在 Modrinth 上的" + noun + "，可以到 " + site + " 等网站下载 jar，再拖进待装清单。"
	switch {
	case dep:
		return &Note{Why: "Modrinth 上没有叫" + name + "的" + noun + "。", Next: next}
	case some:
		why := "Modrinth 上搜到的" + name + "都不适合" + strings.TrimRight(spaced(target(q)), " ") + "：加载器或版本对不上"
		if q.Type == "mod" && !q.ClientOK {
			why += "，或者只在客户端用"
		}
		return &Note{Why: why + "。"}
	}
	return &Note{Why: "Modrinth 上搜不到" + name + "。", Next: next}
}
