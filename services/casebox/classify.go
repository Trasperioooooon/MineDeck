package main

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// category 大类的编号和名字。规则（internal/diag 的规则编号）归到大类：人按大类翻，机器按特征对。
type category struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	rules []string // 归到这一类的规则
}

var categories = []category{
	{"deps", "缺少前置", []string{"missing-deps"}},
	{"conflict", "模组冲突", []string{"incompatible-mods", "mixin", "duplicate-mods"}},
	{"wrong-mod", "装错模组", []string{"client-only", "wrong-loader", "client-mismatch"}},
	{"java", "Java 和启动参数", []string{"java-broken", "java-version", "jvm-option"}},
	{"memory", "内存", []string{"out-of-memory"}},
	{"hang", "卡死", []string{"watchdog"}},
	{"config", "配置文件", []string{"broken-config"}},
	{"core", "服务端核心", []string{"core-broken"}},
	{"crash", "未识别的崩溃", []string{"crash"}},
	{"app", "MineDeck 自身", nil},
	{"other", "其他", nil}, // 新版本加的规则，这里还不认识
}

func categoryOf(kind, print string) string {
	if kind == "app" {
		return "app"
	}
	rule := print // 「missing-deps:create」「crash in com.a.B」「mixin」
	if i := strings.IndexAny(print, ": "); i >= 0 {
		rule = print[:i]
	}
	for _, c := range categories {
		if slices.Contains(c.rules, rule) {
			return c.ID
		}
	}
	return "other"
}

func categoryName(id string) string {
	for _, c := range categories {
		if c.ID == id {
			return c.Name
		}
	}
	return ""
}

// modRef 报告里提到的一个模组。
type modRef struct{ ID, Version, Role string }

// parsed 从报告全文里取出来的各项。用户去掉了的段，对应的项是空的。
type parsed struct {
	Kind, Print, Title      string
	Core, Build, MC, App    string
	Java                    int
	Cause, Fix, Change, Log string
	Mods                    []modRef
}

var (
	coreRe   = regexp.MustCompile(`^([^（\s]+)(?: ([^（\s]+))?(?:（Minecraft ([^）]+)）)?$`)
	ruleRe   = regexp.MustCompile(`^规则：\S+（(.+)）$`)
	changeRe = regexp.MustCompile(`^(\S+) 从 (\S+) 换成 (\S+)$`)
	notMods  = regexp.MustCompile(` |(?:Error|Exception)$`) // 「mixin:异常 in 类名」后面不是模组
	unescape = regexp.MustCompile("\\\\([\\\\`*_{}\\[\\]<>#|~!])")
)

// parse 照 internal/cases 的 compose 反着拆。拆不出来的项留空，不报错：原文总归留着。
func parse(text string) parsed {
	p := parsed{Kind: "fault"}
	sec := sections(text)
	p.Cause, p.Fix, p.Change, p.Log = sec["原因"], sec["解决办法"], sec["改动内容"], sec["关键日志"]
	problem := sec["故障"]
	if q, ok := sec["问题"]; ok {
		p.Kind, problem = "app", q
	}
	var prints []string // 修好一个又露出下一个时不止一种，以最后一种为准：日志、原因和解决办法说的都是它
	for _, l := range strings.Split(problem, "\n") {
		if v, ok := strings.CutPrefix(l, "特征："); ok {
			prints = append(prints, v)
			p.Print, p.Title = v, ""
		} else if m := ruleRe.FindStringSubmatch(l); m != nil && p.Title == "" {
			p.Title = m[1]
		}
	}
	if p.Kind == "app" { // 反馈没有原因和解决办法，借这几格放，搜得到
		p.Cause, p.Fix, p.Change = sec["复现步骤"], sec["预期结果"], problem
	}
	if p.Kind == "app" && p.Title == "" {
		p.Title, _, _ = strings.Cut(problem, "\n")
	}
	for _, l := range strings.Split(sec["环境"], "\n") {
		k, v, _ := strings.Cut(l, "：")
		switch k {
		case "核心":
			if m := coreRe.FindStringSubmatch(v); m != nil {
				p.Core, p.Build, p.MC = m[1], m[2], m[3]
			}
		case "Java":
			p.Java, _ = strconv.Atoi(v)
		case "MineDeck":
			p.App = v
		}
	}
	add := func(role, id, ver string) {
		id = strings.ToLower(strings.TrimSpace(id))
		if id != "" && !slices.ContainsFunc(p.Mods, func(m modRef) bool { return m.ID == id && m.Role == role }) && len(p.Mods) < 2000 {
			p.Mods = append(p.Mods, modRef{id, ver, role})
		}
	}
	for _, print := range slices.Backward(prints) {
		rule, ids, _ := strings.Cut(print, ":")
		if rule == "crash" || rule == "watchdog" || notMods.MatchString(ids) {
			continue
		}
		for _, id := range strings.Split(ids, ",") {
			add("involved", id, "")
		}
	}
	for _, l := range strings.Split(p.Change, "\n") {
		if m := changeRe.FindStringSubmatch(l); m != nil && m[1] != "核心" && m[1] != "Java" {
			add("changed", m[1], m[3])
			continue
		}
		for pre, role := range map[string]string{"新增 ": "added", "移除 ": "removed", "启用 ": "added", "禁用 ": "removed"} {
			if v, ok := strings.CutPrefix(l, pre); ok && !strings.HasPrefix(v, "JVM ") {
				v, _, _ = strings.Cut(v, "（")
				id, ver, _ := strings.Cut(v, " ")
				add(role, id, ver)
			}
		}
	}
	for _, l := range strings.Split(sec["模组清单"], "\n") {
		if l = strings.TrimSuffix(strings.TrimSpace(l), "（已禁用）"); l != "" && l != "……" {
			id, ver, _ := strings.Cut(l, " ")
			add("installed", id, ver)
		}
	}
	p.Print, p.Title = clip(p.Print, 300), clip(p.Title, 120) // 正常的都很短；别让一份瞎写的把列表撑坏
	return p
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// sections 拆成一段一段：「### 名字」开头，内容要么整个在代码块里，要么是转义过的文字。
// 逐行走、认代码块的头尾，日志里正好有「### 」开头的行也不会拆错。
func sections(text string) map[string]string {
	out := map[string]string{}
	name, fence := "", ""
	var buf []string
	flush := func() {
		if _, dup := out[name]; name != "" && !dup {
			out[name] = strings.TrimSpace(strings.Join(buf, "\n"))
		}
		buf = nil
	}
	for _, l := range strings.Split(text, "\n") {
		switch {
		case fence != "":
			if l == fence {
				fence = ""
			} else {
				buf = append(buf, l)
			}
		case strings.HasPrefix(l, "### "):
			flush()
			name = strings.TrimSpace(l[4:])
		case strings.HasPrefix(l, "```"):
			fence = strings.TrimRight(l, "text")
		case l != mark:
			buf = append(buf, strings.ReplaceAll(unescape.ReplaceAllString(strings.TrimSpace(l), "$1"), "\u200b", ""))
		}
	}
	flush()
	return out
}

// about 有关的模组（不含清单里只是装着的），给搜索用。
func (p parsed) about() string {
	var out []string
	for _, m := range p.Mods {
		if m.Role != "installed" && !slices.Contains(out, m.ID) {
			out = append(out, m.ID)
		}
	}
	return strings.Join(out, " ")
}

// mcKey 版本号换成能比大小的数：1.20.1 → 1020001，26.1 → 26001000。快照这类认不出的是 0。
func mcKey(v string) int {
	v, _, _ = strings.Cut(v, "-")
	parts := strings.Split(v, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return 0
	}
	n := 0
	for i := range 3 {
		x := 0
		if i < len(parts) {
			var err error
			if x, err = strconv.Atoi(parts[i]); err != nil || x < 0 || x > 999 {
				return 0
			}
		}
		n = n*1000 + x
	}
	return n
}
