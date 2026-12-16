package inst

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"minedeck/internal/atomicfile"
)

// Props 保序解析/写回 server.properties，保留注释行。
// 值按 Java Properties 规范对非 ASCII 字符做 \uXXXX 转义（MOTD 中文兼容）。
type propLine struct {
	raw  string
	key  string
	val  string
	isKV bool
}

type Props struct {
	lines []propLine
}

type KV struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func LoadProps(path string) (*Props, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Props{}, nil
		}
		return nil, err
	}
	return ParseProps(b), nil
}

// ParseProps 解析一段 server.properties 文本（交接包读包里的端口这类「不落盘」的场景用）。
//
// 分行照服务端（java.util.Properties）的规矩：\n、\r\n、单独的 \r 都算换行；行尾没成对的反斜杠把下一行接上来，
// 接起来的几行算一条（注释行不续）。这样读到的值和服务端一样，改这一项时被接上来的行跟着整条换掉。原来按 \n 一行行切，
// 被接走的行在 MineDeck 这边是单独一行没有等号的字，改写时被改的那行行尾的反斜杠没了，它就露出来成了生效的一项，
// 比如 level-name:../../别处（2026-12-06 Carbon 复核 R4-1）。
func ParseProps(b []byte) *Props {
	p := &Props{}
	lines := splitNaturalLines(string(b))
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if jl := strings.TrimLeft(line, " \t\f"); jl != "" && jl[0] != '#' && jl[0] != '!' {
			for endsWithOddBackslashes(line) && i+1 < len(lines) {
				i++
				line = line[:len(line)-1] + strings.TrimLeft(lines[i], " \t\f")
			}
			if endsWithOddBackslashes(line) { // 接到了文件末尾：服务端把这个反斜杠丢掉
				line = line[:len(line)-1]
			}
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "!") {
			p.lines = append(p.lines, propLine{raw: line})
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			p.lines = append(p.lines, propLine{raw: line})
			continue
		}
		p.lines = append(p.lines, propLine{
			key: trimJavaKey(k), val: unescapeUnicode(strings.TrimSpace(v)), isKV: true,
		})
	}
	// 去掉末尾空行
	for len(p.lines) > 0 && !p.lines[len(p.lines)-1].isKV && strings.TrimSpace(p.lines[len(p.lines)-1].raw) == "" {
		p.lines = p.lines[:len(p.lines)-1]
	}
	return p
}

// javaSpace 是服务端（java.util.Properties）认的空白：空格、制表符、换页符，只有这三个。
const javaSpace = " \t\f"

// trimJavaKey 去掉键两头服务端认的空白；结尾的空白前面是没成对的反斜杠（转义的空白）时它是键的一部分，留着。
//
// 原来用 strings.TrimSpace，连 \v、不换行空格、全角空格这些也去掉了，服务端却把它们当成键里的字：
// 「\vlevel-name=../../别处」服务端读成另一个键，MineDeck 读成第二个 level-name，检查只看第一个、放过；
// 写回时键前面的 \v 没了，它就成了生效的 level-name（同一项写几行，服务端认最后一行。2026-12-06 Carbon 复核 N4-1）。
func trimJavaKey(k string) string {
	k = strings.TrimLeft(k, javaSpace)
	for k != "" && strings.IndexByte(javaSpace, k[len(k)-1]) >= 0 && !endsWithOddBackslashes(k[:len(k)-1]) {
		k = k[:len(k)-1]
	}
	return k
}

func (p *Props) Get(key string) (string, bool) {
	for _, l := range p.lines {
		if l.isKV && l.key == key {
			return l.val, true
		}
	}
	return "", false
}

func (p *Props) Set(key, val string) {
	for i := range p.lines {
		if p.lines[i].isKV && p.lines[i].key == key {
			p.lines[i].val = val
			return
		}
	}
	p.lines = append(p.lines, propLine{key: key, val: val, isKV: true})
}

func (p *Props) Pairs() []KV {
	var out []KV
	for _, l := range p.lines {
		if l.isKV {
			out = append(out, KV{Key: l.key, Value: l.val})
		}
	}
	return out
}

func (p *Props) Save(path string) error {
	return writeFileAtomic(path, p.bytes())
}

// Bytes 返回序列化后的 server.properties 字节流（用于内存态安全预检，不落盘）。
func (p *Props) Bytes() []byte {
	return p.bytes()
}

// bytes 写回文件的内容。
func (p *Props) bytes() []byte {
	var sb strings.Builder
	for _, l := range p.lines {
		if l.isKV {
			sb.WriteString(l.key)
			sb.WriteString("=")
			// 行尾不能留一个没成对的反斜杠：那是续行，会把下一行接上来、藏起来。原文的「反斜杠加空白」去掉空白以后、
			// 用 Unicode 转义写的反斜杠解开以后、调用方给的值本来这样，都会落到这里。去掉它，和服务端读到文件末尾落单的反斜杠一样
			v := escapeUnicode(l.val)
			if endsWithOddBackslashes(v) {
				v = v[:len(v)-1]
			}
			sb.WriteString(v)
		} else {
			sb.WriteString(l.raw)
		}
		sb.WriteString("\n")
	}
	return []byte(sb.String())
}

// writeFileAtomic 把 data 写成 path：写好、刷盘、一步改名盖掉原文件，任何时刻 path 上都是完整的一份。
// 做法和它管不了的事见 atomicfile.Write。
//
// 这个函数以前是「写临时文件、删掉原文件、再改名」：删和改名之间程序退出或者断电，server.properties 就没了，
// 服务器下次按默认设置启动，level-name 是自定义的服务器会另生成一张叫 world 的新地图（2026-11-14 Codex 合并复审第 4 条）。
func writeFileAtomic(path string, data []byte) error {
	return atomicfile.Write(path, data, 0o644)
}

// 同一个文件的「读、改、写」要串起来：两个请求同时改 server.properties，各自读到的都是改之前的内容，
// 后存的那一份会把先存的改动盖掉。临时文件名不同只保证存下去的每一份是完整的，保证不了这个。
// 登记（UseWorld）不管这件事：它故意让几个保存可以同时进行。
type keyedLock struct {
	slot chan struct{}
	refs int
}

var fileLocks = struct {
	sync.Mutex
	byKey map[string]*keyedLock
}{byKey: map[string]*keyedLock{}}

// LockKey 按逻辑键排队；不能在持有同一键时重入。请求路径用可取消的 LockKeyContext。
func LockKey(key string) func() {
	release, _ := LockKeyContext(context.Background(), key)
	return release
}

func LockKeyContext(ctx context.Context, key string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fileLocks.Lock()
	l := fileLocks.byKey[key]
	if l == nil {
		l = &keyedLock{slot: make(chan struct{}, 1)}
		fileLocks.byKey[key] = l
	}
	l.refs++
	fileLocks.Unlock()
	drop := func() {
		fileLocks.Lock()
		l.refs--
		if l.refs == 0 {
			delete(fileLocks.byKey, key)
		}
		fileLocks.Unlock()
	}
	select {
	case l.slot <- struct{}{}:
	case <-ctx.Done():
		drop()
		return nil, ctx.Err()
	}
	var once sync.Once
	release := func() { once.Do(func() { <-l.slot; drop() }) }
	if err := ctx.Err(); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

// UpdateProps 读出 path 这份 server.properties，交给 fn 改，再存回去；整个过程和别的 UpdateProps、ForceProp 排队。
// fn 返回错误就不存。
func UpdateProps(path string, fn func(p *Props) error) error {
	return UpdatePropsContext(context.Background(), path, fn)
}

func UpdatePropsContext(ctx context.Context, path string, fn func(p *Props) error) error {
	release, err := atomicfile.LockPathContext(ctx, path)
	if err != nil {
		return err
	}
	defer release()
	p, err := LoadProps(path)
	if err != nil {
		return err
	}
	if err := fn(p); err != nil {
		return err
	}
	return p.Save(path)
}

func escapeUnicode(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	var sb strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			// MOTD 等两行文本存成 Java Properties 换行转义 \n，物理文件保持单行（B4-17）
			sb.WriteString(`\n`)
		case r < 0x80:
			sb.WriteRune(r)
		case r > 0xFFFF:
			// Java Properties 的 \uXXXX 只有 4 位，超出 BMP 的字符（如 Emoji）需按 UTF-16 代理对编码
			v := r - 0x10000
			fmt.Fprintf(&sb, "\\u%04x\\u%04x", 0xD800+(v>>10), 0xDC00+(v&0x3FF))
		default:
			fmt.Fprintf(&sb, "\\u%04x", r)
		}
	}
	return sb.String()
}

func unescapeUnicode(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); {
		if c, n, ok := parseUEscape(s, i); ok {
			// 合并 UTF-16 高/低代理对
			if c >= 0xD800 && c <= 0xDBFF {
				if c2, n2, ok2 := parseUEscape(s, i+n); ok2 && c2 >= 0xDC00 && c2 <= 0xDFFF {
					sb.WriteRune(((c-0xD800)<<10 | (c2 - 0xDC00)) + 0x10000)
					i += n + n2
					continue
				}
			}
			sb.WriteRune(c)
			i += n
			continue
		}
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case '\\':
				// 保留双反斜杠原样，避免把 \\n 误解成 \ + 换行
				sb.WriteString(`\\`)
				i += 2
				continue
			case 'n':
				sb.WriteByte('\n')
				i += 2
				continue
			case 'r':
				if i+3 < len(s) && s[i+2] == '\\' && s[i+3] == 'n' {
					sb.WriteByte('\n')
					i += 4
					continue
				}
				sb.WriteByte('\n')
				i += 2
				continue
			}
		}
		sb.WriteByte(s[i])
		i++
	}
	return sb.String()
}

func parseUEscape(s string, i int) (rune, int, bool) {
	if i+6 <= len(s) && s[i] == '\\' && (s[i+1] == 'u' || s[i+1] == 'U') {
		var code rune
		if _, err := fmt.Sscanf(s[i+2:i+6], "%04x", &code); err == nil {
			return code, 6, true
		}
	}
	return 0, 0, false
}
