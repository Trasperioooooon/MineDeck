// Package themes 只含测试：校验前端配色方案（internal/web/ui/themes.css）的 WCAG 对比度。
// 不依赖 Windows 专属代码，任何平台都能跑：go test ./internal/themes/
package themes

import (
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

type rgba struct{ r, g, b, a float64 }

var (
	reComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	reBlock   = regexp.MustCompile(`((?:\[data-[^{]+)|:root)\s*\{([^}]*)\}`)
	reVar     = regexp.MustCompile(`(--[\w-]+)\s*:\s*([^;]+);`)
	reScheme  = regexp.MustCompile(`^\[data-scheme="(\w+)"\]\[data-theme="(light|dark)"\]$`)
	reAccent  = regexp.MustCompile(`^\[data-accent="(\w+)"\]\[data-theme="(light|dark)"\]$`)
	reHex     = regexp.MustCompile(`^#([0-9a-f]{3}|[0-9a-f]{6})$`)
	reRGB     = regexp.MustCompile(`^rgba?\(([^)]+)\)$`)
)

func parseColor(s string) (rgba, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if m := reHex.FindStringSubmatch(s); m != nil {
		h := m[1]
		if len(h) == 3 {
			h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
		}
		v, _ := strconv.ParseUint(h, 16, 32)
		return rgba{float64(v >> 16 & 255), float64(v >> 8 & 255), float64(v & 255), 1}, nil
	}
	if m := reRGB.FindStringSubmatch(s); m != nil {
		p := strings.Split(m[1], ",")
		if len(p) < 3 {
			return rgba{}, fmt.Errorf("颜色分量不足: %s", s)
		}
		f := make([]float64, 4)
		f[3] = 1
		for i := range p {
			v, err := strconv.ParseFloat(strings.TrimSpace(p[i]), 64)
			if err != nil {
				return rgba{}, fmt.Errorf("无法解析颜色: %s", s)
			}
			f[i] = v
		}
		return rgba{f[0], f[1], f[2], f[3]}, nil
	}
	return rgba{}, fmt.Errorf("无法解析颜色: %s", s)
}

// over 把半透明前景 alpha 合成到不透明背景上。
func over(fg, bg rgba) rgba {
	a := fg.a
	return rgba{fg.r*a + bg.r*(1-a), fg.g*a + bg.g*(1-a), fg.b*a + bg.b*(1-a), 1}
}

func luminance(c rgba) float64 {
	ch := func(v float64) float64 {
		v /= 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.r) + 0.7152*ch(c.g) + 0.0722*ch(c.b)
}

func ratio(x, y rgba) float64 {
	a, b := luminance(x), luminance(y)
	if a < b {
		a, b = b, a
	}
	return (a + 0.05) / (b + 0.05)
}

type palette map[string]string

// color 取令牌的颜色；以 # 开头的是字面色值（app.css 里 color-mix 用到的 #000 等）。
func (p palette) color(k string) (rgba, error) {
	v := p[k]
	if strings.HasPrefix(k, "#") {
		v = k
	}
	c, err := parseColor(v)
	if err != nil {
		return rgba{}, fmt.Errorf("%s: %w", k, err)
	}
	return c, nil
}

// pair 计算 c.fg 叠在 c.bg 上的对比度：bg 半透明时先合成到 base 上；
// c.mix 非空时再按 c.pct 的比例把 mix 色混进去（对应 app.css 里的 color-mix(in srgb, mix pct%, bg)）。
func (p palette) pair(c check) (float64, error) {
	b, err := p.color(c.bg)
	if err != nil {
		return 0, err
	}
	if b.a < 1 {
		under, err := p.color(c.base)
		if err != nil {
			return 0, err
		}
		b = over(b, under)
	}
	if c.mix != "" {
		m, err := p.color(c.mix)
		if err != nil {
			return 0, err
		}
		b = over(rgba{m.r, m.g, m.b, c.pct}, b)
	}
	f, err := p.color(c.fg)
	if err != nil {
		return 0, err
	}
	if f.a < 1 {
		f = over(f, b)
	}
	return ratio(f, b), nil
}

type check struct {
	fg, bg, base string
	min          float64
	mix          string  // 可选：混入背景的颜色（令牌或字面色值）
	pct          float64 // mix 的比例（0–1）
}

// 与 design-system/MASTER.md「配色方案」一节的约定一致：正文 / 小字 ≥ 4.5，图形 ≥ 3。
// mode 用于只按明暗区分的派生色（如标签页轨道 --track，见 app.css）。
func schemeChecks(mode string) []check {
	surfaces := []string{"--bg", "--surface", "--chrome", "--overlay"}
	var cs []check
	for _, s := range append(append([]string{}, surfaces...), "--surface-2") {
		cs = append(cs, check{fg: "--text", bg: s, min: 4.5})
	}
	for _, s := range surfaces {
		cs = append(cs, check{fg: "--muted", bg: s, min: 4.5})
	}
	cs = append(cs,
		check{fg: "--text", bg: "--accent-subtle", base: "--chrome", min: 4.5}, // 当前导航项
		check{fg: "--text", bg: "--hover", base: "--chrome", min: 4.5},
		check{fg: "--on-danger", bg: "--danger-solid", min: 4.5},
		check{fg: "--on-danger", bg: "--danger-solid-hov", min: 4.5},
	)
	for _, k := range []string{"success", "warning", "danger"} {
		for _, s := range []string{"--surface", "--bg"} {
			cs = append(cs, check{fg: "--" + k + "-text", bg: s, min: 4.5}, check{fg: "--" + k + "-text", bg: "--" + k + "-subtle", base: s, min: 4.5})
		}
	}
	for _, k := range []string{"fg", "cmd", "warn", "err"} {
		cs = append(cs, check{fg: "--term-" + k, bg: "--term-bg", min: 4.5})
	}
	// v5：凸起控件（次要按钮、下拉、分段的底）与输入框上的文字
	for _, s := range []string{"--control", "--control-hov", "--control-act", "--field"} {
		cs = append(cs, check{fg: "--text", bg: s, min: 4.5})
	}
	for _, s := range []string{"--control", "--field", "--surface-2"} {
		cs = append(cs, check{fg: "--muted", bg: s, min: 4.5}) // 按钮里的次要字、输入框占位符
	}
	// 标签页 / 分段控件的凹陷轨道：浅色 = 正文色 6% 混进页面底，深色 = 黑 30% 混进页面底（同 app.css 的 --track）
	track := check{bg: "--bg", mix: "--text", pct: .06}
	if mode == "dark" {
		track = check{bg: "--bg", mix: "#000000", pct: .30}
	}
	for _, fg := range []string{"--text", "--muted"} {
		t := track
		t.fg, t.min = fg, 4.5
		cs = append(cs, t)
	}
	cs = append(cs,
		check{fg: "--danger-text", bg: "--control", min: 4.5},                    // 列表里的危险按钮（红字）
		check{fg: "--text", bg: "--hover", base: "--surface", min: 4.5},          // 第三级按钮、菜单项悬停（卡片上 / 浮层上）
		check{fg: "--text", bg: "--hover", base: "--bg", min: 4.5},               // 第三级按钮悬停（页面底上）
		check{fg: "--muted", bg: "--surface", mix: "--text", pct: .07, min: 4.5}, // 徽标、已停止的状态胶囊
		check{fg: "--muted", bg: "--bg", mix: "--text", pct: .06, min: 4.5},      // 分组标题旁的计数
		check{fg: "--warning-text", bg: "--overlay", min: 4.5},                   // 吸底保存条里的「运行中：保存后需重启生效」
		check{fg: "--danger-text", bg: "--overlay", min: 4.5},                    // 菜单里的危险项
	)
	return append(cs, accentChecks()...)
}

func accentChecks() []check {
	var cs []check
	for _, s := range []string{"--bg", "--surface", "--chrome", "--overlay"} {
		cs = append(cs, check{fg: "--accent-text", bg: s, min: 4.5})
	}
	return append(cs,
		check{fg: "--accent-text", bg: "--accent-subtle", base: "--surface", min: 4.5},
		check{fg: "--muted", bg: "--accent-subtle", base: "--surface", min: 4.5}, // 选中版本行的类型 / 发布日期副行
		check{fg: "--on-accent", bg: "--accent-solid", min: 4.5},
		check{fg: "--on-accent", bg: "--accent-solid-hov", min: 4.5},
		check{fg: "--accent", bg: "--surface", min: 3},
		check{fg: "--accent", bg: "--bg", min: 3},
		// v5
		check{fg: "--accent-text", bg: "--control", min: 4.5},
		check{fg: "--text", bg: "--accent-subtle", base: "--surface", min: 4.5},        // 选中行、菜单当前项
		check{fg: "--text", bg: "--surface", mix: "--accent", pct: .06, min: 4.5},      // 选中的单选卡 / 核心卡
		check{fg: "--muted", bg: "--surface", mix: "--accent", pct: .06, min: 4.5},     // 同上，卡片里的说明
		check{fg: "--accent-text", bg: "--surface", mix: "--accent", pct: .12, min: 3}, // 设置行左侧的图标瓦片（图形）
	)
}

// defaultScheme 是默认配色方案（index.html、app.js 的默认值与它一致，见 TestSchemeListsInSync）。
const defaultScheme = "craft"

// v5 起每个方案 × 明暗都必须定义的层级令牌（app.css 直接引用，缺了会回退到别的方案的值）。
var v5Tokens = []string{"--control", "--control-hov", "--control-act", "--field", "--shadow-rgb"}

// parseThemes 解析 themes.css，返回 方案 → 明暗 → 变量，以及 强调色 → 明暗 → 变量。
func parseThemes(t *testing.T) (schemes, accents map[string]map[string]palette) {
	t.Helper()
	raw, err := os.ReadFile("../web/ui/themes.css")
	if err != nil {
		t.Fatal(err)
	}
	css := reComment.ReplaceAllString(string(raw), "")
	schemes = map[string]map[string]palette{}
	accents = map[string]map[string]palette{}
	for _, m := range reBlock.FindAllStringSubmatch(css, -1) {
		sel := strings.TrimSpace(m[1])
		vars := palette{}
		for _, v := range reVar.FindAllStringSubmatch(m[2], -1) {
			vars[v[1]] = strings.TrimSpace(v[2])
		}
		if s := reScheme.FindStringSubmatch(sel); s != nil {
			if schemes[s[1]] == nil {
				schemes[s[1]] = map[string]palette{}
			}
			schemes[s[1]][s[2]] = vars
		} else if a := reAccent.FindStringSubmatch(sel); a != nil {
			if accents[a[1]] == nil {
				accents[a[1]] = map[string]palette{}
			}
			accents[a[1]][a[2]] = vars
		}
	}
	return schemes, accents
}

func TestThemeContrast(t *testing.T) {
	schemes, accents := parseThemes(t)
	if len(schemes) < 7 || len(accents) < 8 {
		t.Fatalf("解析到的方案 / 强调色数量异常：%d / %d", len(schemes), len(accents))
	}
	if _, ok := schemes[defaultScheme]; !ok {
		t.Fatalf("缺少默认方案 %s", defaultScheme)
	}
	n := 0
	run := func(ctx string, p palette, cs []check) {
		for _, c := range cs {
			n++
			r, err := p.pair(c)
			if err != nil {
				t.Errorf("%s: %v", ctx, err)
				continue
			}
			if r < c.min {
				on := c.bg
				if c.base != "" {
					on += "@" + c.base
				}
				if c.mix != "" {
					on = fmt.Sprintf("%s 混入 %.0f%% %s", on, c.pct*100, c.mix)
				}
				t.Errorf("%s: %s 叠在 %s 上对比度 %.2f < %.1f", ctx, c.fg, on, r, c.min)
			}
		}
	}
	for name, modes := range schemes {
		for _, mode := range []string{"light", "dark"} {
			base, ok := modes[mode]
			if !ok {
				t.Errorf("方案 %s 缺少 %s 模式", name, mode)
				continue
			}
			for _, k := range v5Tokens {
				if _, ok := base[k]; !ok {
					t.Errorf("方案 %s/%s 缺少令牌 %s", name, mode, k)
				}
			}
			run(name+"/"+mode, base, schemeChecks(mode))
			for acc, am := range accents {
				merged := palette{}
				for k, v := range base {
					merged[k] = v
				}
				for k, v := range am[mode] {
					merged[k] = v
				}
				run(name+"/"+mode+"+"+acc, merged, accentChecks())
			}
		}
	}
	t.Logf("校验 %d 个方案 × 2 模式 + %d 种强调色，共 %d 组对比度", len(schemes), len(accents), n)
}

// index.html（首帧前落属性）与 app.js（「设置 → 外观」的方案卡）各有一份方案列表与默认值：
// 两份列表都必须与 themes.css 里定义的方案一一对应，默认值都必须是 defaultScheme。
func TestSchemeListsInSync(t *testing.T) {
	schemes, _ := parseThemes(t)
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile("../web/ui/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	ids := func(list string, re *regexp.Regexp) []string {
		var out []string
		for _, m := range re.FindAllStringSubmatch(list, -1) {
			out = append(out, m[1])
		}
		return out
	}
	same := func(where string, got []string) {
		t.Helper()
		seen := map[string]bool{}
		for _, id := range got {
			if _, ok := schemes[id]; !ok {
				t.Errorf("%s 列出了 themes.css 里没有的方案 %s", where, id)
			}
			seen[id] = true
		}
		for id := range schemes {
			if !seen[id] {
				t.Errorf("%s 缺少方案 %s", where, id)
			}
		}
	}
	// 旧界面和新界面（next/）的 index.html 各有一份首帧以前落属性的脚本，写法一样
	for _, name := range []string{"index.html", "next/index.html"} {
		html := read(name)
		if m := regexp.MustCompile(`var SCHEMES = \[([^\]]*)\]`).FindStringSubmatch(html); m == nil {
			t.Errorf("%s 里找不到 SCHEMES 列表", name)
		} else {
			same(name, ids(m[1], regexp.MustCompile(`"(\w+)"`)))
		}
		for _, re := range []string{`get\("amh_scheme", "(\w+)"\)`, `SCHEMES\.indexOf\(scheme\) < 0\) scheme = "(\w+)"`} {
			if m := regexp.MustCompile(re).FindStringSubmatch(html); m == nil || m[1] != defaultScheme {
				t.Errorf("%s 的默认方案应为 %s：%v", name, defaultScheme, m)
			}
		}
	}
	for _, file := range []string{"app.js", "next/js/pages/settings/appearance.js"} {
		js := read(file)
		if m := regexp.MustCompile(`(?s)const SCHEMES = \[(.*?)\];`).FindStringSubmatch(js); m == nil {
			t.Errorf("%s 里找不到 SCHEMES 列表", file)
		} else {
			got := ids(m[1], regexp.MustCompile(`id: "(\w+)"`))
			same(file, got)
			if len(got) == 0 || got[0] != defaultScheme {
				t.Errorf("%s 的方案列表应以默认方案 %s 开头：%v", file, defaultScheme, got)
			}
		}
		if m := regexp.MustCompile(`scheme: d\.scheme \|\| "(\w+)"`).FindStringSubmatch(js); m == nil || m[1] != defaultScheme {
			t.Errorf("%s 读取外观时的默认方案应为 %s：%v", file, defaultScheme, m)
		}
	}
}

// 原生窗口在页面画出来之前用的默认底色（webviewbg_windows.go，用户还没上报过界面底色时用）
// 必须等于默认方案的标题栏色 --chrome，否则冷启动会先闪一下别的颜色。
func TestDefaultWindowBackground(t *testing.T) {
	schemes, _ := parseThemes(t)
	src, err := os.ReadFile("../../cmd/minedeck/webviewbg_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	for mode, name := range map[string]string{"light": "defaultChromeLight", "dark": "defaultChromeDark"} {
		m := regexp.MustCompile(name + `\s*=\s*"(#[0-9a-f]{6})"`).FindSubmatch(src)
		if m == nil {
			t.Errorf("webviewbg_windows.go 里找不到 %s", name)
			continue
		}
		if want := schemes[defaultScheme][mode]["--chrome"]; string(m[1]) != want {
			t.Errorf("%s = %s，应与方案 %s/%s 的 --chrome（%s）一致", name, m[1], defaultScheme, mode, want)
		}
	}
}

// ---------- 新界面（next/styles/tokens.css）的派生色 ----------
// 和上面旧界面的检查分开跑：旧界面并存期间还在用 themes.css 的那些颜色，新界面的派生色不合进旧的调色板，
// 旧的检查照旧只看旧界面的写法。新界面的调色板是「方案的令牌 + tokens.css 里算出来的派生色」，同名的以派生色为准（同 CSS）。

// nextChecks 新界面要核对的几对（MASTER 第 2.4 节）。派生色的混法不在这里抄，从 tokens.css 读出来算，改了 tokens.css 这里跟着变。
func nextChecks() []check {
	cs := []check{
		check{fg: "--text", bg: "--col", base: "--surface", min: 4.5},  // 面板里的栏：正文
		check{fg: "--muted", bg: "--col", base: "--surface", min: 4.5}, // 面板里的栏：次要字
		// 阶段 2 第二批：共用件
		check{fg: "--text", bg: "--hover-act", base: "--surface", min: 4.5},        // 透明底行、图标按钮按下（面板上）
		check{fg: "--text", bg: "--hover-act", base: "--overlay", min: 4.5},        // 菜单项按下（浮层上）
		check{fg: "--text", bg: "--hover-act", base: "--bg", min: 4.5},             // 透明底按钮按下（页面底上）
		check{fg: "--danger-text", bg: "--hover-act", base: "--overlay", min: 4.5}, // 菜单危险项按下
		check{fg: "--danger-text", bg: "--danger-subtle-hov", base: "--surface", min: 4.5},
		// 阶段 2 第三批：首页
		check{fg: "--text", bg: "--tile-bg", base: "--bg", min: 4.5},          // 「其他」小块：正文
		check{fg: "--muted", bg: "--tile-bg", base: "--bg", min: 4.5},         // 「其他」小块：次要字
		check{fg: "--text", bg: "--nrow-bg", base: "--col", min: 4.5},         // 提示行与赞赏按钮：正文
		check{fg: "--muted", bg: "--nrow-bg", base: "--col", min: 4.5},        // 提示行：次要字
		check{fg: "--warning-text", bg: "--nrow-bg", base: "--col", min: 4.5}, // 提示行：警告字
		check{fg: "--danger-text", bg: "--nrow-bg", base: "--col", min: 4.5},  // 提示行：失败字
		check{fg: "--accent-text", bg: "--nrow-bg", base: "--col", min: 4.5},  // 提示行：进行中字
		// 阶段 3 到 6 并行开发：新派生色的核对只加在自己的分区里（并行约定第四节）
		// ---- 阶段 3：新建、导入、任务页 ----
		check{fg: "--text", bg: "--card-sub", min: 4.5},
		check{fg: "--muted", bg: "--card-sub", min: 4.5},
		check{fg: "--accent-text", bg: "--card-sub", min: 4.5},
		check{fg: "--warning-text", bg: "--card-sub", min: 4.5},
		check{fg: "--danger-text", bg: "--card-sub", min: 4.5},
		check{fg: "--muted", bg: "--tag-plain-bg", min: 4.5},
		// ---- 阶段 3 结束 ----
		// ---- 阶段 4：服务器详情页 ----
		{fg: "--term-fg", bg: "--term-field", base: "--term-bg", min: 4.5},
		{fg: "--term-fg", bg: "--term-field-hov", base: "--term-bg", min: 4.5},
		{fg: "--term-muted", bg: "--term-bg", min: 4.5},
		{fg: "--term-fg", bg: "--term-err-bg", base: "--term-bg", min: 4.5},
		{fg: "--term-fg", bg: "--term-warn-bg", base: "--term-bg", min: 4.5},
		{fg: "--term-muted", bg: "--term-pre-bg", base: "--term-bg", min: 4.5},
		// ---- 阶段 4 结束 ----
		// ---- 阶段 5：全局设置、引导页、下载与更新 ----
		check{fg: "--muted", bg: "--pill-off", base: "--surface", min: 4.5},
		// ---- 阶段 5 结束 ----
		// ---- 阶段 6：AI 助手面板、工具箱 ----

		// ---- 阶段 6 结束 ----
	}
	for _, core := range []string{
		"vanilla", "paper", "purpur", "leaves", "folia", "fabric",
		"forge", "neoforge", "mohist", "banner", "velocity", "waterfall", "unknown",
	} {
		bg := "--cover-" + core
		cs = append(cs,
			check{fg: "--text", bg: bg, base: "--surface", min: 4.5},
			check{fg: "--cover-meta", bg: bg, base: "--surface", min: 4.5},
		)
	}
	return cs
}

// nextExempt tokens.css 里带 data-theme 的选择器上、不进对比度检查的令牌，各写一句为什么。
// 新加一个派生色，要么在 nextChecks 里核对，要么加进这里说明（只做描边、投影、遮罩的）；两边都没有，测试会报。
var nextExempt = map[string]string{
	"--line-focus":    "聚焦的描边，图形，不承载字",
	"--line-danger":   "填错的描边，图形，不承载字",
	"--track-off":     "开关关着的轨道，图形",
	"--thumb":         "滚动条的细条，图形",
	"--thumb-hov":     "滚动条的细条（鼠标移上去），图形",
	"--glass":         "底部胶囊的半透明外壳：压在页面和壁纸上，上面图标的对比度等胶囊那一批定了样子再核",
	"--ring-border":   "细边（描边）",
	"--ring-selected": "选中框的细内框（描边）",
	"--ring-focus":    "输入框聚焦的光晕",
	"--ring-danger":   "填错的框的光晕",
	"--ring-key":      "键盘焦点环",
	"--elev-1":        "投影",
	"--elev-2":        "投影",
	"--elev-3":        "投影",
	"--elev-4":        "投影",
	"--scrim":         "弹窗的遮罩",
	// 阶段 2 第二批：共用件
	"--line-hover":     "下拉触发框等悬停与展开时的描边，不承载字",
	"--line-check":     "自绘勾选框未勾时的边框，不承载字",
	"--skeleton":       "骨架占位块，不承载字",
	"--skeleton-soft":  "骨架卡片底色，不承载字",
	"--key-ring-color": "键盘焦点环外圈描边，图形，不承载字",
	"--ring-held":      "条件没满足时的标红反馈框，图形，不承载字",
	// 阶段 2 第三批：首页
	"--av-vanilla":    "像素头像底色，纯图形瓦片，不承载字",
	"--av-paper":      "像素头像底色，纯图形瓦片，不承载字",
	"--av-purpur":     "像素头像底色，纯图形瓦片，不承载字",
	"--av-leaves":     "像素头像底色，纯图形瓦片，不承载字",
	"--av-folia":      "像素头像底色，纯图形瓦片，不承载字",
	"--av-fabric":     "像素头像底色，纯图形瓦片，不承载字",
	"--av-forge":      "像素头像底色，纯图形瓦片，不承载字",
	"--av-neoforge":   "像素头像底色，纯图形瓦片，不承载字",
	"--av-mohist":     "像素头像底色，纯图形瓦片，不承载字",
	"--av-banner":     "像素头像底色，纯图形瓦片，不承载字",
	"--av-velocity":   "像素头像底色，纯图形瓦片，不承载字",
	"--av-waterfall":  "像素头像底色，纯图形瓦片，不承载字",
	"--av-unknown":    "像素头像底色，纯图形瓦片，不承载字",
	"--cover-tools":   "封面条右上星标与更多图标槽半透明底，只放图标按钮，不承载正文",
	"--cover-checker": "封面条棋盘格暗纹，纯装饰，不承载字",
	"--bar-track":     "启动进度条底轨，图形，不承载字",
	"--line-accent":   "强调色浅边框，描边，不承载字",
	"--ring-av":       "像素头像细边与顶光，纯装饰，不承载字",
	"--ring-av-cover": "封面像素头像顶光，纯装饰，不承载字",
	// 阶段 3 到 6 并行开发：免检的派生色只加在自己的分区里（并行约定第四节）
	// ---- 阶段 3：新建、导入、任务页 ----
	"--mem-used":             "内存条与图例系统已占色块，图形，不承载字",
	"--mem-free":             "内存条与图例空闲底块，图形，不承载字",
	"--mem-free-ring":        "内存图例空闲块细内边，图形，不承载字",
	"--mem-bevel":            "内存条分配色块上下高光暗边，纯装饰",
	"--mem-knob-ring":        "内存滑块把手外圈隔断描边，图形，不承载字",
	"--line-selected-strong": "选中节点卡片与已有隧道行的描边，不承载字",
	"--line-dashed":          "未连接平台账号虚线占位框描边，不承载字",
	"--av-ov":                "服务器头像上传悬停半透明黑遮罩，仅放纯白相机图标，不承载正文",
	"--ring-play":            "新建向导玩法卡选中滑动框描边，图形，不承载字",
	"--step-dot":             "任务步骤待执行像素点，纯图形，不承载字",
	"--xp-cell":              "任务 30 格经验条未点亮格底色，图形，不承载字",
	// ---- 阶段 3 结束 ----
	// ---- 阶段 4：服务器详情页 ----
	"--pane-dim":       "扩展子页总开关关闭时覆盖下方 inert 设置区的半透明暗罩，不按常规可读正文核对",
	"--cover-kv-hov":   "封面条可点击数字块悬停底色（比常态更接近 --surface，正文对比度不降反升）",
	"--term-field-off": "停服时命令行禁用态底色，不按常规可用正文核对",
	"--term-border":    "终端内分割线与浮层描边，图形，不承载字",
	"--term-cmd-bg":    "终端发送图标按钮与补全高亮底色",
	"--term-cmd-hov":   "终端发送图标按钮悬停底色",
	"--term-err-ring":  "终端报错横幅内描边，图形，不承载字",
	"--term-warn-ring": "终端提醒横幅内描边，图形，不承载字",
	"--term-focus":     "终端命令行聚焦内描边，图形，不承载字",
	"--term-thumb":     "终端细滚动条滑块，图形，不承载字",
	"--term-thumb-hov": "终端细滚动条滑块悬停，图形，不承载字",
	"--warn-badge-bg":  "常驻提示计数胶囊底色（与 --warning-text 配对）",
	"--warn-badge-hov": "常驻提示计数胶囊悬停底色",
	// ---- 阶段 4 结束 ----
	// ---- 阶段 5：全局设置、引导页、下载与更新 ----
	"--surface-o":     "铺壁纸调卡片透明度时，弹窗与浮层还原的不透明 --surface 副本",
	"--surface-2-o":   "铺壁纸调卡片透明度时，弹窗与浮层还原的不透明 --surface-2 副本",
	"--col-o":         "铺壁纸调卡片透明度时，弹窗与浮层还原的不透明 --col 副本（与 --col 同混法）",
	"--surface-85":    "用户自选背景图时面板 15% 透明档位（下层为自选图片，不参与固定对比度计算）",
	"--surface-70":    "用户自选背景图时面板 30% 透明档位（下层为自选图片，不参与固定对比度计算）",
	"--surface-55":    "用户自选背景图时面板 45% 透明档位（下层为自选图片，不参与固定对比度计算）",
	"--surface-2-85":  "用户自选背景图时次级底色 15% 透明档位（下层为自选图片）",
	"--surface-2-70":  "用户自选背景图时次级底色 30% 透明档位（下层为自选图片）",
	"--surface-2-55":  "用户自选背景图时次级底色 45% 透明档位（下层为自选图片）",
	"--col-85":        "用户自选背景图时栏底色 15% 透明档位（下层为自选图片）",
	"--col-70":        "用户自选背景图时栏底色 30% 透明档位（下层为自选图片）",
	"--col-55":        "用户自选背景图时栏底色 45% 透明档位（下层为自选图片）",
	"--bg-scrim":      "用户自选背景图上的页面底色半透明遮罩层，不承载正文",
	"--line-dash":     "背景图虚线占位框边框，图形，不承载字",
	"--line-dash-hov": "背景图虚线占位框悬停边框，图形，不承载字",
	"--pv-dot":        "外观页配色预览缩略图里的小胶囊圆点，纯装饰，不承载字",
	"--ring-sw":       "外观页强调色色块细内框，描边，不承载字",
	"--ring-acc":      "外观页强调色滑动选中环，描边，不承载字",
	"--ring-bgi":      "外观页背景图预览框细内边，描边，不承载字",
	"--ring-bgi-hov":  "外观页背景图预览框悬停高光覆层，纯装饰，不承载字",
	"--ring-err":      "引导页未同意协议行内描红提示框，描边，不承载字",
	"--line-warn":     "警告态输入框描边，图形，不承载字",
	// ---- 阶段 5 结束 ----
	// ---- 阶段 6：AI 助手面板、工具箱 ----
	"--line-warning": "待确认卡片与皮肤撞槽行的警告描边，图形，不承载字",
	// ---- 阶段 6 结束 ----
}

type cssRule struct{ sel, body string }

// cssRules 拆出样式表里的规则（@supports、@media 里面的也拆出来）。sel 是选择器原文。
func cssRules(s string) []cssRule {
	var out []cssRule
	for i := 0; i < len(s); {
		open := strings.IndexByte(s[i:], '{')
		if open < 0 {
			break
		}
		open += i
		prelude := s[i:open]
		if k := strings.LastIndexByte(prelude, ';'); k >= 0 { // 前面是 @import 这类不带块的语句
			prelude = prelude[k+1:]
		}
		prelude = strings.TrimSpace(prelude)
		depth, j := 0, open
		for ; j < len(s); j++ {
			if s[j] == '{' {
				depth++
			} else if s[j] == '}' {
				if depth--; depth == 0 {
					break
				}
			}
		}
		if j >= len(s) {
			j = len(s) - 1
		}
		body := s[open+1 : j]
		if strings.HasPrefix(prelude, "@") {
			out = append(out, cssRules(body)...)
		} else {
			out = append(out, cssRule{prelude, body})
		}
		i = j + 1
	}
	return out
}

// colorMix 是 color-mix(in srgb, a pct%, b)：a、b 是 var(--x)、transparent 或字面色值。
type colorMix struct {
	a, b string
	pct  float64
}

var (
	reMix    = regexp.MustCompile(`^color-mix\(in srgb, (\S+) ([0-9.]+)%, (\S+)\)$`)
	reVarArg = regexp.MustCompile(`^var\((--[\w-]+)\)$`)
)

// nextDef tokens.css 里带 data-theme 的选择器上的一条声明，按源码的先后排（同一个名字后写的算数，同 CSS）。
type nextDef struct {
	mode, name, val string // mode：""（[data-theme]，两种都有）、"light"、"dark"
	mix             *colorMix
}

// parseNextTokens 解析 tokens.css 的内容，返回带 data-theme 的选择器上的令牌和认不出的地方。认不出的一律报出来，不跳过：
// 算出来的必须是实际生效的颜色。
//   - 带 data-theme 的选择器只认 [data-theme]、[data-theme="light"]、[data-theme="dark"] 三种写法（单引号、合并选择器、属性里带空格都报）；
//   - 别的选择器上不许有 color-mix（派生色要按所在元素的方案算，见 tokens.css 开头）；
//   - 值以 color-mix 开头的必须正好是 color-mix(in srgb, A n%, B)，n 在 0 到 100 之间，大小写也算；
//   - 每个令牌要么进 nextChecks，要么在 nextExempt 里说明免检；免检名单里写了、tokens.css 里却没有的也报。
func parseNextTokens(src string) (defs []nextDef, errs []string) {
	bad := func(format string, a ...any) { errs = append(errs, fmt.Sprintf(format, a...)) }
	checked := map[string]bool{}
	for _, c := range nextChecks() {
		checked[c.fg], checked[c.bg], checked[c.base] = true, true, true
	}
	seen := map[string]bool{}
	for _, r := range cssRules(reComment.ReplaceAllString(src, "")) {
		mode, ok := map[string]string{`[data-theme]`: "", `[data-theme="light"]`: "light", `[data-theme="dark"]`: "dark"}[r.sel]
		if !ok {
			if strings.Contains(r.sel, "data-theme") {
				bad("选择器 %q 认不出：只认 [data-theme]、[data-theme=\"light\"]、[data-theme=\"dark\"] 三种写法", r.sel)
			} else if strings.Contains(strings.ToLower(r.body), "color-mix") {
				bad("%s 上有 color-mix：派生色要声明在带 data-theme 的选择器上", r.sel)
			}
			continue
		}
		for _, d := range strings.Split(r.body, ";") {
			name, val, found := strings.Cut(d, ":")
			name, val = strings.TrimSpace(name), strings.TrimSpace(val)
			if !found || !strings.HasPrefix(name, "--") {
				continue // color-scheme 这类普通属性
			}
			def := nextDef{mode: mode, name: name, val: val}
			if strings.HasPrefix(strings.ToLower(val), "color-mix") {
				m := reMix.FindStringSubmatch(val)
				if m == nil {
					bad("%s 认不出混法（只认小写的 color-mix(in srgb, A n%%, B)）：%s", name, val)
					continue
				}
				pct, err := strconv.ParseFloat(m[2], 64)
				if err != nil || pct < 0 || pct > 100 {
					bad("%s 的比例不对：%s", name, val)
					continue
				}
				def.mix = &colorMix{a: m[1], b: m[3], pct: pct / 100}
			}
			if !checked[name] && nextExempt[name] == "" {
				bad("%s 既不在对比度检查里（nextChecks），也没在免检名单里（nextExempt）说明", name)
			}
			seen[name] = true
			defs = append(defs, def)
		}
	}
	for name := range nextExempt {
		if !seen[name] {
			bad("免检名单里的 %s 在带 data-theme 的选择器上已经没有了，从 nextExempt 里拿掉", name)
		}
	}
	return defs, errs
}

// nextTokens 读真的 tokens.css，认不出的地方报错。
func nextTokens(t *testing.T) []nextDef {
	t.Helper()
	raw, err := os.ReadFile("../web/ui/next/styles/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	defs, errs := parseNextTokens(string(raw))
	for _, e := range errs {
		t.Errorf("tokens.css：%s", e)
	}
	if len(defs) == 0 {
		t.Fatal("tokens.css 里没解析到带 data-theme 的令牌")
	}
	return defs
}

// nextPalette 一套方案（已经合上强调色覆盖）在 mode 下的新界面调色板：方案的令牌加上算出来的派生色。
// 派生色引用另一个派生色时取算出来的那个（不去旧调色板里取同名的），转圈引用报错。
func nextPalette(base palette, defs []nextDef, mode string) (palette, error) {
	mixes := map[string]*colorMix{}
	direct := map[string]string{}
	for _, d := range defs {
		if d.mode != "" && d.mode != mode {
			continue
		}
		if d.mix != nil {
			mixes[d.name] = d.mix
			delete(direct, d.name)
		} else {
			delete(mixes, d.name) // 后写的不是混色：前面的混法不算数
			if nextExempt[d.name] == "" {
				direct[d.name] = d.val
			} else {
				delete(direct, d.name)
			}
		}
	}
	done := map[string]rgba{}
	busy := map[string]bool{}
	var eval func(name string) (rgba, error)
	operand := func(k string) (rgba, error) {
		if k == "transparent" {
			return rgba{}, nil
		}
		if v := reVarArg.FindStringSubmatch(k); v != nil {
			if _, ok := mixes[v[1]]; ok {
				return eval(v[1])
			}
			if _, ok := direct[v[1]]; ok {
				return eval(v[1])
			}
			return base.color(v[1])
		}
		return parseColor(k)
	}
	eval = func(name string) (rgba, error) {
		if c, ok := done[name]; ok {
			return c, nil
		}
		if busy[name] {
			return rgba{}, fmt.Errorf("%s 转圈引用", name)
		}
		busy[name] = true
		var c rgba
		if m, ok := mixes[name]; ok {
			a, err := operand(m.a)
			if err != nil {
				return rgba{}, fmt.Errorf("%s: %w", name, err)
			}
			b, err := operand(m.b)
			if err != nil {
				return rgba{}, fmt.Errorf("%s: %w", name, err)
			}
			// 按 CSS 的规矩混色：srgb 里带透明度的按预乘算
			if alpha := a.a*m.pct + b.a*(1-m.pct); alpha > 0 {
				ch := func(x, y float64) float64 { return (x*a.a*m.pct + y*b.a*(1-m.pct)) / alpha }
				c = rgba{ch(a.r, b.r), ch(a.g, b.g), ch(a.b, b.b), alpha}
			}
		} else {
			var err error
			c, err = operand(direct[name])
			if err != nil {
				return rgba{}, fmt.Errorf("%s: %w", name, err)
			}
		}
		done[name] = c
		return c, nil
	}
	out := palette{}
	for k, v := range base {
		out[k] = v
	}
	for name := range mixes {
		c, err := eval(name)
		if err != nil {
			return nil, err
		}
		out[name] = fmt.Sprintf("rgba(%g, %g, %g, %g)", c.r, c.g, c.b, c.a)
	}
	for name := range direct {
		c, err := eval(name)
		if err != nil {
			return nil, err
		}
		out[name] = fmt.Sprintf("rgba(%g, %g, %g, %g)", c.r, c.g, c.b, c.a)
	}
	return out, nil
}

func TestNextContrast(t *testing.T) {
	schemes, accents := parseThemes(t)
	defs := nextTokens(t)
	n := 0
	run := func(ctx string, base palette, mode string) {
		p, err := nextPalette(base, defs, mode)
		if err != nil {
			t.Errorf("%s：tokens.css 的派生色算不出来：%v", ctx, err)
			return
		}
		for _, c := range nextChecks() {
			n++
			r, err := p.pair(c)
			if err != nil {
				t.Errorf("%s: %v", ctx, err)
				continue
			}
			if r < c.min {
				t.Errorf("%s: %s 叠在 %s@%s 上对比度 %.2f < %.1f", ctx, c.fg, c.bg, c.base, r, c.min)
			}
		}
	}
	for name, modes := range schemes {
		for _, mode := range []string{"light", "dark"} {
			run(name+"/"+mode, modes[mode], mode)
			for acc, am := range accents { // 有的派生色拿强调色混，强调色覆盖以后重算
				merged := palette{}
				for k, v := range modes[mode] {
					merged[k] = v
				}
				for k, v := range am[mode] {
					merged[k] = v
				}
				run(name+"/"+mode+"+"+acc, merged, mode)
			}
		}
	}
	t.Logf("新界面：%d 个令牌，校验 %d 组对比度", len(defs), n)
}

// parseNextTokens 自己的用例：该报错的写法都报出来，认得的写法照常认。
func TestParseNextTokens(t *testing.T) {
	// 免检名单里的令牌都写上，免得「名单里有、文件里没有」的报错混进来
	var all strings.Builder
	for name := range nextExempt {
		all.WriteString(name + ": transparent; ")
	}
	ok := "[data-theme] { --col: color-mix(in srgb, var(--surface-2) 70%, var(--surface)); " + all.String() + "}"
	defs, errs := parseNextTokens(ok)
	if len(errs) != 0 || len(defs) != len(nextExempt)+1 || defs[0].mix == nil || defs[0].mix.pct != .7 {
		t.Errorf("认得的写法：defs %d 个，errs %v", len(defs), errs)
	}
	for _, c := range []struct{ css, want string }{
		{`[data-theme='light'] { --col: red; }`, "认不出"},
		{`:root, [data-theme] { --col: red; }`, "认不出"},
		{`[data-theme = "dark"] { --col: red; }`, "认不出"},
		{`:root { --col: color-mix(in srgb, red 10%, blue); }`, "派生色要声明在带 data-theme"},
		{`[data-theme] { --col: Color-Mix(in srgb, var(--a) 10%, transparent); }`, "认不出混法"},
		{`[data-theme] { --col: color-mix(in oklab, var(--a) 10%, transparent); }`, "认不出混法"},
		{`[data-theme] { --col: color-mix(in srgb, var(--a) 110%, transparent); }`, "比例不对"},
		{`[data-theme] { --col: color-mix(in srgb, var(--a) 1.2.3%, transparent); }`, "比例不对"},
		{`[data-theme] { --new-mix: color-mix(in srgb, var(--a) 10%, transparent); }`, "免检名单"},
	} {
		_, errs := parseNextTokens(ok + c.css)
		if !strings.Contains(strings.Join(errs, " | "), c.want) {
			t.Errorf("%s 应报「%s」，实际：%v", c.css, c.want, errs)
		}
	}
}
