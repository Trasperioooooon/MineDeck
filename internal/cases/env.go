package cases

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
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

func (m Mod) key() string {
	if m.ID != "" {
		return m.ID
	}
	return strings.TrimSuffix(strings.ToLower(m.File), ".disabled")
}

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

// SafeJVM 只收 -X 开头、不带路径的参数。-D 和 -javaagent 的值里什么都可能有。
func SafeJVM(args []string) []string {
	var out []string
	for _, a := range args {
		if strings.HasPrefix(a, "-X") && !strings.ContainsAny(a, `\/`) && !strings.HasPrefix(a, "-Xmx") && !strings.HasPrefix(a, "-Xms") {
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

	before, after := map[string]Mod{}, map[string]Mod{}
	for _, m := range a.Mods {
		before[m.key()] = m
	}
	for _, m := range b.Mods {
		after[m.key()] = m
	}
	for _, k := range slices.Sorted(maps.Keys(after)) {
		n := after[k]
		o, had := before[k]
		switch {
		case !had && !n.Off:
			add("新增 %s", n.name())
		case !had:
		case o.Off && !n.Off:
			add("启用 %s", n.name())
		case !o.Off && n.Off:
			add("禁用 %s", n.name())
		case o.Version != n.Version:
			add("%s 从 %s 换成 %s", n.key(), orNone(o.Version), orNone(n.Version))
		case o.File != n.File:
			add("%s 换了文件：%s", n.key(), n.File)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(before)) {
		if _, still := after[k]; !still {
			add("移除 %s", before[k].name())
		}
	}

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

// coreNames 核心的写法，用在报告里。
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
