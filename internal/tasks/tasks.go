// Package tasks 提供后台任务（如实例创建）的进度跟踪，供前端轮询。
package tasks

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/url"
	"slices"
	"sync"
	"time"

	"minedeck/internal/errhint"
	"minedeck/internal/msg"
)

type Step struct {
	NameMsg *msg.Message `json:"nameMsg,omitempty"`
	ID      string       `json:"stepId,omitempty"`
	Name    string       `json:"name"`
	Status  string       `json:"status"` // pending | running | done | error | cancelled（用户取消时正在做的那一步）
}

// WarnItem 一条可点击的告警条目（如需手动补装的模组）。
type WarnItem struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// Warning 任务完成后需在结果页醒目呈现的结构化提示（区别于滚动日志）。
type Warning struct {
	TitleMsg *msg.Message `json:"titleMsg,omitempty"`
	NoteMsg  *msg.Message `json:"noteMsg,omitempty"`
	// 界面更正后的说明，操作结果仍用 Note。
	webNote string     `json:"-"`
	Kind    string     `json:"kind"`  // 如 cf-unresolved
	Title   string     `json:"title"` // 如「3 个模组需手动补装」
	Note    string     `json:"note,omitempty"`
	Items   []WarnItem `json:"items,omitempty"`
}

// NetRetry 当前这一步里下载超时、失败重试的情况：部署页据此在进度旁提示「下载慢或者在重试」（测试报告 B-01）。
type NetRetry struct {
	WhatMsg *msg.Message `json:"whatMsg,omitempty"`
	Count   int          `json:"count"`          // 这一步里一共出过几次
	Host    string       `json:"host,omitempty"` // 最近一次出问题的地址（只到主机名）
	What    string       `json:"what"`           // 最近一次是什么问题，如「连接超时」「下载失败」
	Ago     int          `json:"ago"`            // 最近一次是几秒前
}

// PendingItem 整合包导入里一个「无法自动下载、等用户处置」的文件（处置见 inst.ResolveImportPending）。
// 可用处置：skip 跳过（记进结果摘要）、local 保留本地已有文件 / 手动指定本地文件、
// trust 信任自定义站点后下载（只有 reason=host 的项有）；处置完成后项从清单里消失，
// 结果记进任务日志和实例目录的报告文件，待决结束后任务仍是已完成。
type PendingItem struct {
	ID      string   `json:"id"`             // 稳定编号（p1、p2…），处置按它认项
	Path    string   `json:"path"`           // 相对实例目录（如 mods/xxx.jar）
	Reason  string   `json:"reason"`         // host | nohash | badurl | hash | cf
	Note    string   `json:"note,omitempty"` // 给用户看的一句话（为什么没法自动下载）
	Host    string   `json:"host,omitempty"` // reason=host 时要确认的站点（规范主机名，多个空格分隔）
	Size    int64    `json:"size,omitempty"` // 整合包声明的文件大小（可能没有）
	URLs    []string `json:"urls,omitempty"` // reason=host：候选地址（信任站点后从中下载）
	SHA1    string   `json:"sha1,omitempty"` // 下载要过的校验值
	Options []string `json:"options"`        // 可用处置：skip、local、trust 的子集
}

// Info 在任务加入列表前一并登记。导入时 SourceName 可能是包名，不能据此定位实例。
type Info struct {
	TitleMsg                         *msg.Message
	StepMessages                     map[string]*msg.Message
	Kind, Inst, Core, MC, SourceName string
	StepIDs                          []string // 顺序与 StartStep 的下标相同
}

// Progress 补充原标签的用途。同一个文件的计数变化时 ItemID 不变。
// HideLabel 表示步骤已经写明当前动作，Detail 则只补充步骤未包含的部分。
type Progress struct {
	Kind      string `json:"kind"` // download、copy 或 other，决定进度停滞时的提示
	ItemID    string `json:"itemId"`
	HideLabel bool   `json:"hideLabel,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

type LogMeta struct {
	Msg          *msg.Message `json:"msg,omitempty"`
	Index        int          `json:"index"` // 从 0 开始，指向本次快照的 Log
	Kind         string       `json:"kind"`
	OmittedCount int          `json:"omittedCount"`
}

type Snapshot struct {
	TitleMsg   *msg.Message  `json:"titleMsg,omitempty"`
	LabelMsg   *msg.Message  `json:"labelMsg,omitempty"`
	ErrorMsg   *msg.Message  `json:"errorMsg,omitempty"`
	ErrHintMsg *msg.Message  `json:"errHintMsg,omitempty"`
	ResultMsg  *msg.Message  `json:"resultMsg,omitempty"`
	ID         string        `json:"id"`
	Title      string        `json:"title"`
	Kind       string        `json:"kind,omitempty"` // 空 = 新建 / 导入（部署）；adopt = 接管已有服务器；java = 换 Java。界面按它换说法
	Inst       string        `json:"inst,omitempty"` // 任务操作的实际实例，可能与导入包的名称不同
	Steps      []Step        `json:"steps"`
	Log        []string      `json:"log"`
	Label      string        `json:"label"`
	Done       int64         `json:"done"`
	Total      int64         `json:"total"`
	Ended      bool          `json:"ended"`
	CanCancel  bool          `json:"canCancel"`
	CanRetry   bool          `json:"canRetry"`
	Err        string        `json:"error,omitempty"`
	ErrHint    string        `json:"errHint,omitempty"`
	Result     string        `json:"result,omitempty"`
	Warnings   []Warning     `json:"warnings,omitempty"`
	Pending    []PendingItem `json:"pending,omitempty"` // 整合包导入的待决文件（已结束的任务也可能有）：逐项列出、待用户处置

	Core       string    `json:"core,omitempty"`
	MC         string    `json:"mc,omitempty"`
	SourceName string    `json:"sourceName,omitempty"`
	Progress   *Progress `json:"progress,omitempty"`
	LogMeta    []LogMeta `json:"logMeta,omitempty"`

	// Net 最近一次出问题以后还没有新的下载进度时才有（下载又动起来、换了步骤就清掉）
	Net *NetRetry `json:"net,omitempty"`
	// NetSwitch 这一步里刚换过线路（原线路持续过慢，见 netswitch.go），换过以后留 10 秒，下载动起来也不清掉
	NetSwitch *LineSwitch `json:"netSwitch,omitempty"`
	// Cancelled 任务是用户取消的，半成品也清理干净了：界面显示中性的「已取消」，不是失败（2026-11-14 复审发现 9）。
	// error 里照旧有那句中文说明（如「已取消，没有创建服务器」）：只看 error 判成败的老调用方不会把它当成功。
	// 取消以后半成品没清干净的不算这一种，是失败（cancelled 为假，error 里写着清理失败的原因）。
	Cancelled bool `json:"cancelled,omitempty"`
	// Cancelling 取消请求已经收下、还在清理半成品（任务还没结束）
	Cancelling bool `json:"cancelling,omitempty"`
	// CleanupFailed 建服、导入失败以后半成品没清干净（文件被占着之类，error 里写着原因）：界面不再说「已经清理干净」，
	// 改说去「没建完的文件夹」里处理。界面只认这个字段，不按 error 里的字认。
	CleanupFailed bool `json:"cleanupFailed,omitempty"`
}

type Task struct {
	titleMsg, labelMsg, errorMsg, errHintMsg, resultMsg, netWhatMsg *msg.Message

	logMessages map[int]*msg.Message
	webLines    map[int]string
	webError    string
	webHint     string
	mgr         *Manager
	id          string
	title       string
	kind        string
	inst        string
	mu          sync.Mutex
	steps       []Step
	log         []string
	logCut      int // 日志太长时从中间丢掉了多少行（见 appendLog）
	label       string
	done        int64
	total       int64
	ended       bool
	endedCh     chan struct{} // 首次等待时创建；收到取消请求不算结束，要等清理完成
	err         string
	errHint     string
	result      string
	warnings    []Warning
	pending     []PendingItem
	cancel      context.CancelFunc
	canCancel   bool
	cancelled   bool // 用户的取消请求收下了（Cancel）
	endCancel   bool // 按「已取消」结束的（EndCancelled），见 Snapshot.Cancelled

	core       string
	mc         string
	sourceName string
	progress   Progress

	cleanupFailed bool // 失败以后半成品没清干净（MarkCleanupFailed），见 Snapshot.CleanupFailed

	retry    *RetrySpec // 失败后一键重试所需的原操作与参数（nil 表示不可重试）
	retrying bool       // 正在发起重试（防并发连点重入）

	netCount int       // 这一步里出过几次网络问题
	netHost  string    // 最近一次的地址
	netWhat  string    // 最近一次是什么问题
	netAt    time.Time // 最近一次的时间；零值表示之后已经有了新进度（或者还没出过问题）

	switchFrom, switchTo string    // 这一步里最近一次换线路：原来的、换到的下载站（NetSwitch）
	switchAt             time.Time // 那次换线路的时间；零值表示这一步里没换过
}

// Summary 任务列表里的一项：只够认出是哪个任务、看出它眼下是什么状态（首页提示浮层的「后台任务」一栏、
// 刷新或重开窗口以后找回进度页用）。步骤、日志、进度数字和告警的内容不在这里，要看按编号取 Snapshot。
// 和 Snapshot 重名的字段意思一样。
type Summary struct {
	TitleMsg *msg.Message `json:"titleMsg,omitempty"`
	LabelMsg *msg.Message `json:"labelMsg,omitempty"`
	ErrorMsg *msg.Message `json:"errorMsg,omitempty"`
	StepMsg  *msg.Message `json:"stepMsg,omitempty"`
	ID       string       `json:"id"`
	Title    string       `json:"title"`
	Kind     string       `json:"kind,omitempty"`
	Inst     string       `json:"inst,omitempty"`
	// Step 正在做的是哪一步，Label 这一步里正在下的那一项（ProgressFn 给的，可能是空的）：任务结束以后两个都没有
	Step       string `json:"step,omitempty"`
	Label      string `json:"label,omitempty"`
	Ended      bool   `json:"ended"`
	Err        string `json:"error,omitempty"`
	Cancelled  bool   `json:"cancelled,omitempty"`
	Cancelling bool   `json:"cancelling,omitempty"`
	// PendingCount 待决文件还剩几个（Snapshot.Pending 的条数）
	PendingCount int `json:"pendingCount,omitempty"`
	// WarnKinds 结果里有哪几类告警（Warning.Kind，按加进来的先后，同一类只写一次）。没写类别的告警记成一个空串：
	// 有告警就一定有一项，界面照样看得出这个任务有提示（空串不属于下面要并掉的那几类，算一般的提示）。
	// 界面据此决定已结束的任务要不要单独列出来，
	// 和「没装上的文件」说同一件事的几类（cf-unresolved、import-pending）由界面自己并掉
	WarnKinds []string `json:"warnKinds,omitempty"`
}

type Manager struct {
	mu        sync.Mutex
	m         map[string]*Task
	order     []*Task // 按创建顺序排列，不按任务编号排序
	storeDir  string  // 失败任务持久化目录（<Base>/data/tasks）；空串表示纯内存模式
	persistMu sync.Mutex
}

func NewManager() *Manager { return NewManagerAt("") }

// New 创建任务并返回其生命周期 context。
func (mg *Manager) New(title string, steps []string) (*Task, context.Context) {
	return mg.NewWithInfo(title, steps, Info{})
}

func (mg *Manager) NewWithInfo(title string, steps []string, info Info) (*Task, context.Context) {
	mg.mu.Lock()
	defer mg.mu.Unlock()
	// 成功和进行中的任务不会落盘。每次启动从头编号会让旧任务页指向新任务。
	// 取 10 位（约 50 比特）：地址和 AI 的回答里都要写它，太长容易抄错。
	id := "t" + rand.Text()[:10]
	for mg.m[id] != nil {
		id = "t" + rand.Text()[:10]
	}
	t := &Task{titleMsg: info.TitleMsg, mgr: mg, id: id, title: title, kind: info.Kind, inst: info.Inst,
		core: info.Core, mc: info.MC, sourceName: info.SourceName}
	for i, name := range steps {
		step := Step{Name: name, Status: "pending"}
		if i < len(info.StepIDs) {
			step.ID = info.StepIDs[i]
			step.NameMsg = info.StepMessages[step.ID]
		}
		t.steps = append(t.steps, step)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	mg.m[t.id] = t
	mg.order = append(mg.order, t)
	return t, ctx
}

func (mg *Manager) Get(id string) *Task {
	mg.mu.Lock()
	defer mg.mu.Unlock()
	return mg.m[id]
}

// List 本次运行里建过的全部任务（进行中、做完、失败、取消的都在），新建的在前。一个都没有时是空切片，不是 nil。
// 先在管理器的锁里取出任务、放开锁，再逐个读任务自己的锁：不会和 Cancel（先管理器后任务）交叉等待。
func (mg *Manager) List() []Summary    { return mg.list(false) }
func (mg *Manager) WebList() []Summary { return mg.list(true) }

func (mg *Manager) list(web bool) []Summary {
	mg.mu.Lock()
	all := append([]*Task(nil), mg.order...)
	mg.mu.Unlock()
	out := make([]Summary, 0, len(all))
	for i := len(all) - 1; i >= 0; i-- {
		out = append(out, all[i].summary(web))
	}
	return out
}

// EnableCancel 只给能清理半成品的任务开放取消；换图等有自己提交边界的任务不自动开放。
func (t *Task) EnableCancel() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.ended && !t.cancelled {
		t.canCancel = true
	}
}

// BeginCommit 与 Cancel 在同一把锁里分先后。返回真以后，任务必须完成发布或报错清理。
func (t *Task) BeginCommit() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.canCancel = false
	return !t.cancelled && !t.ended
}

// Cancelled 用户取消过这个任务（Cancel 收下了请求）。
func (t *Task) Cancelled() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cancelled
}

// NoteCancel 任务自己的取消入口收下了取消（换地图有自己的取消和提交边界，见 worldimport.Service.Cancel，不走 Manager.Cancel）：
// 只记下「用户取消了」，好让之后的 EndCancelled 按「已取消」结束、快照里先显示「正在取消」；不开放通用的取消（canCancel 不变）。
// 任务已经结束的不记。
func (t *Task) NoteCancel() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.ended {
		t.cancelled = true
	}
}

// Cancel 返回真表示取消请求已被收下；任务会在清理完成后才结束。
func (mg *Manager) Cancel(id string) bool {
	t := mg.Get(id)
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ended || !t.canCancel || t.cancel == nil {
		return false
	}
	t.cancelled, t.canCancel = true, false
	t.cancel()
	return true
}

func (t *Task) ID() string { return t.id }

// Done 在任务成功、失败或取消收尾后关闭。任务自己的上下文可能在清理开始前就已取消。
func (t *Task) Done() <-chan struct{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.endedCh == nil {
		t.endedCh = make(chan struct{})
		if t.ended { // 包括从磁盘恢复的失败任务
			close(t.endedCh)
		}
	}
	return t.endedCh
}

// endLocked 终态写齐后再通知所有等待者。调用方持有 t.mu。
func (t *Task) endLocked() {
	if !t.ended && t.endedCh != nil {
		close(t.endedCh)
	}
	t.ended = true
	t.cancel()
}

// SetKind 标明这是哪一类任务（见 Snapshot.Kind）；不设就是部署任务。
func (t *Task) SetKind(kind string) {
	t.mu.Lock()
	t.kind = kind
	t.mu.Unlock()
}

// SetInst 标明这个任务操作的是哪台服务器（见 Snapshot.Inst）。
func (t *Task) SetInst(name string) {
	t.mu.Lock()
	t.inst = name
	t.mu.Unlock()
}

// StartStep 将第 i 步标记为运行中（前序步骤自动标记完成）。
func (t *Task) StartStep(i int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for j := range t.steps {
		if j < i && t.steps[j].Status == "running" {
			t.steps[j].Status = "done"
		}
	}
	if i >= 0 && i < len(t.steps) {
		t.steps[i].Status = "running"
	}
	t.label, t.done, t.total = "", 0, 0
	t.labelMsg, t.netWhatMsg = nil, nil
	t.progress = Progress{}
	t.netCount, t.netHost, t.netWhat, t.netAt = 0, "", "", time.Time{}
	t.switchFrom, t.switchTo, t.switchAt = "", "", time.Time{}
}

// NetRetry 记一次下载超时或失败（之后会自动重试）：host 是出问题的地址（可以带路径，只留主机名），what 是什么问题。
func (t *Task) NetRetry(host, what string)                  { t.netRetry(host, what, nil) }
func (t *Task) NetRetryMessage(host string, m *msg.Message) { t.netRetry(host, m.Text, m) }

func (t *Task) netRetry(host, what string, m *msg.Message) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if u, err := url.Parse(host); err == nil && u.Host != "" {
		host = u.Host
	}
	t.netCount++
	t.netWhatMsg = m
	t.netHost, t.netWhat, t.netAt = host, what, time.Now()
}

// 一个任务的日志最多留 logMax 行。超出时不是只留最后的：开头的 logHead 行是任务自己说的话
// （这是什么包、里面有什么、哪些没带过来、用哪个 Java），后面常常跟着官方安装器几百行的输出，
// 只留末尾的话，这些说明就被挤掉了，而收尾那句「没带过来的东西见上面几行」还指着它们。
// 所以开头的留着，从中间往外丢，丢了多少行在快照里标一行。
const (
	logHead = 40
	logMax  = 10000
)

func (t *Task) Logf(format string, a ...any) {
	// Java 和下载器共用标准日志回调。只有显式的消息对象才保留元数据。
	if format == "%s" && len(a) == 1 {
		if m, ok := a[0].(*msg.Message); ok {
			t.LogMessage(m)
			return
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.appendLog(fmt.Sprintf(format, a...))
}

func (t *Task) LogMessage(m *msg.Message) { t.LogWeb(m.String(), m) }

// LogWeb 对界面更正的日志单独保存。按未截断的行号记录，避免截断后错位。
func (t *Task) LogWeb(original string, m *msg.Message) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.appendWebLog(original, m)
}

func (t *Task) appendWebLog(original string, m *msg.Message) {
	if t.logMessages == nil {
		t.logMessages = map[int]*msg.Message{}
	}
	t.logMessages[len(t.log)+t.logCut] = m
	display := m.Text
	if display != "" && display != original {
		if t.webLines == nil {
			t.webLines = map[int]string{}
		}
		t.webLines[len(t.log)+t.logCut] = display
	}
	t.appendLog(original)
}

// appendLog 记一行日志，超出上限时丢掉开头那几十行之后最早的。调用方持有 t.mu。
func (t *Task) appendLog(line string) {
	t.log = append(t.log, line)
	if over := len(t.log) - logMax; over > 0 {
		t.log = append(t.log[:logHead], t.log[logHead+over:]...)
		for i := range over {
			delete(t.webLines, logHead+t.logCut+i)
			delete(t.logMessages, logHead+t.logCut+i)
		}
		t.logCut += over
	}
}

func omitted(count int) *msg.Message {
	return msg.Sprintf("progress.log.omitted", msg.Args{"count": count}, "……（中间的 %d 行太多，没有保留）……", count)
}

// logLines 给快照用的日志：中间丢过行的话，在断开的地方插一行说明。调用方持有 t.mu。
func (t *Task) logLines() []string {
	if t.logCut == 0 {
		return append([]string(nil), t.log...)
	}
	out := make([]string, 0, len(t.log)+1)
	out = append(out, t.log[:logHead]...)
	out = append(out, omitted(t.logCut).Text)
	return append(out, t.log[logHead:]...)
}

func (w *Warning) prepare() {
	if w.TitleMsg != nil {
		w.Title = w.TitleMsg.Text
	}
	if w.NoteMsg != nil {
		if w.Note == "" {
			w.Note = w.NoteMsg.Text
		} else if w.NoteMsg.Text != w.Note {
			w.webNote = w.NoteMsg.Text
		}
	}
}

// AddWarning 追加一条结构化告警，供结果页醒目呈现。
func (t *Task) AddWarning(w Warning) {
	w.prepare()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.warnings = append(t.warnings, w)
}

// SetWarning 换掉同一类（kind 相同）的告警，没有就追加；用来让告警跟着事情的进展变（如「N 个文件待处理」的 N）。
func (t *Task) SetWarning(w Warning) {
	w.prepare()
	t.mu.Lock()
	defer t.mu.Unlock()
	for k := range t.warnings {
		if t.warnings[k].Kind == w.Kind {
			t.warnings[k] = w
			return
		}
	}
	t.warnings = append(t.warnings, w)
}

// RemoveWarning 去掉某一类告警（事情已经处理完了，结果页上不再挂着）。
func (t *Task) RemoveWarning(kind string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	keep := t.warnings[:0:0]
	for _, w := range t.warnings {
		if w.Kind != kind {
			keep = append(keep, w)
		}
	}
	t.warnings = keep
}

// SetPending 设定任务的待决文件清单（整合包导入收尾时一次设全，之后只经 ResolvePending 减少）。
func (t *Task) SetPending(items []PendingItem) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pending = items
}

// PendingItems 返回待决清单的副本。
func (t *Task) PendingItems() []PendingItem {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]PendingItem{}, t.pending...)
}

// ResolvePending 把 ids 里的项从待决清单里移走（处置已定：跳过 / 保留本地 / 信任下载），
// 返回移走的那些。处置失败、重试的机会由调用方自己决定是否把项还回去；这里只管清单本身。
func (t *Task) ResolvePending(ids []string) []PendingItem {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	var removed []PendingItem
	keep := t.pending[:0:0]
	for _, it := range t.pending {
		if set[it.ID] {
			removed = append(removed, it)
			delete(set, it.ID)
			continue
		}
		keep = append(keep, it)
	}
	t.pending = keep
	return removed
}

// ProgressFn 返回带标签的进度回调。
func (t *Task) ProgressFn(label string) func(done, total int64) {
	return t.ProgressWith(label, Progress{})
}

// ProgressWith 与原始标签和字节数一起更新，避免并行下载时串到另一个文件。
func (t *Task) ProgressWith(label string, info Progress) func(done, total int64) {
	return t.progressWith(label, info, nil)
}
func (t *Task) progressWith(label string, info Progress, m *msg.Message) func(int64, int64) {
	return func(done, total int64) {
		t.mu.Lock()
		t.label, t.done, t.total = label, done, total
		t.progress = info
		t.labelMsg = m
		t.netAt = time.Time{} // 下载又动起来了：不再提示「在重试」（次数留着，再出问题接着数）
		t.mu.Unlock()
	}
}

func (t *Task) JavaDownloadProgress(major int) func(int64, int64) {
	m := msg.Sprintf("install.javaProgress", msg.Args{"major": msg.ID(major)}, "下载 Java %d", major)
	return t.progressWith(m.Text, Progress{Kind: "download", ItemID: fmt.Sprintf("java.%d", major)}, m)
}

func (t *Task) FileDownloadProgress(name string) func(int64, int64) {
	m := msg.Sprintf("install.downloading", msg.Args{"file": name}, "下载 %s", name)
	return t.progressWith(m.Text, Progress{Kind: "download", ItemID: "file." + name}, m)
}

func (t *Task) Finish(result string)         { t.finish(result, nil) }
func (t *Task) FinishMessage(m *msg.Message) { t.finish(m.Text, m) }
func (t *Task) finish(result string, m *msg.Message) {
	t.mu.Lock()
	for j := range t.steps {
		if t.steps[j].Status == "running" || t.steps[j].Status == "pending" {
			t.steps[j].Status = "done"
		}
	}
	t.result = result
	t.resultMsg = m
	var stash string
	if t.retry != nil {
		stash = t.retry.StashFile
		t.retry = nil
	}
	t.endLocked()
	t.mu.Unlock()
	if t.mgr != nil && stash != "" {
		t.mgr.RemoveStash(stash)
	}
}

// MarkCleanupFailed 记下这个任务失败以后半成品没清干净（见 Snapshot.CleanupFailed）。在 Fail 之前调：
// 界面一看到任务结束就读快照。
func (t *Task) MarkCleanupFailed() {
	t.mu.Lock()
	t.cleanupFailed = true
	t.mu.Unlock()
}

func (t *Task) Fail(err error) {
	t.mu.Lock()
	for j := range t.steps {
		if t.steps[j].Status == "running" {
			t.steps[j].Status = "error"
		}
	}
	t.err = err.Error()
	t.errHint = errhint.FromError(err)
	t.errorMsg = msg.FromError(err)
	t.errHintMsg = msg.Hint(err, t.errHint)
	if m := t.errHintMsg; m != nil && m.Text != t.errHint {
		t.webHint = m.Text
	}
	if display := msg.Text(err); display != t.err {
		t.webError = display
	}
	t.appendWebLog("❌ "+t.err, msg.Sprintf("install.retry.failure", msg.Args{"error": msg.Cause(err)}, "❌ %s", msg.Text(err)))
	shouldPersist := t.retry != nil && t.retry.Persist
	t.mu.Unlock()
	if shouldPersist && t.mgr != nil {
		t.mgr.saveFailed(t)
	}
	t.mu.Lock()
	t.endLocked()
	t.mu.Unlock()
}

// EndCancelled 用户取消、半成品也清理干净以后结束任务：状态是「已取消」（Snapshot.Cancelled），不是失败。
// err 是给人看的那句（如「已取消，没有创建服务器」），照旧放进 error，见 Snapshot.Cancelled。
// 正在做的那一步标成 cancelled（不是 error）：界面上不画红叉。没收下过取消请求的任务调它，按失败处理。
func (t *Task) EndCancelled(err error) {
	t.mu.Lock()
	if !t.cancelled {
		t.mu.Unlock()
		t.Fail(err)
		return
	}
	for j := range t.steps {
		if t.steps[j].Status == "running" {
			t.steps[j].Status = "cancelled"
		}
	}
	t.endCancel = true
	t.err = err.Error()
	t.errorMsg = msg.FromError(err)
	if t.errorMsg != nil {
		t.appendWebLog(t.err, t.errorMsg)
	} else {
		t.appendLog(t.err)
	}
	var stash string
	if t.retry != nil {
		stash = t.retry.StashFile
		t.retry = nil
	}
	t.endLocked()
	t.mu.Unlock()
	if t.mgr != nil && stash != "" {
		t.mgr.RemoveStash(stash)
	}
}

// Summary 列表里这个任务的那一项（见 Summary 类型）。不拷日志和步骤清单，任务多、日志长时也便宜。
func (t *Task) Summary() Summary { return t.summary(false) }

func (t *Task) summary(web bool) Summary {
	t.mu.Lock()
	defer t.mu.Unlock()
	cancelled, cancelling := t.cancelState()
	s := Summary{
		ID: t.id, Title: t.title, Kind: t.kind, Inst: t.inst,
		Ended: t.ended, Err: t.err,
		Cancelled: cancelled, Cancelling: cancelling,
		PendingCount: len(t.pending),
	}
	if web {
		s.TitleMsg, s.ErrorMsg = t.titleMsg, t.errorMsg
	}
	if web && t.webError != "" {
		s.Err = t.webError
	}
	if !t.ended {
		s.Label = t.label
		if web {
			s.LabelMsg = t.labelMsg
		}
		for _, st := range t.steps {
			if st.Status == "running" {
				s.Step = st.Name
				if web {
					s.StepMsg = st.NameMsg
				}
				break
			}
		}
	}
	for _, w := range t.warnings {
		if !slices.Contains(s.WarnKinds, w.Kind) { // 没写类别的记成空串，见 Summary.WarnKinds
			s.WarnKinds = append(s.WarnKinds, w.Kind)
		}
	}
	return s
}

// cancelState 「已取消」「正在取消」从任务里怎么推出来，快照和列表摘要共用这一处。调用方持有 t.mu。
// 已取消：按「已取消」结束的（EndCancelled，见 Snapshot.Cancelled）；正在取消：收下了取消请求、任务还没结束。
func (t *Task) cancelState() (cancelled, cancelling bool) {
	return t.ended && t.endCancel, t.cancelled && !t.ended
}

func (t *Task) Snapshot() Snapshot {
	return t.snapshot(false)
}

// WebSnapshot 只用于网页。AI 的任务记录和命令行保持原样。
func (t *Task) WebSnapshot() Snapshot {
	return t.snapshot(true)
}

// 省略行占据 logHead，后续绝对行号要扣除丢掉的行数再加一。
func (t *Task) snapshotLogIndex(index int) int {
	if index >= logHead && t.logCut > 0 {
		return index - t.logCut + 1
	}
	return index
}

func (t *Task) snapshot(web bool) Snapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	cancelled, cancelling := t.cancelState()
	s := Snapshot{
		ID: t.id, Title: t.title, Kind: t.kind, Inst: t.inst, Label: t.label,
		Core: t.core, MC: t.mc, SourceName: t.sourceName,
		Done: t.done, Total: t.total,
		Ended: t.ended, CanCancel: t.canCancel && !t.ended, CanRetry: t.canRetryLocked(),
		Err: t.err, ErrHint: t.errHint, Result: t.result,
		Cancelled: cancelled, Cancelling: cancelling, CleanupFailed: t.cleanupFailed,
	}
	s.Steps = append(s.Steps, t.steps...)
	s.Log = t.logLines()
	if t.logCut > 0 {
		s.LogMeta = []LogMeta{{Index: logHead, Kind: "cut", OmittedCount: t.logCut}}
	}
	if t.progress.ItemID != "" {
		info := t.progress
		s.Progress = &info
	}
	s.Warnings = append(s.Warnings, t.warnings...)
	s.Pending = append(s.Pending, t.pending...)
	if !t.netAt.IsZero() && !t.ended {
		s.Net = &NetRetry{Count: t.netCount, Host: t.netHost, What: t.netWhat, Ago: int(time.Since(t.netAt).Seconds())}
	}
	s.NetSwitch = t.lineSwitchLocked()
	if web {
		t.addWebMessages(&s)
	} else {
		for i := range s.Steps {
			s.Steps[i].NameMsg = nil
		}
		for i := range s.Warnings {
			w := &s.Warnings[i]
			w.NoteMsg, w.TitleMsg = nil, nil
			w.webNote = ""
		}
	}
	// 空切片显式化为 []：任务刚创建、尚无日志时 nil 切片会被 JSON 编码成 null，
	// 前端对其做 .map() 会抛错。此处从数据源头兜底，前端另有 (x||[]) 双保险。
	if s.Steps == nil {
		s.Steps = []Step{}
	}
	if s.Log == nil {
		s.Log = []string{}
	}
	return s
}

// 调用方持有任务锁。只修改已经复制出的快照。
func (t *Task) addWebMessages(s *Snapshot) {
	if t.webHint != "" {
		s.ErrHint = t.webHint
	}

	if t.webError != "" {
		s.Err = t.webError
	}
	for idx, line := range t.webLines {
		idx = t.snapshotLogIndex(idx)
		if idx >= 0 && idx < len(s.Log) {
			s.Log[idx] = line
		}
	}
	for i, w := range s.Warnings {
		if w.webNote != "" {
			s.Warnings[i].Note = w.webNote
		}
	}

	s.TitleMsg, s.LabelMsg, s.ErrorMsg, s.ErrHintMsg, s.ResultMsg = t.titleMsg, t.labelMsg, t.errorMsg, t.errHintMsg, t.resultMsg
	if s.Net != nil {
		s.Net.WhatMsg = t.netWhatMsg
	}
	if t.logCut > 0 {
		s.LogMeta[0].Msg = omitted(t.logCut)
	}
	for index, m := range t.logMessages {
		index = t.snapshotLogIndex(index)
		if index >= 0 && index < len(s.Log) {
			s.LogMeta = append(s.LogMeta, LogMeta{Index: index, Kind: "message", Msg: m})
		}
	}
	slices.SortFunc(s.LogMeta, func(a, b LogMeta) int { return a.Index - b.Index })
}
