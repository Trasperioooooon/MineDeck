package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/scanner"

	"minedeck/tools/i18n-pack/pack"
)

// 只解析约定的字面量调用。第三个参数必须直接写出对象的字段，便于比较参数集合。
var callStart = regexp.MustCompile(`\btr(?:Nodes)?\s*\(`)

// 换了名字、可选调用或经 call、apply 取词时，下面读不到这次调用，漏接会没有提示。
var hiddenCall = regexp.MustCompile(`\b(?:tr|trNodes|msgText)(?:\s+as\s+\w|\s*\?\.\s*\(|\s*\.\s*(?:call|apply|bind)\s*\()`)
var sourceArg = regexp.MustCompile(`\$\{[^{}]*\}|\{[\w.]+\}|%[-+#0-9.]*[wsdfvqt]`)

func normalized(s string) string {
	s = strings.TrimSuffix(strings.TrimPrefix(s, "`"), "`")
	s = strings.ReplaceAll(s, `\n`, "\n")
	return sourceArg.ReplaceAllString(s, "{}")
}

func literal(s *scanner.Scanner) (string, error) {
	switch s.Scan() {
	case scanner.String:
		return strconv.Unquote(s.TokenText())
	case scanner.Char:
		v := s.TokenText()
		if len(v) >= 2 {
			return strconv.Unquote(`"` + strings.ReplaceAll(strings.ReplaceAll(v[1:len(v)-1], `\'`, "'"), `"`, `\"`) + `"`)
		}
	}
	return "", fmt.Errorf("需要普通字符串字面量")
}

func argumentNames(s *scanner.Scanner) ([]string, error) {
	var names []string
	tok := s.Scan()
	if tok == ')' {
		return names, nil
	}
	if tok != ',' || s.Scan() != '{' {
		return nil, fmt.Errorf("参数须写成对象字面量")
	}
	for {
		tok = s.Scan()
		if tok == '}' {
			break
		}
		if tok != scanner.Ident {
			return nil, fmt.Errorf("无效参数名 %s", s.TokenText())
		}
		names = append(names, s.TokenText())
		tok = s.Scan()
		if tok == ':' {
			depth := 0
			for {
				tok = s.Scan()
				if tok == scanner.EOF {
					return nil, fmt.Errorf("参数对象未闭合")
				}
				if depth == 0 && (tok == ',' || tok == '}') {
					break
				}
				switch tok {
				case '(', '[', '{':
					depth++
				case ')', ']', '}':
					depth--
				}
			}
		}
		if tok == '}' {
			break
		}
		if tok != ',' {
			return nil, fmt.Errorf("无效的参数对象")
		}
	}
	if s.Scan() != ')' {
		return nil, fmt.Errorf("参数对象后应结束调用")
	}
	slices.Sort(names)
	return names, nil
}

func checkCall(src string, rows map[string][]string) (string, error) {
	var s scanner.Scanner
	s.Init(strings.NewReader(src))
	// scanner.Char 也能定位 JS 单引号字符串的边界。字面量的内容另行解码。
	s.Error = func(*scanner.Scanner, string) {}
	id, err := literal(&s)
	if err != nil || s.Scan() != ',' {
		return "", fmt.Errorf("编号须为字符串字面量")
	}
	row := rows[id]
	if row == nil {
		return id, fmt.Errorf("译文表中没有该键")
	}
	text, err := literal(&s)
	if err != nil {
		return id, err
	}
	if text != row[colSource] {
		return id, fmt.Errorf("原文与代码不同 %q / %q", row[colSource], text)
	}
	want, err := parameters(row[colParams])
	if err != nil {
		return id, err
	}
	if err := checkPlaceholders(text, want); err != nil {
		return id, err
	}
	got, err := argumentNames(&s)
	if err != nil {
		return id, err
	}
	if !slices.Equal(got, want) {
		return id, fmt.Errorf("调用参数为 %v，应为 %v", got, want)
	}
	return id, nil
}

func checkJS(root string) ([]string, []string) {
	rows := map[string][]string{}
	files, _ := filepath.Glob(filepath.Join(root, tableDir, "*.csv"))
	for _, file := range files {
		if err := readCSV(file, func(r []string, line int) error {
			if line > 1 {
				rows[r[0]] = r
			}
			return nil
		}); err != nil {
			return nil, []string{err.Error()}
		}
	}
	var report, issues []string
	used := map[string]bool{}
	dir := filepath.Join(root, "internal/web/ui/js")
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "locales" {
			return filepath.SkipDir
		}
		if filepath.Ext(path) != ".js" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		src := string(data)
		for _, at := range hiddenCall.FindAllStringIndex(src, -1) {
			issues = append(issues, fmt.Sprintf("%s:%d 取词函数须按原名直接调用 %q", path, 1+strings.Count(src[:at[0]], "\n"), src[at[0]:at[1]]))
		}
		for _, at := range callStart.FindAllStringIndex(src, -1) {
			start := strings.LastIndexByte(src[:at[0]], '\n') + 1
			before := strings.TrimSpace(src[start:at[0]])
			if strings.HasPrefix(before, "//") || strings.HasSuffix(before, "function") {
				continue
			}
			// 取词接口内部转交参数，不是界面消息。
			if (d.Name() == "dom.js" || d.Name() == "i18n.js") && strings.HasPrefix(src[at[1]:], "id, source, args)") {
				continue
			}
			id, problem := checkCall(src[at[1]:], rows)
			if problem != nil {
				issues = append(issues, fmt.Sprintf("%s:%d %s %v", path, 1+strings.Count(src[:at[0]], "\n"), id, problem))
			} else {
				used[id] = true
			}
		}
		return nil
	})
	if err != nil {
		issues = append(issues, err.Error())
	}
	err = readCSV(filepath.Join(root, inventoryPath), func(r []string, line int) error {
		if row := rows[r[0]]; row != nil && normalized(r[1]) != normalized(row[1]) {
			report = append(report, fmt.Sprintf("%s 原文差异 %q → %q", r[0], r[1], row[1]))
		}
		return nil
	})
	if err != nil {
		issues = append(issues, err.Error())
	}
	total, first, err := pack.Verify(root)
	if err != nil {
		issues = append(issues, err.Error())
	}
	report = append(report, fmt.Sprintf("JS 取词 %d 条，表内未由 JS 取词 %d 条，词包共 %d B，首屏最大 %d B", len(used), len(rows)-len(used), total, first))
	return report, issues
}
