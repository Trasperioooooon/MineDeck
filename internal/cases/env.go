package cases

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Env 服务器某一刻的设置。修复前后各记一份，两份的差异就是「做了什么」。
type Env struct {
	App   string            `json:"app"` // MineDeck 版本
	OS    string            `json:"os"`
	Core  string            `json:"core"`
	Build string            `json:"build,omitempty"`
	MC    string            `json:"mc,omitempty"`
	Java  int               `json:"java,omitempty"`
	XmxMB int               `json:"xmxMb,omitempty"`
	XmsMB int               `json:"xmsMb,omitempty"`
	RAMMB int               `json:"ramMb,omitempty"`
	JVM   []string          `json:"jvm,omitempty"`   // 只收 -X 开头的参数，见 SafeJVM
	Mods  []Mod             `json:"mods,omitempty"`  // 模组或插件
	Props map[string]string `json:"props,omitempty"` // server.properties，见 SafeProps
}

// Mod 一个模组或插件。
type Mod struct {
	ID      string `json:"id,omitempty"`
	Version string `json:"version,omitempty"`
	File    string `json:"file"`
	Off     bool   `json:"off,omitempty"` // 禁用了
}

// base 文件名，不管禁没禁用。
func (m Mod) base() string { return strings.TrimSuffix(strings.ToLower(m.File), ".disabled") }

func (m Mod) name() string {
	s := m.File
	if m.ID != "" {
		s = strings.TrimSpace(m.ID + " " + m.Version)
	}
	return strings.TrimSuffix(s, ".disabled")
}

// openProps server.properties 里可以公开值的键：开关和数字，和谁在玩、怎么连都没有关系。
var openProps = map[string]bool{"online-mode": true, "difficulty": true, "gamemode": true, "force-gamemode": true, "hardcore": true, "pvp": true, "view-distance": true,
	"simulation-distance": true, "max-tick-time": true, "max-players": true, "max-world-size": true, "network-compression-threshold": true, "allow-flight": true, "allow-nether": true,
	"spawn-monsters": true, "spawn-animals": true, "spawn-npcs": true, "spawn-protection": true, "generate-structures": true, "enable-command-block": true, "enable-rcon": true,
	"enable-query": true, "enforce-secure-profile": true, "enforce-whitelist": true, "white-list": true, "prevent-proxy-connections": true, "use-native-transport": true,
	"sync-chunk-writes": true, "entity-broadcast-range-percentage": true, "max-chained-neighbor-updates": true, "server-port": true, "rate-limit": true, "level-type": true}

// SafeProps 能公开的键留下值，别的只留指纹：看得出改没改，看不出是什么。
func SafeProps(all map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range all {
		if openProps[k] {
			out[k] = v
		} else {
			out[k] = "#" + Fingerprint([]byte(k+"="+v))
		}
	}
	return out
}

var jvmRe = regexp.MustCompile(`^-X(?:X:[+-]?\w+(?:=[\w.%]+)?|(?:ss|mn|share|verify|int|comp|rs|batch|noclassgc|mixed)[\w:]*)$`)

// SafeJVM 只收调内存和回收的参数：-XX 开头、值是数字或单词的，和几种 -X。-D、-javaagent、-Xrunjdwp 的值里
// 有路径和地址；最大、最小内存另有一栏。
func SafeJVM(args []string) []string {
	var out []string
	for _, a := range args {
		if jvmRe.MatchString(a) {
			out = append(out, a)
		}
	}
	return out
}

// Fingerprint 一段内容的指纹。
func Fingerprint(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// diffEnv 从 a 到 b 改了什么，一项一句。
func diffEnv(a, b Env) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }

	out = append(out, diffMods(a.Mods, b.Mods)...)

	if a.Core != b.Core || a.MC != b.MC || a.Build != b.Build {
		add("核心从 %s 换成 %s", a.core(), b.core())
	}
	if a.Java != b.Java {
		add("Java 从 %d 换成 %d", a.Java, b.Java)
	}
	if a.XmxMB != b.XmxMB {
		add("最大内存从 %d MB 改成 %d MB", a.XmxMB, b.XmxMB)
	}
	if a.XmsMB != b.XmsMB {
		add("最小内存从 %d MB 改成 %d MB", a.XmsMB, b.XmsMB)
	}
	for _, x := range b.JVM {
		if !slices.Contains(a.JVM, x) {
			add("新增 JVM 参数 %s", x)
		}
	}
	for _, x := range a.JVM {
		if !slices.Contains(b.JVM, x) {
			add("去掉 JVM 参数 %s", x)
		}
	}
	// server.properties 由服务端自己补全和改写：只看两边都有的键
	for _, k := range slices.Sorted(maps.Keys(b.Props)) {
		o, had := a.Props[k]
		n := b.Props[k]
		if !had || o == n {
			continue
		}
		if openProps[k] {
			add("server.properties：%s 从 %s 改成 %s", k, orNone(o), orNone(n))
		} else {
			add("server.properties：改了 %s", k)
		}
	}
	return out
}

// core 核心的写法，用在报告里。
func (e Env) core() string {
	s := e.Core
	if e.Build != "" {
		s += " " + e.Build
	}
	if e.MC != "" {
		s += "（Minecraft " + e.MC + "）"
	}
	return s
}

// diffMods 一轮一轮配对：文件名一样的，只差禁没禁用的，编号一样的（换了版本），剩下的才是新增和移除。
// 不能只按编号对：同一个模组可以装着两份，重复模组正是一种故障，删掉其中一份要看得出来。
func diffMods(a, b []Mod) []string {
	var out []string
	gone, added := slices.Clone(a), slices.Clone(b)
	pair := func(match func(o, n Mod) bool, say func(o, n Mod) string) {
		added = slices.DeleteFunc(added, func(n Mod) bool {
			i := slices.IndexFunc(gone, func(o Mod) bool { return match(o, n) })
			if i < 0 {
				return false
			}
			if s := say(gone[i], n); s != "" {
				out = append(out, s)
			}
			gone = slices.Delete(gone, i, i+1)
			return true
		})
	}
	version := func(o, n Mod) string {
		return fmt.Sprintf("%s 从 %s 换成 %s", n.title(), orNone(o.Version), orNone(n.Version))
	}
	pair(func(o, n Mod) bool { return strings.EqualFold(o.File, n.File) }, func(o, n Mod) string {
		if o.Version == n.Version || n.Off {
			return ""
		}
		return version(o, n)
	})
	pair(func(o, n Mod) bool { return o.base() == n.base() }, func(o, n Mod) string {
		if n.Off {
			return "禁用 " + n.label(a)
		}
		return "启用 " + n.label(b)
	})
	// 禁用着的不起作用，删了、换了都不算
	off := func(m Mod) bool { return m.Off }
	gone, added = slices.DeleteFunc(gone, off), slices.DeleteFunc(added, off)
	pair(func(o, n Mod) bool { return n.ID != "" && o.ID == n.ID }, func(o, n Mod) string {
		if o.Version == n.Version {
			return n.title() + " 换了文件：" + n.File
		}
		return version(o, n)
	})
	for _, n := range added {
		out = append(out, "新增 "+n.name())
	}
	for _, o := range gone {
		out = append(out, "移除 "+o.label(a))
	}
	return out
}

// title 模组编号；没有编号的用文件名。
func (m Mod) title() string {
	if m.ID != "" {
		return m.ID
	}
	return strings.TrimSuffix(m.File, ".disabled")
}

// label 同 name；all 里同编号的不止一份时带上文件名，看得出是哪一份。
func (m Mod) label(all []Mod) string {
	n := 0
	for _, x := range all {
		if m.ID != "" && x.ID == m.ID {
			n++
		}
	}
	if n > 1 {
		return m.name() + "（" + strings.TrimSuffix(m.File, ".disabled") + "）"
	}
	return m.name()
}

func orNone(s string) string {
	if s == "" {
		return "（空）"
	}
	return s
}

// changes 从第一次出故障到 after 改了什么，加上差异里看不出的几步。after 为 nil 时只有后者。
func (c *Case) changes(after *Env) []string {
	var out []string
	if after != nil {
		out = diffEnv(c.Before, *after)
	}
	for _, st := range c.Steps {
		s := st.Title
		if st.Detail != "" {
			s += " " + st.Detail
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// summarize 列表和横幅上的一句话。
func summarize(ch []string) string {
	if len(ch) == 1 {
		return ch[0]
	}
	return ch[0] + " 等 " + strconv.Itoa(len(ch)) + " 项"
}

func itoa(n int) string { return strconv.Itoa(n) }

// clip 截到 n 个字节以内，不切断一个字。
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n -= len("…"); n <= 0 {
		return ""
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// tidy 去掉两头的空白和多余的空行。
func tidy(s string) string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
