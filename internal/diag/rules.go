package diag

import (
	"cmp"
	"fmt"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"minedeck/internal/modinfo"
	"minedeck/internal/msg"
)

// rules 规则库第一版（设计文档 §5.3 的 13 类），按顺序检查。每条规则都有 testdata 里的正例和反例。
var rules = []func(*ruleCtx) *Finding{
	ruleMissingDeps,    // 1 缺少前置模组
	ruleClientOnly,     // 2 客户端模组放进了服务端
	ruleWrongLoader,    // 3 装错加载器
	ruleDuplicate,      // 4 重复模组
	ruleIncompatible,   // 5 模组之间声明不兼容
	ruleMixin,          // 6 Mixin 冲突
	ruleJavaBroken,     // 7a Java 无法启动（缺 jvm.dll / java.dll / 运行时损坏）
	ruleJava,           // 7b Java 版本不对 / JVM 参数不被支持
	ruleCoreBroken,     // 7c 核心文件缺失或已损坏（B5-34）
	rulePort,           // 8 端口被占
	ruleMemory,         // 9 内存不够
	ruleWatchdog,       // 10 卡死被看门狗关掉
	ruleEULA,           // 11 没同意 EULA
	ruleClientMismatch, // 12 好友进不来（模组对不上）
	ruleBrokenConfig,   // 13 配置文件被改坏
}

// ---------- Fabric Loader 的模组要求（规则 1、5、7b 共用） ----------

// Fabric Loader 列出来的每一条没满足的要求。它的报错跟着系统语言走（jar 里的 net/fabricmc/loader/Messages*.properties）：
// 繁体中文从 0.15.2、简体中文从 0.15.4 起有，到 0.20.1 没改过字；日、韩、西、越几种没收。每种语言一条，取出来的东西一样。
// 装了的模组写成「模组 '名字' (ID)」，没装的前置只写 ID，Minecraft 和 Java 没有「模组」两个字。
// 都从行首的「- 」锚住：中文名玩家的聊天认不出是聊天行，聊天里贴的这句不能算。模组名里可以有空格、括号、单引号，版本号里不会有单引号。
var (
	// 没装、版本不对（resolution.depends.missing、.mismatch），没装时 have 是空的。要更高的 Java 也是这个句式，dep 是 java。
	// 末尾的「但没有安装它！」和「建议安装」（recommends，照常开服的警告）共用，所以「需要」不能省。
	fabricDepRes = []*regexp.Regexp{
		regexp.MustCompile(`^\s*- Mod '.+?' \((?P<by>[^\s()]+)\) [^']+? requires (?:version )?(?P<want>.+?) of (?P<dep>(?:mod )?'.+?' \([^\s()]+\)|\S+), (?:which is missing|but only the wrong versions? (?:is|are) present: (?P<have>.+?))!`),
		regexp.MustCompile(`^\s*- 模组 '.+?' \((?P<by>[^\s()]+)\) [^']+? 需要 (?P<dep>(?:模组 )?'.+?' \([^\s()]+\)|\S+) 的 (?P<want>.+?)(?: 版本)?，但(?:没有安装它|已经安装了的版本 (?P<have>.+?) 不对)！`),
		regexp.MustCompile(`^\s*- 模組 '.+?' \((?P<by>[^\s()]+)\) [^']+? 需要 (?:版本 )?(?P<want>.+?) (?P<dep>(?:模組 )?'.+?' \([^\s()]+\)|\S+)，但(?:該版本缺失|只有錯誤的版本可用：(?P<have>.+?))！`),
	}
	// 不兼容（resolution.breaks.invalid），英文从 0.19.3 起把 but … matching 改成了 yet … conflicting。
	// 「冲突」（conflicts）只是警告，服务器照常开得起来，不收。
	fabricBreakRes = []*regexp.Regexp{
		regexp.MustCompile(`^\s*- Mod '.+?' \((?P<by>[^\s()]+)\) [^']+? is incompatible with (?:version )?(?P<want>.+?) of (?P<dep>(?:mod )?'.+?' \([^\s()]+\)|\S+), (?:but|yet)(?: a)? (?:matching|conflicting) versions? (?:is|are) present: (?P<have>.+?)!`),
		regexp.MustCompile(`^\s*- 模组 '.+?' \((?P<by>[^\s()]+)\) [^']+? 与 (?P<dep>(?:模组 )?'.+?' \([^\s()]+\)|\S+) 的 (?P<want>.+?)(?: 版本)? 不兼容，但已经安装了的版本是 (?P<have>.+?)！`),
		regexp.MustCompile(`^\s*- 模組 '.+?' \((?P<by>[^\s()]+)\) [^']+? 與 (?:版本 )?(?P<want>.+?) (?P<dep>(?:模組 )?'.+?' \([^\s()]+\)|\S+) 不相容，但有匹配的版本可用：(?P<have>.+?)！`),
	}
)

// anyVersion 没限定版本时 modReq.want 的写法。
const anyVersion = "任意版本"

// modReq 一条没满足的要求：模组 by 对 dep 的版本要求 want（缺前置时是要装这些版本，不兼容时是不能装这些版本），
// 现在装的是 have（没装是 [MISSING]）。
type modReq struct{ dep, by, want, have string }

// fabricReq 用 res（fabricDepRes 或 fabricBreakRes）认这一行。
func fabricReq(res []*regexp.Regexp, text string) (modReq, bool) {
	for _, re := range res {
		g := re.FindStringSubmatch(text)
		if g == nil {
			continue
		}
		m := modReq{by: g[re.SubexpIndex("by")], dep: g[re.SubexpIndex("dep")], want: g[re.SubexpIndex("want")], have: g[re.SubexpIndex("have")]}
		if i := strings.LastIndex(m.dep, " ("); i >= 0 { // 「模组 'Axiom' (axiom)」只留 axiom
			m.dep = strings.TrimSuffix(m.dep[i+2:], ")")
		}
		if m.want == "any version" || m.want == "所有版本" {
			m.want = anyVersion
		}
		if m.have == "" {
			m.have = "[MISSING]"
		}
		return m, true
	}
	return modReq{}, false
}

// ---------- 1 缺少前置模组 ----------

var (
	// Forge / NeoForge 的 ModSorter：「Missing or unsupported mandatory dependencies:」下一行起每行一个
	// 版本范围可能是空的：Connector 转过来的 Fabric 模组（测试报告 E-06：Expected range: ''）
	depLineRe = regexp.MustCompile(`Mod ID: '(.+?)', Requested by: '(.+?)', Expected range: '(.*?)', Actual version: '(.+?)'`)
	depHeadRe = regexp.MustCompile(`Missing or unsupported mandatory dependencies`)
	// NeoForge 的汇总：「Mod create requires geckolib 4.2 or above」+「Currently, geckolib is not installed」；
	// 版本范围空着时只有「Mod continuity requires fabric_api 」
	neoReqRe = regexp.MustCompile(`Mod (\S+) requires (\S+)(?: (.+?))?\s*$`)
	neoCurRe = regexp.MustCompile(`Currently, (\S+) is (not installed|\S+)`)
)

func ruleMissingDeps(c *ruleCtx) *Finding {
	var ms []modReq
	var hit []int
	seen := map[string]bool{}
	add := func(m modReq, i int) {
		if k := m.by + "→" + m.dep; !seen[k] {
			seen[k] = true
			ms = append(ms, m)
		}
		hit = append(hit, i)
	}
	block := "" // 正在读哪一段：deps（缺少依赖）或 incomp（不兼容，格式一样，由规则 5 处理）
	for i, l := range c.ls {
		if l.skip {
			continue
		}
		if depHeadRe.MatchString(l.text) {
			block = "deps"
			hit = append(hit, i)
			continue
		}
		if incompHeadRe.MatchString(l.text) {
			block = "incomp"
			continue
		}
		if m := depLineRe.FindStringSubmatch(l.text); m != nil {
			if block != "incomp" {
				add(modReq{dep: m[1], by: m[2], want: m[3], have: m[4]}, i)
			}
			continue
		}
		if m, ok := fabricReq(fabricDepRes, l.text); ok {
			if m.dep != "java" { // Java 版本不对不是缺模组，归规则 7b
				add(m, i)
			}
			continue
		}
		if m := neoReqRe.FindStringSubmatch(l.text); m != nil && !strings.Contains(l.text, "is incompatible") {
			have := ""
			if i+1 < len(c.ls) {
				if n := neoCurRe.FindStringSubmatch(c.ls[i+1].text); n != nil && n[1] == m[2] {
					have = strings.TrimRight(n[2], ",") // 汇总里几条之间用逗号隔开
				}
			}
			if have != "" {
				if have == "not installed" {
					have = "[MISSING]"
				}
				add(modReq{dep: m[2], by: m[1], want: strings.TrimSpace(m[3]), have: have}, i)
			}
			continue
		}
		if l.text != "" && !strings.HasPrefix(l.text, "\t") && !strings.HasPrefix(l.text, " ") {
			block = ""
		}
	}
	if len(ms) == 0 {
		return nil
	}
	f := &Finding{Rule: "missing-deps", Title: "缺少前置模组", Evidence: c.evidence(hit)}
	var names, hosts []string      // 要的是哪些；其中不是模组、是服务器本身的（minecraft、加载器）
	missing, wrong := false, false // 有没有：没装的模组、装了但版本不对的模组
	foreign := 0                   // 要的是别的加载器的有几条
	var foreignFiles []string      // 提出这种要求的文件，认不出是哪个 jar 的写模组 ID
	for _, m := range ms {
		names = append(names, m.dep)
		absent := m.have == "[MISSING]" || m.have == ""
		switch {
		case modinfo.HostID(m.dep):
			hosts = append(hosts, m.dep)
			// 加载器自己说没有这个加载器；other 是混合端，不按加载器判错（同规则 3）
			if absent && m.dep != "minecraft" && m.dep != "java" && c.in.Core != "other" {
				foreign++
				foreignFiles = append(foreignFiles, cmp.Or(c.modFile(m.by), m.by))
			}
		case absent:
			missing = true
			f.Mods = append(f.Mods, m.dep)
		default:
			wrong = true
			f.Mods = append(f.Mods, m.dep)
		}
		f.Mods = append(f.Mods, m.by)
		if file := c.modFile(m.by); file != "" {
			f.Files = append(f.Files, file)
		}
		want := m.want
		if want == "" {
			want = anyVersion
		}
		switch {
		case absent:
			f.Details = append(f.Details, fmt.Sprintf("%s 需要 %s（版本 %s），但没有装", m.by, m.dep, want))
		case m.want == "": // 装了却说不满足：模组没写清要哪一版（多见于 Connector 转过来的 Fabric 模组）
			f.Details = append(f.Details, fmt.Sprintf("%s 需要 %s，装的是 %s，加载器认为版本不对（这个模组没写清要哪一版，一般是要更新的 %s）", m.by, m.dep, m.have, m.dep))
		default:
			f.Details = append(f.Details, fmt.Sprintf("%s 需要 %s（版本 %s），装的是 %s，版本不对", m.by, m.dep, m.want, m.have))
		}
	}
	names, hosts = uniq(names), uniq(hosts)
	f.Mods, f.Files = uniq(f.Mods), uniq(f.Files)
	f.Summary = "少装了前置模组，或者前置的版本不对：" + strings.Join(names, "、")
	switch {
	case foreign == len(ms): // 装的是别的加载器的模组：和规则 3 是同一回事，只是由依赖检查报出来
		foreignFiles = uniq(foreignFiles)
		f.Rule, f.Title, f.Summary = "wrong-loader", wrongLoaderTitle, wrongLoaderSummary(foreignFiles)
	case !missing && !wrong:
		f.Title = hostMismatchTitle
		f.Summary = "有模组要求的版本和这台服务器的不符：" + strings.Join(names, "、")
	}
	if missing {
		// 模组 ID 和 Modrinth 上的名字常常不一样（fabric_api / Fabric API），拿到 Modrinth 网站上原样搜多半搜不到；
		// 程序里的搜索认模组 ID，搜不到也会说明原因（modcart 的 lookup.go）。所以指去程序里搜
		fix := "在这台服务器的「模组」标签切到「添加」，按模组 ID 搜索该前置，加入待装清单后安装；搜不到时那里会说明原因"
		if c.in.Temp {
			fix = "在整合包中补齐该前置，再重新选择整合包转换"
		}
		if wrong || len(hosts) > 0 { // 装着的搜出来是「已安装」，minecraft 和加载器搜不到
			fix = "没有装的前置：" + fix
		}
		f.Fixes = append(f.Fixes, fix)
	}
	if wrong {
		f.Fixes = append(f.Fixes, "装了但版本不对的前置，换成满足版本范围的那一版")
	}
	if missing || wrong {
		f.Fixes = append(f.Fixes, "好友的客户端也要装同样的前置")
	}
	for _, id := range hosts {
		f.Fixes = append(f.Fixes, c.hostFix(id))
	}
	return f
}

// hostFix 模组要求的不是另一个模组、是服务器本身的版本（见 modinfo.HostID）时怎么修。
func (c *ruleCtx) hostFix(id string) string {
	switch {
	case id == "minecraft": // 模组不是给这个 Minecraft 版本用的
		return "版本不对的是 minecraft 时，要换的是提出要求的那个模组：换成适合这台服务器 Minecraft 版本的那一版"
	case id == "java":
		return c.followJava(false)
	case id == c.in.Core, id == "fabricloader" && c.in.Core == "fabric": // 这几种核心的「构建」就是加载器的版本；Banner 的不是
		if c.in.Temp {
			return fmt.Sprintf("版本不对的是 %s 时，是整合包的加载器版本不满足要求：更新整合包的加载器，或者将提出要求的模组换成支持当前加载器版本的那一版，然后重新选择整合包转换；服务端不需要该模组时，也可以返回上一步将其禁用，再重新验证", id)
		}
		return fmt.Sprintf("版本不对的是 %s 时，要换的是加载器的版本：在「设置 → 启动与内存」的「构建」中换成满足要求的那一版，或者将提出要求的模组换成支持当前加载器版本的那一版", id)
	}
	return fmt.Sprintf("要求 %s 的模组，换成适合这台服务器的加载器和版本的那一版", id)
}

// ---------- 2 客户端模组放进了服务端 ----------

var (
	distRe = regexp.MustCompile(`Attempted to load class (\S+) for invalid (?:dist DEDICATED_SERVER|side SERVER)\b`)
	// 堆栈帧：「at com.example.Mod.init(Mod.java:42) ~[examplemod-1.0.jar%23123!/:?]」或「~[examplemod-1.0.jar:?]」
	frameRe     = regexp.MustCompile(`^\s*at ([\w$.]+)\.[\w$<>]+\(.*?\)(?: ~?\[([^\]%!:]+\.jar))?`)
	modFailRe   = regexp.MustCompile(`Mod (\S+) has failed to load correctly|for modid (\S+)|ModID: ([\w\-]+)`)
	coreFrameRe = regexp.MustCompile(`^(net\.minecraft|net\.minecraftforge|net\.neoforged|java\.|javax\.|jdk\.|sun\.|cpw\.mods|org\.spongepowered|com\.mojang|org\.objectweb|org\.apache|com\.google|io\.netty|MC-BOOTSTRAP)`)
	coreJarRe   = regexp.MustCompile(`(?i)^(forge|neoforge|fmlloader|fmlcore|javafmllanguage|lowcodelanguage|mclanguage|server|minecraft|loader|securejarhandler|bootstraplauncher|modlauncher|mixin|sponge-mixin)[-.]`)
)

// 「不影响启动」的 invalid dist（作者 12-05 定的，搬自整合包转服务端包的开服验证，原来只放过 PlayerEngine 一个模组）：
// 双端的模组和库在专用服务器上常会去碰客户端的类，碰不到就跳过、服务器照常启动。认两种跳过：
//   - mixin 找不到目标类、跳过了这个 mixin：WARN 级的「@Mixin target <类> was not found <配置>.json:<mixin>」；
//   - 事件总线找不到父类、跳过了这个类：「Could not find parent <父类> for class <类>」（随后那行 ClassNotFoundException 也算）。
//
// 一行「Attempted to load class <类> for invalid dist」，后面 benignWindow 行以内就说了跳过同一个类的，才算不影响启动
// （mixin 的「Error loading class」那行自己也带着这句原文，同样看它后面）。只认紧跟着的：同一个类在日志里
// 先被某个库的 mixin 探过、跳过了，后来又被一个真装错的客户端模组加载、崩掉，是常有的（2026-12-05 真机开服验证
// 香草纪元时就是这样：Forgified Fabric 的界面 API 先跳过了 Screen，随后 searchonmcmod 加载 Screen 崩了），
// 后面那次跟的是堆栈，照常报。只有「Error loading class」、后面没说跳过的也照常报。
//
// 2026-12-06 复审整改收紧了三处：mixin 的说法只认 WARN 级（Mixin 开了 mixin.debug.targets 时找不到目标类打的是 ERROR，
// 随后抛 InvalidMixinException，配置是 required 的就崩服；没开时是 WARN、跳过——见 Mixin 的 MixinInfo.handleTargetError）；
// 说了跳过、后面紧跟着同一个 mixin（或配置、目标类）的 InvalidMixinException、MixinPrepareError 的不算；往后找时遇到
// 新的一行 invalid dist（别的模组又去碰了，不是 mixin 那行「Error loading class」的回显）就停，不借别人的「跳过」。
var (
	mixinSkipRe  = regexp.MustCompile(`@Mixin target (\S+) was not found(?: (\S+))?`)
	mixinFatalRe = regexp.MustCompile(`InvalidMixinException|MixinPrepareError`)
	loadEchoRe   = regexp.MustCompile(`Error loading class: (\S+)`)
	eventSkipRe  = regexp.MustCompile(`Could not find parent (\S+) for class (\S+)`)
	classNotFdRe = regexp.MustCompile(`^java\.lang\.ClassNotFoundException:\s*(\S+)`)
)

// benignWindow 跳过的说法离 invalid dist 那一行最多几行。
const benignWindow = 5

// slashed 类名统一成斜杠写法（日志里两种都有）。
func slashed(cls string) string { return strings.ReplaceAll(cls, ".", "/") }

// benignDist 「不影响启动」的行（下标）：invalid dist 行后面 benignWindow 行以内，mixin 说跳过了同一个类，
// 或者事件总线说找不到这个父类（这种情况紧随其后那行同一个类的 ClassNotFoundException 也算）。细则见上面的说明。
// skip 为真的行（聊天、MineDeck 自己的行）不看。
func benignDist(ls []line) map[int]bool {
	benign := map[int]bool{}
	// near 往后看 benignWindow 行（不看 skip 的行），fn 返回 true 就停
	near := func(from int, fn func(j int) bool) {
		for j := from + 1; j < len(ls) && j <= from+benignWindow; j++ {
			if !ls[j].skip && fn(j) {
				return
			}
		}
	}
	for i, l := range ls {
		if l.skip {
			continue
		}
		m := distRe.FindStringSubmatch(l.text)
		if m == nil {
			continue
		}
		cls := slashed(m[1])
		near(i, func(j int) bool {
			t := ls[j].text
			if distRe.MatchString(t) {
				// 又一行 invalid dist：mixin 那行「Error loading class」是这个类的回显，接着往后看；别的都是新的一次，停
				e := loadEchoRe.FindStringSubmatch(t)
				return e == nil || slashed(e[1]) != cls
			}
			if s := mixinSkipRe.FindStringSubmatch(t); s != nil && slashed(s[1]) == cls {
				benign[i] = LineLevel(t) == "warn" && !mixinFailsAfter(ls, j, s)
				return true
			}
			if s := eventSkipRe.FindStringSubmatch(t); s != nil && slashed(s[1]) == cls {
				benign[i] = true
				near(j, func(k int) bool {
					if c := classNotFdRe.FindStringSubmatch(strings.TrimSpace(ls[k].text)); c != nil && slashed(c[1]) == cls {
						benign[k] = true
						return true
					}
					return false
				})
				return true
			}
			return false
		})
	}
	return benign
}

// mixinFailsAfter 第 at 行 mixin 说跳过了（s 是 mixinSkipRe 的匹配：目标类、「配置.json:mixin」），后面 benignWindow 行以内
// 有没有说到同一个 mixin（或同一个配置、同一个目标类）的 InvalidMixinException、MixinPrepareError：有就不是真的跳过了。
func mixinFailsAfter(ls []line, at int, s []string) bool {
	keys := []string{s[1], slashed(s[1])}
	if ref := s[2]; ref != "" {
		cfg, _, _ := strings.Cut(ref, ":")
		keys = append(keys, ref, cfg)
	}
	for j := at + 1; j < len(ls) && j <= at+benignWindow; j++ {
		if ls[j].skip || !mixinFatalRe.MatchString(ls[j].text) {
			continue
		}
		for _, k := range keys {
			if k != "" && strings.Contains(ls[j].text, k) {
				return true
			}
		}
	}
	return false
}

// BenignDistLines 日志里「不影响启动」的那几行（规则见 benignDist），按原来的先后，给开服验证的结果单独列出来。
// 聊天和 MineDeck 自己的行同 Analyze 一样不看。
func BenignDistLines(lines []string) []string {
	ls := parseLines(lines, nil)
	benign := benignDist(ls)
	out := make([]string, 0, len(benign))
	for i, l := range ls {
		if benign[i] {
			out = append(out, strings.TrimSpace(l.text))
		}
	}
	return out
}

func ruleClientOnly(c *ruleCtx) *Finding {
	benign := benignDist(c.ls)
	var idx []int
	for _, i := range c.find(distRe) {
		if !benign[i] {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 {
		return c.fabricClientEntry()
	}
	cls := distRe.FindStringSubmatch(c.ls[idx[0]].text)[1]
	var files, mods []string
	// 往下看堆栈：第一个不属于游戏本体、加载器和 Java 的帧就是装错的模组（帧里常带着 jar 名）
	for _, i := range idx {
		for j := i + 1; j < len(c.ls) && j < i+80; j++ {
			m := frameRe.FindStringSubmatch(c.ls[j].text)
			if m == nil {
				continue
			}
			if coreFrameRe.MatchString(m[1]) {
				continue
			}
			if m[2] != "" && !coreJarRe.MatchString(baseName(m[2])) {
				files = append(files, baseName(m[2]))
			} else if c.in.FindClass != nil {
				files = append(files, c.in.FindClass(m[1]))
			}
			break
		}
		// 往上看：NeoForge 的「Mod xxx has failed to load correctly」、Forge 的「… for modid xxx」
		for j := i; j >= 0 && j > i-20; j-- {
			if m := modFailRe.FindStringSubmatch(c.ls[j].text); m != nil {
				mods = append(mods, m[1]+m[2]+m[3])
				break
			}
		}
	}
	// 报错里的类本身就是模组的（不是 net/minecraft/client/…）：直接按类名找 jar
	if !strings.HasPrefix(cls, "net/minecraft/") && !strings.HasPrefix(cls, "com/mojang/") && c.in.FindClass != nil {
		files = append(files, c.in.FindClass(cls))
	}
	return c.clientOnlyFinding(cls, idx, mods, files)
}

func (c *ruleCtx) clientOnlyFinding(cls string, idx []int, mods, files []string) *Finding {
	f := &Finding{Rule: "client-only", Title: "客户端模组放进了服务端", Evidence: c.evidence(idx)}
	// Fabric 的多个入口可能只有一部分能找到独立文件，其余仍要按 ID 点名。
	names := slices.Clone(files)
	unresolved := false
	for _, m := range mods {
		file := c.modFile(m)
		files = append(files, file)
		names = append(names, cmp.Or(file, m))
		unresolved = unresolved || file == ""
	}
	f.Files, f.Mods = uniq(files), uniq(mods)
	if c.in.Core != "fabric" && len(f.Files) > 0 {
		names = f.Files
	}
	who := cmp.Or(strings.Join(uniq(names), "、"), "某个模组")
	f.Summary = fmt.Sprintf("%s 只能装在客户端（小地图、界面美化、光影一类），服务端加载它时用到了客户端才有的类 %s", who, strings.ReplaceAll(cls, "/", "."))
	f.Fixes = []string{"把这个模组从服务端禁用（mods 文件夹里改名成 .jar.disabled），客户端照常装着就行"}
	if c.in.Core == "fabric" {
		// Fabric Loader 在服务端本来就跳过声明只给客户端用的模组。走到这里的多半是两端都要的模组这一版有问题
		// （公开的日志里大多如此），不能叫人直接禁用：它的方块和物品会从已有的世界里消失。
		f.Title = "模组在服务端用到了客户端的类"
		f.Summary = fmt.Sprintf("%s 启动时用到了客户端才有的类 %s，服务端无法加载", who, strings.ReplaceAll(cls, "/", "."))
		f.Fixes = []string{"更换为能在服务端运行的版本：更新该模组，或退回之前可用的版本",
			"确认它只用于客户端时，从服务端禁用即可。带方块、物品或作为其他模组前置的不要直接禁用，世界里对应的内容会丢失"}
	}
	if len(f.Files) == 0 || (c.in.Core == "fabric" && unresolved) {
		f.Fixes = append(f.Fixes, "认不出是哪个 jar：看报错下面的堆栈，第一个不是 net.minecraft、net.neoforged、net.minecraftforge、net.fabricmc 开头的类属于哪个模组")
	}
	return f
}

// ---------- 3 装错加载器 ----------

var (
	wrongLoaderRe = regexp.MustCompile(`File (.+?) is (a Fabric mod|for Minecraft Forge or an older version of NeoForge|a Bukkit or Bukkit-implementor)`)
	// Paper 系：把模组放进了 plugins
	notPluginRe = regexp.MustCompile(`Could not load '(.+?\.jar)' in folder '(.+?)'`)
	invalidYML  = regexp.MustCompile(`InvalidDescriptionException|Invalid plugin\.yml|plugin\.yml not found|does not contain plugin\.yml`)
)

const wrongLoaderTitle = "装错加载器"

// hostMismatchTitle 依赖检查报出来的全是服务器本身（Minecraft、加载器）的版本对不上时用的标题。
// 这时没有哪个前置没装，也不是两个模组互相不兼容，沿用那两条规则原来的标题会把人引去找不存在的模组。
const hostMismatchTitle = "模组与服务器版本不符"

func wrongLoaderSummary(files []string) string {
	return fmt.Sprintf("有 %d 个文件是给别的加载器用的：%s", len(files), strings.Join(files, "、"))
}

func ruleWrongLoader(c *ruleCtx) *Finding {
	if c.in.Core == "other" { // 「其他（按原样启动）」的混合端不按核心加载器判错（B3-16）
		return nil
	}
	idx := c.find(wrongLoaderRe)
	var files, details []string
	for _, i := range idx {
		m := wrongLoaderRe.FindStringSubmatch(c.ls[i].text)
		file := baseName(strings.Trim(m[1], "'\""))
		files = append(files, file)
		switch {
		case strings.Contains(m[2], "Fabric"):
			details = append(details, file+" 是 Fabric 模组，"+c.loaderName()+" 加载不了")
		case strings.Contains(m[2], "Bukkit"):
			details = append(details, file+" 是插件（Bukkit / Spigot / Paper 用的），不是模组")
		default:
			details = append(details, file+" 是给 Forge（或旧版 NeoForge）的，NeoForge 加载不了")
		}
	}
	for _, i := range c.find(notPluginRe) {
		near := false
		for j := i; j < len(c.ls) && j < i+4; j++ {
			near = near || invalidYML.MatchString(c.ls[j].text)
		}
		if near {
			m := notPluginRe.FindStringSubmatch(c.ls[i].text)
			file := baseName(m[1])
			files = append(files, file)
			details = append(details, file+" 不是插件（多半是模组），插件服加载不了")
			idx = append(idx, i)
		}
	}
	if len(files) == 0 {
		return nil
	}
	f := &Finding{Rule: "wrong-loader", Title: wrongLoaderTitle, Files: uniq(files), Details: uniq(details), Evidence: c.evidence(idx),
		Summary: wrongLoaderSummary(uniq(files)),
		Fixes:   []string{"把它禁用（改名成 .jar.disabled）", "到 Modrinth 找这个模组的 " + c.loaderName() + " 版本（同一个 MC 版本）"}}
	if c.loaderName() == "插件服" {
		f.Fixes[1] = "模组要在模组服（NeoForge / Forge / Fabric）上用；插件服只能装插件"
	}
	return f
}

func (c *ruleCtx) loaderName() string {
	switch c.in.Core {
	case "neoforge":
		return "NeoForge"
	case "forge":
		return "Forge"
	case "fabric":
		return "Fabric"
	case "paper", "purpur", "leaves", "folia":
		return "插件服"
	}
	return "这个服务端"
}

// ---------- 4 重复模组 ----------

var (
	dupHeadRe = regexp.MustCompile(`Found duplicate mods`)
	dupLineRe = regexp.MustCompile(`Mod ID: '(.+?)' from mod files: (.+)$`)
	dupNeoRe  = regexp.MustCompile(`Mod (\S+) is present in multiple files: (.+)$`)
)

func ruleDuplicate(c *ruleCtx) *Finding {
	var idx []int
	var mods, files, details []string
	for i, l := range c.ls {
		if l.skip {
			continue
		}
		if dupHeadRe.MatchString(l.text) {
			idx = append(idx, i)
			continue
		}
		m := dupLineRe.FindStringSubmatch(l.text)
		if m == nil {
			m = dupNeoRe.FindStringSubmatch(l.text)
		}
		if m == nil {
			continue
		}
		idx = append(idx, i)
		mods = append(mods, m[1])
		fs := strings.Split(m[2], ",")
		for k := range fs {
			fs[k] = baseName(strings.TrimSpace(fs[k]))
		}
		files = append(files, fs...)
		details = append(details, fmt.Sprintf("%s 装了不止一份：%s", m[1], strings.Join(fs, "、")))
	}
	if len(mods) == 0 {
		return nil
	}
	return &Finding{Rule: "duplicate-mods", Title: "重复模组", Mods: uniq(mods), Files: uniq(files), Details: uniq(details), Evidence: c.evidence(idx),
		Summary: "同一个模组装了两份（多半是更新时旧版没删）：" + strings.Join(uniq(mods), "、"),
		Fixes:   []string{"每个模组只留版本新的那一份，旧的禁用（改名成 .jar.disabled）或删掉"}}
}

// ---------- 5 模组之间声明不兼容 ----------

var (
	incompHeadRe = regexp.MustCompile(`Incompatibilities between mods|Found incompatible mods`)
	incompNeoRe  = regexp.MustCompile(`Mod (\S+) is incompatible with (\S+)`)
)

func ruleIncompatible(c *ruleCtx) *Finding {
	var idx []int
	var ms []modReq
	at := map[string]int{} // 谁声明的→和谁：在 ms 里的下标
	add := func(i int, m modReq) {
		idx = append(idx, i)
		k := m.by + "→" + m.dep
		if j, ok := at[k]; !ok {
			at[k] = len(ms)
			ms = append(ms, m)
		} else if ms[j].have == "" { // NeoForge 把同一对用两种格式各报一遍，只有一种写了装的是哪一版：留写了的
			ms[j] = m
		}
	}
	inBlock := false
	for i, l := range c.ls {
		if l.skip {
			continue
		}
		if incompHeadRe.MatchString(l.text) {
			inBlock = true
			idx = append(idx, i)
			continue
		}
		if depHeadRe.MatchString(l.text) {
			inBlock = false
			continue
		}
		if m, ok := fabricReq(fabricBreakRes, l.text); ok {
			add(i, m)
			continue
		}
		if m := incompNeoRe.FindStringSubmatch(l.text); m != nil {
			add(i, modReq{by: m[1], dep: m[2], want: anyVersion})
			continue
		}
		if m := depLineRe.FindStringSubmatch(l.text); m != nil && inBlock {
			add(i, modReq{by: m[2], dep: m[1], want: anyVersion, have: m[4]})
			continue
		}
		if !strings.HasPrefix(l.text, "\t") && !strings.HasPrefix(l.text, " ") {
			inBlock = false
		}
	}
	if len(ms) == 0 {
		return nil
	}
	var mods, hosts, details []string // hosts：和服务器本身（minecraft、加载器）不兼容的，没有「两个里面留一个」
	pair, ranged := false, false      // 有没有：两个模组之间的、其中写明了版本范围的
	for _, m := range ms {
		switch {
		case m.have == "":
			details = append(details, fmt.Sprintf("%s 声明和 %s 不兼容", m.by, m.dep))
		case m.want == anyVersion:
			details = append(details, fmt.Sprintf("%s 声明和 %s（%s）不兼容", m.by, m.dep, m.have))
		default:
			details = append(details, fmt.Sprintf("%s 声明和 %s（版本 %s）不兼容，装的是 %s", m.by, m.dep, m.want, m.have))
		}
		mods = append(mods, m.by)
		if modinfo.HostID(m.dep) {
			hosts = append(hosts, m.dep)
			continue
		}
		mods = append(mods, m.dep)
		pair, ranged = true, ranged || m.want != anyVersion
	}
	host := strings.Join(uniq(hosts), "、")
	what := "不能和另一个模组一起装"
	switch {
	case !pair:
		what = fmt.Sprintf("不支持现在的 %s 版本", host)
	case host != "":
		what += fmt.Sprintf("，或者不支持现在的 %s 版本", host)
	}
	list := strings.Join(details, "；")
	if len(details) > 3 { // 横幅上只有一行，逐项的在 Details 里
		list = fmt.Sprintf("%s 等 %d 处", strings.Join(details[:3], "；"), len(details))
	}
	f := &Finding{Rule: "incompatible-mods", Title: "模组之间声明不兼容", Mods: uniq(mods), Details: details, Evidence: c.evidence(idx),
		Summary: fmt.Sprintf("有模组声明了%s：%s", what, list)}
	if !pair {
		f.Title = hostMismatchTitle
	}
	if pair {
		keep := "两个里面留一个：想留哪个由你决定，另一个禁用（改名成 .jar.disabled）"
		if host != "" {
			keep = "两个模组不兼容的，" + keep
		}
		f.Fixes = append(f.Fixes, keep)
		if ranged {
			f.Fixes = append(f.Fixes, "写明了版本范围的，也可以两个都留：把对方换成不在这个范围里的一版")
		}
	}
	if host != "" {
		f.Fixes = append(f.Fixes, fmt.Sprintf("和 %s 不兼容的，是提出来的那个模组不支持现在的版本：把它换成适合的那一版", host))
	}
	for _, m := range f.Mods {
		f.Files = append(f.Files, c.modFile(m))
	}
	f.Files = uniq(f.Files)
	return f
}

// ---------- 6 Mixin 冲突 ----------

var (
	mixinRe      = regexp.MustCompile(`MixinApplyError|InvalidInjectionException|InvalidMixinException|MixinTransformerError|Mixin application of .+ has failed|Mixin \[.+?\] from phase \[\w+\] in config \[.+?\] FAILED during APPLY`)
	mixinCfgRe   = regexp.MustCompile(`in config \[(.+?)\]|\b([\w.\-]+\.mixins?\.json)\b|\b([\w.\-]+mixins\.json)\b`)
	mixinClassRe = regexp.MustCompile(`Mixin \[([^\]]+)\] from phase`)
)

func ruleMixin(c *ruleCtx) *Finding {
	idx := c.find(mixinRe)
	if len(idx) == 0 {
		return nil
	}
	var cfgs, mods, files, classes []string
	for _, i := range idx {
		for j := i; j < len(c.ls) && j < i+3; j++ { // 配置名有时在下一两行
			for _, m := range mixinCfgRe.FindAllStringSubmatch(c.ls[j].text, -1) {
				cfgs = append(cfgs, m[1]+m[2]+m[3])
			}
		}
		if m := mixinClassRe.FindStringSubmatch(c.ls[i].text); m != nil {
			classes = append(classes, m[1])
		}
	}
	cfgs = uniq(cfgs)
	var details []string
	for _, cfg := range cfgs {
		id, file := c.modByMixin(cfg)
		if id == "" { // 没有模组清单时按配置名猜：create.mixins.json → create
			id = strings.SplitN(cfg, ".", 2)[0]
			file = c.modFile(id)
		}
		mods, files = append(mods, id), append(files, file)
		details = append(details, fmt.Sprintf("mixin 配置 %s 属于 %s", cfg, id))
	}
	f := &Finding{Rule: "mixin", Title: "Mixin 冲突", Mods: uniq(mods), Files: uniq(files), Details: details, Evidence: c.evidence(idx)}
	if len(f.Mods) > 0 {
		f.Summary = "模组修改游戏代码时失败了（Mixin 冲突），出问题的是：" + strings.Join(f.Mods, "、")
	} else {
		f.Summary = "有模组修改游戏代码时失败了（Mixin 冲突）"
	}
	if len(classes) > 0 {
		f.Details = append(f.Details, "出错的 mixin 类："+strings.Join(uniq(classes), "、"))
	}
	f.Fixes = []string{"先把这个模组更新到最新版（同一个 MC 版本）", "还不行就和最近新装的、同类功能的模组二选一，禁用其中一个"}
	return f
}

// ---------- 7a Java 无法启动（缺 jvm.dll / java.dll / 运行时损坏；Linux 上是 libjvm.so / libjava.so） ----------

// hostOS 结论里按系统换说法的地方看它（Linux 上没有杀毒软件删文件这回事）；测试里改它，在 Windows 上也能查 Linux 的说法。
var hostOS = runtime.GOOS

var (
	javaMissingJVMRe = regexp.MustCompile("(?i)Error:\\s*missing\\s+`[^']+'\\s+JVM\\s+at\\s+`([^']+)'")
	// 缺的是 Java 自己的库：Windows 上报「could not find java.dll」这类（所有系统都认这一条，Windows 上只认它，一个字不改）。只取文件名。
	javaMissingDLLRe = regexp.MustCompile(`(?i)Error:\s*(?:could not find|Failed to load|loading:).*?(jvm\.dll|java\.dll|jvm\.cfg)`)
	// Linux 另外认：启动器报「Error: failed …/libjvm.so, because …」（前面常有一行「Error: dl failure on line N」），
	// 动态链接器报「error while loading shared libraries: libjvm.so: …」（同 java/check.go 的 missingFileRe 认的那几种）。
	// 只认 Linux 上的库名：「failed」「dl failure」这两种开头很宽，不能拿去认别的文件。见 javaMissingLibRes。
	javaMissingSoRe    = regexp.MustCompile(`(?i)(?:Error:\s*(?:could not find|Failed to load|loading:|failed\s|dl failure).*?|error while loading shared libraries:\s*)(libjvm\.so|libjava\.so)`)
	javaMissingCfgRe   = regexp.MustCompile("(?i)Error:\\s*could not open\\s+`([^']*jvm\\.cfg)'")
	javaVMInitRe       = regexp.MustCompile(`Error occurred during initialization of VM`)
	javaVMCorruptRe    = regexp.MustCompile(`(?i)Unable to load native library|Failed setting boot class path|java/lang/NoClassDefFoundError:\s*java/lang/Object|jimage|lib[\\/]modules`)
	javaPortablePathRe = regexp.MustCompile(`(?i)runtimes[\\/]java-(\d+)`)
)

// javaMissingLibRes 「缺 Java 自己的库」按系统认哪几种写法：Windows（和别的系统）只认原来那一条；Linux 先认它，再认 Linux 的库名。
// 调用时按 hostOS 取（测试里改 hostOS，同一条日志在两边各查一遍）。
func javaMissingLibRes(goos string) []*regexp.Regexp {
	if goos == "linux" {
		return []*regexp.Regexp{javaMissingDLLRe, javaMissingSoRe}
	}
	return []*regexp.Regexp{javaMissingDLLRe}
}

func ruleJavaBroken(c *ruleCtx) *Finding {
	var hit []int
	missingPart := ""
	portableFromLog := 0

	if idx := c.find(javaMissingJVMRe); len(idx) > 0 {
		hit = append(hit, idx...)
		if m := javaMissingJVMRe.FindStringSubmatch(c.ls[idx[0]].text); m != nil {
			missingPart = extractDiagRelPath(m[1])
			if pm := javaPortablePathRe.FindStringSubmatch(m[1]); pm != nil {
				portableFromLog, _ = strconv.Atoi(pm[1])
			}
		}
		// 紧随其后的提示行（Please install or use the JRE or JDK...）一并收入证据
		if idx[0]+1 < len(c.ls) && !c.ls[idx[0]+1].skip && strings.Contains(c.ls[idx[0]+1].text, "JRE or JDK") {
			hit = append(hit, idx[0]+1)
		}
	}
	if len(hit) == 0 {
		for _, re := range javaMissingLibRes(hostOS) {
			if idx := c.find(re); len(idx) > 0 {
				hit = append(hit, idx...)
				if m := re.FindStringSubmatch(c.ls[idx[0]].text); m != nil {
					missingPart = m[1]
				}
				break
			}
		}
	}
	if len(hit) == 0 {
		if idx := c.find(javaMissingCfgRe); len(idx) > 0 {
			hit = append(hit, idx...)
			if m := javaMissingCfgRe.FindStringSubmatch(c.ls[idx[0]].text); m != nil {
				missingPart = extractDiagRelPath(m[1])
				if pm := javaPortablePathRe.FindStringSubmatch(m[1]); pm != nil {
					portableFromLog, _ = strconv.Atoi(pm[1])
				}
			}
		}
	}
	if len(hit) == 0 {
		for _, i := range c.find(javaVMInitRe) {
			for j := i + 1; j <= i+2 && j < len(c.ls); j++ {
				if !c.ls[j].skip && javaVMCorruptRe.MatchString(c.ls[j].text) {
					hit = append(hit, i, j)
					break
				}
			}
			if len(hit) > 0 {
				break
			}
		}
	}
	if len(hit) == 0 {
		return nil
	}

	// 启动行里如果有 runtimes/java-N 也能识别出便携大版本（即使 c.in.JavaMajor 未传）
	if portableFromLog == 0 {
		for _, raw := range c.in.Lines {
			if pm := javaPortablePathRe.FindStringSubmatch(raw); pm != nil {
				portableFromLog, _ = strconv.Atoi(pm[1])
				break
			}
		}
	}

	major := c.in.JavaMajor
	if major <= 0 {
		major = portableFromLog
	}
	portable := false
	if c.in.JavaPath != "" {
		if pm := javaPortablePathRe.FindStringSubmatch(c.in.JavaPath); pm != nil {
			portable = true
			if major <= 0 {
				major, _ = strconv.Atoi(pm[1])
			}
		}
	} else if portableFromLog > 0 || major > 0 {
		portable = true
	}

	f := &Finding{
		Rule:     "java-broken",
		TitleMsg: msg.New("diagnostic.java.broken", nil, "Java 无法启动"),
		Evidence: c.evidence(hit),
	}
	if portable && major > 0 {
		f.JavaBroken = &JavaBroken{Major: major}
		why := msg.New("diagnostic.java.removed", nil, "文件可能已被杀毒软件删除或磁盘异常")
		if hostOS == "linux" || hostOS == "darwin" {
			why = msg.New("diagnostic.java.missing", nil, "文件可能被误删或磁盘异常")
		}
		if missingPart != "" {
			f.SummaryMsg = msg.Sprintf("diagnostic.java.missingPart", msg.Args{"javaMajor": msg.ID(major), "missingFile": missingPart, "reason": why}, "MineDeck 下载的 Java %d 缺少 %s，%s", major, missingPart, why)
		} else {
			f.SummaryMsg = msg.Sprintf("diagnostic.java.cannotRun", msg.Args{"javaMajor": msg.ID(major), "reason": why}, "MineDeck 下载的 Java %d 无法启动，%s", major, why)
		}
		f.FixesMsg = []*msg.Message{
			msg.Sprintf("diagnostic.java.redownload", msg.Args{"javaMajor": msg.ID(major)}, "重新下载 Java %d：先下载至临时位置，检查通过后再替换，服务器设置无需修改", major),
			msg.New("diagnostic.java.replace", nil, "或在「设置 → 启动与内存」中更换其他 Java"),
		}
		if c.in.Temp {
			f.FixesMsg = []*msg.Message{msg.Sprintf("diagnostic.java.tempDownload", msg.Args{"major": msg.ID(major)}, "在「设置 → Java 运行时」中重新下载 Java %d", major)}
		}
	} else {
		source := msg.New("diagnostic.java.source", nil, "这台服务器配置的本机 Java")
		fix := msg.New("diagnostic.java.select", nil, "在「设置 → 启动与内存」中更换其他 Java（可选用或自动下载 MineDeck 的 Java 运行时）")
		if c.in.Temp {
			source = msg.New("diagnostic.java.tempSource", nil, "开服验证使用的 Java")
			fix = msg.New("diagnostic.java.tempSelect", nil, "在「设置 → Java 运行时」中检查 MineDeck 下载的 Java")
		}
		if missingPart != "" && (hostOS == "linux" || hostOS == "darwin") {
			f.SummaryMsg = msg.Sprintf("diagnostic.java.missingLinux", msg.Args{"javaSource": source, "missingFile": missingPart}, "%s 缺少 %s，文件可能被误删或已损坏", source, missingPart)
		} else if missingPart != "" {
			f.SummaryMsg = msg.Sprintf("diagnostic.java.missingOther", msg.Args{"javaSource": source, "missingFile": missingPart}, "%s 缺少 %s，文件可能已被杀毒软件删除或损坏", source, missingPart)
		} else {
			f.SummaryMsg = msg.Sprintf("diagnostic.java.corrupt", msg.Args{"source": source}, "%s 无法启动，运行时文件可能已损坏或被删除", source)
		}
		f.FixesMsg = []*msg.Message{fix}
	}
	return f
}

// ---------- 7c 核心文件缺失或已损坏（B5-34） ----------

var (
	// 只认 Java 启动器自己报的、只会是核心本身出了问题的几句（这几句是启动器里写死的英文，不随系统语言变）：
	// -jar 的文件找不到、打不开，@ 参数文件打不开（Forge / NeoForge 1.17 起固定是 win_args.txt，Mac 上是 unix_args.txt）。
	// 「找不到或无法加载主类」一般不算：自定义 JVM 参数漏了短横线时 Java 也这么报；模组里的类找不到也不算，多半是模组的问题
	// （找不到的是核心自己的启动类时算，见 missingMainClass）。Forge 1.13–1.16.5 自己报的缺文件另见 forgeNeedInstallerRe、fmlMissingCoreRe。
	// 打不开的 @ 文件只认这两个名字：Java 自己的 jvm.cfg 也是这句，归 7a；自己在 JVM 参数里写的 @ 别的文件也不算。
	coreArgsFileRe   = regexp.MustCompile("(?i)^\\s*Error:\\s*could not open\\s+`((?:[^']*[\\\\/])?(?:win|unix)_args\\.txt)'")
	coreJarAccessRe  = regexp.MustCompile(`(?i)^\s*Error:\s*Unable to access jarfile\s+(.+?)\s*$`)
	coreJarCorruptRe = regexp.MustCompile(`(?i)^\s*Error:\s*Invalid or corrupt jarfile\s+(.+?)\s*$`)
	// 「原因: / Caused by: java.lang.ClassNotFoundException: 类名」：前面那半句随系统语言变，类名那一截不变
	cnfeTailRe = regexp.MustCompile(`java\.lang\.ClassNotFoundException:\s*([\w.$]+)\s*$`)
	// 老 Forge（1.7.10–1.12.2）启动 jar 的主类是 FML 的 ServerLaunchWrapper，它自己去找 launchwrapper，找不到时先打这两句
	// （英文写死在 jar 里，Forge 1.7.10 的 jar 里核对过），第二句不换行就接着打异常，同一行末尾就是 ClassNotFoundException: 类名
	forgeMissingLibsRe = regexp.MustCompile(`We appear to be missing one or more essential library files|before FML and Forge will run successfully`)
	// Forge 1.13–1.16.5 启动 jar 的主类是 ServerMain，它先找 modlauncher、forgespi，找不到时只打这一句就退出（没有 ClassNotFoundException）。
	// 英文写死在 jar 里；12-06 在 Forge 1.16.5-36.2.34 上核对过 jar 里的字、真机删掉 modlauncher 看到的就是它。1.13–1.15 没核对。
	forgeNeedInstallerRe = regexp.MustCompile(`^\s*FATAL ERROR, You need to run the installer\. The libraries required to launch a server are missing`)
	// 同一代 Forge 的 FML 开服前核对自己的核心文件：安装器解出来的 universal jar（前一句）、处理器生成的 srg jar 和打过补丁的服务端 jar
	// （后一句），不在时打一行 FATAL 再抛异常。12-06 在 Forge 1.16.5-36.2.34 上真机分别删掉这几个文件看到的；1.13–1.15 没核对。
	// 这句得是日志正文的开头：行首，或者行首一串方括号（时间、线程/级别、logger，几段都行）加「: 」之后。聊天里贴的这句前面
	// 是玩家名，离线模式下中文名、带连字符的名字认不出是聊天行（mclog 的 chatRe 只认正版名的写法），连日志头整行贴进来也一样，
	// 不从行首锚住就会被当成核心损坏（2026-12-06 Carbon 复核 N3-1、N6-1）。
	fmlMissingCoreRe = regexp.MustCompile(`^\s*(?:(?:\[[^\]]*\]\s*)+:\s+)?Failed to find (?:forge version \S+ for MC \S+|Minecraft resource version \S+) at (.+?)\s*$`)
)

// coreMainClasses 各核心自己的启动类：Forge 1.17 起和 NeoForge 的 @ 参数文件里写的 BootstrapLauncher（NeoForge 21.1 装出来的也是它）、
// Forge 新版的 ForgeBootstrap、老 Forge 的 launchwrapper（只属于老 Forge）。NeoForge 新版的启动类没核实，没列；
// Forge 1.13–1.16.5 的启动器缺库时不报找不到类（见 forgeNeedInstallerRe），不在这里列。
var coreMainClasses = map[string][]string{
	"forge":    {"cpw.mods.bootstraplauncher.BootstrapLauncher", "net.minecraftforge.bootstrap.ForgeBootstrap", "net.minecraft.launchwrapper.Launch"},
	"neoforge": {"cpw.mods.bootstraplauncher.BootstrapLauncher"},
}

const (
	legacyForgeASM = "org.objectweb.asm.Type"
)

func ruleCoreBroken(c *ruleCtx) *Finding {
	at := -1
	var summary *msg.Message
	for _, re := range []*regexp.Regexp{coreArgsFileRe, coreJarAccessRe, coreJarCorruptRe} {
		if idx := c.find(re); len(idx) > 0 {
			at = idx[0]
			file := strings.TrimSpace(re.FindStringSubmatch(c.ls[at].text)[1])
			summary = msg.Sprintf("diagnostic.file", msg.Args{"file": file}, "找不到启动文件 %s，核心可能没有装完整，或文件已被删除", file)
			if re == coreJarCorruptRe {
				summary = msg.Sprintf("diagnostic.damaged", msg.Args{"file": file}, "启动文件 %s 已损坏，无法打开", file)
			}
			break
		}
	}
	if at < 0 {
		var cls string
		if at, cls = c.missingMainClass(); at >= 0 {
			if cls == legacyForgeASM {
				summary = msg.New("diagnostic.library", nil, "找不到核心启动要用的依赖库，核心可能没有装完整，或文件已被删除")
			} else {
				summary = msg.Sprintf("diagnostic.core", msg.Args{"className": cls}, "找不到核心的启动类 %s，核心的依赖库可能缺失或已损坏", cls)
			}
		}
	}
	if at < 0 {
		at, summary = c.forgeMissingFiles()
	}
	if at < 0 {
		return nil
	}
	var fixes []*msg.Message
	if !c.in.NoReinstall && !c.in.Temp { // 开服验证的临时服务器验证完就删，没有重装这一说
		fixes = append(fixes, c.reinstallFix())
	}
	if c.in.NoReinstall && !c.in.Temp {
		fixes = append(fixes, msg.New("diagnostic.restoreCore", nil, "这台服务器的核心无法自动重新安装，请手动将完整的核心文件放回服务器文件夹"))
	} else if len(fixes) > 0 && hostOS != "linux" {
		fixes = append(fixes, msg.New("diagnostic.antivirus", nil, "若文件是被杀毒软件删除的，请先将服务器文件夹加入它的排除项，再重新安装"))
	}
	return &Finding{
		Rule:       "core-broken",
		TitleMsg:   msg.New("diagnostic.missing", nil, "核心文件缺失或已损坏"),
		SummaryMsg: summary,
		Evidence:   c.evidence([]int{at}),
		CoreBroken: true,
		FixesMsg:   fixes,
	}
}

// reinstallFix 重新安装核心会做什么，随核心不同：Forge、NeoForge 要再跑一遍安装器，代理端没有存档和模组。
func (c *ruleCtx) reinstallFix() *msg.Message {
	switch c.in.Core {
	case "forge", "neoforge":
		return msg.New("diagnostic.reinstall", nil, "重新安装核心：只重新下载核心、重新运行安装器，存档、模组与配置保持不变")
	case "velocity", "waterfall":
		return msg.New("diagnostic.reinstallProxy", nil, "重新安装核心：只重新下载并替换核心文件，插件与配置保持不变")
	}
	return msg.New("diagnostic.reinstallPlain", nil, "重新安装核心：只重新下载并替换核心文件，存档、模组、插件与配置保持不变")
}

// missingMainClass 找不到的是这台服务器的核心自己的启动类（coreMainClasses）：核心的依赖库缺了或坏了
// （12-05 真机实测：删掉 bootstraplauncher 的 jar 就是这样）。只认最近一次启动以后、服务端还没打出带时间戳的日志以前的这两种：
//   - Java 启动器报的：上一行是「找不到或无法加载主类 类名」（随系统语言变，类名不一定在行尾，只看有没有完整地写着同一个类），
//     这一行是「ClassNotFoundException: 类名」，下一行不是栈帧；
//   - 老 Forge 的 ServerLaunchWrapper 报的 launchwrapper 或 ASM（见 forgeMissingLibsRe）。
//
// 服务端起来以后再找不到这几个类，是模组引用了别的版本的东西（1.12 的老模组放进新版 Forge / NeoForge / Fabric 就报 launchwrapper），
// 重装核心修不好。返回那一行的下标和类名，没有时下标是 -1。
func (c *ruleCtx) missingMainClass() (int, string) {
	classes := coreMainClasses[c.in.Core]
	if len(classes) == 0 {
		return -1, ""
	}
	logged := false
	for i, l := range c.ls {
		switch {
		case l.start:
			logged = false
			continue
		case l.level != "": // 带时间戳的服务端日志
			logged = true
			continue
		case logged || l.skip:
			continue
		}
		m := cnfeTailRe.FindStringSubmatch(l.text)
		if m == nil {
			continue
		}
		prev, next := "", ""
		if i > 0 {
			prev = c.ls[i-1].text
		}
		// Forge 1.12.2 的 ServerLaunchWrapper 找到 Launch 后还会检查 ASM。
		// ASM 不是启动主类，只有明确的缺库提示才算。
		if c.in.Core == "forge" && (m[1] == "net.minecraft.launchwrapper.Launch" || m[1] == legacyForgeASM) &&
			(forgeMissingLibsRe.MatchString(l.text) || forgeMissingLibsRe.MatchString(prev)) {
			return i, m[1]
		}
		if !contains(classes, m[1]) {
			continue
		}
		if i+1 < len(c.ls) {
			next = strings.TrimSpace(c.ls[i+1].text)
		}
		// 类名后面不能接着类名里的字符：栈帧里的「类名.main(」不算
		named := regexp.MustCompile(regexp.QuoteMeta(m[1]) + `(?:[^\w.$]|$)`).MatchString(prev)
		launcher := named && !strings.HasPrefix(next, "at ")
		if launcher {
			return i, m[1]
		}
	}
	return -1, ""
}

// forgeMissingFiles Forge 1.13–1.16.5 自己报的核心文件缺失：启动器 ServerMain 找不到依赖库（forgeNeedInstallerRe），
// 或者 FML 找不到 universal jar、处理器生成的那几个 jar（fmlMissingCoreRe）。这几句只有 Forge 打，别的核心不认。
// 返回那一行的下标和结论的说法，没有时下标是 -1。
func (c *ruleCtx) forgeMissingFiles() (int, *msg.Message) {
	if c.in.Core != "forge" {
		return -1, nil
	}
	if idx := c.find(forgeNeedInstallerRe); len(idx) > 0 {
		return idx[0], msg.New("diagnostic.library", nil, "找不到核心启动要用的依赖库，核心可能没有装完整，或文件已被删除")
	}
	if idx := c.find(fmlMissingCoreRe); len(idx) > 0 {
		file := strings.TrimRight(fmlMissingCoreRe.FindStringSubmatch(c.ls[idx[0]].text)[1], `\/`)
		file = file[strings.LastIndexAny(file, `\/`)+1:] // 只说文件名：路径是这台电脑上服务器文件夹的绝对路径
		return idx[0], msg.Sprintf("diagnostic.missingFile", msg.Args{"file": file}, "找不到核心文件 %s，核心可能没有装完整，或文件已被删除", file)
	}
	return -1, nil
}

func extractDiagRelPath(full string) string {
	norm := strings.ReplaceAll(full, "/", `\`)
	low := strings.ToLower(norm)
	for _, anchor := range []string{`\bin\`, `\lib\`} {
		if idx := strings.LastIndex(low, anchor); idx >= 0 {
			return norm[idx+1:]
		}
	}
	return norm
}

// ---------- 7b Java 版本不对 / JVM 参数不被支持 ----------

var (
	classVerRe  = regexp.MustCompile(`UnsupportedClassVersionError: (\S+) has been compiled by a more recent version of the Java Runtime \(class file version (\d+)\.\d+\), this version of the Java Runtime only recognizes class file versions up to (\d+)\.\d+`)
	urlLoaderRe = regexp.MustCompile(`ClassLoaders\$AppClassLoader cannot be cast to class java\.net\.URLClassLoader`)
	featureRe   = regexp.MustCompile(`Mod (\S+) is missing a feature it requires to run`)
	featureReq  = regexp.MustCompile(`It requires (.+?) but (.+?) is available`)
	vmOptRe     = regexp.MustCompile(`Unrecognized VM option '(.+?)'|Unrecognized option: (\S+)`)
	noJVMRe     = regexp.MustCompile(`Could not create the Java Virtual Machine`)
	// Fabric Loader 写的「N 及以上」，三种语言（英文、简体、繁体，去掉了开头的「version / 版本」）。
	// 只认整数：加载器拿来比的当前版本只有大版本（日志里就写 21），要「25.0.1 及以上」的，换成 Java 25 还是不满足
	javaMinRe = regexp.MustCompile(`^(\d+)(?: or later| 及以上版本| 以上（含）)$`)
	javaDotRe = regexp.MustCompile(`\d\.\d`) // 要求里带小版本
)

// javaDownloads 「设置 → 启动与内存」里能下载的 Java 大版本，从低到高。名单是界面上的（core/java-versions.js），
// 后端没有；两边对不上时 TestJavaDownloadsMatchUI 会失败。
var macJavaDownloads = []int{11, 17, 21, 25}
var javaDownloads = []int{8, 11, 16, 17, 21, 25}

// followJava 说不出该换成哪一版 Java 时的修法（要求是一段范围、带小版本……）。
// dotted：要求里带小版本。能下载的只按大版本列，里面不一定有满足的，不指过去。
func (c *ruleCtx) followJava(dotted bool) string {
	if c.in.Temp {
		return tempJava + "满足要求的 Java"
	}
	if dotted {
		return "请按要求为此服务器切换 Java"
	}
	return "请按要求为此服务器切换 Java（可在「设置 → 启动与内存」中使用 MineDeck 下载的 Java）"
}

// tempJava 开服验证时 Java 版本不对的修法，后面接要哪一版。
const tempJava = "开服验证使用 MineDeck 按 Minecraft 版本选定的 Java，不能在此更换；正式开服时请使用"

// switchJava 要 Java need 或更高时的修法：指到能下载的、满足要求的那一版。
func (c *ruleCtx) switchJava(need int) *msg.Message {
	if c.in.Temp {
		return msg.Sprintf("diagnostic.tempJava", msg.Args{"major": msg.ID(need)}, "开服验证使用 MineDeck 按 Minecraft 版本选定的 Java，不能在此更换；正式开服时请使用 Java %d 或更高版本", need)
	}
	downloads := javaDownloads
	if hostOS == "darwin" {
		downloads = macJavaDownloads
	}
	i := slices.IndexFunc(downloads, func(v int) bool { return v >= need })
	switch {
	case i < 0:
		return msg.Sprintf("diagnostic.switchJava", msg.Args{"requiredJava": msg.ID(need)}, "请将此服务器切换为 Java %d 或更高版本（MineDeck 的下载列表里没有这样的版本，需自行安装）", need)
	case downloads[i] > need:
		return msg.Sprintf("diagnostic.useJava", msg.Args{"requiredJava": msg.ID(need), "availableJava": msg.ID(downloads[i])}, "请将此服务器切换为 Java %d 或更高版本（可在「设置 → 启动与内存」中使用 MineDeck 下载的 Java %d）", need, downloads[i])
	}
	return msg.Sprintf("diagnostic.selectJava", msg.Args{"requiredJava": msg.ID(need)}, "请将此服务器切换为 Java %d（可在「设置 → 启动与内存」中使用 MineDeck 下载的 Java）", need)
}

func ruleJava(c *ruleCtx) *Finding {
	if idx := c.find(classVerRe); len(idx) > 0 {
		m := classVerRe.FindStringSubmatch(c.ls[idx[0]].text)
		need, _ := strconv.Atoi(m[2])
		have, _ := strconv.Atoi(m[3])
		need, have = need-44, have-44 // 类文件版本 52 是 Java 8，61 是 Java 17，65 是 Java 21
		return &Finding{Rule: "java-version", TitleMsg: msg.New("diagnostic.version", nil, "Java 版本不对"), Evidence: c.evidence(idx),
			SummaryMsg: msg.Sprintf("diagnostic.needsJava", msg.Args{"className": strings.ReplaceAll(m[1], "/", "."), "requiredJava": msg.ID(need), "currentJava": msg.ID(have)}, "%s 需要 Java %d 或更高版本，当前使用的是 Java %d", strings.ReplaceAll(m[1], "/", "."), need, have),
			FixesMsg:   []*msg.Message{c.switchJava(need)}}
	}
	if idx := c.find(urlLoaderRe); len(idx) > 0 {
		return &Finding{Rule: "java-version", TitleMsg: msg.New("diagnostic.version", nil, "Java 版本不对"), Evidence: c.evidence(idx),
			Summary: "旧版 Forge（1.16.5 及更早）仅支持 Java 8，当前使用的 Java 版本过高",
			Fixes:   []string{"请将此服务器切换为 Java 8"}}
	}
	if idx := c.find(featureRe); len(idx) > 0 {
		f := &Finding{Rule: "java-version", TitleMsg: msg.New("diagnostic.version", nil, "Java 版本不对"), Evidence: c.evidence(idx)}
		var mods []string
		need := ""
		for _, i := range idx {
			mods = append(mods, featureRe.FindStringSubmatch(c.ls[i].text)[1])
			if i+1 < len(c.ls) {
				if m := featureReq.FindStringSubmatch(c.ls[i+1].text); m != nil {
					need = m[1]
					f.Details = append(f.Details, fmt.Sprintf("要求 %s，当前为 %s", m[1], m[2]))
				}
			}
		}
		f.Mods = uniq(mods)
		f.Summary = "模组声明的运行环境要求未满足（通常为 Java 版本不匹配）：" + strings.Join(f.Mods, "、")
		f.Fixes = []string{c.followJava(false)}
		if need != "" {
			f.Fixes[0] = fmt.Sprintf("请将此服务器切换为满足 %s 的 Java", need)
		}
		return f
	}
	if f := c.fabricJava(); f != nil {
		return f
	}
	if idx := c.find(vmOptRe); len(idx) > 0 && len(c.find(noJVMRe)) > 0 {
		var opts []string
		for _, i := range idx {
			m := vmOptRe.FindStringSubmatch(c.ls[i].text)
			opts = append(opts, m[1]+m[2])
		}
		opts = uniq(opts)
		fix := msg.New("diagnostic.removeJvm", nil, "在「设置 → 启动与内存」中移除这些 JVM 参数，或更换支持它们的 Java 版本")
		if c.in.Temp {
			fix = msg.New("diagnostic.tempJvm", nil, "正式开服时移除这些 JVM 参数，或更换支持它们的 Java 版本")
		}
		return &Finding{Rule: "jvm-option", TitleMsg: msg.New("diagnostic.flags", nil, "JVM 参数不被支持"), Evidence: c.evidence(append(idx, c.find(noJVMRe)...)),
			SummaryMsg: msg.Sprintf("diagnostic.unsupported", msg.Args{"options": strings.Join(opts, " ")}, "当前 Java 不支持这些启动参数，Java 虚拟机未能启动：%s", strings.Join(opts, " ")),
			FixesMsg:   []*msg.Message{fix}}
	}
	return nil
}

// fabricJava Fabric Loader 说模组要求的 Java 版本不对（和缺前置同一个句式，见 fabricDepRes）。
func (c *ruleCtx) fabricJava() *Finding {
	var idx []int
	var mods, details []string
	have, need, onlyMin := "", 0, true // need：几个模组要的最低版本里最高的；onlyMin：要求全是「N 及以上」
	dotted := false                    // 有没有带小版本的要求
	for i, l := range c.ls {
		if l.skip {
			continue
		}
		m, ok := fabricReq(fabricDepRes, l.text)
		if !ok || m.dep != "java" {
			continue
		}
		idx = append(idx, i)
		mods = append(mods, m.by)
		details = append(details, fmt.Sprintf("%s 需要 Java %s，当前为 Java %s", m.by, m.want, m.have))
		have = m.have
		if n := javaMinRe.FindStringSubmatch(m.want); n != nil {
			v, _ := strconv.Atoi(n[1])
			need = max(need, v)
		} else {
			onlyMin = false
			dotted = dotted || javaDotRe.MatchString(m.want)
		}
	}
	if len(idx) == 0 {
		return nil
	}
	f := &Finding{Rule: "java-version", TitleMsg: msg.New("diagnostic.version", nil, "Java 版本不对"), Mods: uniq(mods), Details: uniq(details), Evidence: c.evidence(idx)}
	for _, id := range f.Mods {
		f.Files = append(f.Files, c.modFile(id))
	}
	f.Files = uniq(f.Files)
	who := strings.Join(f.Mods, "、")
	if onlyMin {
		f.Summary = fmt.Sprintf("%s 需要 Java %d 或更高版本，当前使用的是 Java %s", who, need, have)
		f.FixesMsg = []*msg.Message{c.switchJava(need)}
		f.Fixes = []string{f.FixesMsg[0].Text}
	} else {
		f.Summary = fmt.Sprintf("%s 要求的 Java 版本和当前使用的 Java %s 不符", who, have)
		f.Fixes = []string{c.followJava(dotted)}
	}
	f.Fixes = append(f.Fixes, fmt.Sprintf("不想更换 Java 时，将提出要求的模组换成支持 Java %s 的版本", have))
	return f
}

// ---------- 8 端口被占 ----------

var (
	bindRe   = regexp.MustCompile(`\*\*\*\* FAILED TO BIND TO PORT|Address already in use|java\.net\.BindException|Couldn't bind to`)
	listenRe = regexp.MustCompile(`Starting Minecraft server on (\S*):(\d+)`)
	queryRe  = regexp.MustCompile(`Unable to initiali[sz]e (query|rcon|RCON)`)
)

func rulePort(c *ruleCtx) *Finding {
	idx := c.find(bindRe)
	if len(idx) == 0 {
		return nil
	}
	port := c.in.Port
	for _, l := range c.ls {
		if m := listenRe.FindStringSubmatch(l.text); m != nil {
			port, _ = strconv.Atoi(m[2])
		}
	}
	f := &Finding{Rule: "port-in-use", TitleMsg: msg.New("diagnostic.port.busy", nil, "端口被占"), Evidence: c.evidence(idx)}
	what, portKey := msg.New("diagnostic.port.name", nil, "服务器的端口"), "server-port"
	for _, i := range c.find(queryRe) {
		kind := queryRe.FindStringSubmatch(c.ls[i].text)[1]
		what = map[string]*msg.Message{"query": msg.New("diagnostic.port.query", nil, "查询（query）端口"), "rcon": msg.New("diagnostic.port.rcon", nil, "远程控制（RCON）端口")}[strings.ToLower(kind)]
		portKey = strings.ToLower(kind) + ".port"
		f.Evidence = c.evidence(append([]int{i}, idx...))
	}
	if port > 0 && portKey == "server-port" {
		f.SummaryMsg = msg.Sprintf("diagnostic.port.occupied", msg.Args{"port": msg.ID(port)}, "端口 %d 已被占用，服务器无法绑定（可能存在未关闭的残留进程、端口重复或被其他程序占用）", port)
	} else {
		f.SummaryMsg = msg.Sprintf("diagnostic.port.inUse", msg.Args{"portName": what}, "%s已被占用（可能存在未关闭的残留进程、端口重复或被其他程序占用）", what)
	}
	f.FixesMsg = []*msg.Message{msg.New("diagnostic.port.close", nil, "排查并关闭占用该端口的程序"), msg.New("diagnostic.port.change", nil, "或在 server.properties 中将 server-port 修改为其他端口（如 25566），好友连接时需同步更换端口")}
	if portKey != "server-port" { // 查询和 RCON 的端口跟玩家进服无关：改它，好友不用换地址
		f.FixesMsg[1] = msg.Sprintf("diagnostic.port.changeOther", msg.Args{"key": portKey}, "或在 server.properties 中将 %s 修改为其他空闲端口，好友连接地址无需变更", portKey)
	}
	return f
}

// ---------- 9 内存不够 ----------

var (
	oomRe     = regexp.MustCompile(`OutOfMemoryError: (Java heap space|GC overhead limit exceeded|Metaspace)`)
	reserveRe = regexp.MustCompile(`Could not reserve enough space for .*object heap|There is insufficient memory for the Java Runtime Environment to continue|Invalid maximum heap size|Native memory allocation \(\w+\) failed`)
)

func ruleMemory(c *ruleCtx) *Finding {
	if idx := c.find(reserveRe); len(idx) > 0 {
		f := &Finding{Rule: "out-of-memory", TitleMsg: msg.New("diagnostic.memory.title", nil, "内存不够"), Evidence: c.evidence(idx)}
		f.SummaryMsg = msg.New("diagnostic.memory.reserve", nil, "最大内存设置过高，本机可用内存不足，Java 虚拟机未能启动")
		if c.in.Temp {
			f.FixesMsg = []*msg.Message{msg.New("diagnostic.memory.temp", nil, "在「验证设置」中调小内存")}
		} else if s := c.suggestMB(false); s > 0 && s < c.in.XmxMB {
			f.FixesMsg = []*msg.Message{msg.Sprintf("diagnostic.memory.lower", msg.Args{"suggested": s, "current": c.in.XmxMB, "available": c.in.AvailMB}, "将最大内存调低至 %d MB 左右（当前 %d MB，本机可用约 %d MB）", s, c.in.XmxMB, c.in.AvailMB)}
		} else if s == 0 {
			f.FixesMsg = []*msg.Message{msg.New("diagnostic.memory.lowerHint", nil, "在「设置 → 启动与内存」中调小最大内存，低于本机可用内存 1–2 GB")}
		}
		if hostOS == "linux" { // 服务器上一般没有浏览器、游戏客户端
			f.FixesMsg = append(f.FixesMsg, msg.New("diagnostic.memory.linux", nil, "关闭这台服务器上占用内存较多的程序后再启动"))
		} else {
			f.FixesMsg = append(f.FixesMsg, msg.New("diagnostic.memory.desktop", nil, "关闭占用内存较多的程序（如浏览器、游戏客户端）后再启动"))
		}
		return f
	}
	idx := c.find(oomRe)
	if len(idx) == 0 {
		return nil
	}
	kind := oomRe.FindStringSubmatch(c.ls[idx[0]].text)[1]
	f := &Finding{Rule: "out-of-memory", TitleMsg: msg.New("diagnostic.memory.heapTitle", nil, "内存不够"), Evidence: c.evidence(idx)}
	if kind == "Metaspace" {
		f.SummaryMsg = msg.New("diagnostic.memory.metaspace", nil, "类元数据空间（Metaspace）用完了：模组太多，或者 JVM 参数里给 Metaspace 设了上限")
		f.FixesMsg = []*msg.Message{msg.New("diagnostic.memory.removeLimit", nil, "在「设置 → 启动与内存」里去掉 -XX:MaxMetaspaceSize 这类限制"), msg.New("diagnostic.memory.increase", nil, "同时适当调高最大内存")}
		if c.in.Temp {
			f.FixesMsg[0] = nil
			f.Fixes = []string{"正式开服时去掉 -XX:MaxMetaspaceSize 这类限制"}
		}
		return f
	}
	f.SummaryMsg = msg.Sprintf("diagnostic.memory.exhausted", msg.Args{"oomKind": kind}, "服务器运行中内存用完了（%s），最大内存设得太小", kind)
	if c.in.Temp {
		f.Fixes = []string{"在「验证设置」中调高内存（模组服一般 6–8 GB）"}
		f.FixesMsg = []*msg.Message{nil}
	} else if s := c.suggestMB(true); s > 0 {
		f.FixesMsg = []*msg.Message{msg.Sprintf("diagnostic.memory.raise", msg.Args{"suggested": s, "current": c.in.XmxMB, "total": c.in.RAMMB}, "把最大内存调到 %d MB（现在是 %d MB，本机共 %d MB）", s, c.in.XmxMB, c.in.RAMMB)}
	} else {
		f.FixesMsg = []*msg.Message{msg.New("diagnostic.memory.raiseHint", nil, "在「设置 → 启动与内存」里调高最大内存（模组服一般 6–8 GB）")}
	}
	f.FixesMsg = append(f.FixesMsg, msg.New("diagnostic.memory.extra", nil, "装了很多模组或者在跑大范围地形生成的话，再预留一些"))
	return f
}

// suggestMB 按本机内存算一个建议的最大内存（MB，取整到 1024）。up 为 true 表示要调高，否则调低。
// 不知道本机内存时返回 0。
func (c *ruleCtx) suggestMB(up bool) int {
	if up {
		if c.in.RAMMB <= 0 {
			return 0
		}
		limit := c.in.RAMMB - 2048 // 给系统留 2 GB
		want := max(c.in.XmxMB+2048, c.in.XmxMB*3/2)
		s := min(want, limit) / 1024 * 1024
		if s <= c.in.XmxMB || s < 1024 {
			return 0 // 本机已经给不了更多
		}
		return s
	}
	if c.in.AvailMB <= 0 {
		return 0
	}
	s := (c.in.AvailMB - 1024) / 1024 * 1024
	if s < 1024 {
		return 1024
	}
	return s
}

// ---------- 10 卡死被看门狗关掉 ----------

var (
	tickRe = regexp.MustCompile(`A single server tick took ([\d.]+) seconds \(should be max 0\.05\)`)
	// 后一种是 Spigot、Paper 自己的看门狗；它提前打的「has not responded for 10 seconds」只是警告，不算
	watchdogRe = regexp.MustCompile(`Considering it to be crashed, server will forcibly shutdown|The server has stopped responding! This is \(probably\) not a`)
)

func ruleWatchdog(c *ruleCtx) *Finding {
	idx := append(c.find(tickRe), c.find(watchdogRe)...)
	if len(idx) == 0 {
		return nil
	}
	secs := ""
	for _, i := range c.find(tickRe) {
		secs = tickRe.FindStringSubmatch(c.ls[i].text)[1]
	}
	f := &Finding{Rule: "watchdog", Title: "卡死被看门狗关掉", Evidence: c.evidence(idx)}
	if secs != "" {
		f.Summary = fmt.Sprintf("服务器的一次 tick 卡了 %s 秒，看门狗认为它死机了，把服务器强制关掉了", secs)
	} else {
		f.Summary = "服务器卡住太久，看门狗认为它死机了，把服务器强制关掉了"
	}
	f.Fixes = []string{
		"看崩溃报告里「Server thread」的堆栈，找出卡住主线程的模组，更新或禁用它",
		"生成新地形太重时，可以先预生成区块，或减小视距（view-distance）",
		"最后的办法：在 server.properties 里把 max-tick-time 设成 -1（关掉看门狗；卡住时不会自动重启）",
	}
	return f
}

// ---------- 11 没同意 EULA ----------

var eulaRe = regexp.MustCompile(`You need to agree to the EULA in order to run the server`)

func ruleEULA(c *ruleCtx) *Finding {
	idx := c.find(eulaRe)
	if len(idx) == 0 {
		return nil
	}
	return &Finding{Rule: "eula", TitleMsg: msg.New("diagnostic.eulaLicense", nil, "没同意 EULA"), Evidence: c.evidence(idx),
		SummaryMsg: msg.New("diagnostic.eula", nil, "服务器要求先同意 Minecraft EULA（最终用户许可协议）才能运行"),
		FixesMsg: []*msg.Message{msg.New("diagnostic.openEula", nil, "请阅读 https://aka.ms/MinecraftEULA ；若同意协议，请手动将服务器文件夹下 eula.txt 中的 eula=false 改为 eula=true 后重新启动"),
			msg.New("diagnostic.confirmEula", nil, "这一步只能由你自己决定，AI 不能替你同意")}}
}

// ---------- 12 好友进不来（模组对不上） ----------

var (
	channelRe  = regexp.MustCompile(`[Cc]hannel of mod "?([^"\s]+?)"? failed to connect: (.+)`)
	vanillaRe  = regexp.MustCompile(`You are trying to connect to a server that is running (NeoForge|Forge), but you are not`)
	voiceRe    = regexp.MustCompile(`has incompatible voice chat version \(server=(\S+), client=(\S+)\)`)
	mismatchRe = regexp.MustCompile(`mismatched mod channel list|This server has mods that require (?:Forge|NeoForge) to be installed on the client|Mod rejections`)
	lostRe     = regexp.MustCompile(`^(\S+?) (?:\(/[^)]*\) )?lost connection: `)
	// 登录阶段断开时（Forge 1.20.1 等）日志里的「玩家名」是 GameProfile 对象的 toString：
	// com.mojang.authlib.GameProfile@29746d4f[id=<null>,name=TesterA,properties={},legacy=false]
	profileRe = regexp.MustCompile(`GameProfile@?[0-9a-fA-F]*\[.*?\bname=([^,\]\s]+)`)
)

// playerName 从断开行里取出的「玩家名」：GameProfile 那种写法只留 name（测试报告 E-06：横幅把整个对象打了出来）；
// 取不出名字（name=<null>）时返回空。普通玩家名原样返回。
func playerName(s string) string {
	if !strings.Contains(s, "GameProfile") {
		return s
	}
	m := profileRe.FindStringSubmatch(s)
	if m == nil || m[1] == "<null>" || m[1] == "null" {
		return ""
	}
	return m[1]
}

func ruleClientMismatch(c *ruleCtx) *Finding {
	var idx []int
	var mods, details, players []string
	player := func(i int) {
		for j := i; j >= 0 && j > i-3; j-- {
			if m := lostRe.FindStringSubmatch(bodyOf(c.ls[j].text)); m != nil {
				if p := playerName(m[1]); p != "" {
					players = append(players, p)
				}
				return
			}
		}
	}
	for _, i := range c.find(channelRe) {
		m := channelRe.FindStringSubmatch(c.ls[i].text)
		idx, mods = append(idx, i), append(mods, m[1])
		details = append(details, fmt.Sprintf("%s：%s", m[1], strings.TrimSpace(m[2])))
		player(i)
	}
	for _, i := range c.find(vanillaRe) {
		idx = append(idx, i)
		details = append(details, "有人用没装加载器的原版客户端连了模组服")
		player(i)
	}
	for _, i := range c.find(voiceRe) {
		m := voiceRe.FindStringSubmatch(c.ls[i].text)
		idx, mods = append(idx, i), append(mods, "voicechat")
		details = append(details, fmt.Sprintf("Simple Voice Chat 的版本对不上（服务端兼容号 %s，客户端 %s）", m[1], m[2]))
	}
	for _, i := range c.find(mismatchRe) {
		idx = append(idx, i)
		details = append(details, "客户端和服务端装的模组对不上")
		player(i)
	}
	if len(idx) == 0 {
		return nil
	}
	f := &Finding{Rule: "client-mismatch", Title: "好友进不来（模组对不上）", Severity: "warn", Mods: uniq(mods), Details: uniq(details), Evidence: c.evidence(idx)}
	who := "有好友"
	if ps := uniq(players); len(ps) > 0 {
		who = strings.Join(ps, "、")
	}
	f.Summary = who + "连服时因为客户端和服务端的模组对不上被断开了"
	f.Fixes = []string{"让好友把整合包（或模组）更新到和服务端一致，加载器也要一样（NeoForge / Forge）", "服务端最近加了模组的，把新模组也发给好友装上"}
	if contains(f.Mods, "voicechat") {
		f.Fixes = append(f.Fixes, "Simple Voice Chat：服务端和每个人的客户端要装兼容号一样的版本")
	}
	return f
}

// bodyOf 去掉日志前缀，只留正文。
func bodyOf(text string) string {
	for _, sep := range []string{"]: "} {
		if i := strings.Index(text, sep); i >= 0 {
			return text[i+len(sep):]
		}
	}
	return text
}

// ---------- 13 配置文件被改坏 ----------

var (
	cfgFailRe  = regexp.MustCompile(`Failed loading config file (\S+?) of type (\w+) for modid (\S+)|Failed to load config(?:uration)? file (\S+)|Error loading config(?:uration)? file (\S+)`)
	cfgParseRe = regexp.MustCompile(`nightconfig\.core\.io\.ParsingException|ParsingException: (Invalid|Not enough data|Unexpected)|Invalid TOML`)
	cfgPathRe  = regexp.MustCompile(`((?:config|defaultconfigs|serverconfig)[\\/][\w.\-\\/]+\.(?:toml|json5?|cfg|properties|yml|yaml|txt|snbt))`)
)

func ruleBrokenConfig(c *ruleCtx) *Finding {
	idx := append(c.find(cfgFailRe), c.find(cfgParseRe)...)
	if len(idx) == 0 {
		return nil
	}
	var files, mods []string
	for _, i := range idx {
		t := c.ls[i].text
		m := cfgFailRe.FindStringSubmatch(t)
		if m != nil && m[3] != "" {
			mods = append(mods, m[3])
		}
		if p := cfgPathRe.FindStringSubmatch(t); p != nil {
			files = append(files, toSlash(p[1]))
		} else if m != nil { // 只有文件名（如 Forge 的 create-common.toml）
			files = append(files, baseName(m[1]+m[4]+m[5]))
		}
	}
	f := &Finding{Rule: "broken-config", Title: "配置文件被改坏", Mods: uniq(mods), Evidence: c.evidence(idx)}
	f.Details = uniq(files) // 这里是配置文件的相对路径，不是 jar
	if len(f.Details) > 0 {
		f.Summary = "模组的配置文件格式不对，读不进去：" + strings.Join(f.Details, "、")
	} else {
		f.Summary = "有模组的配置文件格式不对，读不进去"
	}
	f.Fixes = []string{"先备份这个配置文件，再删掉它（或恢复默认），让模组下次启动时重新生成", "改过它的话，检查有没有少了引号、括号或等号"}
	return f
}

// baseName、toSlash 和 filepath 的同名函数一样，只是 / 和 \ 都当作分隔符（日志里是 Windows 路径，测试在 Linux 上跑）。
func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

func toSlash(p string) string { return strings.ReplaceAll(p, `\`, "/") }
