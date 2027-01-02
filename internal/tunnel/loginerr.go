package tunnel

import (
	"regexp"
	"strings"
)

// 登录节点（frps）失败的原因由服务端给出，可能跨行：第一行只有「login to server failed: server said」，
// 具体原因在下一行，往往不带「error」「失败」这类字样。逐行按关键词挑会丢掉它，所以登录失败单独处理：
// 记下报错行，把紧跟着的、属于同一条报错的几行接在后面。

// maxLoginFollowUps 一条登录失败最多接几行后续说明。卡片上只放得下几行，全文在日志里。
const maxLoginFollowUps = 3

// loginFailure 正在收集后续说明的一条登录失败。
type loginFailure struct {
	summary   string   // 中文结论，可能为空
	parts     []string // 报错行和后续各行，已脱敏
	truncated bool     // 报错行自己没说完，后面应当还有原因
}

func (f *loginFailure) text() string {
	s := f.summary + strings.Join(f.parts, " ")
	if f.truncated && len(f.parts) == 1 {
		s += "（frpc 未给出原因）"
	}
	return s
}

var (
	// frpcRecordStart 一条新日志的开头：时间、级别或源码位置。
	frpcRecordStart = regexp.MustCompile(`^\s*(?:\d{4}[-/]\d{2}[-/]\d{2}[ T]\d{2}:\d{2}:\d{2}|\[[A-Z]\]|\[(?:TRACE|DEBUG|INFO|WARN|ERROR)\]|\[[\w./-]+\.go:\d+\])`)
	// loginFailureTruncated 报错停在「server said」或冒号上，原因不在这一行。
	loginFailureTruncated = regexp.MustCompile(`(?i)(?:server said|[:：])\s*$`)
)

// isLoginFailure 这一行是不是登录节点失败。中文的一句是樱花 frpc 的说法（樱花帮助文档的「frpc 常见日志对照」）。
func isLoginFailure(line, low string) bool {
	return strings.Contains(low, "login to server failed") || strings.Contains(low, "login to the server failed") ||
		strings.Contains(low, "connect to server error") || strings.Contains(line, "登录节点失败")
}

// platformLoginSummary 平台隧道登录失败的中文结论。原文已经是中文的不再加。
func platformLoginSummary(provider, low string) string {
	if !strings.Contains(low, "login to server failed") && !strings.Contains(low, "login to the server failed") {
		return ""
	}
	switch provider {
	case "openfrp":
		return "登录 OpenFrp 节点失败："
	case "natfrp":
		return "登录樱花穿透节点失败："
	}
	return ""
}

// beginLoginFailure 记下一条登录失败。后面的行只在看得出属于这条报错时才接：报错行带日志前缀的，
// 没有前缀的后续行是同一条日志；都没有前缀时分不清，只有报错行明显没说完才接。
func (m *Manager) beginLoginFailure(t *Tunnel, rs *runState, line, summary string, mask func(string) string) {
	reason := frpcReason(line)
	f := &loginFailure{summary: summary, parts: []string{mask(reason)}, truncated: loginFailureTruncated.MatchString(reason)}
	rs.loginFail = nil
	if f.truncated || frpcRecordStart.MatchString(frpcColorCode.ReplaceAllString(line, "")) {
		rs.loginFail = f
	}
	m.setLastErr(t.ID, mask(f.text()))
}

// continueLoginFailure 这一行是上一条登录失败的后续说明时接上去，返回 true。不是的停止收集，返回 false，照常处理。
func (m *Manager) continueLoginFailure(t *Tunnel, rs *runState, line, low string, mask func(string) string) bool {
	f := rs.loginFail
	if f == nil {
		return false
	}
	text := strings.TrimSpace(frpcColorCode.ReplaceAllString(line, ""))
	if text == "" && len(f.parts) == 1 {
		return true // 报错行和原因之间的空行
	}
	if text == "" || frpcRecordStart.MatchString(text) || isLoginFailure(line, low) || isFrpcStatusLine(line, low) {
		rs.loginFail = nil
		return false
	}
	f.parts = append(f.parts, mask(text))
	if len(f.parts) > maxLoginFollowUps {
		rs.loginFail = nil
	}
	m.setLastErr(t.ID, mask(f.text())) // 各行拼起来以后再遮一次：结论里的字、跨行拼出来的字也不能是凭据
	return true
}

// isFrpcStatusLine 不带日志前缀时也不能当成报错说明的行：条款确认、连上了、给出公网地址、开始重连，以及 OpenFrp 退出前的几句。
func isFrpcStatusLine(line, low string) bool {
	return isTermsPrompt(line, low) || isFrpcSuccess(line, low) ||
		strings.Contains(line, ">>") || strings.Contains(low, "try to connect to server") ||
		isOpenfrpOutdated(line) || isOpenfrpNoConfig(line)
}
