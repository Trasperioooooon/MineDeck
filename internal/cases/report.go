package cases

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"minedeck/internal/casewire"
)

// Section 报告的一段。预览时一段一行，除第一段外都能去掉。
type Section struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Text    string `json:"text"`           // 要发出去的原文
	Lock    bool   `json:"lock,omitempty"` // 不能去掉：没有故障本身，别人对不上号
	Edit    bool   `json:"edit,omitempty"` // 可以改写的几段
	Max     int    `json:"max,omitempty"`  // 改写时最多几个字
	Log     bool   `json:"log,omitempty"`
}

// Masked 报告里换掉了几处，按种类。
type Masked struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// Report 可以公开的报告。
type Report struct {
	ID       string    `json:"id"`
	Sections []Section `json:"sections"`
	Masked   []Masked  `json:"masked"`
	Text     string    `json:"text"`   // 去掉 omit 以后的全文，界面复制的、提交的都是它
	Digest   string    `json:"digest"` // Text 的摘要，提交时带回来核对
}

// maxText 全文最多几个字节，比接收那头的上限（casewire.MaxText）小一截，留给最后一段的收尾。
const maxText = 60000

// Report 整理成报告；omit 是要去掉的段。用现在的名单再匿名化一遍：记下以后才认得的玩家名也要换掉。
func (s *Service) Report(id string, omit []string) (*Report, error) {
	s.mu.Lock()
	c := s.findLocked(id)
	if c == nil {
		s.mu.Unlock()
		return nil, ErrNoCase
	}
	cp := c.clone()
	s.mu.Unlock()

	var keep []string
	for _, f := range cp.Faults {
		for _, r := range f.Rules {
			keep = append(keep, r.Mods...)
		}
	}
	var pub *Public
	r := &Report{ID: cp.ID}
	if cp.Bug != nil {
		var env Env
		var probe *Probe
		pub, env, probe = s.publicBug(cp.Inst)
		r.Sections = cp.bugSections(env, probe)
	} else {
		pub, r.Sections = s.public(cp.Inst, keep...), cp.sections()
	}
	for i := range r.Sections {
		x := &r.Sections[i]
		scrub := pub.Text
		if x.ID == "change" || x.ID == "env" || x.ID == "mods" {
			scrub = pub.Names
		}
		x.Text, x.Summary = scrub(x.Text), scrub(x.Summary)
	}
	kept := slices.DeleteFunc(slices.Clone(r.Sections), func(x Section) bool { return !x.Lock && slices.Contains(omit, x.ID) })
	r.Text = compose(kept)
	r.Masked = countMasked(r.Text)
	r.Digest = digest(r.Text)
	return r, nil
}

func (c *Case) sections() []Section {
	last := c.Faults[len(c.Faults)-1]
	env := c.Before
	out := []Section{{ID: "problem", Title: "故障", Summary: c.title(), Text: c.problem(), Lock: true},
		{ID: "cause", Title: "原因", Summary: oneLine(c.Cause), Text: c.Cause, Edit: true, Max: maxNote / 3},
		{ID: "fix", Title: "解决办法", Summary: oneLine(c.Fix), Text: c.Fix, Edit: true, Max: maxNote / 3}}
	if ch := c.changes(c.After); len(ch) > 0 {
		out = append(out, Section{ID: "change", Title: "改动内容", Summary: summarize(ch), Text: strings.Join(ch, "\n")})
	}
	out = append(out, Section{ID: "env", Title: "环境", Summary: fmt.Sprintf("%s · Java %d · %d MB", env.core(), env.Java, env.XmxMB), Text: env.text()})
	log := strings.Join(last.Log, "\n")
	if last.Crash != "" {
		log = strings.TrimSpace(log + "\n\n----- 崩溃报告节选 -----\n" + last.Crash)
	}
	if log != "" {
		out = append(out, Section{ID: "log", Title: "关键日志", Summary: itoa(strings.Count(log, "\n")+1) + " 行", Text: log, Log: true})
	}
	if len(env.Mods) > 0 {
		var b strings.Builder
		for _, m := range env.Mods {
			b.WriteString(m.name())
			if m.Off {
				b.WriteString("（已禁用）")
			}
			b.WriteByte('\n')
		}
		out = append(out, Section{ID: "mods", Title: "模组清单", Summary: itoa(len(env.Mods)) + " 个", Text: strings.TrimSpace(b.String())})
	}
	return out
}

// problem 每种报错一段，按出现的先后。
func (c *Case) problem() string {
	var b strings.Builder
	for i, f := range c.Faults {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "特征：%s\n", f.Print)
		for _, r := range f.Rules {
			fmt.Fprintf(&b, "规则：%s（%s）\n%s\n", r.Rule, r.Title, r.Summary)
			for _, d := range r.Details {
				fmt.Fprintf(&b, "- %s\n", d)
			}
		}
		when := "启动过程中退出"
		if f.UpSec > 0 {
			when = "启动完成 " + ago(f.UpSec) + "后退出"
		}
		fmt.Fprintf(&b, "%s，出现 %d 次\n", when, f.Count)
	}
	if c.State == Fixed {
		b.WriteString(map[string]string{ByAuto: "修复后已正常运行，由程序确认\n", ByUser: "由用户确认已解决\n"}[c.FixedBy])
	}
	return strings.TrimSpace(b.String())
}

func ago(sec int) string {
	switch {
	case sec < 60:
		return itoa(sec) + " 秒"
	case sec < 3600:
		return itoa(sec/60) + " 分钟"
	}
	return itoa(sec/3600) + " 小时"
}

func (e Env) text() string {
	lines := []string{"核心：" + e.core(), "Java：" + itoa(e.Java), fmt.Sprintf("内存：最大 %d MB（本机 %d MB）", e.XmxMB, e.RAMMB)}
	if len(e.JVM) > 0 {
		lines = append(lines, "JVM 参数："+strings.Join(e.JVM, " "))
	}
	return strings.Join(append(lines, "系统："+e.OS, "MineDeck："+e.App), "\n")
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// compose 拼成 Markdown。清单和日志放进代码块；代码块外的字要转义，否则「<玩家>」会被当成网页标签吃掉，
// 「@某某」以后转到 GitHub 上会给同名的人发通知。
func compose(sec []Section) string {
	var b strings.Builder
	for _, x := range sec {
		if strings.TrimSpace(x.Text) == "" {
			continue
		}
		if maxText-b.Len() < 200 { // 放不下了：日志、模组清单排在最后，先省它们
			break
		}
		fmt.Fprintf(&b, "### %s\n\n", x.Title)
		if x.Edit {
			b.WriteString(escapeMD(x.Text) + "\n\n")
			continue
		}
		fence := "```"
		for strings.Contains(x.Text, fence) {
			fence += "`"
		}
		text := x.Text
		if left := maxText - b.Len(); len(text) > left {
			text = clip(text, left)
		}
		fmt.Fprintf(&b, "%stext\n%s\n%s\n\n", fence, text, fence)
	}
	b.WriteString(casewire.Mark + "\n")
	return b.String()
}

var mdSpecial = regexp.MustCompile("[\\\\`*_{}\\[\\]<>#|~!]")

func escapeMD(s string) string {
	s = mdSpecial.ReplaceAllString(s, `\${0}`)
	s = strings.ReplaceAll(s, "@", "@\u200b")
	return strings.ReplaceAll(s, "\n", "  \n")
}

var placeholderRe = regexp.MustCompile(`<(玩家|服务器名|存档名|服务器文件夹|路径|IP 地址|网址|邮箱|UUID|用户名|计算机名|局域网IP|程序目录|用户目录)>|\*\*\*`)

// countMasked 数全文里换掉了几处。
func countMasked(s string) []Masked {
	name := map[string]string{"服务器文件夹": "文件夹路径", "路径": "文件夹路径", "程序目录": "文件夹路径", "用户目录": "文件夹路径", "局域网IP": "IP 地址", "玩家": "玩家名", "UUID": "玩家 UUID"}
	out := []Masked{}
	for _, m := range placeholderRe.FindAllStringSubmatch(strings.ReplaceAll(s, `\`, ""), -1) {
		k := m[1]
		if k == "" {
			k = "密钥"
		}
		if n, ok := name[k]; ok {
			k = n
		}
		if i := slices.IndexFunc(out, func(x Masked) bool { return x.Kind == k }); i >= 0 {
			out[i].Count++
		} else {
			out = append(out, Masked{Kind: k, Count: 1})
		}
	}
	return out
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
