// Package jvmscript 从批处理脚本、sh 脚本和 Java 参数文件中提取 JVM 参数。
// inst 包在导入服务端和接管已有服务器时使用这些解析函数。
// 本包只处理传入的文本，不读写文件、不执行脚本，也不负责参数准入判断。
package jvmscript

import (
	"bytes"
	"errors"
	"path"
	"strings"
	"unicode"
)

// MaxScriptLine 脚本里一个变量的值、展开以后的一行最长多少。`set A=%A%%A%` 一行翻一倍，二三十行就能把内存吃光；
// 超了整份按认不出办，什么都不带。正常脚本里启动 Java 的那一行也就几百个字。
const MaxScriptLine = 32 << 10

// MaxScriptExpand 一份脚本里各个变量的值、各行展开以后的长度加起来最多多少（A43）。只限单个变量和单行还不够：
// 一个将近 32 KB 的变量在一千行里各用一次（脚本才 29 KB）就是几十 MB，拆成参数还要再翻几倍；几千个这样的变量也一样。
// 比读脚本的上限（256 KB）大得多，没有变量的脚本碰不到它。超了同样整份按认不出办。
const MaxScriptExpand = 1 << 20

var (
	ErrScriptTooLong = errors.New("变量展开以后太长")
	ErrNoJavaLine    = errors.New("认不出启动 Java 的那一行")
)

// JavaOptions 从一个脚本里找启动 Java 的那一行，返回 java 和启动目标之间的那些参数（见 jvmOptions）。
// bat 为 true 时按 cmd 的写法读（^ 续行、set、%变量%），否则按 sh（\ 续行、赋值、$变量）。
// 有几行都在启动 Java 时，用第一行点名 launch 的，没有就用第一行：只留着第一行，碰到点名的就不再往下看。
// 没有这一行回 ErrNoJavaLine；展开超了上限（见 scriptExpander）回 ErrScriptTooLong。
func JavaOptions(src []byte, bat bool, launch string) ([]string, error) {
	e := scriptExpander{bat: bat, vars: map[string]string{}}
	var first []string
	for _, line := range scriptLines(src, bat) {
		if IsComment([]byte(line)) {
			continue
		}
		toks, err := e.line(line)
		if err != nil {
			return nil, err
		}
		if !isJavaCommand(toks) {
			continue
		}
		if launchesTarget(toks, launch) {
			return jvmOptions(toks[1:]), nil
		}
		if first == nil {
			first = toks
		}
	}
	if first == nil {
		return nil, ErrNoJavaLine
	}
	return jvmOptions(first[1:]), nil
}

// scriptExpander 一行一行展开脚本：记着赋值过的变量，和整份已经展开了多少。
type scriptExpander struct {
	bat   bool // 按 cmd 的写法（见 JavaOptions）
	vars  map[string]string
	spent int // 已经展开出来的长度，见 MaxScriptExpand
}

// line 展开一行：是赋值的记下变量，toks 为空；别的拆成参数（sh 去掉开头的 exec）。
// 一个变量的值、展开以后的这一行超过 MaxScriptLine，或者整份加起来超过 MaxScriptExpand，回 ErrScriptTooLong。
func (e *scriptExpander) line(line string) (toks []string, err error) {
	if e.bat {
		line = strings.TrimSpace(strings.TrimPrefix(line, "@"))
		if name, val, ok := batSet(line); ok {
			return nil, e.assign(strings.ToUpper(name), val)
		}
	} else {
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		if name, val, ok := shAssign(line); ok {
			return nil, e.assign(name, val)
		}
	}
	expanded, err := e.expand(line)
	if err != nil {
		return nil, err
	}
	toks = splitArgs(expanded, !e.bat)
	if !e.bat && len(toks) > 0 && toks[0] == "exec" {
		toks = toks[1:]
	}
	return toks, nil
}

func (e *scriptExpander) assign(name, val string) error {
	v, err := e.expand(val)
	if err == nil {
		e.vars[name] = v
	}
	return err
}

// expand 换掉 s 里的变量，展开出来的长度记进 spent。
func (e *scriptExpander) expand(s string) (string, error) {
	var out string
	var ok bool
	if e.bat {
		out, ok = expandBatVars(s, e.vars)
	} else {
		out, ok = expandShVars(s, e.vars)
	}
	e.spent += len(out)
	if !ok || e.spent > MaxScriptExpand {
		return "", ErrScriptTooLong
	}
	return out, nil
}

// IsComment 这一行（已去掉首尾空白）是不是脚本里的注释：bat 的 rem 和 ::，sh / ps1 的 #。
func IsComment(line []byte) bool {
	l := bytes.ToLower(line)
	l = bytes.TrimPrefix(l, []byte("@"))
	return bytes.HasPrefix(l, []byte("::")) || bytes.HasPrefix(l, []byte("#")) ||
		bytes.Equal(l, []byte("rem")) || bytes.HasPrefix(l, []byte("rem ")) || bytes.HasPrefix(l, []byte("rem\t"))
}

// scriptLines 按行拆开，接上续行（cmd 行末的 ^、sh 行末的 \，拿掉它和换行，下一行直接接上）。
func scriptLines(src []byte, bat bool) []string {
	cont := `\`
	if bat {
		cont = "^"
	}
	var out []string
	var cur strings.Builder
	for _, raw := range strings.Split(string(bytes.TrimPrefix(src, []byte("\xef\xbb\xbf"))), "\n") {
		raw = strings.TrimRight(raw, "\r")
		if strings.HasSuffix(raw, cont) {
			cur.WriteString(strings.TrimSuffix(raw, cont))
			continue
		}
		cur.WriteString(raw)
		out = append(out, strings.TrimSpace(cur.String()))
		cur.Reset()
	}
	if cur.Len() > 0 {
		out = append(out, strings.TrimSpace(cur.String()))
	}
	return out
}

// batSet 认 cmd 的 set NAME=value 和 set "NAME=value"（/a、/p 这类不认）。
func batSet(line string) (name, val string, ok bool) {
	if len(line) < 4 || !strings.EqualFold(line[:4], "set ") {
		return "", "", false
	}
	rest := strings.TrimSpace(line[4:])
	if q, ok := strings.CutPrefix(rest, `"`); ok {
		rest = q
		if i := strings.LastIndex(rest, `"`); i >= 0 {
			rest = rest[:i]
		}
	}
	name, val, ok = strings.Cut(rest, "=")
	if !ok || name == "" || strings.HasPrefix(name, "/") || strings.ContainsAny(name, " \t") {
		return "", "", false
	}
	return name, val, true
}

// shAssign 认 sh 的 NAME=value（值可以带引号）。
func shAssign(line string) (name, val string, ok bool) {
	name, val, ok = strings.Cut(line, "=")
	if !ok || name == "" || strings.IndexFunc(name, func(r rune) bool { return !(r == '_' || r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r))) }) >= 0 ||
		unicode.IsDigit(rune(name[0])) {
		return "", "", false
	}
	if toks := splitArgs(val, true); len(toks) == 1 {
		return name, toks[0], true
	}
	return name, strings.TrimSpace(val), true
}

// expandBatVars 换掉 cmd 的变量：脚本里 set 过的换成值；%~dp0 这类（脚本所在的文件夹）、%*、%1 换成空；%% 是一个 %。
// 没 set 过的原样留着：它的值在别人的电脑上，看不到，带着它的参数就不带了（见 inst.filterScriptJVM）。
// 换出来超过 MaxScriptLine 时停下，ok 为 false。
func expandBatVars(s string, vars map[string]string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if b.Len() > MaxScriptLine {
			return "", false
		}
		if s[i] != '%' {
			b.WriteByte(s[i])
			continue
		}
		rest := s[i+1:]
		switch {
		case rest == "":
			b.WriteByte('%')
		case rest[0] == '%':
			b.WriteByte('%')
			i++
		case rest[0] == '*' || rest[0] >= '0' && rest[0] <= '9':
			i++
		case rest[0] == '~':
			j := 1
			for j < len(rest) && (rest[j] >= 'a' && rest[j] <= 'z' || rest[j] >= 'A' && rest[j] <= 'Z') {
				j++
			}
			if j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
				j++
			}
			i += j
		default:
			end := strings.IndexByte(rest, '%')
			if end <= 0 {
				b.WriteByte('%')
				continue
			}
			if v, ok := vars[strings.ToUpper(rest[:end])]; ok {
				b.WriteString(v)
			} else {
				b.WriteString(s[i : i+end+2])
			}
			i += end + 1
		}
	}
	return b.String(), b.Len() <= MaxScriptLine
}

// expandShVars 换掉 sh 的变量：赋值过的 $NAME、${NAME} 换成值；$@、$*、$1 换成空；别的原样留着（同 expandBatVars）。
func expandShVars(s string, vars map[string]string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if b.Len() > MaxScriptLine {
			return "", false
		}
		if s[i] != '$' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		rest := s[i+1:]
		name, used := "", 0
		switch {
		case rest[0] == '@' || rest[0] == '*' || rest[0] >= '0' && rest[0] <= '9':
			i++
			continue
		case rest[0] == '{':
			if end := strings.IndexByte(rest, '}'); end > 1 {
				name, used = rest[1:end], end+1
			}
		default:
			for used < len(rest) && (rest[used] == '_' || rest[used] < 128 && (unicode.IsLetter(rune(rest[used])) || unicode.IsDigit(rune(rest[used])))) {
				used++
			}
			name = rest[:used]
		}
		if v, ok := vars[name]; ok && name != "" {
			b.WriteString(v)
			i += used
			continue
		}
		b.WriteByte('$')
	}
	return b.String(), b.Len() <= MaxScriptLine
}

// splitArgs 按空白拆成参数，双引号里的空白不拆、引号去掉；sh 另认单引号和引号外面的反斜杠转义。
func splitArgs(s string, sh bool) []string {
	var out []string
	var cur strings.Builder
	in, quote := false, rune(0)
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else if sh && quote == '"' && r == '\\' && i+1 < len(rs) && (rs[i+1] == '"' || rs[i+1] == '\\' || rs[i+1] == '$') {
				i++
				cur.WriteRune(rs[i])
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || sh && r == '\'':
			quote, in = r, true
		case sh && r == '\\' && i+1 < len(rs):
			i++
			cur.WriteRune(rs[i])
			in = true
		case r == ' ' || r == '\t':
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}

// isJavaCommand 这一行是不是在启动 Java：第一个参数去掉路径和 .exe 是 java 或 javaw，后面还有东西。
func isJavaCommand(toks []string) bool {
	if len(toks) < 2 {
		return false
	}
	exe := strings.ToLower(path.Base(strings.ReplaceAll(toks[0], `\`, "/")))
	exe = strings.TrimSuffix(exe, ".exe")
	return exe == "java" || exe == "javaw"
}

// launchesTarget 这一行启动的是不是 launch：-jar 后面的文件名、或者 @…/win_args.txt（unix_args.txt）的文件夹对得上。
func launchesTarget(toks []string, launch string) bool {
	norm := func(s string) string {
		return strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(s, `\`, "/"), "./"))
	}
	if jar, ok := strings.CutPrefix(launch, "jar:"); ok {
		for i := 1; i+1 < len(toks); i++ {
			if strings.EqualFold(toks[i], "-jar") && norm(toks[i+1]) == norm(jar) {
				return true
			}
		}
		return false
	}
	args, ok := strings.CutPrefix(launch, "args:")
	if !ok {
		return false
	}
	want := path.Dir(norm(args))
	for _, tok := range toks[1:] {
		if f, ok := strings.CutPrefix(tok, "@"); ok && path.Dir(norm(f)) == want {
			return true
		}
	}
	return false
}
