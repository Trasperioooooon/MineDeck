// Package hintcheck 判断简中错误能否放进界面摘要，并为显式修复提示提供更严格的文案检查。
package hintcheck

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 与网页 String.trim 和正则空白字符一致，包括不换行空格和 BOM。
const spaces = `\s\v\p{Z}\x{FEFF}`

var (
	reWinDrive   = regexp.MustCompile(`(?:^|[^A-Za-z0-9])[A-Za-z]:[\\/]`)
	reBackslash  = regexp.MustCompile(`[^\s\\「『"'(（]\\[^\s\\」』"')）]`)
	reUnixPath   = regexp.MustCompile(`(?:^|[^\w./\\-])\/[\w.-]+\/`)
	reRelFileExt = regexp.MustCompile(`\.[A-Za-z][A-Za-z0-9]{0,7}\b`)
	reExecErr    = regexp.MustCompile(`(?i)fork/exec|exit status|\bi/o\b`)
	reURL        = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s」』"')）>]`)
	reColonSpace = regexp.MustCompile(`: `)
	reEnWords    = regexp.MustCompile(`\b[a-z]{2,}(?: [a-z]{2,})+\b`)
	reEnPhrase   = regexp.MustCompile(`(?i)\b(?:bad gateway|bad request|not found|forbidden|unauthori[sz]ed|internal server error|service unavailable|gateway time-?out|too many requests|access denied|permission denied|connection (?:refused|reset|closed)|timed out|no such host|broken pipe)\b`)
	reEOF        = regexp.MustCompile(`\bEOF\b`)
	reHTTPCode   = regexp.MustCompile(`(?i)\bHTTP[` + spaces + `]*\d{3}\b`)
	reHex        = regexp.MustCompile(`(?i)\b0x[0-9a-f]{4,}\b`)
)

var (
	reHan = regexp.MustCompile(`[\x{3400}-\x{9fff}]`)
	// 运行时允许单独的文件名和引号中的反斜杠，仍排除路径和技术错误。
	summaryTraces = []*regexp.Regexp{
		regexp.MustCompile(`[^` + spaces + `\\「『"'“‘(（]\\[^` + spaces + `\\」』"'”’)）]`),
		regexp.MustCompile(`(?:^|[^\w./\\\x{3400}-\x{9fff}-])/[\w.\x{3400}-\x{9fff}-]+/`),
		regexp.MustCompile(`[\w.\x{3400}-\x{9fff}-]+/[^/` + spaces + `]*\.[A-Za-z][A-Za-z0-9]{0,7}\b`),
		regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^` + spaces + `」』"'”’)）>]`),
		regexp.MustCompile(reEnPhrase.String() + `(?:$|[^.]|\.(?:$|[^A-Za-z0-9]))`),
	}
	commonTraces = []*regexp.Regexp{reWinDrive, reExecErr, reColonSpace, reEnWords, reEOF, reHTTPCode, reHex}
)

func firstTrace(s string, extra []*regexp.Regexp) *regexp.Regexp {
	for _, patterns := range [][]*regexp.Regexp{commonTraces, extra} {
		for _, pat := range patterns {
			if pat.MatchString(s) {
				return pat
			}
		}
	}
	return nil
}

// SafeSummary 只检查当前未结构化的简中原文。排除旧客户端同样不会展示的通用错误，
// 不从原文提取参数，也不把此判定用于其他语言。
func SafeSummary(s string) bool {
	s = strings.TrimFunc(s, func(r rune) bool { return r == '\uFEFF' || r != '\u0085' && unicode.IsSpace(r) })
	switch s {
	case "", "未知错误", "导入失败", "上传失败", "添加失败", "登录失败":
		return false
	}
	return utf8.RuneCountInString(s) <= 60 && !strings.ContainsAny(s, "\r\n") &&
		reHan.MatchString(s) && firstTrace(s, summaryTraces) == nil
}

// CheckUIHint 审核显式修复提示，额外禁止单独的文件扩展名等技术细节。
func CheckUIHint(hint string) error {
	if strings.TrimSpace(hint) == "" {
		return fmt.Errorf("hint 不能为空")
	}
	if !reHan.MatchString(hint) {
		return fmt.Errorf("hint 缺少中文：%q", hint)
	}
	if n := utf8.RuneCountInString(hint); n > 60 {
		return fmt.Errorf("hint 超过 60 字（%d 字）：%q", n, hint)
	}
	if strings.ContainsAny(hint, "\r\n") {
		return fmt.Errorf("hint 不能换行：%q", hint)
	}
	if pat := firstTrace(hint, []*regexp.Regexp{reBackslash, reUnixPath, reRelFileExt, reURL, reEnPhrase}); pat != nil {
		return fmt.Errorf("hint 命中前端技术痕迹过滤（%s）：%q", pat.String(), hint)
	}
	return nil
}
