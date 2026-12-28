package main

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

type lexer struct {
	path, src string
	out       []literal
	err       error
}

func (l *lexer) fail(i int, what string) {
	if l.err == nil {
		l.err = fmt.Errorf("第 %d 行未结束的%s", 1+strings.Count(l.src[:i], "\n"), what)
	}
}

func (l *lexer) add(i int, kind, v string) *literal {
	if !hasHan(v) && !(kind == "JS regexp" && hasHan(decoded(v))) {
		return nil
	}
	l.out = append(l.out, literal{path: l.path, line: 1 + strings.Count(l.src[:i], "\n"), offset: i, kind: kind, value: v})
	return &l.out[len(l.out)-1]
}

func (l *lexer) skip(i int, end string) int {
	j := strings.Index(l.src[i:], end)
	if j < 0 {
		if end != "\n" {
			l.fail(i, "注释")
		}
		return len(l.src)
	}
	return i + j + len(end)
}

func (l *lexer) quoted(i int) int {
	s := l.src
	for j := i + 1; j < len(s); j++ {
		if s[j] == s[i] {
			return j + 1
		}
		if s[j] == '\\' {
			j++
		}
	}
	l.fail(i, "字符串")
	return len(s)
}

// 转义只解码一次。模板整串和正则另存源码，以免改变语义。
func decoded(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	for len(s) > 0 {
		if s[0] != '\\' || len(s) < 2 {
			b.WriteByte(s[0])
			s = s[1:]
			continue
		}
		if strings.HasPrefix(s, `\u{`) {
			if i := strings.IndexByte(s, '}'); i > 3 {
				if r, err := strconv.ParseUint(s[3:i], 16, 32); err == nil && utf8.ValidRune(rune(r)) {
					b.WriteRune(rune(r))
					s = s[i+1:]
					continue
				}
			}
		}
		if s[1] == '\n' {
			s = s[2:]
			continue
		}
		r, _, tail, err := strconv.UnquoteChar(s, s[1])
		if err == nil {
			b.WriteRune(r)
			s = tail
		} else {
			b.WriteByte(s[1])
			s = s[2:]
		}
	}
	return b.String()
}

func (l *lexer) simple(start, end int, kind string) {
	s := l.src
	for i := start; i < end; {
		switch {
		case strings.HasPrefix(s[i:], "/*"):
			i = l.skip(i+2, "*/")
		case kind != "CSS" && strings.HasPrefix(s[i:], "//"):
			i = l.skip(i+2, "\n")
		case s[i] == '"' || s[i] == '\'':
			j := l.quoted(i)
			if l.err != nil {
				return
			}
			if t := l.add(i, kind, decoded(s[i+1:j-1])); t != nil {
				t.before = strings.TrimSpace(s[strings.LastIndexAny(s[:i], ";\n")+1 : i])
				if kind != "CSS" {
					t.params = parameters(t.value)
				}
			}
			i = j
		default:
			i++
		}
	}
}

var markup = regexp.MustCompile(`(?is)<!--.*?-->|<script\b[^>]*>.*?</script\s*>|<style\b[^>]*>.*?</style\s*>|<(?:"[^"]*"|'[^']*'|[^'">])*>|[^<]+`)
var attr = regexp.MustCompile(`([^\s=<>]+)\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)

func (l *lexer) html() {
	for _, span := range markup.FindAllStringIndex(l.src, -1) {
		i := span[0]
		s := l.src[i:span[1]]
		if strings.HasPrefix(s, "<!--") {
			continue
		}
		if s[0] != '<' {
			l.add(i, "HTML text", html.UnescapeString(s))
			continue
		}
		low := strings.ToLower(s)
		if strings.HasPrefix(low, "<script") || strings.HasPrefix(low, "<style") {
			j := strings.IndexByte(s, '>') + 1
			end := i + strings.LastIndex(s, "</")
			if end < i+j {
				l.fail(i, "内联元素")
				return
			}
			if strings.HasPrefix(low, "<script") {
				src := l.src
				l.src = src[:end]
				l.code(i+j, false)
				l.src = src
			} else {
				l.simple(i+j, end, "CSS")
			}
			s = s[:j]
		}
		for _, a := range attr.FindAllStringSubmatchIndex(s, -1) {
			if t := l.add(i+a[4], "HTML attribute", html.UnescapeString(strings.Trim(s[a[4]:a[5]], "'"+`"`))); t != nil {
				t.field = s[a[2]:a[3]]
			}
		}
	}
}

func word(c byte) bool {
	return c == '_' || c == '$' || c > 127 || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func regexpAllowed(prev string) bool {
	switch prev {
	case "", "(", "[", "{", ",", "=", "=>", ":", ";", "!", "~", "?", "|", "&", "+", "-", "*", "/", "%", "^", "==", "===", "!=", "!==", "<", ">", "return", "case", "yield", "await", "typeof", "void", "throw", "in", "of", "delete", "else", "do":
		return true
	}
	return false
}

func (l *lexer) regex(i int) int {
	s := l.src
	set := false
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case '\n', '\r':
			return i
		case '\\':
			j++
		case '[':
			set = true
		case ']':
			set = false
		case '/':
			if !set {
				j++
				for j < len(s) && word(s[j]) {
					j++
				}
				return j
			}
		}
	}
	return i
}

type jsToken struct {
	v          string
	start, end int
}

func (l *lexer) template(i int) int {
	s := l.src
	var pieces []jsToken
	var args []string
	start := i + 1
	for j := start; j < len(s); {
		switch {
		case s[j] == '\\':
			j += 2
		case s[j] == '`':
			pieces = append(pieces, jsToken{s[start:j], start, j})
			for _, p := range pieces {
				if t := l.add(p.start, "JS template", decoded(p.v)); t != nil {
					t.params = strings.Join(args, ", ")
					t.whole = s[i : j+1]
				}
			}
			return j + 1
		case strings.HasPrefix(s[j:], "${"):
			pieces = append(pieces, jsToken{s[start:j], start, j})
			k := l.code(j+2, true)
			if k >= len(s) {
				l.fail(i, "插值")
				return len(s)
			}
			args = append(args, s[j:k+1])
			j = k + 1
			start = j
		default:
			j++
		}
	}
	l.fail(i, "模板")
	return len(s)
}

func (l *lexer) code(start int, interpolation bool) int {
	s := l.src
	var tokens []jsToken
	var control []bool
	afterControl := false
	depth := 0
	i := start
	for i < len(s) && l.err == nil {
		if strings.ContainsRune(" \t\n\r\f", rune(s[i])) {
			i++
			continue
		}
		if strings.HasPrefix(s[i:], "//") {
			i = l.skip(i+2, "\n")
			continue
		}
		if strings.HasPrefix(s[i:], "/*") {
			i = l.skip(i+2, "*/")
			continue
		}
		prev := ""
		if len(tokens) > 0 {
			prev = tokens[len(tokens)-1].v
		}
		j := i + 1
		canStartRegex := afterControl || regexpAllowed(prev)
		afterControl = false
		switch {
		case s[i] == '(':
			control = append(control, one(prev, "if", "for", "while", "with", "switch", "catch"))
		case s[i] == ')' && len(control) > 0:
			afterControl = control[len(control)-1]
			control = control[:len(control)-1]
		case s[i] == '}' && interpolation && depth == 0:
			goto done
		case s[i] == '}':
			depth--
		case s[i] == '{':
			depth++
		case s[i] == '`':
			j = l.template(i)
		case s[i] == '"' || s[i] == '\'':
			j = l.quoted(i)
		case s[i] == '/' && canStartRegex:
			if n := l.regex(i); n > i {
				j = n
			}
		case word(s[i]):
			for j < len(s) && word(s[j]) {
				j++
			}
		default:
			for _, op := range []string{"===", "!==", "!=", "==", "=>", "++", "--"} {
				if strings.HasPrefix(s[i:], op) {
					j = i + len(op)
					break
				}
			}
		}
		tokens = append(tokens, jsToken{s[i:j], i, j})
		i = j
	}
done:
	if l.err == nil {
		l.jsContext(tokens)
	}
	return i
}

func (l *lexer) jsContext(tokens []jsToken) {
	var calls []string
	get := func(i int) string {
		if i < 0 || i >= len(tokens) {
			return ""
		}
		return tokens[i].v
	}
	for i, t := range tokens {
		v := t.v
		switch v {
		case "(":
			calls = append(calls, get(i-1))
		case ")":
			if len(calls) > 0 {
				calls = calls[:len(calls)-1]
			}
		}
		if len(v) < 2 {
			continue
		}
		var items []int
		switch v[0] {
		case '"', '\'':
			if l.add(t.start, "JS string", decoded(v[1:len(v)-1])) != nil {
				items = append(items, len(l.out)-1)
			}
		case '/':
			if l.add(t.start, "JS regexp", v) != nil {
				items = append(items, len(l.out)-1)
			}
		case '`':
			for k := range l.out {
				p := &l.out[k]
				if p.offset > t.start && p.offset < t.end && p.whole == v {
					items = append(items, k)
				}
			}
		}
		for _, k := range items {
			p := &l.out[k]
			p.before = get(i - 1)
			p.after = get(i + 1)
			if p.before == ":" {
				p.field = strings.Trim(get(i-2), "'"+`"`)
			}
			if p.before == "=" {
				p.variable = get(i - 2)
			}
			for a := len(calls) - 1; a >= 0; a-- {
				p.calls = append(p.calls, calls[a])
			}
			if get(i-1) == "(" {
				p.function = get(i - 2)
			}
			if p.after == ":" && (p.before == "{" || p.before == ",") {
				p.field = "map key"
			}
		}
	}
}
