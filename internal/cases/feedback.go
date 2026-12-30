package cases

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// 反馈 MineDeck 自己的问题：AI 帮忙时碰上了写成草稿，或者人自己填。和故障记录存在一起、走同一套匿名化和提交，
// 只是没有症状、不判断修没修好。

// Bug 一条反馈。
type Bug struct {
	Problem string `json:"problem"`
	Steps   string `json:"steps,omitempty"`
	Expect  string `json:"expect,omitempty"`
	By      string `json:"by,omitempty"`      // 外部 AI 写的，记它报的名字
	Session string `json:"session,omitempty"` // 应用内助手的哪个会话写的，对话末尾据此给入口
}

// Draft 反馈一直是草稿，直到提交。
const Draft State = "draft"

// 各项最多几个字。界面的输入框照 Section.Max 限。
const (
	maxProblem = 200
	maxExpect  = 300
	maxRepro   = 800
	maxDrafts  = 10 // AI 最多攒几条没提交的
)

var (
	ErrEmpty  = errors.New("请先填写问题")
	ErrDrafts = errors.New("没提交的反馈已经有 10 条，先请用户在「设置 → 关于与其他」里处理")
)

// BugItem 列表里的一行。
type BugItem struct {
	ID        string    `json:"id"`
	Inst      string    `json:"inst,omitempty"`
	Title     string    `json:"title"`
	By        string    `json:"by,omitempty"`
	Session   string    `json:"session,omitempty"`
	Opened    time.Time `json:"opened"`
	Submitted bool      `json:"submitted"`
	Unsure    bool      `json:"unsure,omitempty"`
}

// blank 一个字都没写、也没发出去过：不列出来，下次新建时接着用。
func (c *Case) blank() bool { return !c.sent() && *c.Bug == Bug{} }

// Feedback 所有反馈，新的在前；还空着的不列。
func (s *Service) Feedback() []BugItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	out := []BugItem{}
	for _, c := range slices.Backward(s.cases) {
		if c.Bug != nil && !c.blank() {
			out = append(out, BugItem{ID: c.ID, Inst: c.Inst, Title: cmp.Or(oneLine(c.Bug.Problem), "未填写问题"), By: c.Bug.By, Session: c.Bug.Session, Opened: c.Opened, Submitted: c.sent(), Unsure: c.sent() && c.SubmittedAt.IsZero()})
		}
	}
	// 原实例的故障记录入口已不可用。沿用这里的撤回和删除操作，不返回凭证、原实例名或报告正文。
	for _, c := range s.parked {
		if !c.sent() {
			continue
		}
		title := c.ReceiptTitle
		if title == "" {
			title = c.title()
		}
		out = append(out, BugItem{ID: c.ID, Title: title, Opened: c.Opened, Submitted: true, Unsure: c.SubmittedAt.IsZero()})
	}
	slices.SortStableFunc(out, func(a, b BugItem) int { return b.Opened.Compare(a.Opened) })
	return out
}

// BugEdit 要写的几项，nil 是不改。
type BugEdit struct{ Problem, Steps, Expect *string }

// DraftBug AI 写一条草稿：同一个问题没提交以前再写，改原来那条；换了服务器也算同一个。
func (s *Service) DraftBug(inst, by, session string, e BugEdit) error {
	if e.Problem == nil || strings.TrimSpace(*e.Problem) == "" {
		return ErrEmpty
	}
	pub, _, probe := s.publicBug(inst)
	title := oneLine(clipRunes(pub.Text(tidy(*e.Problem)), maxProblem))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	var c *Case
	waiting := 0
	for _, x := range s.cases {
		if x.Bug == nil || x.sent() || x.blank() {
			continue
		}
		waiting++
		if strings.EqualFold(oneLine(x.Bug.Problem), title) {
			c = x
		}
	}
	if c == nil {
		if waiting >= maxDrafts {
			return ErrDrafts
		}
		c = s.newBug(inst)
		if probe != nil {
			c.InstCreated = probe.CreatedAt
		}
	}
	c.Bug.By, c.Bug.Session = by, session
	c.Bug.apply(pub, e)
	s.keepLocked(c)
	return nil
}

// SaveBug 人写的：id 为空是新的一条，回它的编号。还空着的那条接着用，不会越攒越多。
func (s *Service) SaveBug(id string, e BugEdit) (string, error) {
	s.mu.Lock()
	inst := ""
	c := s.bugLocked(id)
	if id != "" && c == nil {
		s.mu.Unlock()
		return "", ErrNoCase
	}
	if c != nil {
		inst = c.Inst
	}
	s.mu.Unlock()
	pub, _, _ := s.publicBug(inst)
	s.mu.Lock()
	defer s.mu.Unlock()
	if c = s.bugLocked(id); c == nil {
		if id != "" {
			return "", ErrNoCase
		}
		c = s.newBug("")
	}
	c.Bug.apply(pub, e)
	s.keepLocked(c)
	return c.ID, nil
}

// bugLocked 按编号找还能改的反馈；编号为空时找还空着的那条。没等到回应的也能改：弹窗还开着，人可以改了再交。
func (s *Service) bugLocked(id string) *Case {
	s.loadLocked()
	for _, c := range s.cases {
		if c.Bug != nil && c.SubmittedAt.IsZero() && (c.ID == id || id == "" && c.blank()) {
			return c
		}
	}
	return nil
}

func (s *Service) newBug(inst string) *Case {
	return &Case{V: fileVersion, ID: newID(), Inst: inst, State: Draft, Opened: s.o.Now(), Bug: &Bug{}}
}

func (b *Bug) apply(pub *Public, e BugEdit) {
	for _, x := range []struct {
		to  *string
		new *string
		n   int
	}{{&b.Problem, e.Problem, maxProblem}, {&b.Steps, e.Steps, maxRepro}, {&b.Expect, e.Expect, maxExpect}} {
		if x.new != nil {
			*x.to = clipRunes(pub.Text(tidy(*x.new)), x.n)
		}
	}
}

// publicBug 反馈里可能提到任何一台服务器，名单取全部的；说明了是哪台时，再加上那台自己的。
func (s *Service) publicBug(inst string) (*Public, Env, *Probe) {
	env, known := s.o.Common()
	var probe *Probe
	if inst != "" {
		if p, err := s.o.Probe(inst); err == nil {
			known.Add(p.Known)
			probe = &p
		}
	}
	return NewPublic(s.o.Redact(), known), env, probe
}

func (c *Case) bugSections(env Env, p *Probe) []Section {
	sum, lines := []string{"MineDeck " + env.App, env.OS}, []string{"MineDeck：" + env.App, "系统：" + env.OS}
	// 脱敏名单和环境信息来自同一次读取，避免两次查询之间恰好换了同名服务器。
	if p != nil && c.sameInstance(p.CreatedAt) {
		sum = append(sum, p.Env.core())
		lines = append(lines, "核心："+p.Env.core(), "Java："+itoa(p.Env.Java))
	}
	edit := func(id, title, text string, n int) Section {
		return Section{ID: id, Title: title, Summary: oneLine(text), Text: text, Edit: true, Max: n}
	}
	first := edit("problem", "问题", c.Bug.Problem, maxProblem)
	first.Lock = true
	return []Section{first, edit("steps", "复现步骤", c.Bug.Steps, maxRepro), edit("expect", "预期结果", c.Bug.Expect, maxExpect),
		{ID: "env", Title: "环境", Summary: strings.Join(sum, " · "), Text: strings.Join(lines, "\n")}}
}

func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
