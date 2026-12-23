// Package news 「资讯」板块的内容：模组和插件的介绍、专题、教程链接。
//
// 内容写在仓库的 website/news/，编成一份 JSON 随官网发布。程序只从自家的两处取：官网，和 GitHub 上仓库里的同一份文件；
// 不走第三方加速站，经它们取到的内容可能被改过。两处都取不到时用上一次存在本机的那一份。
//
// 取回来的一律当不可信数据：限大小、条数和正文长度，只认认识的字段和类别，地址只收 https。页面拿到的是校验过的结构，
// 正文仍是 Markdown 原文，由界面的受限渲染器去画（next/js/lib/md.js）。
//
// 这个包只管取、校验和缓存。图标、下载量、装不装得上由操作层向 Modrinth 现问（ops/catalog/news.go）。
package news

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"minedeck/internal/update"
)

// Schema 认得的格式版本（feed.json 的 schema）。只在不兼容的改动时加一，所以别的版本整份不用。
const Schema = 1

// 上限。整份、条数、单条正文超过时整份不要：正常发布出来的不会超（官网编的时候就按同样的数查过），超了说明取到的不是那一份。
const (
	maxFeed  = 512 << 10
	maxItems = 300
	maxBody  = 8000
)

// 单条里各项的上限，超过的只丢这一条。成员数同时管着「加入待装清单」要向 Modrinth 核对几个项目：
// 它和安装共用每分钟 300 次的额度，不能让一条内容把额度占完。
const (
	maxTitle   = 60
	maxSummary = 60
	maxLabel   = 40
	maxLinks   = 6
	maxMembers = 20
	maxURL     = 500
)

// 类别（Item.Kind）。
const (
	KindTopic     = "topic"     // 专题：一组模组或插件
	KindMod       = "mod"       // 模组
	KindPlugin    = "plugin"    // 插件
	KindModPlugin = "modplugin" // 模组和插件两种版本都有
	KindGuide     = "guide"     // 教程链接
)

// Item 一条资讯。字段同 feed.json，写法见 website/news/README.md。切片都不是 nil（JSON 里是 []，界面直接遍历）。
type Item struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Title    string   `json:"title"`
	Summary  string   `json:"summary"`
	Updated  string   `json:"updated"`            // 内容最近一次修改的日期
	Modrinth string   `json:"modrinth,omitempty"` // Modrinth 的项目 ID；有它的才能加入待装清单
	URL      string   `json:"url,omitempty"`      // 主链接：教程的地址，或者不在 Modrinth 上的模组、插件的项目页
	Links    []Link   `json:"links"`
	Loaders  []string `json:"loaders"`        // 只有不在 Modrinth 上的才写；在的由程序现问
	Lang     string   `json:"lang,omitempty"` // 教程的语言：zh / en
	Fit      string   `json:"fit,omitempty"`  // 专题适用于哪些核心，给人看的字
	Members  []string `json:"members"`        // 专题的成员：条目编号，一定在这一份里，而且有 Modrinth 项目
	Body     string   `json:"body"`           // 正文，Markdown 原文

	MinVersion string `json:"minVersion,omitempty"` // 能显示这一条的最低程序版本；低于它的不会出现在结果里
}

// Link 一条外链。
type Link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

var (
	idRe       = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	modrinthRe = regexp.MustCompile(`^[0-9A-Za-z]{8}$`)
	// 写全 https://，主机名只用字母、数字、连字符和点，端口可有可无。带账号的、少斜杠或多斜杠的、主机名里夹着转义和别的符号的都对不上
	webRe = regexp.MustCompile(`^(?i:https)://[0-9A-Za-z.-]+(:[0-9]+)?([/?#]|$)`)
)

// loaders 认得的加载器（Modrinth 的写法）。
var loaders = []string{"fabric", "neoforge", "forge", "quilt", "paper", "purpur", "folia", "spigot", "bukkit",
	"velocity", "waterfall", "bungeecord", "sponge"}

var errTooLong = errors.New("有一条的正文太长")

// Parse 校验一份 feed.json。整份不合格时返回错误；单条不合格的丢掉，其余照常。
// ver 是现在的程序版本：要更新的版本才能显示的条目也丢掉。
func Parse(b []byte, ver string) ([]Item, error) {
	if len(b) > maxFeed {
		return nil, fmt.Errorf("内容超过 %d KB", maxFeed>>10)
	}
	var raw struct {
		Schema int               `json:"schema"`
		Items  []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("内容不是合法的 JSON：%w", err)
	}
	if raw.Schema != Schema {
		return nil, fmt.Errorf("不认识的格式版本 %d", raw.Schema)
	}
	if len(raw.Items) > maxItems {
		return nil, fmt.Errorf("条目太多（%d 条）", len(raw.Items))
	}
	seen := map[string]bool{}
	var items []Item
	for _, r := range raw.Items {
		it, ok, err := parseItem(r)
		if err != nil {
			return nil, err
		}
		if !ok || seen[it.ID] || it.MinVersion != "" && update.Newer(it.MinVersion, ver) {
			continue
		}
		seen[it.ID] = true
		items = append(items, it)
	}
	items = settleMembers(items)
	if len(items) == 0 {
		return nil, errors.New("没有能显示的内容")
	}
	return items, nil
}

// parseItem 解开并校验一条。ok=false 是这一条不要；err 是整份不要（正文太长）。
func parseItem(raw json.RawMessage) (it Item, ok bool, err error) {
	var b struct {
		Body string `json:"body"`
	}
	_ = json.Unmarshal(raw, &b) // 正文单独解：别的字段类型不对时，不保证后面的字段都解得出来
	if utf8.RuneCountInString(b.Body) > maxBody {
		return it, false, errTooLong
	}
	if json.Unmarshal(raw, &it) != nil { // 某个字段的类型不对
		return it, false, nil
	}
	if !idRe.MatchString(it.ID) || !oneLine(it.Title, maxTitle) || !oneLine(it.Summary, maxSummary) ||
		!goodText(it.Body, "\n") || strings.TrimSpace(it.Body) == "" {
		return it, false, nil
	}
	if _, err := time.Parse(time.DateOnly, it.Updated); err != nil {
		return it, false, nil
	}
	if len(it.Links) > maxLinks || slices.ContainsFunc(it.Links, func(l Link) bool { return !oneLine(l.Label, maxLabel) || !webURL(l.URL) }) {
		return it, false, nil
	}
	if !checkKind(&it) {
		return it, false, nil
	}
	if it.Links == nil {
		it.Links = []Link{}
	}
	return it, true, nil
}

// checkKind 按类别查该有的字段，别的类别才有的字段清掉。
func checkKind(it *Item) bool {
	keep := *it
	it.Modrinth, it.URL, it.Loaders, it.Lang, it.Fit, it.Members = "", "", []string{}, "", "", []string{}
	switch keep.Kind {
	case KindTopic:
		it.Fit, it.Members = keep.Fit, keep.Members
		return oneLine(it.Fit, maxLabel) && len(it.Members) > 0 && len(it.Members) <= maxMembers
	case KindGuide:
		it.URL, it.Lang = keep.URL, keep.Lang
		return webURL(it.URL) && (it.Lang == "zh" || it.Lang == "en")
	case KindMod, KindPlugin, KindModPlugin:
		if keep.Modrinth != "" {
			it.Modrinth = keep.Modrinth
			return modrinthRe.MatchString(it.Modrinth)
		}
		it.URL = keep.URL
		it.Loaders = pick(keep.Loaders, func(l string) bool { return slices.Contains(loaders, l) })
		return webURL(it.URL)
	}
	return false
}

// settleMembers 专题的成员只留这一份里有的、有 Modrinth 项目的，去掉重复的；一个都不剩的专题不要。
func settleMembers(items []Item) []Item {
	addable := map[string]bool{}
	for _, it := range items {
		if it.Modrinth != "" {
			addable[it.ID] = true
		}
	}
	for i := range items {
		items[i].Members = pick(items[i].Members, func(id string) bool { return addable[id] })
	}
	return slices.DeleteFunc(items, func(it Item) bool { return it.Kind == KindTopic && len(it.Members) == 0 })
}

// pick 留下 ok 的，去掉重复的，先后不变。结果不是 nil。
func pick(list []string, ok func(string) bool) []string {
	out := []string{}
	for _, s := range list {
		if ok(s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// oneLine 1 到 max 个字的一行字。
func oneLine(s string, max int) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= max && goodText(s, "")
}

// goodText 没有控制字符和改变文字方向的字符（allow 里的除外）。后者看不见，却能让一段字、一个域名显示成另一个样子。
func goodText(s, allow string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool {
		if strings.ContainsRune(allow, r) {
			return false
		}
		return r < ' ' || r >= 0x7f && r < 0xa0 || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 || r == 0x200e || r == 0x200f
	})
}

// webURL 只收 https 的绝对地址（见 webRe），整串是可打印的 ASCII。点开以前界面还要按网站名单再判一次（next/js/lib/news-sites.js），
// 两边认的地址要一样，样例在 testdata/links.json。
func webURL(s string) bool {
	if !webRe.MatchString(s) || len(s) > maxURL || strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r > '~' || strings.ContainsRune(`"'\<>`, r) }) {
		return false
	}
	if _, err := url.PathUnescape(s); err != nil { // url.Parse 不查查询串里写坏的转义，浏览器和界面那边不认
		return false
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	port, _ := strconv.Atoi(u.Port()) // 没写端口是 0；太长的数字得到最大的整数
	return port <= 65535
}
