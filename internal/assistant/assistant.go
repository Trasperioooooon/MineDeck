// Package assistant 应用内 AI 助手（设计文档 §5）：会话、工具映射（从操作层按调用方取可用的操作）、提案流程、
// 上下文打包和脱敏、会话保存。
//
// 一轮对话：用户的话 → AI 回复（流式）→ AI 调用工具：读操作自动执行，写操作和危险操作在操作层生成提案、
// 等人在确认卡片上确认（确认、拒绝、过期、作废都由操作层通知回来）→ 全部处理完一起交回给 AI → 直到 AI 不再调用工具。
// 每次人工确认后重新计算工具和请求次数，等待任务单独计数。单个工具结果超过 64 KB 截断。
//
// 用 ai 接入层的顺序（见 docs/日志/2026-10/2026-10-28-工作分支pensive-pascal-阶段一到四.md「第二阶段」）：Begin → Client → NewConversation → Chat → Record → AddResult / AddToolResults，
// 出错、拒答、空回复、用户停止时 UndoUser；会话用 Save / LoadConversation 存盘读回。
//
// 不引用 Windows API，Linux 上能直接测试。
package assistant

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"minedeck/internal/ai"
	"minedeck/internal/ops"
)

// MaxSessions 本机最多保存几个会话（§5.1），超出时删掉最久没动的。
const MaxSessions = 20

// Options 助手的依赖。
type Options struct {
	Ops    *ops.Registry // 和网页接口共用同一个注册表（提案存在里面）
	AI     *ai.Service
	Dir    string // 会话存放目录，一般是 <程序目录>/data/ai/sessions
	Redact *Redactor
	Now    func() time.Time
	// Protected MineDeck 自己存放密钥、凭据和敏感配置的文件和文件夹（完整路径）：读本机文件（file.read）不论哪一档都不读，
	// 原名后面接点的备份也不读。产品里由 catalog 从各自定义的地方取。
	Protected []string
}

// Service 应用内助手。
type Service struct {
	reg       *ops.Registry
	ai        *ai.Service
	dir       string
	redact    *Redactor
	now       func() time.Time
	protected []string // 见 Options.Protected

	mu       sync.Mutex
	sessions map[string]*Session
}

// New 读回保存的会话，登记提案确认和处理结果的回调。不联网。
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Redact == nil {
		o.Redact = &Redactor{}
	}
	s := &Service{reg: o.Ops, ai: o.AI, dir: o.Dir, redact: o.Redact, now: o.Now, protected: o.Protected, sessions: map[string]*Session{}}
	s.loadAll()
	o.Ops.OnConfirming(s.onConfirming)
	o.Ops.OnResolve(s.onResolve)
	return s
}

// ---------- 会话 ----------

// Origin 会话是谁开的：本机，还是局域网/远程管理员。
type Origin struct {
	Local       bool   `json:"local"`
	RemoteAdmin bool   `json:"remoteAdmin,omitempty"`
	Actor       string `json:"actor"`
}

// Session 一个会话。存盘的字段带 json 标签；会话历史（ai.Conversation）原样存在 Conv 里。
type Session struct {
	ID         string            `json:"id"`
	Title      string            `json:"title"`
	Inst       string            `json:"inst,omitempty"`
	Created    time.Time         `json:"created"`
	Updated    time.Time         `json:"updated"`
	Origin     Origin            `json:"origin"`
	AI         ai.Current        `json:"ai"`                   // 开会话时的服务商和模型：换了就要开新会话
	Tools      map[string]string `json:"tools"`                // 工具名 → 操作名（创建时定下来，之后不增不减）
	AdviceOnly bool              `json:"adviceOnly,omitempty"` // 建会话时固定，不能改写已发送的系统提示和工具清单
	Items      []*Item           `json:"items"`
	Wait       *Wait             `json:"wait,omitempty"` // 在等确认卡片
	Long       bool              `json:"long,omitempty"` // 会话已经很长了，建议开新会话
	Conv       json.RawMessage   `json:"conv"`

	mu     sync.Mutex
	conv   *ai.Conversation
	busy   bool
	cancel context.CancelFunc
	hub    hub
	attach *attachment
	early  map[string]ops.Resolution // 提案在记下对照之前就处理完了（极快的确认）：先存着
	nextID int
}

// Item 会话里的一条（界面显示用）。
type Item struct {
	ID        string      `json:"id"`
	Kind      string      `json:"kind"` // user / assistant / notice
	T         time.Time   `json:"t"`
	Text      string      `json:"text,omitempty"`
	Detail    string      `json:"detail,omitempty"`    // 提示：报错的原文（脱敏后）。正文只写结论，原文给「复制原文」用
	Think     string      `json:"think,omitempty"`     // 思考内容（可折叠）。流式时先一段段推，结束时以服务商给的全文为准
	Sent      string      `json:"sent,omitempty"`      // 用户的话：实际发给 AI 的内容（脱敏后、带上附加的排错资料），和 Text 一样时为空
	Attach    int         `json:"attach,omitempty"`    // 用户的话：附加了多少字的排错资料
	Files     []ItemFile  `json:"files,omitempty"`     // 用户的话：附带的图片与文本附件（图片仅存小缩略图）
	Masked    bool        `json:"masked,omitempty"`    // 用户的话：里面的隐私信息（路径里的用户名、局域网 IP、Key 等）发送前替换掉了
	Withdrawn bool        `json:"withdrawn,omitempty"` // 用户的话：没得到回复，已经从历史里撤回
	Tools     []*ToolItem `json:"tools,omitempty"`     // AI 的回复：这次调用的工具
	Usage     *ai.Usage   `json:"usage,omitempty"`
	Cost      *ai.Cost    `json:"cost,omitempty"`
	Model     string      `json:"model,omitempty"`
	Partial   bool        `json:"partial,omitempty"` // AI 的回复：没说完（停止、断开），不在历史里
	Level     string      `json:"level,omitempty"`   // 提示：info / warn / error
}

// ToolItem 一次工具调用。
type ToolItem struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Op       string          `json:"op,omitempty"`
	Title    string          `json:"title,omitempty"`
	Level    string          `json:"level,omitempty"` // R / S / W / D
	Args     json.RawMessage `json:"args,omitempty"`
	Status   string          `json:"status"` // running / done / error / skipped / pending（等确认）/ confirmed / failed / rejected / expired / invalid / canceled / unknown
	Error    string          `json:"error,omitempty"`
	Sent     string          `json:"sent,omitempty"` // 交还给 AI 的内容（脱敏、截断后）
	Proposal *ProposalView   `json:"proposal,omitempty"`
}

// ProposalView 确认卡片上要显示的提案（含 B6-04 读取本机文件确认卡片）。
type ProposalView struct {
	ID      string       `json:"id"`
	Kind    string       `json:"kind,omitempty"` // read 为读取本机文件，guide 为手动引导，空为普通操作提案
	Guide   *Guide       `json:"guide,omitempty"`
	Op      string       `json:"op"`
	Title   string       `json:"title"`
	Level   string       `json:"level"`
	Args    ops.Args     `json:"args,omitempty"`
	Plan    *ops.Plan    `json:"plan,omitempty"`
	Consent *ops.Consent `json:"consent,omitempty"`
	Expires time.Time    `json:"expires"`
	Path    string       `json:"path,omitempty"`    // file.read：真实规范路径（仅本机可见）
	Label   string       `json:"label,omitempty"`   // file.read：简短展示名
	Size    int64        `json:"size,omitempty"`    // file.read：文件大小（字节）
	Why     string       `json:"why,omitempty"`     // file.read：读取原因
	Outcome string       `json:"outcome,omitempty"` // 处理结果，同 ops.Outcome，另有 canceled（没处理就发了新消息）及 read 结局
	Reason  string       `json:"reason,omitempty"`  // 拒绝的理由
	By      string       `json:"by,omitempty"`      // 处理的人
	Error   string       `json:"error,omitempty"`
}

// PendingRead 等用户确认的本机文件读取请求（B6-04，不过期）。批准时按 Path 重新打开、重新查一遍，
// 落点还得是 Real（挂卡片时打开问出来的真实位置）才读。
type PendingRead struct {
	ID     string `json:"id"`
	CallID string `json:"callId"`
	Path   string `json:"path"`
	Real   string `json:"real,omitempty"`
	Label  string `json:"label"`
	Size   int64  `json:"size"`
	Why    string `json:"why"`

	deciding bool
}

// turnBudget 从用户发消息或上次确认提案起累计。回复字节上限和每日用量不随确认重置。
type turnBudget struct {
	Tools  int `json:"tools"`
	Waits  int `json:"waits,omitempty"`
	Rounds int `json:"rounds"`
}

// Wait 等确认卡片时存下的这一轮：工具调用、已有的结果、提案与文件读取对照。
type Wait struct {
	turnBudget
	Item          string                   `json:"item"`
	Calls         []ai.ToolCall            `json:"calls"`
	Results       map[string]ai.ToolResult `json:"results"`
	Props         map[string]string        `json:"props"`                   // 提案编号 → 工具调用编号
	Reads         map[string]*PendingRead  `json:"reads,omitempty"`         // 文件读取编号 → 待确认读取
	Guides        map[string]string        `json:"guides,omitempty"`        // 引导卡编号 → 工具调用编号
	Confirmed     bool                     `json:"confirmed,omitempty"`     // 本批有提案经人确认并执行（包括执行失败）
	ResponseBytes int64                    `json:"responseBytes,omitempty"` // 同一轮跨确认卡片的回复额度
	resumePending bool                     // 最后一张卡片在后台准备暂停时已处理
	Executing     map[string]bool          `json:"executing,omitempty"` // 已确认、尚无结局的操作
}

func (w *Wait) waiting() bool {
	return w != nil && len(w.Results)+len(w.Executing) < len(w.Calls)
}

// 同批调用全部收齐后才换额度，避免快速确认给本批余下的调用追加额度。
func (w *Wait) nextBudget() turnBudget {
	if w.Confirmed {
		return turnBudget{}
	}
	return w.turnBudget
}

// attachment 「让 AI 分析」打包好、用户看过预览的排错资料：发送时原样附在用户的话后面。
type attachment struct {
	text    string
	created time.Time
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func (sess *Session) caller() ops.Caller {
	return ops.Caller{
		Source:      ops.SrcAssistant,
		Actor:       sess.Origin.Actor,
		Session:     sess.ID,
		Local:       sess.Origin.Local,
		RemoteAdmin: !sess.Origin.Local && sess.Origin.RemoteAdmin,
	}
}

func (sess *Session) newItem(kind string, now time.Time) *Item {
	sess.nextID++
	it := &Item{ID: fmt.Sprintf("i%d", sess.nextID), Kind: kind, T: now}
	sess.Items = append(sess.Items, it)
	return it
}

func (sess *Session) item(id string) *Item {
	for _, it := range sess.Items {
		if it.ID == id {
			return it
		}
	}
	return nil
}

// ---------- 错误 ----------

// ErrBusy 上一条还在回复。
var ErrBusy = ops.Errorf(409, "上一条消息还在回复，等它说完或者先点停止")

func errNotFound() error { return ops.Errorf(404, "会话不存在，可能已经被删掉了") }

// ---------- 状态 ----------

// Status 界面决定显不显示助手入口用：配置好了、本机或者局域网开关开着才显示（§4.5、§10.3）。
type Status struct {
	Enabled   bool   `json:"enabled"`           // AI 配置好了
	Allowed   bool   `json:"allowed"`           // 这个请求能用助手
	Local     bool   `json:"local"`             // 请求来自本机
	CanManage bool   `json:"canManage"`         // 请求可管理 AI 设置（本机或 Linux 远程管理员）
	LAN       bool   `json:"lan"`               // 「局域网可用 AI 助手」开关
	Missing   string `json:"missing,omitempty"` // 还差什么
	Preset    string `json:"preset,omitempty"`
	Model     string `json:"model,omitempty"`
	Vision    bool   `json:"vision"` // 当前模型是否支持图片输入
	Quota     Quota  `json:"quota"`
}

// Quota 助手今天的用量和每日额度（token，0 表示不限）。
type Quota struct {
	Used  int64 `json:"used"`
	Limit int64 `json:"limit"`
}

func (s *Service) quota() Quota {
	t, limit := s.ai.Usage(ai.FeatAssistant)
	return Quota{Used: t.Tokens, Limit: limit}
}

// Status 见 Status 类型。
func (s *Service) Status(who ops.Caller) Status {
	v := s.ai.View()
	st := Status{
		Enabled:   v.Enabled,
		Local:     who.Local,
		CanManage: who.Local || who.RemoteAdmin,
		LAN:       v.LANAssistant,
		Missing:   v.Missing,
		Vision:    s.ai.SupportsVision(),
		Quota:     s.quota(),
	}
	st.Allowed = st.Enabled && (who.Local || st.LAN)
	if st.Enabled {
		st.Preset, st.Model = v.Provider.Preset, v.Provider.Model
	}
	return st
}

// allowView 这个请求能不能看、删助手的会话。不要求 AI 配好：停用 AI 之后也能看历史、清空会话。
func (s *Service) allowView(who ops.Caller) error {
	if !who.Source.Human() {
		return ops.Errorf(403, "只有人能用助手")
	}
	if !who.Local && !s.ai.LANAssistant() {
		return ops.Errorf(403, "主机关闭了「局域网可用 AI 助手」，局域网登录的设备不能用助手")
	}
	return nil
}

// allow 这个请求能不能用助手（开会话、生成发送预览）：还要 AI 配好了。发消息由 start 经 ai.Begin 检查。
func (s *Service) allow(who ops.Caller) error {
	if err := s.allowView(who); err != nil {
		return err
	}
	if !s.ai.Enabled() {
		return ops.Wrap(400, ai.ErrDisabled)
	}
	return nil
}

// visible 这个会话对请求的人可见：本机都看得见；远程管理员看得见全部非本机会话；普通局域网只看得见非远程管理员的非本机会话。
func visible(who ops.Caller, sess *Session) bool {
	if who.Local {
		return true
	}
	if sess.Origin.Local {
		return false
	}
	if sess.Origin.RemoteAdmin && !who.RemoteAdmin {
		return false
	}
	return true
}

// get 取会话并检查权限。
func (s *Service) get(who ops.Caller, id string) (*Session, error) {
	if err := s.allowView(who); err != nil {
		return nil, err
	}
	s.mu.Lock()
	sess := s.sessions[id]
	s.mu.Unlock()
	if sess == nil || !visible(who, sess) {
		return nil, errNotFound()
	}
	return sess, nil
}

// CanDecide 这个人能不能处理这个提案（网页的确认、拒绝接口用）：助手提出的提案，局域网的设备只能处理
// 局域网开的会话里的，而且主机开着「局域网可用 AI 助手」。其余的交给操作层判断。
func (s *Service) CanDecide(who ops.Caller, p *ops.Proposal) error {
	if p.Caller.Source != ops.SrcAssistant || who.Local {
		return nil
	}
	if !s.ai.LANAssistant() {
		return ops.Errorf(403, "主机关闭了「局域网可用 AI 助手」，局域网登录的设备不能处理确认卡片。")
	}
	if p.Caller.Local {
		return ops.Errorf(403, "这张确认卡片来自主机上的会话，只能在主机上处理。")
	}
	if p.Caller.RemoteAdmin && !who.RemoteAdmin {
		return ops.Errorf(403, "这张确认卡片来自远程管理员会话，需要远程管理员或本机确认。")
	}
	return nil
}

// ---------- 会话的增删查 ----------

// Summary 会话列表的一项。
type Summary struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Inst    string    `json:"inst,omitempty"`
	Updated time.Time `json:"updated"`
	Origin  string    `json:"origin"` // local / lan
	Actor   string    `json:"actor"`
	Busy    bool      `json:"busy,omitempty"`
	Waiting bool      `json:"waiting,omitempty"`
	// Stale 同会话的 stale：AI 设置改过（换了服务商、模型，或者换成不支持图片的模型而对话里有图），这个会话不能接着用。
	// 改设置不会给已开着的会话推 state，界面重新打开抽屉、拉列表时照这里补上
	Stale string `json:"stale,omitempty"`
}

// List 会话列表，最近动过的在前。
func (s *Service) List(who ops.Caller) ([]Summary, error) {
	if err := s.allowView(who); err != nil {
		return nil, err
	}
	s.mu.Lock()
	all := make([]*Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		if visible(who, sess) {
			all = append(all, sess)
		}
	}
	s.mu.Unlock()
	out := []Summary{}
	for _, sess := range all {
		sess.mu.Lock()
		out = append(out, Summary{ID: sess.ID, Title: sess.Title, Inst: sess.Inst, Updated: sess.Updated, Origin: origin(sess.Origin),
			Actor: sess.Origin.Actor, Busy: sess.busy, Waiting: sess.Wait.waiting(), Stale: s.stale(sess)})
		sess.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out, nil
}

func origin(o Origin) string {
	if o.Local {
		return "local"
	}
	return "lan"
}

// Create 开一个新会话（可以关联一个实例）。系统提示和工具清单在这里定下来，按开会话的人取：
// 本机开的 Caller.Local 为 true，局域网开的为 false（「仅本机」的操作由操作层据此判断）。
// replace 是要被顶替的空会话（换服务器、换服务商时用），可以不给。
func (s *Service) Create(who ops.Caller, inst, replace string) (*View, error) {
	if err := s.allow(who); err != nil {
		return nil, err
	}
	inst = strings.TrimSpace(inst)
	if len([]rune(inst)) > 100 {
		return nil, ops.Errorf(400, "服务器名称太长")
	}
	cl, cur, err := s.ai.ClientWithCurrent(true)
	if err != nil {
		return nil, ops.Wrap(400, err)
	}
	now := s.now()
	sess := &Session{ID: newID("s_"), Inst: inst, Created: now, Updated: now,
		Origin: Origin{Local: who.Local, RemoteAdmin: !who.Local && who.RemoteAdmin, Actor: who.Actor},
		AI:     cur, AdviceOnly: cur.ToolCapability == ai.ToolsNone, Items: []*Item{}}
	if sess.Origin.Actor == "" {
		sess.Origin.Actor = "本机"
	}
	sess.Title = "新会话"
	if inst != "" {
		sess.Title = "新会话 · " + inst
	}
	var tl []ai.Tool
	var prompt string
	if sess.AdviceOnly {
		prompt = advicePrompt(s.redact.Text(inst))
	} else {
		tl, sess.Tools = tools(s.reg, sess.caller())
		prompt = sessionPrompt(s.redact.Text(inst), who.Local)
	}
	conv, err := cl.NewConversation(prompt, tl)
	if err != nil {
		return nil, ops.Wrap(500, err)
	}
	sess.conv = conv
	sess.mu.Lock()
	err = s.saveLocked(sess)
	v := s.viewLocked(sess)
	sess.mu.Unlock()
	if err != nil {
		return nil, ops.Wrap(500, err)
	}
	s.mu.Lock()
	s.sessions[sess.ID] = sess
	s.mu.Unlock()
	// 先拿掉被顶替的再数个数：反过来的话，满 20 个时会多删一个有内容的
	if replace != "" {
		if old, err := s.get(who, replace); err == nil && old.blank() {
			s.remove(old)
		}
	}
	s.prune()
	return v, nil
}

// blank 会话里还什么都没有：没说过话、没有打包好的排错资料，也没在回复。
func (sess *Session) blank() bool {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return len(sess.Items) == 0 && sess.attach == nil && sess.Wait == nil && !sess.busy
}

// prune 只留最近的 MaxSessions 个会话。
func (s *Service) prune() {
	s.mu.Lock()
	all := make([]*Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		all = append(all, sess)
	}
	s.mu.Unlock()
	if len(all) <= MaxSessions {
		return
	}
	sort.Slice(all, func(i, j int) bool { return updated(all[i]).After(updated(all[j])) })
	for _, sess := range all[MaxSessions:] {
		s.remove(sess)
	}
}

func updated(sess *Session) time.Time {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return sess.Updated
}

// remove 删掉一个会话：停掉正在跑的回复、取消没处理的提案、删文件、断开订阅。
func (s *Service) remove(sess *Session) {
	s.mu.Lock()
	delete(s.sessions, sess.ID)
	s.mu.Unlock()
	sess.mu.Lock()
	if sess.cancel != nil {
		sess.cancel()
	}
	var props []string
	if sess.Wait != nil {
		for pid := range sess.Wait.Props {
			props = append(props, pid)
		}
	}
	sess.mu.Unlock()
	for _, pid := range props {
		_ = s.reg.Reject(ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}, pid, "会话被删除了")
	}
	_ = os.Remove(s.path(sess.ID))
	sess.hub.closeAll()
}

// Delete 删掉一个会话。
func (s *Service) Delete(who ops.Caller, id string) error {
	sess, err := s.get(who, id)
	if err != nil {
		return err
	}
	s.remove(sess)
	return nil
}

// Rename 修改会话标题（B6-06）。
func (s *Service) Rename(who ops.Caller, id, rawTitle string) (*View, error) {
	sess, err := s.get(who, id)
	if err != nil {
		return nil, err
	}
	clean := strings.Join(strings.Fields(rawTitle), " ")
	n := len([]rune(clean))
	if n == 0 {
		return nil, ops.Errorf(400, "会话名称不能为空")
	}
	if n > 60 {
		return nil, ops.Errorf(400, "会话名称不能超过 60 个字")
	}
	sess.mu.Lock()
	sess.Title = clean
	sess.Updated = s.now()
	err = s.saveLocked(sess)
	v := s.viewLocked(sess)
	sess.mu.Unlock()
	if err != nil {
		return nil, ops.Wrap(500, err)
	}
	s.publishState(sess)
	return v, nil
}

// Clear 清空会话：本机清空全部，局域网的设备只清空局域网开的。返回删了几个。
func (s *Service) Clear(who ops.Caller) (int, error) {
	if err := s.allowView(who); err != nil {
		return 0, err
	}
	s.mu.Lock()
	var del []*Session
	for _, sess := range s.sessions {
		if visible(who, sess) {
			del = append(del, sess)
		}
	}
	s.mu.Unlock()
	for _, sess := range del {
		s.remove(sess)
	}
	return len(del), nil
}

// ---------- 给界面看的会话 ----------

// View 一个会话的完整内容（工具交还给 AI 的原文不在里面，要看时用 Sent 取）。
type View struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Inst    string    `json:"inst,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	Origin  string    `json:"origin"`
	Actor   string    `json:"actor"`
	Model   string    `json:"model"`
	Preset  string    `json:"preset"`
	// Profile、SessionModel 会话开的时候用的那一家和模型：界面换模型之前判断要不要先问「换了要开新会话」
	Profile      string  `json:"profile"`
	SessionModel string  `json:"sessionModel"`
	Items        []*Item `json:"items"`
	Busy         bool    `json:"busy"`
	Waiting      bool    `json:"waiting"`         // 有确认卡片还没处理
	NeedReply    bool    `json:"needReply"`       // 上一次回复没完成（停止、出错），可以「继续回复」
	Stale        string  `json:"stale,omitempty"` // AI 设置改过了，这个会话不能接着用（写明原因）
	AdviceOnly   bool    `json:"adviceOnly,omitempty"`
	Long         bool    `json:"long,omitempty"`   // 会话很长了，建议开新会话
	Attach       int     `json:"attach,omitempty"` // 打包好的排错资料有多少字（发送时会附上）
	// AttachTokens 排错资料大约多少 token、Images 对话历史里每一轮都会照发的图片张数：界面发送前估额度时用，和后端拦的时候
	// 同一个算法（estimateSend）
	AttachTokens int   `json:"attachTokens,omitempty"`
	Images       int   `json:"images,omitempty"`
	Vision       bool  `json:"vision"` // 当前模型是否支持图片输入
	Quota        Quota `json:"quota"`
}

// historyImages 对话历史里会随每一轮请求照发的图片张数：没撤回的用户消息里带的图（作者 11-30 定了缩放后的图留在历史里，
// 之后每一轮都原样再发一次；撤回的那条已经从历史里拿掉了）。调用方持有 sess.mu。
func historyImages(sess *Session) int {
	n := 0
	for _, it := range sess.Items {
		if it.Kind != "user" || it.Withdrawn {
			continue
		}
		for _, f := range it.Files {
			if f.Kind == "image" {
				n++
			}
		}
	}
	return n
}

// stale AI 设置改过了，这个会话还能不能接着用：换了服务商、协议或地址不行；Claude 换了模型也不行（思考块绑定模型）；
// 换成了不支持图片的模型、对话里又有图也不行（历史里的图每一轮都照发，服务商会报错，以后每一条都发不出去）。
// 调用方持有 sess.mu。
func (s *Service) stale(sess *Session) string {
	return s.staleFor(sess, s.ai.Current())
}

func (s *Service) staleFor(sess *Session, cur ai.Current) string {
	a := sess.AI
	// 旧会话没有 id，只能随旧配置迁移到 main。两家自定义配置可能共用同一个地址。
	if a.ID == "" {
		a.ID = "main"
	}
	switch {
	case cur.Preset == "":
		return "AI 已停用"
	case cur.ID != a.ID || cur.Preset != a.Preset || cur.Protocol != a.Protocol || cur.BaseURL != a.BaseURL:
		return "AI 的服务商或接口地址改过了，这个会话不能接着用，请开新会话"
	case cur.Protocol == ai.Anthropic && cur.Model != a.Model:
		return "Claude 的模型换过了，这个会话不能接着用，请开新会话"
	case !sess.AdviceOnly && cur.ToolCapability == ai.ToolsNone:
		return adviceNotice + "请新建会话继续。"
	case sess.AdviceOnly && cur.ToolCapability != ai.ToolsNone:
		return "模型或工具能力已变化，请新建会话使用当前设置。"
	case !s.ai.SupportsVision() && historyImages(sess) > 0:
		return "这个会话里有图片，当前模型不支持图片，请开新会话"
	}
	return ""
}

func (s *Service) viewLocked(sess *Session) *View {
	v := &View{ID: sess.ID, Title: sess.Title, Inst: sess.Inst, Created: sess.Created, Updated: sess.Updated, Origin: origin(sess.Origin),
		Actor: sess.Origin.Actor, Model: s.ai.Current().Model, Preset: sess.AI.Preset, Busy: sess.busy, Waiting: sess.Wait.waiting(),
		Stale: s.stale(sess), AdviceOnly: sess.AdviceOnly, Long: sess.Long, Vision: s.ai.SupportsVision(), Quota: s.quota()}
	if v.Model == "" {
		v.Model = sess.AI.Model
	}
	v.Profile, v.SessionModel = sess.AI.ID, sess.AI.Model
	if v.Profile == "" { // 同 staleFor：以前的会话没有编号，算原来那一家的
		v.Profile = "main"
	}
	v.NeedReply = sess.Wait == nil && !sess.busy && sess.conv != nil && sess.conv.NeedsReply()
	v.Images = historyImages(sess)
	if sess.attach != nil {
		v.Attach = len([]rune(sess.attach.text))
		v.AttachTokens = estimateTokens(sess.attach.text)
	}
	v.Items = make([]*Item, len(sess.Items))
	for i, it := range sess.Items {
		v.Items[i] = sess.slim(it)
	}
	return v
}

// slim 给界面的一条：去掉工具交还给 AI 的原文，只在快照中标记正在执行的提案。调用方持有 sess.mu。
func (sess *Session) slim(it *Item) *Item {
	c := *it
	c.Sent = ""
	if len(it.Tools) > 0 {
		c.Tools = make([]*ToolItem, len(it.Tools))
		for i, t := range it.Tools {
			tc := *t
			tc.Sent = ""
			if t.Proposal != nil {
				p := *t.Proposal // 快照发出后，用户可能已经处理卡片并改了结局
				tc.Proposal = &p
				if tc.Status == "pending" && sess.Wait != nil && sess.Wait.Executing[p.ID] {
					tc.Status = "running"
				}
			}
			c.Tools[i] = &tc
		}
	}
	return &c
}

// Get 取一个会话的完整内容。
func (s *Service) Get(who ops.Caller, id string) (*View, error) {
	sess, err := s.get(who, id)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return s.viewLocked(sess), nil
}

// Sent 发给 AI 的原文（「发送内容预览」）：一条用户的话（含附加的排错资料），或者一次工具调用交还的结果。
func (s *Service) Sent(who ops.Caller, id, item, tool string) (string, error) {
	sess, err := s.get(who, id)
	if err != nil {
		return "", err
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	it := sess.item(item)
	if it == nil {
		return "", ops.Errorf(404, "没有这一条")
	}
	if tool == "" {
		if it.Sent != "" {
			return it.Sent, nil
		}
		if it.Text == "" && len(it.Files) > 0 {
			imgs := 0
			for _, f := range it.Files {
				if f.Kind == "image" {
					imgs++
				}
			}
			if imgs > 0 {
				return fmt.Sprintf("（本条消息包含 %d 张图片附件，图片不作文字替换，按压缩后的尺寸原样发给服务商）", imgs), nil
			}
		}
		return it.Text, nil
	}
	for _, t := range it.Tools {
		if t.ID == tool {
			return t.Sent, nil
		}
	}
	return "", ops.Errorf(404, "没有这次工具调用")
}

// ---------- 存盘 ----------

type sessionFile struct {
	V int `json:"v"`
	*Session
	NextID int `json:"nextId"`
}

func (s *Service) path(id string) string { return filepath.Join(s.dir, id+".json") }

// saveLocked 写会话文件（调用方持有 sess.mu）：会话历史用 Conversation.Save 编好原样放进去（不转义 HTML，
// 读回来发出的请求逐字节不变）。
func (s *Service) saveLocked(sess *Session) error {
	if sess.conv != nil {
		var buf bytes.Buffer
		if err := sess.conv.Save(&buf); err != nil {
			return err
		}
		sess.Conv = json.RawMessage(bytes.TrimRight(buf.Bytes(), "\n"))
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(sessionFile{V: 1, Session: sess, NextID: sess.nextID}); err != nil {
		return err
	}
	tmp := s.path(sess.ID) + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path(sess.ID)); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// loadAll 读回保存的会话。读不懂的文件跳过（不删，留给人看）。程序重启过，没处理的提案已经不在了：
// 读回时仅未确认的提案记为过期，已确认而没有结局的保留为结果未知。
func (s *Service) loadAll() {
	ents, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		sess, err := loadSession(filepath.Join(s.dir, e.Name()))
		if err != nil {
			continue
		}
		s.sessions[sess.ID] = sess
	}
}

func loadSession(path string) (*Session, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f := sessionFile{Session: &Session{}}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	sess := f.Session
	if f.V != 1 || sess.ID == "" || len(sess.Conv) == 0 {
		return nil, errors.New("会话文件格式不对")
	}
	conv, err := ai.LoadConversation(bytes.NewReader(sess.Conv))
	if err != nil {
		return nil, err
	}
	sess.conv = conv
	sess.nextID = f.NextID
	if sess.Items == nil {
		sess.Items = []*Item{}
	}
	sess.settleRestart()
	return sess, nil
}

// 没有收到结果时，已确认的写操作可能已经生效。
const interruptedProposalText = "用户已确认该操作，但程序重新打开前未收到执行结果，操作可能已经执行，不能当作未执行。请先核实当前状态后再操作。"

const interruptedText = "程序重启过，这次调用中断了，没有拿到结果。需要的话请重新查看最新情况。"

// settleRestart 程序重启过：操作层的提案都不在了，执行到一半的工具（多半是在等后台任务）也断了。给它们补上结果，
// 会话才能接着用；不补的话，对话停在「工具调用还没交回结果」，再也发不出话。文件读取和手动引导卡随会话保留。
func (sess *Session) settleRestart() {
	w := sess.Wait
	if w == nil { // 这批工具还没跑完就退出，盘上没有 Wait，只有对话里等着结果的调用
		calls := sess.conv.Pending()
		if len(calls) == 0 {
			return
		}
		w = &Wait{Calls: calls}
	}
	if w.Results == nil {
		w.Results = map[string]ai.ToolResult{}
	}
	for pid, callID := range w.Props {
		if _, ok := w.Results[callID]; !ok {
			out, detail := string(ops.OutExpired), "程序重启过，这张确认卡片已失效"
			text := outcomeText(out, "")
			if w.Executing[pid] {
				// 同批可能还有读取或引导卡。处理完它们后应能继续核实操作结果。
				w.Confirmed = true
				out, detail, text = "unknown", "", interruptedProposalText
			}
			w.Results[callID] = ai.ToolResult{ID: callID, IsError: true, Content: text}
			if it := setOutcome(sess, pid, out, "", "", detail); it != nil {
				setSent(it, callID, text)
			}
		}
	}
	w.Executing = nil
	pending := map[string]bool{}
	for _, pr := range w.Reads {
		pending[pr.CallID] = true
	}
	for id, callID := range w.Guides {
		if _, ti := sess.guideItem(id); ti != nil && ti.Status == "pending" {
			pending[callID] = true
		}
	}
	for _, c := range w.Calls {
		if _, ok := w.Results[c.ID]; ok || pending[c.ID] {
			continue
		}
		w.Results[c.ID] = ai.ToolResult{ID: c.ID, IsError: true, Content: interruptedText}
		for _, it := range sess.Items {
			for _, ti := range it.Tools {
				if ti.ID == c.ID && ti.Status == "running" {
					ti.Status, ti.Error, ti.Sent = "error", interruptedText, interruptedText
				}
			}
		}
	}
	if len(w.Results) < len(w.Calls) {
		return // 还有文件读取或引导卡等用户处理
	}
	if err := sess.conv.AddToolResults(orderedResults(w)); err == nil {
		sess.Wait = nil
	}
}
