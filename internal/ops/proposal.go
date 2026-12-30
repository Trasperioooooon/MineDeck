package ops

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"
)

// Proposal AI 发起的写操作先生成的提案（设计文档 §3.3）：等人在界面上确认，确认后按这里存下的参数原样执行，
// 不让 AI 再生成一遍参数。唯一的例外是 Consent：确认的人勾了同意，才把那一项设成 true。
type Proposal struct {
	ID      string    `json:"id"` // "p_8f2c1a9e3b7d"
	Op      string    `json:"op"`
	Title   string    `json:"title"`
	Level   Level     `json:"level"`
	Args    Args      `json:"args"` // 确认后原样执行的参数（规范化后的原文）
	Plan    *Plan     `json:"plan"`
	Consent *Consent  `json:"consent,omitempty"` // 确认时要勾选的同意（如 EULA）；不需要时为空
	Caller  Caller    `json:"caller"`            // 谁提出的
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
}

const maxPending = 100 // 同时等确认的提案上限，超出时挤掉最早的

const maxReason = 300 // 拒绝理由最多几个字，和界面输入框的 maxlength 一样

func (p *Proposal) clone() *Proposal {
	c := *p
	c.Args = bytes.Clone(p.Args)
	if p.Plan != nil {
		plan := *p.Plan
		plan.Pre = maps.Clone(p.Plan.Pre)
		plan.PreLabels = maps.Clone(p.Plan.PreLabels)
		plan.Changes = slices.Clone(p.Plan.Changes)
		c.Plan = &plan
	}
	if p.Consent != nil {
		consent := *p.Consent
		c.Consent = &consent
	}
	return &c
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "p_" + hex.EncodeToString(b)
}

// Outcome 提案的结局。
type Outcome string

const (
	OutDone     Outcome = "done"     // 确认后执行成功
	OutFailed   Outcome = "failed"   // 确认后执行失败
	OutRejected Outcome = "rejected" // 人拒绝了
	OutCanceled Outcome = "canceled" // 新消息取消未处理的提案
	OutExpired  Outcome = "expired"  // 过期了
	OutInvalid  Outcome = "invalid"  // 前置条件变了（或者预览失败），作废
)

// Resolution 一个提案处理完了：结局、执行结果、拒绝的理由、处理的人。
type Resolution struct {
	Proposal *Proposal
	Outcome  Outcome
	Result   any    // 执行的结果（OutDone）
	Err      error  // 执行失败、作废、过期的原因
	Reason   string // 拒绝的理由（可以为空）
	By       Caller // 处理的人
}

// OnConfirming 登记人确认后、提案开始复查时的通知。通知不代表复查通过或操作成功，结局由 OnResolve 给出。
func (r *Registry) OnConfirming(fn func(*Proposal)) {
	r.mu.Lock()
	r.confirming = append(r.confirming, fn)
	r.mu.Unlock()
}

// OnResolve 登记提案处理完时的回调（助手据此把结果交还给 AI）。在处理提案的那个调用里同步执行。
func (r *Registry) OnResolve(fn func(Resolution)) {
	r.mu.Lock()
	r.resolved = append(r.resolved, fn)
	r.mu.Unlock()
}

func (r *Registry) notify(res Resolution) {
	r.mu.Lock()
	fns := slices.Clone(r.resolved)
	r.mu.Unlock()
	for _, fn := range fns {
		fn(res)
	}
}

// preview 不修改共享的操作定义。提案、复查和直接调用都从同一份预览取等级。
func (op *Op) preview(ctx context.Context, c Caller, args Args) (*Plan, Level, error) {
	level := op.Level
	var plan *Plan
	var err error
	if op.RiskPreview != nil {
		var danger bool
		plan, danger, err = op.RiskPreview(ctx, c, args)
		if danger && level == Write {
			level = Danger
		}
	} else if op.Preview != nil {
		plan, err = op.Preview(ctx, c, args)
	}
	if plan == nil {
		plan = &Plan{Summary: op.Title}
	}
	return plan, level, err
}

// propose 调用预览函数生成提案并存起来，不执行；记一条操作记录（event 为 propose）。
func (r *Registry) propose(ctx context.Context, c Caller, op *Op, args Args) (*Proposal, error) {
	plan, level, err := op.preview(ctx, c, args)
	if err != nil {
		return nil, err
	}
	now := r.now()
	p := &Proposal{ID: newID(), Op: op.Name, Title: op.Title, Level: level, Args: bytes.Clone(args),
		Plan: plan, Caller: c, Created: now, Expires: now.Add(r.TTL)}
	if op.Consent != nil && (op.Consent.Need == nil || op.Consent.Need(args)) {
		cs := *op.Consent
		cs.Need = nil
		p.Consent = &cs
	}
	r.mu.Lock()
	r.gcLocked()
	for len(r.proposals) >= maxPending {
		oldest := ""
		for id, q := range r.proposals {
			if oldest == "" || q.Created.Before(r.proposals[oldest].Created) {
				oldest = id
			}
		}
		delete(r.proposals, oldest)
	}
	r.proposals[p.ID] = p
	r.mu.Unlock()
	r.record(c, op.Name, p.Level, args, EvPropose, p.ID, "", nil, 0)
	return p.clone(), nil
}

// gcLocked 丢掉过期已久的提案。刚过期的再留一个有效期，确认时还能明确告诉用户「已过期」。
func (r *Registry) gcLocked() {
	now := r.now()
	for id, p := range r.proposals {
		if now.After(p.Expires.Add(r.TTL)) {
			delete(r.proposals, id)
		}
	}
}

// Pending 还在等确认、没有过期的提案，按提出的时间排序；session 不为空时只列这个会话的。
func (r *Registry) Pending(session string) []*Proposal {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gcLocked()
	now := r.now()
	out := []*Proposal{}
	for _, p := range r.proposals {
		if !now.Before(p.Expires) || (session != "" && p.Caller.Session != session) {
			continue
		}
		out = append(out, p.clone())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.Before(out[j].Created) })
	return out
}

// Proposal 按编号取一个还没处理的提案（过期了但还没清理的也给）；没有返回 nil。
func (r *Registry) Proposal(id string) *Proposal {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p := r.proposals[id]; p != nil {
		return p.clone()
	}
	return nil
}

// ConfirmInput 确认时人给出的东西。
type ConfirmInput struct {
	Ack     bool // 危险操作的第二次确认（「我知道这会让在线玩家掉线」）
	Consent bool // 勾了提案要求的同意（如 Minecraft EULA）
}

// Confirm 同 ConfirmWith，只带危险操作的第二次确认。
func (r *Registry) Confirm(ctx context.Context, approver Caller, id string, ack bool) (any, error) {
	return r.ConfirmWith(ctx, approver, id, ConfirmInput{Ack: ack})
}

// ConfirmWith 人确认提案：先查确认的人有没有资格，再复查有效期和前置条件，最后按提案里存下的参数原样执行
// （要求勾选同意的，勾了才把那一项设成 true）。提案只能用一次：查过资格之后，不论成败都从等待列表里拿掉。
func (r *Registry) ConfirmWith(ctx context.Context, approver Caller, id string, in ConfirmInput) (any, error) {
	r.mu.Lock()
	p := r.proposals[id]
	if p == nil {
		r.mu.Unlock()
		return nil, Errorf(404, "提案不存在，或者已经处理过了")
	}
	op := r.ops[p.Op]
	switch {
	case !approver.Source.Human():
		r.mu.Unlock()
		return nil, Errorf(403, "提案只能由人确认")
	case op.LocalOnly && !approver.allowLocalOnly(op):
		r.mu.Unlock()
		return nil, Errorf(403, "「%s」仅支持在本机确认", op.Title)
	case p.Level == Danger && !in.Ack:
		r.mu.Unlock()
		return nil, Errorf(400, "这是危险操作，需要再确认一次")
	case p.Consent != nil && !in.Consent:
		r.mu.Unlock()
		return nil, Errorf(400, "需要先勾选「%s」", p.Consent.Text)
	}
	r.takeLocked(id)
	defer r.finishResolution(id)
	confirming := slices.Clone(r.confirming)
	r.mu.Unlock()

	void := func(out Outcome, err error) (any, error) {
		r.record(p.Caller, op.Name, p.Level, p.Args, EvVoid, p.ID, approver.Actor, err, 0)
		r.notify(Resolution{Proposal: p.clone(), Outcome: out, Err: err, By: approver})
		return nil, err
	}
	if !r.now().Before(p.Expires) {
		return void(OutExpired, Errorf(410, "提案已过期，请让 AI 重新提出"))
	}
	// net/http 会接住 panic，进程照跑：这里不给结局，会话就一直停在「正在执行」，再也发不了消息
	defer func() {
		if v := recover(); v != nil {
			r.notify(Resolution{Proposal: p.clone(), Outcome: OutFailed, Err: Errorf(500, "执行中断：%v", v), By: approver})
			panic(v)
		}
	}()
	// 复查也可能耗时。提案已经从待确认列表取出，在锁外通知会话，避免刷新时重复询问。
	for _, fn := range confirming {
		fn(p.clone())
	}
	if op.Preview != nil || op.RiskPreview != nil {
		plan, level, err := op.preview(ctx, p.Caller, p.Args)
		if err != nil {
			return void(OutInvalid, Errorf(409, "提案作废：%w。请让 AI 重新预览", err))
		}
		if level != p.Level {
			return void(OutInvalid, Errorf(409, "提案作废：风险等级已变化，请重新预览并确认"))
		}
		pre := plan.Pre
		if changed := diffPre(p.Plan, plan); len(changed) > 0 {
			return void(OutInvalid, Errorf(409, "提案作废：预览之后%s变了，请让 AI 重新预览", strings.Join(changed, "、")))
		}
		// 上面的比对和下面的执行之间还隔着一段时间（预览可能要联网几秒到几十秒）：把人确认的这份前置条件
		// 带给 Run，执行时读到的状态对不上的，由 Run 自己拒绝（见 ConfirmedPre）。
		if pre != nil {
			ctx = WithConfirmedPre(ctx, pre)
		}
	}
	args := p.Args
	if p.Consent != nil {
		args = setParam(args, p.Consent.Param, true)
	}
	// 确认时把当前人的非本机身份限制同步到执行上下文，防止非本机确认者借主机 AI 提案拿到 Local=true 权限。
	execCaller := p.Caller
	if !approver.Local {
		execCaller.Local = false
		execCaller.RemoteAdmin = approver.RemoteAdmin
	}
	res, err := r.exec(ctx, execCaller, op, p.Level, args, p.ID, approver.Actor)
	out := OutDone
	if err != nil {
		out = OutFailed
	}
	r.notify(Resolution{Proposal: p.clone(), Outcome: out, Result: res, Err: err, By: approver})
	return res, err
}

type confirmedPreKey struct{}

// WithConfirmedPre 标明这次执行是人确认提案以后发起的，带上确认那一刻预览算出来的前置条件（ConfirmedPre 取回，没有返回 nil）。
// 预览和执行是先后两步，各读各的状态；执行时读到的东西会改变要做什么的操作（比如按购物车装文件），
// 要在 Run 里拿它再核一遍，对不上就不做——否则在确认和执行之间改一下状态，做的就不是人确认的那件事。
func WithConfirmedPre(ctx context.Context, pre map[string]string) context.Context {
	return context.WithValue(ctx, confirmedPreKey{}, pre)
}

// ConfirmedPre 见 WithConfirmedPre。
func ConfirmedPre(ctx context.Context) map[string]string {
	pre, _ := ctx.Value(confirmedPreKey{}).(map[string]string)
	return pre
}

// Reject 人拒绝提案；reason 是理由（可以为空，由上层交还给 AI）。过期的提案按作废处理，返回 410。
func (r *Registry) Reject(approver Caller, id, reason string) error {
	if !approver.Source.Human() {
		return Errorf(403, "提案只能由人处理")
	}
	r.mu.Lock()
	p := r.proposals[id]
	if p == nil {
		r.mu.Unlock()
		return Errorf(404, "提案不存在，或者已经处理过了")
	}
	r.takeLocked(id)
	r.mu.Unlock()
	defer r.finishResolution(id)
	return r.reject(p, approver, reason, OutRejected, r.now())
}

func (r *Registry) takeLocked(id string) {
	delete(r.proposals, id)
	r.resolving[id] = true
}

func (r *Registry) finishResolution(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.resolving, id)
}

// CancelAssistantPending 在新消息开始前一次性取走本轮剩余提案。与确认、拒绝互斥，
// 已有窗口在处理其中任何一张时，整批保持原样。调用方释放会话锁后调用返回的函数通知结果。
// at 与会话判断是否可以继续回复的时间一致，避免在交接过程中混淆过期和主动取消。
func (r *Registry) CancelAssistantPending(who Caller, session string, ids []string, at time.Time) (func(), bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !who.Source.Human() || session == "" {
		return nil, false
	}
	for _, id := range ids {
		p := r.proposals[id]
		if r.resolving[id] || p != nil && (p.Caller.Source != SrcAssistant || p.Caller.Session != session) {
			return nil, false
		}
	}
	var taken []*Proposal
	for _, id := range ids {
		if p := r.proposals[id]; p != nil {
			r.takeLocked(id)
			taken = append(taken, p)
		}
	}
	return func() {
		for _, p := range taken {
			_ = r.reject(p, who, "用户没有处理这张确认卡片，接着发了新消息", OutCanceled, at)
			r.finishResolution(p.ID)
		}
	}, true
}

func (r *Registry) reject(p *Proposal, approver Caller, reason string, outcome Outcome, at time.Time) error {
	if !at.Before(p.Expires) {
		err := Errorf(410, "提案已过期")
		r.record(p.Caller, p.Op, p.Level, p.Args, EvVoid, p.ID, approver.Actor, err, 0)
		r.notify(Resolution{Proposal: p.clone(), Outcome: OutExpired, Err: err, By: approver})
		return err
	}
	// 和界面输入框的上限一致：截在这里会把跨过边界的密钥切成半截，后面按整串脱敏就认不出来了
	reason = truncateRunes(strings.TrimSpace(reason), maxReason)
	if r.Log != nil {
		rec := Record{T: r.now().Format(time.RFC3339), Op: p.Op, Level: p.Level.String(), Src: p.Caller.Source, Actor: p.Caller.Actor, Session: p.Caller.Session,
			Event: EvReject, Proposal: p.ID, ApprovedBy: approver.Actor, Reason: reason, OK: true}
		rec.Inst, rec.Args = splitArgs(p.Args)
		r.Log.Write(rec)
	}
	r.notify(Resolution{Proposal: p.clone(), Outcome: outcome, Reason: reason, By: approver})
	return nil
}

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// diffPre 列出值变了（或多了、少了）的前置条件名称。
func diffPre(before, after *Plan) []string {
	a, b := before.Pre, after.Pre
	var out []string
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			out = append(out, cmp.Or(before.PreLabels[k], after.PreLabels[k], k))
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			out = append(out, cmp.Or(after.PreLabels[k], k))
		}
	}
	slices.Sort(out)
	return out
}
