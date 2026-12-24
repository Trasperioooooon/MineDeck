package web

// 新界面的样式只引用 token（design-system/前端结构.md 第六节、MASTER.md 第 12 节最后一段）：
// 扫 ui/styles 下除 tokens.css 以外的样式表，和外壳页 ui/index.html 里的 <style>、style="…"，写了裸数值的报出文件和行。
//
// 查的：
//   - 颜色，哪个属性都查：#rgb 这类色值、rgb() / hsl() / color-mix() 这类现写的颜色；颜色名（red、white…）在跟颜色有关的属性
//     （color、background、border、outline、shadow、fill、stroke、filter、mask…）和自己起的变量里查，函数里面的也算（linear-gradient(white, …)）。
//   - border-radius、padding、margin、gap、font-size、line-height、font-weight、font、box-shadow、z-index，以及自己起的变量（--…）：
//     数值要用 var(--…)；0、1px（细线、calc 里对 token 加减 1px）不算。var(--x, 12px) 里的备用值也算数值。
//     字重的关键字（bold、bolder、lighter，font-weight 里还有 normal）和字号的关键字（small、larger…）也算。
//   - transition、animation：时长（s、ms）和曲线（ease、ease-in、ease-out、ease-in-out、cubic-bezier()、steps()、linear()）要用 token；
//     linear、step-start、step-end 这三个关键字不算曲线（匀速转圈这类），动画的次数（infinite、2）不管。自己起的变量里写曲线、字重关键字也报。
//   - opacity：「不能用」「先给人看」的两档（.45、.7）要写 --op-disabled、--op-dim；0、1 和别的数不管。
//   - 宽高正好是表里有名字的尺寸要写 token：高度 40、36、32、28、44、52、120（--h-…）、16（--ico）；宽度 1080、200（--w-page、--w-side）、
//     16（--ico）、46（--w-winkey）。别的宽高、定位的偏移照写。
// 不查的：选择器、@media 这类条件、@keyframes 里的百分比、注释、字符串和 url() 里面；HTML 的注释和 <script> 里面。

import (
	"fmt"
	"io/fs"
	"maps"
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
	reHexColor  = regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	reVarRef    = regexp.MustCompile(`var\(\s*--[\w-]+\s*\)`)
	reVarName   = regexp.MustCompile(`var\(\s*(--[\w-]+)`)
	reJSSetProp = regexp.MustCompile("setProperty\\(\\s*[\"'`](--[\\w-]+)[\"'`]")
	reCSSNumber = regexp.MustCompile(`(?i)(?:^|[^\w.#-])(-?(?:\d+\.?\d*|\.\d+))(%|[a-z]+)?`)
	reImportant = regexp.MustCompile(`(?i)!\s*important`)
	reHTMLSkip  = regexp.MustCompile(`(?is)<!--.*?-->|<script\b[^>]*>.*?</script>`)
	reStyleTag  = regexp.MustCompile(`(?is)<style[^>]*>(.*?)</style>`)
	reStyleAttr = regexp.MustCompile(`(?is)\sstyle\s*=\s*("[^"]*"|'[^']*')`)
)

// CSS 的颜色名（CSS Color 4）。transparent、currentColor 和系统色（Canvas、Highlight…）不在里面，不报。
var cssNamedColors = map[string]bool{}

// 现写颜色的函数
var cssColorFuncs = map[string]bool{"rgb": true, "rgba": true, "hsl": true, "hsla": true, "hwb": true, "lab": true, "lch": true,
	"oklab": true, "oklch": true, "color": true, "color-mix": true, "light-dark": true}

var (
	curveWords    = map[string]bool{"ease": true, "ease-in": true, "ease-out": true, "ease-in-out": true}
	curveFuncs    = map[string]bool{"cubic-bezier": true, "steps": true, "linear": true}
	weightWords   = map[string]bool{"bold": true, "bolder": true, "lighter": true}
	fontSizeWords = map[string]bool{"xx-small": true, "x-small": true, "small": true, "medium": true, "large": true, "x-large": true,
		"xx-large": true, "xxx-large": true, "smaller": true, "larger": true}
)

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

// 表里有名字的尺寸（MASTER 第 12 节「控件高度」），值 → token
var (
	tokenHeights = map[float64]string{40: "var(--h-field) 或 var(--h-titlebar)", 36: "var(--h-btn)", 32: "var(--h-pill)", 28: "var(--h-chip)",
		44: "var(--h-nav)", 52: "var(--h-bar)", 120: "var(--h-head)", 16: "var(--ico)"}
	tokenWidths = map[float64]string{1080: "var(--w-page)", 200: "var(--w-side)", 16: "var(--ico)", 46: "var(--w-winkey)"}
)

func fillBlank(b []byte, from, to int) {
	for k := from; k < to && k < len(b); k++ {
		if b[k] != '\n' {
			b[k] = ' '
		}
	}
}

func isIdentByte(c byte) bool {
	return c == '-' || c == '_' || c >= 0x80 || ('0' <= c && c <= '9') || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')
}

// blankCSS 从左往右一遍认出注释、字符串、url()，把里面的字换成空格（换行留着，行号才对得上）：
// 注释整段抹掉；字符串留下两头的引号；url( … ) 留下「url(」和右括号。一遍认，字符串里的 /* 不会被当成注释的开头。
func blankCSS(src string) string {
	b := []byte(src)
	n := len(b)
	skipString := func(i int) int { // i 是开头的引号，返回收尾引号的下标（没收尾的到行尾）
		q := b[i]
		j := i + 1
		for j < n && b[j] != q && b[j] != '\n' {
			if b[j] == '\\' && j+1 < n {
				j++
			}
			j++
		}
		return j
	}
	for i := 0; i < n; {
		switch {
		case b[i] == '/' && i+1 < n && b[i+1] == '*':
			end := n
			if j := strings.Index(src[i+2:], "*/"); j >= 0 {
				end = i + 2 + j + 2
			}
			fillBlank(b, i, end)
			i = end
		case b[i] == '"' || b[i] == '\'':
			j := skipString(i)
			fillBlank(b, i+1, j)
			i = j + 1
		case (b[i] == 'u' || b[i] == 'U') && i+4 <= n && strings.EqualFold(src[i:i+4], "url(") && (i == 0 || !isIdentByte(b[i-1])):
			j := i + 4
			for j < n && b[j] != ')' {
				if b[j] == '"' || b[j] == '\'' {
					j = skipString(j)
				}
				j++
			}
			fillBlank(b, i+4, j)
			i = j + 1
		default:
			i++
		}
	}
	return string(b)
}

type cssIdent struct {
	name string // 小写
	fn   bool   // 后面紧跟着 (
}

// cssIdents 认出值里的关键字和函数名（前面不是字母、数字、连字符的才算开头，--变量名、12px 里的 px 不算）。不吃掉括号，函数的第一个参数照样认得出
func cssIdents(s string) []cssIdent {
	var out []cssIdent
	for i := 0; i < len(s); {
		c := s[i]
		if (('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')) && (i == 0 || !isIdentByte(s[i-1])) {
			j := i + 1
			for j < len(s) && isIdentByte(s[j]) {
				j++
			}
			out = append(out, cssIdent{strings.ToLower(s[i:j]), j < len(s) && s[j] == '('})
			i = j
			continue
		}
		i++
	}
	return out
}

// argFuncs 括号里的内容不再逐个查数和颜色名：现写的颜色、曲线函数本身已经报了一条，里面的数不重复报
var argFuncs = func() map[string]bool {
	m := map[string]bool{}
	for k := range cssColorFuncs {
		m[k] = true
	}
	for k := range curveFuncs {
		m[k] = true
	}
	return m
}()

// blankArgs 把 names 里这几种函数括号里的内容换成空格（套着的括号跟着配对），函数名和括号留着
func blankArgs(s string, names map[string]bool) string {
	b := []byte(s)
	for i := 0; i < len(b); {
		c := b[i]
		if (('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')) && (i == 0 || !isIdentByte(b[i-1])) {
			j := i + 1
			for j < len(b) && isIdentByte(b[j]) {
				j++
			}
			if j < len(b) && b[j] == '(' && names[strings.ToLower(string(b[i:j]))] {
				depth, k := 0, j
				for ; k < len(b); k++ {
					if b[k] == '(' {
						depth++
					} else if b[k] == ')' {
						if depth--; depth == 0 {
							break
						}
					}
				}
				fillBlank(b, j+1, k)
				i = k + 1
				continue
			}
			i = j
			continue
		}
		i++
	}
	return string(b)
}

type cssDecl struct {
	line    int
	rawProp string
	prop    string
	val     string
}

func scanCSSDecls(src string, lineBase int) []cssDecl {
	s := blankCSS(src)
	var out []cssDecl
	start := 0
	for i := 0; i <= len(s); i++ {
		if i < len(s) && s[i] != '{' && s[i] != '}' && s[i] != ';' {
			continue
		}
		decl := s[start:i]
		atBrace := i < len(s) && s[i] == '{'
		declStart := start
		start = i + 1
		if atBrace { // 选择器、@media 这类条件、@keyframes 里的百分比
			continue
		}
		trimmed := strings.TrimSpace(decl)
		colon := strings.IndexByte(trimmed, ':')
		if trimmed == "" || trimmed[0] == '@' || colon <= 0 {
			continue
		}
		line := lineBase + strings.Count(s[:declStart+strings.Index(decl, trimmed)], "\n")
		rawProp := strings.TrimSpace(trimmed[:colon])
		val := strings.TrimSpace(reImportant.ReplaceAllString(trimmed[colon+1:], ""))
		out = append(out, cssDecl{
			line:    line,
			rawProp: rawProp,
			prop:    strings.ToLower(rawProp),
			val:     val,
		})
	}
	return out
}

func extractCSSVarDefs(src string) map[string]bool {
	defs := map[string]bool{}
	for _, d := range scanCSSDecls(src, 1) {
		if strings.HasPrefix(d.rawProp, "--") {
			defs[d.rawProp] = true
		}
	}
	return defs
}

// lintTokenStyles 查一份样式表（或 <style> 里的内容），返回违规的行和原因。lineBase 是这段内容在文件里从第几行开始（从 1 起）。
func lintTokenStyles(src string, lineBase int) []styleIssue {
	var out []styleIssue
	for _, d := range scanCSSDecls(src, lineBase) {
		for _, msg := range lintDecl(d.prop, d.val) {
			out = append(out, styleIssue{d.line, d.prop + ": " + d.val + "：" + msg})
		}
	}
	return out
}

// lintCSSVarRefs 校验样式表引用的所有 var(--xxx) 是否已在 defined 或同文件自定义属性中声明。
func lintCSSVarRefs(src string, lineBase int, defined map[string]bool) []styleIssue {
	decls := scanCSSDecls(src, lineBase)
	local := map[string]bool{}
	for _, d := range decls {
		if strings.HasPrefix(d.rawProp, "--") {
			local[d.rawProp] = true
		}
	}
	var out []styleIssue
	for _, d := range decls {
		for _, m := range reVarName.FindAllStringSubmatch(d.val, -1) {
			name := m[1]
			if !defined[name] && !local[name] {
				out = append(out, styleIssue{d.line, d.rawProp + ": " + d.val + "：未定义 CSS 变量 var(" + name + ")"})
			}
		}
	}
	return out
}

// lintDecl 查一条声明，返回原因（没问题返回空）。
func lintDecl(prop, val string) []string {
	var msgs []string
	add := func(format string, a ...any) { msgs = append(msgs, fmt.Sprintf(format, a...)) }
	custom := strings.HasPrefix(prop, "--")
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(prop, p) {
				return true
			}
		}
		return false
	}
	// var(--名字) 拿掉；带备用值的 var(--x, 12px) 不拿，备用值照样查。现写颜色、曲线函数括号里的不再逐个查
	rest := blankArgs(reVarRef.ReplaceAllString(val, " "), argFuncs)
	idents := cssIdents(rest)

	// 颜色：色值和现写颜色的函数哪个属性都查，颜色名在跟颜色有关的属性里查
	for _, m := range reHexColor.FindAllString(val, -1) {
		add("裸的色值 %s，颜色用 tokens.css 里的名字", m)
	}
	colorish := custom || has("color", "background", "border", "outline", "shadow", "fill", "stroke", "filter", "mask", "column-rule", "text-decoration", "text-emphasis")
	for _, id := range idents {
		if id.fn && cssColorFuncs[id.name] {
			add("现写的颜色 %s()，混色、半透明先在 tokens.css 里起名字", id.name)
		}
		if colorish && !id.fn && cssNamedColors[id.name] {
			add("颜色名 %s，颜色用 tokens.css 里的名字", id.name)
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
	curves := func() {
		for _, id := range idents {
			if (id.fn && curveFuncs[id.name]) || (!id.fn && curveWords[id.name]) {
				add("曲线 %s 要用 var(--ease-…)", id.name+map[bool]string{true: "()"}[id.fn])
			}
		}
	}
	weights := func(alsoNormal bool) {
		for _, id := range idents {
			if !id.fn && (weightWords[id.name] || (alsoNormal && id.name == "normal")) {
				add("字重 %s 要用 var(--fw-…)", id.name)
			}
		}
	}

	switch {
	case prop == "transition" || strings.HasPrefix(prop, "transition-") || prop == "animation" || strings.HasPrefix(prop, "animation-"):
		for _, n := range nums {
			if (n.unit == "s" || n.unit == "ms") && n.v != 0 {
				add("时长 %s 要用 var(--dur-…)", n.text)
			}
		}
		curves()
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
				add("%s 是表里有名字的尺寸，要用 %s", n.text, tok)
			}
		}
	case prop == "width" || prop == "min-width" || prop == "max-width" || prop == "inline-size" || prop == "min-inline-size" || prop == "max-inline-size":
		for _, n := range nums {
			if tok, ok := tokenWidths[n.v]; ok && n.unit == "px" {
				add("%s 是表里有名字的尺寸，要用 %s", n.text, tok)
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
		if prop == "font-weight" || prop == "font" || custom {
			weights(prop == "font-weight")
		}
		if prop == "font-size" || prop == "font" {
			for _, id := range idents {
				if !id.fn && fontSizeWords[id.name] {
					add("字号 %s 要用 var(--fs-…)", id.name)
				}
			}
		}
		if custom {
			curves()
		}
	}
	return msgs
}

type htmlStyleChunk struct {
	src      string
	lineBase int
}

func htmlStyleChunks(html string) []htmlStyleChunk {
	b := []byte(html)
	for _, m := range reHTMLSkip.FindAllStringIndex(html, -1) {
		fillBlank(b, m[0], m[1])
	}
	clean := string(b)
	var chunks []htmlStyleChunk
	for _, m := range reStyleTag.FindAllStringSubmatchIndex(clean, -1) {
		chunks = append(chunks, htmlStyleChunk{clean[m[2]:m[3]], 1 + strings.Count(clean[:m[2]], "\n")})
	}
	for _, m := range reStyleAttr.FindAllStringSubmatchIndex(clean, -1) {
		v := clean[m[2]+1 : m[3]-1] // 去掉引号
		chunks = append(chunks, htmlStyleChunk{v + ";", 1 + strings.Count(clean[:m[2]], "\n")})
	}
	return chunks
}

// lintHTMLStyles 查 HTML 里的 <style> 和 style="…"（HTML 注释和 <script> 里面的不算）。
func lintHTMLStyles(html string) []styleIssue {
	var out []styleIssue
	for _, ch := range htmlStyleChunks(html) {
		out = append(out, lintTokenStyles(ch.src, ch.lineBase)...)
	}
	return out
}

// lintHTMLVarRefs 查 HTML 里的 <style> 和 style="…" 是否引用了未定义的 CSS 变量。
func lintHTMLVarRefs(html string, defined map[string]bool) []styleIssue {
	chunks := htmlStyleChunks(html)
	if len(chunks) == 0 {
		return nil
	}
	merged := map[string]bool{}
	maps.Copy(merged, defined)
	for _, ch := range chunks {
		maps.Copy(merged, extractCSSVarDefs(ch.src))
	}
	var out []styleIssue
	for _, ch := range chunks {
		out = append(out, lintCSSVarRefs(ch.src, ch.lineBase, merged)...)
	}
	return out
}

// uiStyleRoots 这条检查管的范围：外壳页、脚本、样式表。ui 根下另有配色（themes.css）、字体（fonts/）、图片（img/），
// 不在范围里：配色和字体本来就是写数值的地方，只取它们定义的变量名。
var uiStyleRoots = []string{"ui/index.html", "ui/js", "ui/styles"}

// walkUIStyleFiles 依次走 uiStyleRoots 里的每个文件。
func walkUIStyleFiles(fn func(p string) error) error {
	for _, root := range uiStyleRoots {
		if err := fs.WalkDir(uiFS, root, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil || d.IsDir() {
				return werr
			}
			return fn(p)
		}); err != nil {
			return err
		}
	}
	return nil
}

// collectNextCSSVarDefs 收集 themes.css、fonts/*.css、ui/styles 顶层公共样式表与 ui/js 中
// setProperty 动态注入的自定义属性（global），以及 ui/styles 各子目录样式表自己定义的局部变量（byDir）。
func collectNextCSSVarDefs() (global map[string]bool, byDir map[string]map[string]bool, err error) {
	global = map[string]bool{}
	byDir = map[string]map[string]bool{}
	addCSS := func(p string, dst map[string]bool) error {
		b, rerr := fs.ReadFile(uiFS, p)
		if rerr != nil {
			return rerr
		}
		maps.Copy(dst, extractCSSVarDefs(string(b)))
		return nil
	}
	if err := addCSS("ui/themes.css", global); err != nil {
		return nil, nil, err
	}
	if err := fs.WalkDir(uiFS, "ui/fonts", func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() || path.Ext(p) != ".css" {
			return werr
		}
		return addCSS(p, global)
	}); err != nil {
		return nil, nil, err
	}
	if err := walkUIStyleFiles(func(p string) error {
		switch path.Ext(p) {
		case ".css":
			if path.Dir(p) == "ui/styles" {
				return addCSS(p, global)
			}
			dir := path.Dir(p)
			if byDir[dir] == nil {
				byDir[dir] = map[string]bool{}
			}
			return addCSS(p, byDir[dir])
		case ".js":
			b, rerr := fs.ReadFile(uiFS, p)
			if rerr != nil {
				return rerr
			}
			for _, m := range reJSSetProp.FindAllStringSubmatch(string(b), -1) {
				global[m[1]] = true
			}
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	return global, byDir, nil
}

func TestNextStylesUseTokens(t *testing.T) {
	globalDefs, dirDefs, err := collectNextCSSVarDefs()
	if err != nil {
		t.Fatal(err)
	}
	if len(globalDefs) < 50 {
		t.Fatalf("只收集到 %d 个 CSS 自定义属性，themes.css / tokens.css 路径不对？", len(globalDefs))
	}

	css, html := 0, 0
	err = walkUIStyleFiles(func(p string) error {
		ext := path.Ext(p)
		if ext != ".css" && ext != ".html" {
			return nil
		}
		b, err := fs.ReadFile(uiFS, p)
		if err != nil {
			return err
		}
		allowed := globalDefs
		if extra := dirDefs[path.Dir(p)]; len(extra) > 0 {
			allowed = maps.Clone(globalDefs)
			maps.Copy(allowed, extra)
		}
		var issues []styleIssue
		if ext == ".css" {
			if p != "ui/styles/tokens.css" {
				css++
				issues = lintTokenStyles(string(b), 1)
			}
			issues = append(issues, lintCSSVarRefs(string(b), 1, allowed)...)
		} else {
			html++
			issues = lintHTMLStyles(string(b))
			issues = append(issues, lintHTMLVarRefs(string(b), allowed)...)
		}
		for _, is := range issues {
			t.Errorf("%s 第 %d 行 %s", strings.TrimPrefix(p, "ui/"), is.line, is.msg)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if css < 2 || html < 1 { // 至少 base.css、shell.css 和 index.html：路径写错了会一个都扫不到、白白通过
		t.Fatalf("只扫到 %d 个样式表、%d 个 html，uiStyleRoots 的路径不对？", css, html)
	}
}

// 检查本身的用例：该报的报够条数、该放过的放过、行号对得上。
func TestLintTokenStyles(t *testing.T) {
	bad := []struct {
		src string
		n   int
	}{
		{`.a { color: #fff; }`, 1},
		{`.a { background: rgb(0 0 0 / .5); }`, 1},
		{`.a { border-color: color-mix(in srgb, var(--text) 10%, transparent); }`, 1},
		{`.a { color: white; }`, 1},
		{`.a { --mine: red; }`, 1},
		{`.a { border-radius: 12px; }`, 1},
		{`.a { border-top-left-radius: calc(var(--r-bar) - 2px); }`, 1},
		{`.a { padding: 8px 16px; }`, 2},
		{`.a { margin-top: -4px; }`, 1},
		{`.a { gap: 6px; }`, 1},
		{`.a { font-size: 13px; }`, 1},
		{`.a { line-height: 1.5; }`, 1},
		{`.a { font-weight: 600; }`, 1},
		{`.a { font-weight: bold; }`, 1},
		{`.a { font: 600 13px/20px var(--font); }`, 3},
		{`.a { box-shadow: 0 2px 4px var(--x); }`, 2},
		{`.a { z-index: 5; }`, 1},
		{`.a { transition: opacity .2s; }`, 1},
		{`.a { transition: opacity var(--dur-in) ease-out; }`, 1},
		{`.a { animation: x var(--dur-in) cubic-bezier(.2, .7, .2, 1) both; }`, 1},
		{`.a { transition-delay: 30ms; }`, 1},
		{`.a { opacity: .45; }`, 1},
		{`.a { opacity: 70%; }`, 1},
		{`.a { height: 40px; }`, 1},
		{`.a { min-height: 52px; }`, 1},
		{`.a { width: 1080px; }`, 1},
		{`.a { width: 16px; height: 16px; }`, 2},
		{`.a { width: 46px; }`, 1},
		{`.a { --mine: 12px; }`, 1},
		{`.a { padding: var(--x, 12px); }`, 1},
		{`@media (min-width: 900px) { .a { padding: 3px } }`, 1},
		{`.a { & .b { margin: 2px; } }`, 1},
		// 函数的第一个参数里的颜色
		{`.a { background: linear-gradient(white, transparent); }`, 1},
		{`.a { filter: drop-shadow(black 0 2px 4px); }`, 1},
		{`.a { mask-image: linear-gradient(to right, transparent, black var(--sp-24)); }`, 1},
		{`.a { box-shadow: 0 0 0 1px rgb(0 0 0 / .1), inset 0 0 0 1px hsl(0 0% 0%); }`, 2},
		// 字符串里的 /* 不吞掉后面的规则；url() 抹完不影响后面
		{`.a::after { content: "/*"; color: #fff; } /* 注释 */`, 1},
		{`.a { background: url(x.png) red; }`, 1},
		// 自己起的变量里的曲线、字重；字号关键字
		{`.a { --e: ease-out; }`, 1},
		{`.a { --e: cubic-bezier(.2, .7, .2, 1); }`, 1},
		{`.a { --fw: bold; }`, 1},
		{`.a { font-size: small; }`, 1},
		{`.a { font: larger var(--font); }`, 1},
	}
	for _, c := range bad {
		got := lintTokenStyles(c.src, 1)
		if len(got) != c.n {
			t.Errorf("应报 %d 条，报了 %d 条：%s → %v", c.n, len(got), c.src, got)
		}
		t.Logf("%s → %v", c.src, got)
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
		`.a { width: 47px; height: 17px; top: 40px; left: -8px; transform: translateY(5px); }`,
		`.a { width: var(--ico); height: var(--ico); } .b { width: var(--w-winkey); }`,
		`.a { opacity: 0; } .b { opacity: var(--op-disabled); } .c { opacity: 1; }`,
		`.a { font: var(--fw-medium) var(--fs-text)/var(--lh-text) var(--font); }`,
		`.a { line-height: normal; font-weight: inherit; font: inherit; font-size: var(--fs-small); }`,
		`@keyframes k { from { opacity: 0 } 50% { transform: translateX(-6px) } to { opacity: 1 } }`,
		`.a::after { content: "#fff 12px; color: red"; }`,
		`.a::after { content: "/*"; } .b { display: block; } /* x */`,
		`.a:hover { color: currentColor; } #app { display: flex; }`,
		`/* color: #fff; padding: 3px; */ .a { display: block; }`,
		`.a { background: url("x#fff.png") center / cover no-repeat; }`,
		`.a { background: url(a/b-white.png) center; }`,
		`.a { mask-image: linear-gradient(to right, transparent, var(--mask) var(--sp-24)); }`,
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
	// HTML：<style> 和 style="…" 都查，注释和 <script> 里的不算
	html := "<!doctype html>\n<head>\n<style>\n.a { color: var(--text); }\n.b { gap: 5px; }\n</style>\n</head>\n<body><div style=\"padding: 2px\"></div>\n" +
		"<!-- <div style=\"padding: 3px\"></div> -->\n<script>const s = '<style>.x { gap: 5px }</style><b style=\"margin: 4px\">';</script>\n</body>\n"
	got := lintHTMLStyles(html)
	if len(got) != 2 || got[0].line != 5 || got[1].line != 8 {
		t.Errorf("html 里的 <style> 和 style=\"…\"：%v", got)
	}

	// 未定义 CSS 变量：拦截拼写错误与未定义 var(--no-such-token)，放过已定义及局部自定义属性
	defined := map[string]bool{"--text": true, "--accent": true}
	badRefs := `.a {
  color: var(--text);
  border-color: var(--no-such-token);
  background: var(--missing, var(--accent));
}
`
	varGot := lintCSSVarRefs(badRefs, 1, defined)
	if len(varGot) != 2 || varGot[0].line != 3 || !strings.Contains(varGot[0].msg, "--no-such-token") || varGot[1].line != 4 || !strings.Contains(varGot[1].msg, "--missing") {
		t.Errorf("未定义 CSS 变量未按预期拦截：%v", varGot)
	}
	goodRefs := `/* var(--no-such-token) */
.a {
  --local-bg: var(--accent);
  color: var(--text);
  background: var(--local-bg);
  content: "var(--no-such-token)";
}
`
	if got := lintCSSVarRefs(goodRefs, 1, defined); len(got) != 0 {
		t.Errorf("已定义与局部 CSS 变量不该误报：%v", got)
	}
	badHTML := "<!doctype html>\n<style>\n.a { color: var(--no-such-token); }\n</style>\n<div style=\"color: var(--text)\"></div>\n<!-- <div style=\"color: var(--no-such-token)\"></div> -->\n"
	if hGot := lintHTMLVarRefs(badHTML, defined); len(hGot) != 1 || hGot[0].line != 3 || !strings.Contains(hGot[0].msg, "--no-such-token") {
		t.Errorf("HTML 未定义 CSS 变量检查不对：%v", hGot)
	}
}
