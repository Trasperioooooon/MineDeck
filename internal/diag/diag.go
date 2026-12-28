// Package diag 本地规则排错（设计文档 §5.3）：从一次启动的控制台输出里认出 NeoForge / Forge 等服务端的常见报错，
// 给出中文结论和修复办法。不联网、不花钱，没配置 AI 也照常工作；控制台顶部的报错横幅就是它的结果。
//
// 另有给 AI 打包上下文用的精简函数（Condense、CrashSummary、HsErrSummary）。
//
// 不依赖 Windows，Linux 上可以直接测试。规则库的样本在 testdata/。
package diag

import (
	"regexp"
	"strings"

	"minedeck/internal/mclog"
	"minedeck/internal/modinfo"
	"minedeck/internal/msg"
)

// Input 要分析的东西。只有 Lines 是必需的，其余的有就用（比如推荐内存要知道本机内存）。
type Input struct {
	Lines     []string     // 控制台输出（一般是最近一次启动以来的，见 SinceStart）
	Events    mclog.Events // 与 Lines 同一快照的进程事件，旧日志可以不传
	Core      string       // neoforge / forge / fabric / paper …
	MC        string       // Minecraft 版本
	JavaMajor int
	JavaPath  string // 实例配置的 java 可执行文件路径（可选，用来区分便携 Java 与本机 Java）
	XmxMB     int
	RAMMB     int // 本机内存总量
	AvailMB   int // 本机可用内存
	Port      int // server.properties 里的端口
	Mods      []modinfo.Mod
	// FindClass 这个类在哪个 jar 里（客户端模组规则用：报错里只有类名时据此找到 jar）；可以为 nil
	FindClass func(class string) string
	// LastStartError 上一次点启动没起来的原因（端口被占、找不到 Java……，MineDeck 自己记的，见 inst.LastStartError）。
	// 有的话排在结论最前面：这类失败发生在服务端起来之前，控制台里没有服务端的报错可认
	LastStartError string
	// Temp 工具箱开服验证的临时服务器（serverpack.Judge）：没登记进服务器列表、验证完就删，没有「设置 → 启动与内存」，
	// 加载器版本跟着整合包、Java 由 MineDeck 选。加载器和 Java 版本不对时，修复建议不指到设置页去
	Temp bool
}

// JavaBroken 认出便携 Java 损坏或无法启动时附带的大版本号，供控制台横幅直接挂「重新下载 Java N」。
type JavaBroken struct {
	Major int `json:"major"`
}

// Finding 一条结论。
type Finding struct {
	TitleMsg   *msg.Message   `json:"titleMsg,omitempty"`
	SummaryMsg *msg.Message   `json:"summaryMsg,omitempty"`
	DetailsMsg []*msg.Message `json:"detailsMsg,omitempty"`
	FixesMsg   []*msg.Message `json:"fixesMsg,omitempty"`

	Rule       string      `json:"rule"`                 // 规则编号，如 missing-deps
	Title      string      `json:"title"`                // 「缺少前置模组」
	Summary    string      `json:"summary"`              // 一句话结论
	Details    []string    `json:"details,omitempty"`    // 逐项说明
	Fixes      []string    `json:"fixes,omitempty"`      // 怎么修
	Evidence   []string    `json:"evidence,omitempty"`   // 认出来的那几行原文（最多 5 行）
	Mods       []string    `json:"mods,omitempty"`       // 相关的模组 ID
	Files      []string    `json:"files,omitempty"`      // 相关的 jar 文件名
	Severity   string      `json:"severity"`             // error：起不来或崩了；warn：还能跑，但有问题
	JavaBroken *JavaBroken `json:"javaBroken,omitempty"` // 便携 Java 无法启动时附带 {major}
	CoreBroken bool        `json:"coreBroken,omitempty"` // 核心文件缺失或损坏（core-broken）：横幅上直接给「重新安装核心」（B5-34）
}

// Report 一次分析的结果。
type Report struct {
	Findings []Finding `json:"findings"`
	Crashed  bool      `json:"crashed"`        // 服务器自己退出了（不是用户停的）
	Exit     string    `json:"exit,omitempty"` // 退出时 MineDeck 写的那一行
	Lines    int       `json:"lines"`          // 分析了多少行
}

// StartMark MineDeck 每次启动服务器时写进控制台的第一行的开头。
const StartMark = mclog.StartMark

// SinceStart 取最近一次启动以来的输出（含启动那一行）；没有启动记录时原样返回。
func SinceStart(lines []string) []string {
	tail, _ := mclog.Events(nil).SinceStart(lines)
	return tail
}

// line 一行输出：原文（去掉颜色和格式码）、是不是聊天或 MineDeck 自己写的行。
type line struct {
	text  string
	start bool
	skip  bool // 玩家聊天、MineDeck 的命令回显和提示：规则不看这些行（玩家打一句「FAILED TO BIND TO PORT」不算）
	level string
}

// parseLines 原始输出 → 规则看的行（去掉颜色、认出聊天和 MineDeck 自己的行）。
func parseLines(raw []string, events mclog.Events) []line {
	ls := make([]line, len(raw))
	for i, r := range raw {
		p := mclog.Parse(r)
		say := p.Level == "INFO" && sayRe.MatchString(p.Body) // /say、/me 的广播：玩家或控制台说的话，同样不看
		event := events.At(i, p.Text)
		ls[i] = line{text: p.Text, start: event == mclog.Start, skip: event != mclog.NoEvent || p.Kind == mclog.Chat || p.Kind == mclog.MineDeck || say, level: p.Level}
	}
	return ls
}

// Reinstall 描述当前服务器可用的重装方式，由掌握完整实例设置的操作层判断。
type Reinstall uint8

const (
	NoReinstall Reinstall = iota
	ReplaceFiles
	RunInstaller
	ReplaceProxy
)

// AnalyzeWeb 仅用于网页的本地诊断，其他消费者保留原来的报告。
func AnalyzeWeb(in Input, mode Reinstall) Report { return analyze(in, true, mode) }

// Analyze 按规则逐条检查。
func Analyze(in Input) Report { return analyze(in, false, NoReinstall) }
func analyze(in Input, web bool, mode Reinstall) Report {
	ls := parseLines(in.Lines, in.Events)
	rep := Report{Findings: []Finding{}, Lines: len(ls)}
	rep.Crashed, rep.Exit = exitState(in.Core, in.Lines, in.Events)
	ctx := &ruleCtx{in: in, ls: ls, web: web, reinstall: mode}
	for _, r := range rules {
		if f := r(ctx); f != nil {
			if f.Severity == "" {
				f.Severity = "error"
			}
			rep.Findings = append(rep.Findings, *f)
		}
	}
	if in.Core == "fabric" {
		prioritizeFabricJava(rep.Findings, in.Mods)
	}
	if rep.Crashed {
		hasErr := false
		for _, f := range rep.Findings {
			hasErr = hasErr || f.Severity == "error"
		}
		if !hasErr {
			rep.Findings = append(rep.Findings, Finding{Rule: "crash", TitleMsg: msg.New("diagnostic.crash", nil, "服务器异常退出"), Severity: "error",
				SummaryMsg: msg.New("diagnostic.unknown", nil, "服务器异常退出，本地规则未能识别具体原因。"),
				FixesMsg:   []*msg.Message{msg.New("diagnostic.inspect", nil, "查看控制台退出前最后几行 ERROR 和异常堆栈"), msg.New("diagnostic.ai", nil, "如已配置 AI，可让 AI 结合崩溃报告分析")},
				Evidence:   []string{rep.Exit}})
		}
	}
	if in.LastStartError != "" { // 放在「异常退出」的判断之后：这条说的是这次没起来，不影响上一次运行是不是崩了
		rep.Findings = append([]Finding{{Rule: "start-failed", TitleMsg: msg.New("diagnostic.start", nil, "上次未能启动"), Severity: "error",
			Summary:  in.LastStartError,
			FixesMsg: []*msg.Message{msg.New("diagnostic.retry", nil, "按提示原因处理后重新启动"), msg.New("diagnostic.clear", nil, "启动成功后此提示将自动消失")}}}, rep.Findings...)
	}
	for i := range rep.Findings {
		rep.Findings[i].finish(web)
	}
	return rep
}

// 消息和中文在规则命中时一同构造。未覆盖的细节保留原文和对应的空位，
// 给助手、游戏内 AI、MCP 和故障记录的报告不序列化消息。
func (f *Finding) finish(web bool) {
	if f.TitleMsg != nil {
		f.Title = f.TitleMsg.Text
	}
	if f.SummaryMsg != nil {
		f.Summary = f.SummaryMsg.Text
	}
	f.Details, f.DetailsMsg = align(f.Details, f.DetailsMsg)
	f.Fixes, f.FixesMsg = align(f.Fixes, f.FixesMsg)
	if !web {
		f.TitleMsg, f.SummaryMsg = nil, nil
		f.DetailsMsg, f.FixesMsg = nil, nil
	}
}

func align(text []string, messages []*msg.Message) ([]string, []*msg.Message) {
	for len(messages) < len(text) {
		messages = append(messages, nil)
	}
	for len(text) < len(messages) {
		text = append(text, "")
	}
	for i, m := range messages {
		if m != nil {
			text[i] = m.Text
		}
	}
	return text, messages
}

// Fabric 会把内嵌的可选模组一起列入版本冲突。无法定位独立模组的服务器版本提示
// 排到 Java 结论之后，保留其他诊断的原有顺序和全部证据。
func prioritizeFabricJava(fs []Finding, mods []modinfo.Mod) {
	for i, f := range fs {
		if f.Rule != "java-version" {
			continue
		}
		// 提出 Java 要求的也只是内嵌的可选模组时，换 Java 未必有用，不提前
		if len(mods) > 0 && len(f.Mods) > 0 && !directFabricMod(f.Mods, mods) {
			return
		}
		var later []Finding
		ordered := fs[:0]
		for _, candidate := range fs[:i] {
			if candidate.Title == hostMismatchTitle && !directFabricMod(candidate.Mods, mods) {
				later = append(later, candidate)
			} else {
				ordered = append(ordered, candidate)
			}
		}
		ordered = append(ordered, f)
		copy(fs[len(ordered):], later)
		return
	}
}

func directFabricMod(ids []string, mods []modinfo.Mod) bool {
	for _, m := range mods {
		if m.Disabled {
			continue
		}
		for _, id := range ids {
			if m.ID == id || contains(m.ExtraAlso, id) || contains(m.Also, id) {
				return true
			}
		}
	}
	return false
}

// sayRe /say 的广播「[Server] …」「[Steve] …」和 /me 的「* Steve …」。
var sayRe = regexp.MustCompile(`^(\[[A-Za-z0-9_ ]{1,16}\] |\* [A-Za-z0-9_]{1,16} )`)

// 控制台里打的停服命令（同 inst 的 stopCommand：认大小写和前面的 /）。各核心认的不一样：服务端是 stop，
// Velocity 是 shutdown、end、stop，Waterfall 只有 end。
var (
	stopCmdRe    = regexp.MustCompile(`^> /?(?i:stop)(\s|$)`)
	proxyStopRes = map[string]*regexp.Regexp{
		"velocity":  regexp.MustCompile(`^> /?(?i:shutdown|end|stop)(\s|$)`),
		"waterfall": regexp.MustCompile(`^> /?(?i:end)(\s|$)`),
	}
)

// exitState 最近一次启动之后服务器有没有自己退出：有退出行，而且之前没有用户停服、强杀或在控制台打停服命令。
func exitState(core string, lines []string, events mclog.Events) (crashed bool, exit string) {
	start := max(0, events.LastStart(lines))
	stopCmd := stopCmdRe
	if re := proxyStopRes[core]; re != nil {
		stopCmd = re
	}
	user := false
	for i := start; i < len(lines); i++ {
		l := lines[i]
		switch events.At(i, l) {
		case mclog.Stop, mclog.WorldStop, mclog.ForceStop, mclog.TimeoutStop, mclog.CommandStop:
			user = true
		case mclog.CleanExit:
			return false, l
		case mclog.ProcessExit:
			return !user, l
		default:
			if stopCmd.MatchString(l) {
				user = true
			}
		}
	}
	return false, ""
}

// ruleCtx 规则共用的东西。
type ruleCtx struct {
	web       bool
	reinstall Reinstall
	in        Input
	ls        []line
}

// find 找匹配 re 的行（跳过聊天和 MineDeck 的行），返回下标。
func (c *ruleCtx) find(re *regexp.Regexp) []int {
	var out []int
	for i, l := range c.ls {
		if !l.skip && re.MatchString(l.text) {
			out = append(out, i)
		}
	}
	return out
}

// evidence 取这几行原文（最多 60 行，每行最多 4000 字，B4-04）。
func (c *ruleCtx) evidence(idx []int) []string {
	var out []string
	seen := map[string]bool{}
	for _, i := range idx {
		t := strings.TrimSpace(c.ls[i].text)
		if r := []rune(t); len(r) > 4000 {
			t = string(r[:4000]) + "…"
		}
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
		if len(out) == 60 {
			break
		}
	}
	return out
}

// modByMixin 按 mixin 配置文件名找模组。
func (c *ruleCtx) modByMixin(cfg string) (id, file string) {
	for _, m := range c.in.Mods {
		if m.Disabled {
			continue
		}
		if contains(m.Mixins, cfg) || c.in.Core == "fabric" && contains(m.ExtraMixins, cfg) {
			return m.ID, m.File
		}
	}
	return "", ""
}

// modFile 按模组 ID 找 jar。
func (c *ruleCtx) modFile(id string) string {
	for _, m := range c.in.Mods {
		if m.Disabled {
			continue
		}
		if m.ID == id || contains(m.Also, id) || c.in.Core == "fabric" && contains(m.ExtraAlso, id) {
			return m.File
		}
	}
	return ""
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

func uniq(ss []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range ss {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// isModded 是不是模组服（有 mods 目录的核心）。
func (c *ruleCtx) isModded() bool {
	switch c.in.Core {
	case "neoforge", "forge", "fabric", "mohist", "banner":
		return true
	}
	return false
}
