package web

// 新界面的样式只引用 token（design-system/前端结构.md 第六节、MASTER.md 第 12 节最后一段）：
// 扫 ui/next 下除 styles/tokens.css 以外的样式表，和 next/index.html 里的 <style>、style="…"，写了裸数值的报出文件和行。
//
// 查的：
//   - 颜色，哪个属性都查：#rgb 这类色值、rgb() / hsl() / color-mix() 这类现写的颜色；颜色名（red、white…）只在跟颜色有关的属性和自己起的变量里查。
//   - border-radius、padding、margin、gap、font-size、line-height、font-weight、font、box-shadow、z-index，以及自己起的变量（--…）：
//     数值要用 var(--…)；0、1px（细线、calc 里对 token 加减 1px）不算。var(--x, 12px) 里的备用值也算数值。
//   - transition、animation：时长（s、ms）和曲线（ease、ease-in、ease-out、ease-in-out、cubic-bezier()、steps()、linear()）要用 token；
//     linear、step-start、step-end 这三个关键字不算曲线（匀速转圈这类），动画的次数（infinite、2）不管。
//   - opacity：「不能用」「先给人看」的两档（.45、.7）要写 --op-disabled、--op-dim；0、1 和别的数不管。
//   - 高度正好是表里的控件高度（40、36、32、28、44、52、120）要写 --h-…；宽度 1080、200 要写 --w-page、--w-side。别的宽高、定位的偏移照写。
// 不查的：选择器、@media 这类条件、@keyframes 里的百分比、字符串和 url() 里面。

import (
	"fmt"
	"io/fs"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

type styleIssue struct {
	line int
	msg  string
}

var (
	reCSSComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	reCSSString  = regexp.MustCompile(`"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'`)
	reCSSURL     = regexp.MustCompile(`(?i)url\([^)]*\)`)
	reHexColor   = regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	reColorFunc  = regexp.MustCompile(`(?i)(?:^|[^\w-])(rgba?|hsla?|hwb|lab|lch|oklab|oklch|color|color-mix|light-dark)\(`)
	reVarRef     = regexp.MustCompile(`var\(\s*--[\w-]+\s*\)`)
	reCSSNumber  = regexp.MustCompile(`(?i)(?:^|[^\w.#-])(-?(?:\d+\.?\d*|\.\d+))(%|[a-z]+)?`)
	reCSSIdent   = regexp.MustCompile(`(?i)(?:^|[^\w-])([a-z][\w-]*)(\()?`)
	reImportant  = regexp.MustCompile(`(?i)!\s*important`)
	reStyleTag   = regexp.MustCompile(`(?is)<style[^>]*>(.*?)</style>`)
	reStyleAttr  = regexp.MustCompile(`(?is)\sstyle\s*=\s*("[^"]*"|'[^']*')`)
)

// CSS 的颜色名（CSS Color 4）。transparent、currentColor 和系统色（Canvas、Highlight…）不在里面，不报。
var cssNamedColors = map[string]bool{}

func init() {
	for _, n := range strings.Fields(`aliceblue antiquewhite aqua aquamarine azure beige bisque black blanchedalmond blue blueviolet brown burlywood
		cadetblue chartreuse chocolate coral cornflowerblue cornsilk crimson cyan darkblue darkcyan darkgoldenrod darkgray darkgreen darkgrey
		darkkhaki darkmagenta darkolivegreen darkorange darkorchid darkred darksalmon darkseagreen darkslateblue darkslategray darkslategrey
		darkturquoise darkviolet deeppink deepskyblue dimgray dimgrey dodgerblue firebrick floralwhite forestgreen fuchsia gainsboro ghostwhite
		gold goldenrod gray green greenyellow grey honeydew hotpink indianred indigo ivory khaki lavender lavenderblush lawngreen lemonchiffon
		lightblue lightcoral lightcyan lightgoldenrodyellow lightgray lightgreen lightgrey lightpink lightsalmon lightseagreen lightskyblue
		lightslategray lightslategrey lightsteelblue lightyellow lime limegreen linen magenta maroon mediumaquamarine mediumblue mediumorchid
		mediumpurple mediumseagreen mediumslateblue mediumspringgreen mediumturquoise mediumvioletred midnightblue mintcream mistyrose moccasin
		navajowhite navy oldlace olive olivedrab orange orangered orchid palegoldenrod palegreen paleturquoise palevioletred papayawhip peachpuff
		peru pink plum powderblue purple rebeccapurple red rosybrown royalblue saddlebrown salmon sandybrown seagreen seashell sienna silver
		skyblue slateblue slategray slategrey snow springgreen steelblue tan teal thistle tomato turquoise violet wheat white whitesmoke yellow yellowgreen`) {
		cssNamedColors[n] = true
	}
}

// 表里有名字的控件高度和两个固定的宽（MASTER 第 12 节「控件高度」），值 → token
var (
	tokenHeights = map[float64]string{40: "var(--h-field) 或 var(--h-titlebar)", 36: "var(--h-btn)", 32: "var(--h-pill)", 28: "var(--h-chip)", 44: "var(--h-nav)", 52: "var(--h-bar)", 120: "var(--h-head)"}
	tokenWidths  = map[float64]string{1080: "var(--w-page)", 200: "var(--w-side)"}
)

// blank 把匹配到的部分换成空格，换行留着，行号才对得上。keep 为真时留下首尾各一个字符（字符串的引号、url 的括号）。
func blank(re *regexp.Regexp, s string, keep bool) string {
	return re.ReplaceAllStringFunc(s, func(m string) string {
		b := []byte(m)
		lo, hi := 0, len(b)
		if keep && len(b) >= 2 {
			lo, hi = 1, len(b)-1
		}
		for i := lo; i < hi; i++ {
			if b[i] != '\n' {
				b[i] = ' '
			}
		}
		return string(b)
	})
}

// lintTokenStyles 查一份样式表（或 <style> 里的内容），返回违规的行和原因。lineBase 是这段内容在文件里从第几行开始（从 1 起）。
func lintTokenStyles(src string, lineBase int) []styleIssue {
	s := blank(reCSSComment, src, false)
	s = blank(reCSSString, s, true)
	s = blank(reCSSURL, s, true)
	var out []styleIssue
	start := 0
	for i := 0; i <= len(s); i++ {
		if i < len(s) && s[i] != '{' && s[i] != '}' && s[i] != ';' {
			continue
		}
		decl := s[start:i]
		atBrace := i < len(s) && s[i] == '{'
		start = i + 1
		if atBrace { // 选择器、@media 这类条件、@keyframes 里的百分比
			continue
		}
		trimmed := strings.TrimSpace(decl)
		colon := strings.IndexByte(trimmed, ':')
		if trimmed == "" || trimmed[0] == '@' || colon <= 0 {
			continue
		}
		line := lineBase + strings.Count(s[:i-len(decl)+strings.Index(decl, trimmed)], "\n")
		prop := strings.ToLower(strings.TrimSpace(trimmed[:colon]))
		val := strings.TrimSpace(reImportant.ReplaceAllString(trimmed[colon+1:], ""))
		for _, msg := range lintDecl(prop, val) {
			out = append(out, styleIssue{line, prop + ": " + val + "：" + msg})
		}
	}
	return out
}

// lintDecl 查一条声明，返回原因（没问题返回空）。
func lintDecl(prop, val string) []string {
	var msgs []string
	add := func(format string, a ...any) { msgs = append(msgs, fmt.Sprintf(format, a...)) }
	custom := strings.HasPrefix(prop, "--")

	// 颜色：哪个属性都查
	for _, m := range reHexColor.FindAllString(val, -1) {
		add("裸的色值 %s，颜色用 tokens.css 里的名字", m)
	}
	for _, m := range reColorFunc.FindAllStringSubmatch(val, -1) {
		add("现写的颜色 %s()，混色、半透明先在 tokens.css 里起名字", strings.ToLower(m[1]))
	}
	rest := reVarRef.ReplaceAllString(val, " ") // var(--名字) 拿掉；带备用值的 var(--x, 12px) 不拿，备用值照样查
	colorish := custom || strings.Contains(prop, "color") || strings.HasPrefix(prop, "background") || prop == "fill" || prop == "stroke" ||
		prop == "filter" || strings.HasSuffix(prop, "shadow") || strings.HasPrefix(prop, "outline") || strings.HasPrefix(prop, "column-rule") ||
		strings.HasPrefix(prop, "text-decoration") || (strings.HasPrefix(prop, "border") && !strings.Contains(prop, "radius") && !strings.Contains(prop, "width") &&
		!strings.Contains(prop, "style") && !strings.Contains(prop, "spacing") && !strings.Contains(prop, "collapse") && !strings.Contains(prop, "image"))
	idents := reCSSIdent.FindAllStringSubmatch(rest, -1)
	if colorish {
		for _, m := range idents {
			if cssNamedColors[strings.ToLower(m[1])] && m[2] == "" {
				add("颜色名 %s，颜色用 tokens.css 里的名字", m[1])
			}
		}
	}

	type num struct {
		text, unit string
		v          float64
	}
	var nums []num
	for _, m := range reCSSNumber.FindAllStringSubmatch(rest, -1) {
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			continue
		}
		nums = append(nums, num{m[1] + m[2], strings.ToLower(m[2]), v})
	}
	free := func(n num) bool { return n.v == 0 || (math.Abs(n.v) == 1 && n.unit == "px") } // 0、细线、calc 里加减 1px

	switch {
	case prop == "transition" || strings.HasPrefix(prop, "transition-") || prop == "animation" || strings.HasPrefix(prop, "animation-"):
		for _, n := range nums {
			if (n.unit == "s" || n.unit == "ms") && n.v != 0 {
				add("时长 %s 要用 var(--dur-…)", n.text)
			}
		}
		for _, m := range idents {
			k := strings.ToLower(m[1])
			if m[2] == "(" && (k == "cubic-bezier" || k == "steps" || k == "linear") || m[2] == "" && (k == "ease" || k == "ease-in" || k == "ease-out" || k == "ease-in-out") {
				add("曲线 %s 要用 var(--ease-…)", m[1]+strings.Repeat("()", len(m[2])))
			}
		}
	case prop == "opacity":
		for _, n := range nums {
			v := n.v
			if n.unit == "%" {
				v /= 100
			}
			if math.Abs(v-.45) < 1e-9 || math.Abs(v-.7) < 1e-9 {
				add("透明度 %s 要用 var(--op-disabled) 或 var(--op-dim)", n.text)
			}
		}
	case prop == "height" || prop == "min-height" || prop == "max-height" || prop == "block-size" || prop == "min-block-size" || prop == "max-block-size":
		for _, n := range nums {
			if tok, ok := tokenHeights[n.v]; ok && n.unit == "px" {
				add("%s 是表里的控件高度，要用 %s", n.text, tok)
			}
		}
	case prop == "width" || prop == "min-width" || prop == "max-width" || prop == "inline-size" || prop == "min-inline-size" || prop == "max-inline-size":
		for _, n := range nums {
			if tok, ok := tokenWidths[n.v]; ok && n.unit == "px" {
				add("%s 要用 %s", n.text, tok)
			}
		}
	case custom || strings.HasSuffix(prop, "radius") || strings.HasPrefix(prop, "padding") || strings.HasPrefix(prop, "margin") ||
		prop == "gap" || prop == "row-gap" || prop == "column-gap" || prop == "font" || prop == "font-size" || prop == "line-height" ||
		prop == "font-weight" || prop == "box-shadow" || prop == "z-index":
		for _, n := range nums {
			if !free(n) {
				if custom {
					add("自己起的变量里写了数值 %s，数值只放 tokens.css", n.text)
				} else {
					add("数值 %s 要用 var(--…)", n.text)
				}
			}
		}
		if prop == "font-weight" || prop == "font" {
			for _, m := range idents {
				if k := strings.ToLower(m[1]); k == "bold" || k == "bolder" || k == "lighter" || (prop == "font-weight" && k == "normal") {
					add("字重 %s 要用 var(--fw-…)", m[1])
				}
			}
		}
	}
	return msgs
}

// lintHTMLStyles 查 HTML 里的 <style> 和 style="…"。
func lintHTMLStyles(html string) []styleIssue {
	var out []styleIssue
	for _, m := range reStyleTag.FindAllStringSubmatchIndex(html, -1) {
		out = append(out, lintTokenStyles(html[m[2]:m[3]], 1+strings.Count(html[:m[2]], "\n"))...)
	}
	for _, m := range reStyleAttr.FindAllStringSubmatchIndex(html, -1) {
		v := html[m[2]+1 : m[3]-1] // 去掉引号
		out = append(out, lintTokenStyles(v+";", 1+strings.Count(html[:m[2]], "\n"))...)
	}
	return out
}

func TestNextStylesUseTokens(t *testing.T) {
	scanned := 0
	err := fs.WalkDir(uiFS, "ui/next", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		var issues []styleIssue
		switch {
		case p == "ui/next/styles/tokens.css":
			return nil
		case path.Ext(p) == ".css":
			b, err := fs.ReadFile(uiFS, p)
			if err != nil {
				return err
			}
			issues = lintTokenStyles(string(b), 1)
		case p == "ui/next/index.html":
			b, err := fs.ReadFile(uiFS, p)
			if err != nil {
				return err
			}
			issues = lintHTMLStyles(string(b))
		default:
			return nil
		}
		scanned++
		for _, is := range issues {
			t.Errorf("%s 第 %d 行 %s", strings.TrimPrefix(p, "ui/"), is.line, is.msg)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if scanned < 3 { // 至少 base.css、shell.css 和 index.html：路径写错了会一个都扫不到、白白通过
		t.Fatalf("只扫到 %d 个文件，ui/next 的路径不对？", scanned)
	}
}

// 检查本身的用例：该报的报、该放过的放过、行号对得上。
func TestLintTokenStyles(t *testing.T) {
	bad := []string{
		`.a { color: #fff; }`,
		`.a { background: rgb(0 0 0 / .5); }`,
		`.a { border-color: color-mix(in srgb, var(--text) 10%, transparent); }`,
		`.a { color: white; }`,
		`.a { --mine: red; }`,
		`.a { border-radius: 12px; }`,
		`.a { border-top-left-radius: calc(var(--r-bar) - 2px); }`,
		`.a { padding: 8px 16px; }`,
		`.a { margin-top: -4px; }`,
		`.a { gap: 6px; }`,
		`.a { font-size: 13px; }`,
		`.a { line-height: 1.5; }`,
		`.a { font-weight: 600; }`,
		`.a { font-weight: bold; }`,
		`.a { font: 600 13px/20px var(--font); }`,
		`.a { box-shadow: 0 2px 4px var(--x); }`,
		`.a { z-index: 5; }`,
		`.a { transition: opacity .2s; }`,
		`.a { transition: opacity var(--dur-in) ease-out; }`,
		`.a { animation: x var(--dur-in) cubic-bezier(.2, .7, .2, 1) both; }`,
		`.a { transition-delay: 30ms; }`,
		`.a { opacity: .45; }`,
		`.a { opacity: 70%; }`,
		`.a { height: 40px; }`,
		`.a { min-height: 52px; }`,
		`.a { width: 1080px; }`,
		`.a { --mine: 12px; }`,
		`.a { padding: var(--x, 12px); }`,
		`@media (min-width: 900px) { .a { padding: 3px } }`,
		`.a { & .b { margin: 2px; } }`,
	}
	for _, src := range bad {
		got := lintTokenStyles(src, 1)
		if len(got) == 0 {
			t.Errorf("该报没报：%s", src)
		}
		t.Logf("%s → %v", src, got)
	}
	good := []string{
		`.a { color: var(--text); background: transparent; border: 1px solid var(--border); }`,
		`.a { padding: 0; margin: 0 auto; gap: 0; }`,
		`.a { border-radius: calc(var(--r-bar) - var(--pad-panel)); }`,
		`.a { padding: calc(var(--sp-4) - 1px); margin-left: -1px; }`,
		`.a { box-shadow: inset 0 0 0 1px var(--border); }`,
		`.a { box-shadow: var(--ring-key); z-index: var(--z-dock); }`,
		`.a { transition: opacity var(--dur-in) var(--ease-out), transform var(--dur-in) var(--ease-out); }`,
		`.a { animation: spin var(--dur-spin) linear infinite; }`,
		`.a { width: 46px; height: 16px; top: 40px; left: -8px; transform: translateY(5px); }`,
		`.a { opacity: 0; } .b { opacity: var(--op-disabled); } .c { opacity: 1; }`,
		`.a { font: var(--fw-medium) var(--fs-text)/var(--lh-text) var(--font); }`,
		`.a { line-height: normal; font-weight: inherit; font: inherit; }`,
		`@keyframes k { from { opacity: 0 } 50% { transform: translateX(-6px) } to { opacity: 1 } }`,
		`.a::after { content: "#fff 12px; color: red"; }`,
		`.a:hover { color: currentColor; } #app { display: flex; }`,
		`/* color: #fff; padding: 3px; */ .a { display: block; }`,
		`.a { background: url("x#fff.png") center / cover no-repeat; }`,
		`@supports not (corner-shape: superellipse(2)) { .a { display: grid; } }`,
		`.a { image-rendering: pixelated; -webkit-user-select: none; flex: 1 1 0; grid-template-columns: repeat(3, 1fr); }`,
	}
	for _, src := range good {
		if got := lintTokenStyles(src, 1); len(got) != 0 {
			t.Errorf("不该报却报了：%s → %v", src, got)
		}
	}
	// 行号：注释和字符串里的换行都算
	src := "/* 一\n二 */\n.a {\n  color: var(--text);\n  content: \"x\";\n  padding:\n    3px;\n}\n"
	if got := lintTokenStyles(src, 1); len(got) != 1 || got[0].line != 6 {
		t.Errorf("行号不对：%v", got)
	}
	html := "<!doctype html>\n<head>\n<style>\n.a { color: var(--text); }\n.b { gap: 5px; }\n</style>\n</head>\n<body><div style=\"padding: 2px\"></div></body>\n"
	got := lintHTMLStyles(html)
	if len(got) != 2 || got[0].line != 5 || got[1].line != 8 {
		t.Errorf("index.html 里的 <style> 和 style=\"…\"：%v", got)
	}
}
