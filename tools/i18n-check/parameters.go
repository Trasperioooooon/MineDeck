package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
)

const identifier = `[a-zA-Z_][a-zA-Z0-9_]*(?:\.[a-zA-Z_][a-zA-Z0-9_]*)*`

var (
	paramName   = regexp.MustCompile(`^` + identifier + `$`)
	placeholder = regexp.MustCompile(`\{(` + identifier + `)\}`)
	numbered    = regexp.MustCompile(`^arg[0-9]+$`)
)

func parameters(s string) ([]string, error) {
	s = strings.TrimSpace(s)
	if s == "无" {
		return nil, nil
	}
	seen, aliases := map[string]bool{}, map[string]bool{}
	for _, part := range strings.Split(strings.NewReplacer("，", ",", "、", ",").Replace(s), ",") {
		part = strings.TrimSpace(part)
		name := part
		if from, to, ok := strings.Cut(part, "="); ok {
			from, to = strings.TrimSpace(from), strings.TrimSpace(to)
			if !paramName.MatchString(from) || aliases[from] || !strings.HasPrefix(to, "{") || !strings.HasSuffix(to, "}") {
				return nil, fmt.Errorf("参数映射无效 %q", part)
			}
			aliases[from] = true
			name = to
		}
		if strings.HasPrefix(name, "{") && strings.HasSuffix(name, "}") {
			name = name[1 : len(name)-1]
		}
		if !paramName.MatchString(name) || numbered.MatchString(name) || seen[name] {
			return nil, fmt.Errorf("参数名无效或重复 %q", name)
		}
		seen[name] = true
	}
	return slices.Sorted(maps.Keys(seen)), nil
}

func checkPlaceholders(text string, want []string) error {
	seen := map[string]bool{}
	for _, m := range placeholder.FindAllStringSubmatch(text, -1) {
		seen[m[1]] = true
	}
	if strings.Contains(text, "${") || strings.ContainsAny(placeholder.ReplaceAllString(text, ""), "{}") {
		return fmt.Errorf("占位符花括号或名称无效")
	}
	got := slices.Sorted(maps.Keys(seen))
	if !slices.Equal(got, want) {
		return fmt.Errorf("参数为 %v，应为 %v", got, want)
	}
	return nil
}

// 逐个读取对象成员，避免重复分支在反序列化时被最后一个值覆盖。
func pluralForms(s string) (map[string]string, error) {
	d := json.NewDecoder(strings.NewReader(s))
	if first, err := d.Token(); err != nil || first != json.Delim('{') {
		return nil, fmt.Errorf("复数应写为 JSON 对象")
	}
	forms := map[string]string{}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok {
			return nil, fmt.Errorf("无效的复数分支名")
		}
		if _, exists := forms[name]; exists {
			return nil, fmt.Errorf("重复分支 %s", name)
		}
		var value string
		if err := d.Decode(&value); err != nil || strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("分支 %s 需要非空字符串", name)
		}
		forms[name] = value
	}
	if end, err := d.Token(); err != nil || end != json.Delim('}') {
		return nil, fmt.Errorf("复数对象未闭合")
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fmt.Errorf("复数对象后有多余内容")
	}
	return forms, nil
}

// 仅靠类型或 arg1 这样的名称分不出数量、端口和版本。列出首期清单中
// 需要按数量取词的语义键，避免同时漏写五列分支时也通过。
func quantity(key string, params []string) bool {
	switch key {
	case "nav.pendingExternal", "nav.pendingSession", "toast.queued", "login.retryAfter",
		"home.running", "home.online", "home.servers", "home.notices.tally", "home.notices.summary",
		"home.notices.active", "home.notices.attention", "home.notices.endedCount", "home.notices.alerts",
		"card.seconds", "card.online", "server.minutes", "server.totalZero", "server.totalUnderHour", "server.totalHours",
		"server.minutesAgo", "server.hoursAgo", "server.daysAgo", "server.weeksAgo", "server.monthsAgo", "server.yearsAgo",
		"network.nodes.available", "progress.state.idleSeconds", "progress.state.idleLong", "progress.state.idleMinutes",
		"progress.state.retrying", "progress.state.warnings", "progress.log.omitted",
		"install.extra.offline", "install.extra.online", "install.extra.uuidWarning",
		"download.incomplete", "download.small", "runtime.tar.entries", "runtime.tar.tooMany",
		"detail.seconds", "detail.bootSeconds", "detail.moreNotices", "console.issues":
		return true
	}
	for _, p := range params {
		if p == "count" || strings.HasSuffix(p, "Count") {
			return true
		}
	}
	return false
}

func categories(lang string) []string {
	switch lang {
	case "en", "de":
		return []string{"one", "other"}
	case "fr":
		return []string{"many", "one", "other"}
	default:
		return []string{"other"}
	}
}

func checkRow(row []string) []string {
	var problems []string
	if strings.TrimSpace(row[colSource]) == "" {
		problems = append(problems, "缺少原文")
	}
	if strings.TrimSpace(row[colUsage]) == "" {
		problems = append(problems, "缺少用途")
	}
	if row[colStatus] != draftStatus {
		problems = append(problems, "状态应为「"+draftStatus+"」")
	}
	params, err := parameters(row[colParams])
	if err != nil {
		return append(problems, err.Error())
	}
	plural := quantity(row[colKey], params)
	for _, cell := range row[colLangs:colUsage] {
		s := strings.TrimSpace(cell)
		if strings.HasPrefix(s, "{") && strings.HasPrefix(strings.TrimSpace(s[1:]), "\"") {
			plural = true
		}
	}
	if plural && len(params) == 0 {
		problems = append(problems, "数量消息缺少参数")
	}
	for i, lang := range languages {
		s := row[colLangs+i]
		if strings.TrimSpace(s) == "" {
			problems = append(problems, lang+" 空文案")
			continue
		}
		forms := map[string]string{"": s}
		if plural {
			forms, err = pluralForms(s)
			if err != nil {
				problems = append(problems, lang+" "+err.Error())
				continue
			}
			want := categories(lang)
			if got := slices.Sorted(maps.Keys(forms)); !slices.Equal(got, want) {
				problems = append(problems, fmt.Sprintf("%s 复数分支为 %v，应为 %v", lang, got, want))
			}
		}
		for _, branch := range slices.Sorted(maps.Keys(forms)) {
			label := lang
			if branch != "" {
				label += "." + branch
			}
			value := forms[branch]
			if err := checkPlaceholders(value, params); err != nil {
				problems = append(problems, label+" "+err.Error())
			}
			if err := checkLanguage(row[colKey], lang, value); err != nil {
				problems = append(problems, label+" "+err.Error())
			}
		}
	}
	return problems
}
