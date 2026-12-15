package mcdr

import "strings"

// 只认 MCDR 配置里要用的那一小段 YAML：顶层标量（含块标量 | / >）、顶层列表（块式或单行方括号）。
// 有意不支持锚点、带引号的键名（如 "start_command":）和跨行行内列表（[\n...\n]）：
// 漏判比误判安全，认不全就当没认出，避免把别的 config.yml 说成 MCDR。

const (
	ykMissing byte = iota
	ykScalar
	ykList
	ykOther
)

type yval struct {
	kind   byte
	scalar string
	list   []string
}

func parseTop(src string) map[string]yval {
	src = strings.TrimPrefix(src, "\uFEFF")
	lines := strings.Split(src, "\n")
	out := map[string]yval{}
	for i := 0; i < len(lines); {
		indent, content := splitIndent(lines[i])
		if content == "" || strings.HasPrefix(content, "#") || content == "---" || content == "..." {
			i++
			continue
		}
		if indent != 0 {
			i++
			continue
		}
		key, rest, ok := splitKey(content)
		if !ok {
			i++
			continue
		}
		i++
		if style, isBlock := parseBlockHeader(rest); isBlock {
			var blockLines []string
			for i < len(lines) {
				kin, kc := splitIndent(lines[i])
				if kc == "" {
					i++
					continue
				}
				if kin <= indent {
					break
				}
				blockLines = append(blockLines, kc)
				i++
			}
			sep := "\n"
			if style == '>' {
				sep = " "
			}
			out[key] = yval{kind: ykScalar, scalar: strings.Join(blockLines, sep)}
			continue
		}
		var kids []string
		for i < len(lines) {
			kin, kc := splitIndent(lines[i])
			if kc == "" || strings.HasPrefix(kc, "#") {
				i++
				continue
			}
			// 列表项可以和键同一列（plugin_directories:\n- plugins）。别的顶层行才是下一个键。
			if kin == 0 {
				if _, item := listItem(kc); !item {
					break
				}
			}
			kids = append(kids, kc)
			i++
		}
		out[key] = classify(rest, kids)
	}
	return out
}

func splitIndent(line string) (int, string) {
	i := 0
	n := 0
	for i < len(line) {
		switch line[i] {
		case ' ':
			n++
			i++
		case '\t':
			n += 2
			i++
		default:
			return n, strings.TrimRight(line[i:], "\r \t")
		}
	}
	return n, ""
}

func splitKey(content string) (key, rest string, ok bool) {
	for i := 0; i < len(content); i++ {
		c := content[i]
		if c == ':' {
			if i == 0 {
				return "", "", false
			}
			return content[:i], strings.TrimSpace(content[i+1:]), true
		}
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9' && i > 0) || c == '_') {
			return "", "", false
		}
	}
	return "", "", false
}

// parseBlockHeader 识别合法的 YAML 块标量头：| 或 >，可带可选的裁剪符（- / +）
// 与 1–9 缩进指示（两者顺序不限），行尾可有空白分隔的 # 注释。
func parseBlockHeader(rest string) (byte, bool) {
	hdr := stripComment(rest)
	if len(hdr) == 0 || (hdr[0] != '|' && hdr[0] != '>') {
		return 0, false
	}
	seenChomp, seenIndent := false, false
	for i := 1; i < len(hdr); i++ {
		c := hdr[i]
		switch {
		case (c == '-' || c == '+') && !seenChomp:
			seenChomp = true
		case c >= '1' && c <= '9' && !seenIndent:
			seenIndent = true
		default:
			return 0, false
		}
	}
	return hdr[0], true
}

func classify(rest string, kids []string) yval {
	rest = stripComment(rest)
	if strings.HasPrefix(rest, "|") || strings.HasPrefix(rest, ">") {
		return yval{kind: ykOther}
	}
	if strings.HasPrefix(rest, "[") {
		items, ok := parseFlow(rest)
		if !ok {
			return yval{kind: ykOther}
		}
		return yval{kind: ykList, list: items}
	}
	if rest != "" {
		s, _ := unquoteScalar(rest)
		return yval{kind: ykScalar, scalar: s}
	}
	var items []string
	sawList := false
	sawOther := false
	for _, k := range kids {
		item, isItem := listItem(k)
		if !isItem {
			sawOther = true
			continue
		}
		sawList = true
		item = stripComment(item)
		if item == "" || isNestedKey(item) {
			continue
		}
		s, _ := unquoteScalar(item)
		if s != "" {
			items = append(items, s)
		}
	}
	switch {
	case sawList:
		return yval{kind: ykList, list: items}
	case sawOther:
		return yval{kind: ykOther}
	default:
		return yval{kind: ykScalar, scalar: ""}
	}
}

// isNestedKey 列表项本身又是「键: 值」（比如 rcon 下面那种），不是一条路径或一条命令。
func isNestedKey(s string) bool {
	if strings.HasPrefix(s, "'") || strings.HasPrefix(s, "\"") {
		return false
	}
	_, _, ok := splitKey(s)
	return ok && strings.Contains(s, ": ")
}

func listItem(content string) (string, bool) {
	if !strings.HasPrefix(content, "-") {
		return "", false
	}
	rest := content[1:]
	if rest == "" {
		return "", true
	}
	if rest[0] != ' ' && rest[0] != '\t' {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

func parseFlow(s string) ([]string, bool) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "[") {
		return nil, false
	}
	var b strings.Builder
	var items []string
	inS, inD, esc := false, false, false
	closed := false
	var rest string
	for i := 0; i < len(s); i++ {
		c := s[i]
		if i == 0 {
			continue
		}
		if inD && esc {
			b.WriteByte(c)
			esc = false
			continue
		}
		if inD && c == '\\' {
			esc = true
			b.WriteByte(c)
			continue
		}
		if c == '\'' && !inD {
			inS = !inS
			b.WriteByte(c)
			continue
		}
		if c == '"' && !inS {
			inD = !inD
			b.WriteByte(c)
			continue
		}
		if !inS && !inD && c == ',' {
			items = append(items, strings.TrimSpace(b.String()))
			b.Reset()
			continue
		}
		if !inS && !inD && c == ']' {
			items = append(items, strings.TrimSpace(b.String()))
			closed = true
			rest = s[i+1:]
			break
		}
		b.WriteByte(c)
	}
	if !closed || stripComment(rest) != "" {
		return nil, false
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		it = stripComment(it)
		if it == "" {
			continue
		}
		s, _ := unquoteScalar(it)
		if s != "" {
			out = append(out, s)
		}
	}
	return out, true
}

func stripComment(s string) string {
	inS, inD, esc := false, false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inD && esc {
			esc = false
			continue
		}
		if inD && c == '\\' {
			esc = true
			continue
		}
		if c == '\'' && !inD {
			inS = !inS
			continue
		}
		if c == '"' && !inS {
			inD = !inD
			continue
		}
		if c == '#' && !inS && !inD && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return strings.TrimSpace(s[:i])
		}
	}
	return strings.TrimSpace(s)
}

func unquoteScalar(s string) (string, bool) {
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'"), true
	}
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s, true
	}
	var b strings.Builder
	for i := 1; i < len(s)-1; i++ {
		if s[i] == '\\' && i+1 < len(s)-1 {
			switch s[i+1] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte(s[i+1])
			}
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String(), true
}
