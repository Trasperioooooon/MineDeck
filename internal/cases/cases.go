// Package cases 故障案例：服务器异常退出时记下症状，修好以后对比前后的变化，整理成一份可以公开的报告。
//
// 一个案例从第一次异常退出开始，到确认修好为止；中途换了别的报错，按先后追加在同一个案例里（整合包常常修好一个露出下一个）。
// 「做了什么」以修复前后的差异为主（模组、核心构建、Java、内存、配置），谁动的手都看得出来；差异里看不出的几种
// （改配置文件、还原备份）另从操作记录里取。「修好了」由程序判断，见 track.go。
//
// 落盘的内容已经是公开级匿名化以后的（anonymize.go）；只存在本机，人在界面上看过、点了提交才发到官网（submit.go），没有自动发送。
package cases

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"minedeck/internal/atomicfile"
	"minedeck/internal/diag"
	"minedeck/internal/events"
	"minedeck/internal/mclog"
)

const (
	fileVersion = 1
	maxCases    = 50 // 全部服务器合计，超出时丢掉最早的
	maxFaults   = 8  // 一个案例里最多记几种报错
	maxSteps    = 40
	maxNote     = 500 // 原因、解决办法各最多几个字
)

// State 案例的状态。
type State string

const (
	Open  State = "open"  // 出了故障，还没确认修好
	Fixed State = "fixed" // 已确认修好，可以分享
)

// 谁确认的。
const (
	ByAuto = "auto"
	ByUser = "user"
)

// Case 一个案例。除 Inst 外，文字都已经匿名化。实例名及创建时间仅在本机使用。
type Case struct {
	V       int       `json:"v"`
	ID      string    `json:"id"`
	Inst    string    `json:"inst"` // 服务器名，只在本机用，不进报告
	State   State     `json:"state"`
	Opened  time.Time `json:"opened"`
	Updated time.Time `json:"updated"`
	Faults  []Fault   `json:"faults"`
	Before  Env       `json:"before"`          // 第一次出故障时
	After   *Env      `json:"after,omitempty"` // 确认修好时
	Steps   []Step    `json:"steps,omitempty"`
	Cause   string    `json:"cause,omitempty"`
	Fix     string    `json:"fix,omitempty"`
	NotedAt time.Time `json:"notedAt,omitzero"` // 原因和解决办法最近一次写的时间
	FixedAt time.Time `json:"fixedAt,omitzero"`
	FixedBy string    `json:"fixedBy,omitempty"`

	FolderID    string    `json:"folderId,omitempty"`   // 本机目录编号，只在接管损坏的原文件夹时作为辅助依据
	InstCreated time.Time `json:"instCreated,omitzero"` // 用于区分同名实例

	// Token 提交用的凭证：发送之前先存下，没收到回应时重发一次不会变成两份，撤回也靠它
	Token        string    `json:"token,omitempty"`
	ReceiptTitle string    `json:"receiptTitle,omitempty"` // 原服务器已移除，只保留撤回所需信息
	SubmittedAt  time.Time `json:"submittedAt,omitzero"`
	Hidden       bool      `json:"hidden,omitempty"` // 控制台上的横幅收起了
	Bug          *Bug      `json:"bug,omitempty"`    // 不为空时这一条是反馈 MineDeck 的问题，不是故障，见 feedback.go
}

// Fault 一次异常退出的症状。同样的故障接连出现只加次数。
type Fault struct {
	At    time.Time `json:"at"`
	Count int       `json:"count"`
	Print string    `json:"print"` // 特征，见 fingerprint
	Rules []Rule    `json:"rules"`
	Log   []string  `json:"log,omitempty"`
	Crash string    `json:"crash,omitempty"` // 崩溃报告节选
	UpSec int       `json:"upSec,omitempty"` // 启动完成以后多久退出；0 是没启动完
}

// Rule 本地规则的一条结论（diag.Finding 里要公开的几项）。
type Rule struct {
	Rule    string   `json:"rule"`
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Details []string `json:"details,omitempty"`
	Mods    []string `json:"mods,omitempty"`
}

// Step 从操作记录里取的一步。
type Step struct {
	At     time.Time `json:"at"`
	Op     string    `json:"op"`
	Title  string    `json:"title"`
	Detail string    `json:"detail,omitempty"`
}

// Probe 一台服务器此刻的样子，由 Options.Probe 取。
type Probe struct {
	CreatedAt time.Time
	FolderID  string

	Status string
	Report diag.Report
	Lines  []string     // 最近一次启动以来的控制台原文
	Events mclog.Events // 与 Lines 对应的进程事件
	Crash  string       // 这次启动写下的崩溃报告的节选
	Env    Env
	Known  Known
}

// ErrNoCase 没有这条记录。
var ErrNoCase = errors.New("没有这条故障记录")

// InstanceIdentity 重新登记时的实例身份。只有启动时配置损坏、之后在原目录接管的实例才标记 Recovered。
type InstanceIdentity struct {
	CreatedAt time.Time
	FolderID  string
	Recovered bool
}

// Options 见各字段。
type Options struct {
	// Instances 启动时已经登记的实例及创建时间。只在读取旧记录时使用，nil 表示不筛选。
	Instances map[string]time.Time
	Folders   map[string]string                     // 启动时已登记实例的本机目录编号
	Current   func(string) (InstanceIdentity, bool) // 接管后查询当前身份

	Dir   string                           // 案例存在这个文件夹，一条一个文件，用到才建
	Ready func() bool                      // 能不能落盘（首次同意协议以前不能）；nil 表示总能
	Probe func(inst string) (Probe, error) // 取服务器此刻的样子
	// Common 和哪台服务器都无关的环境，和全部服务器的已知名字：反馈 MineDeck 的问题时用
	Common func() (Env, Known)
	// Configs 配置文件（相对服务器文件夹的路径）→ 大小和修改时间。停服时记一份、下次启动时再比：
	// 停着的时候变了的，一定是人改的，不会混进模组自己的重写
	Configs func(inst string) map[string]string
	// Redact 取一份通用脱敏（密钥、令牌、计算机名等），匿名化在它的基础上再加一层；可以为 nil。
	// 每处理一次案例取一份：现有的密钥只读一遍
	Redact func() func(string) string
	// Subscribe 订阅服务器的启停事件；nil 只订阅启停和故障事件
	Subscribe func(func(events.Event))
	Now       func() time.Time
	// Endpoint 报告提交到哪里；Client 发请求用
	Endpoint string
	Client   *http.Client
	// AfterFunc 过一段时间执行，返回取消的函数；nil 用 time.AfterFunc
	AfterFunc func(time.Duration, func()) (stop func())
}

// Service 记录和查询案例。
type Service struct {
	o       Options
	mu      sync.Mutex
	loaded  bool
	cases   []*Case
	parked  map[string]*Case             // 暂时无法匹配实例的案例和独立的撤回凭证
	runs    map[string]*run              // 服务器名 → 这次运行，见 track.go
	idle    map[string]map[string]string // 服务器名 → 停下时的配置文件，只在有没修好的故障时记
	gone    map[string]time.Time         // 服务器名 → 删掉的时刻，见 onCrash
	sending map[string]bool              // 正在提交或撤回的，见 begin
}

// New 建服务并订阅事件。案例文件到第一次用到时才读。
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Redact == nil {
		o.Redact = func() func(string) string { return nil }
	}
	if o.AfterFunc == nil {
		o.AfterFunc = func(d time.Duration, fn func()) func() {
			t := time.AfterFunc(d, fn)
			return func() { t.Stop() }
		}
	}
	if o.Subscribe == nil {
		o.Subscribe = func(fn func(events.Event)) {
			events.SubscribeTypes(fn, "instance.start", "instance.stop", "instance.ready", "instance.crash")
		}
	}
	if o.Common == nil {
		o.Common = func() (Env, Known) { return Env{}, Known{} }
	}
	if o.Configs == nil {
		o.Configs = func(string) map[string]string { return nil }
	}
	s := &Service{o: o, runs: map[string]*run{}, idle: map[string]map[string]string{}, gone: map[string]time.Time{}, sending: map[string]bool{}}
	o.Subscribe(s.onEvent)
	go s.resume()
	return s
}

// resume 程序刚打开：上次没修好的，从现在起留意配置文件。程序关着的时候改的看不出来。
func (s *Service) resume() {
	s.mu.Lock()
	s.loadLocked()
	var open []string
	for _, c := range s.cases {
		if c.State == Open {
			open = append(open, c.Inst)
		}
	}
	s.mu.Unlock()
	for _, inst := range open {
		if p, err := s.o.Probe(inst); err != nil || p.Status != "stopped" {
			continue
		}
		m := s.o.Configs(inst)
		s.mu.Lock()
		if s.idle[inst] == nil && s.runs[inst] == nil {
			s.idle[inst] = m
		}
		s.mu.Unlock()
	}
}

var caseFile = regexp.MustCompile(`^c_[0-9a-f]{12}\.json$`)

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "c_" + hex.EncodeToString(b)
}

// 服务器文件夹可能在程序关闭后被删除。再次遇到同名服务器时不把旧故障记在它名下。
// 老记录没有创建时间，只能排除早于本次创建的记录。
func (c *Case) belongsTo(instances map[string]time.Time) bool {
	if instances == nil || c.Inst == "" {
		return true
	}
	created, ok := instances[c.Inst]
	return ok && c.sameInstance(created)
}

func (c *Case) sameInstance(created time.Time) bool {
	if c.InstCreated.IsZero() {
		return !c.Opened.Before(created)
	}
	return c.InstCreated.Equal(created)
}

func (c *Case) detachInstance() {
	c.Inst, c.InstCreated = "", time.Time{}
}

// loadLocked 第一次用到时读盘。读不懂的文件留在原处、不管它：可能是新版本写的。
func (s *Service) loadLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	s.parked = make(map[string]*Case)
	ents, _ := os.ReadDir(s.o.Dir)
	for _, e := range ents {
		if e.IsDir() || !caseFile.MatchString(e.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.o.Dir, e.Name()))
		if err != nil {
			log.Println("读故障记录失败:", err)
			continue
		}
		var c Case
		if err := json.Unmarshal(b, &c); err != nil || c.V != fileVersion || c.ID+".json" != e.Name() || !c.valid() {
			continue
		}
		if c.ReceiptTitle != "" || !c.belongsTo(s.o.Instances) {
			if c.Bug == nil {
				s.parked[c.ID] = &c
				continue
			}
			// 离线删除与 Forget 一致，保留产品反馈，但不引用新服务器的环境。
			c.detachInstance()
		}
		// 旧记录在能确认归属时补上目录编号，便于日后修复损坏配置。
		if folder := s.o.Folders[c.Inst]; folder != "" && c.Bug == nil && c.FolderID != folder {
			c.FolderID = folder
			if err := s.saveLocked(&c); err != nil {
				log.Println("存故障记录失败:", err)
			}
		}
		s.cases = append(s.cases, &c)
	}
	slices.SortFunc(s.cases, func(a, b *Case) int { return a.Opened.Compare(b.Opened) })
}

func (s *Service) saveLocked(c *Case) error {
	if s.o.Ready != nil && !s.o.Ready() {
		return nil
	}
	b, err := json.MarshalIndent(c, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.o.Dir, 0o755); err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(s.o.Dir, c.ID+".json"), b, 0o600)
}

// keepLocked 存下 c；数量超出上限时丢掉最早的。
func (s *Service) keepLocked(c *Case) {
	c.Updated = s.o.Now()
	if !slices.Contains(s.cases, c) {
		s.cases = append(s.cases, c)
		for len(s.cases) > maxCases {
			s.retireLocked(s.cases[0])
		}
	}
	if err := s.saveLocked(c); err != nil {
		log.Println("存故障记录失败:", err)
	}
}

// dropLocked 从列表里拿掉并删文件。
func (s *Service) dropLocked(c *Case) error {
	delete(s.parked, c.ID)
	s.cases = slices.DeleteFunc(s.cases, func(x *Case) bool { return x == c })
	if err := os.Remove(filepath.Join(s.o.Dir, c.ID+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Service) findLocked(id string) *Case {
	s.loadLocked()
	for _, c := range s.cases {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// lastLocked 这台服务器最近的一条，ok 筛选。
func (s *Service) lastLocked(inst string, ok func(*Case) bool) *Case {
	s.loadLocked()
	for _, c := range slices.Backward(s.cases) {
		if c.Inst == inst && ok(c) {
			return c
		}
	}
	return nil
}

// Item 列表里的一行。
type Item struct {
	ID        string    `json:"id"`
	Inst      string    `json:"inst"`
	State     State     `json:"state"`
	Title     string    `json:"title"`
	Change    string    `json:"change"` // 改了什么，一句话；还没有改动时为空
	Opened    time.Time `json:"opened"`
	FixedAt   time.Time `json:"fixedAt,omitzero"`
	Fix       string    `json:"fix"` // 解决办法，有就比 Change 说得清楚
	Submitted bool      `json:"submitted"`
	Unsure    bool      `json:"unsure,omitempty"` // 提交了但没等到回应，说不准到没到
	Hidden    bool      `json:"hidden"`
	// Confirm 启动后很久才出的故障，程序短时间内判断不了好没好：服务器又开起来了、也有过改动，等人确认
	Confirm bool `json:"confirm"`
}

// List 一台服务器的案例，新的在前。
func (s *Service) List(inst string) []Item {
	s.attach(inst)
	s.mu.Lock()
	s.loadLocked()
	var mine []Case
	for _, c := range slices.Backward(s.cases) {
		if c.Inst == inst && c.Bug == nil {
			mine = append(mine, c.clone())
		}
	}
	s.mu.Unlock()

	out := []Item{}
	for i := range mine {
		c := &mine[i]
		it := Item{ID: c.ID, Inst: c.Inst, State: c.State, Title: c.title(), Opened: c.Opened, FixedAt: c.FixedAt,
			Fix: oneLine(c.Fix), Submitted: c.sent(), Unsure: c.sent() && c.SubmittedAt.IsZero(), Hidden: c.Hidden}
		after, running := c.After, false
		if c.State == Open && s.o.Now().Sub(c.Updated) < staleAfter { // 最多一条，见 onCrash。搁了很久的不比：差的多半是日常改动
			// 还没修好：拿现在的样子比
			if p, env, err := s.look(inst); err == nil {
				after, running = &env, p.Status == "running"
			}
		}
		if ch := c.changes(after); len(ch) > 0 {
			it.Change = summarize(ch)
			it.Confirm = c.State == Open && running && !c.autoVerifiable()
		}
		out = append(out, it)
	}
	return out
}

// valid 坏掉、改残了的不要。
func (c *Case) valid() bool {
	if c.ReceiptTitle != "" {
		return c.Inst == "" && c.Bug == nil && c.sent()
	}
	if c.Bug != nil {
		return true
	}
	return c.Inst != "" && len(c.Faults) > 0 && !slices.ContainsFunc(c.Faults, func(f Fault) bool { return len(f.Rules) == 0 })
}

// clone 复制一份，解锁以后也能读：c 里的切片随时可能被事件改掉。
func (c *Case) clone() Case {
	x := *c
	x.Faults, x.Steps = slices.Clone(c.Faults), slices.Clone(c.Steps)
	if c.Bug != nil {
		b := *c.Bug
		x.Bug = &b
	}
	return x
}

// title 第一种报错的名字；不止一种时写明。
func (c *Case) title() string {
	t := c.Faults[0].Rules[0].Title
	if len(c.Faults) > 1 {
		t += "等问题"
	}
	return t
}

// Resolve 人确认修好了。
func (s *Service) Resolve(id string) error {
	s.mu.Lock()
	c := s.findLocked(id)
	if c == nil {
		s.mu.Unlock()
		return ErrNoCase
	}
	inst, open := c.Inst, c.State == Open
	s.mu.Unlock()
	if !open {
		return nil
	}
	_, env, err := s.look(inst)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if c = s.findLocked(id); c == nil {
		return ErrNoCase
	}
	if c.State == Open {
		s.fixLocked(c, env, ByUser)
	}
	return nil
}

// fixLocked 记为已修好。
func (s *Service) fixLocked(c *Case, after Env, by string) {
	c.State, c.After, c.FixedAt, c.FixedBy, c.Hidden = Fixed, &after, s.o.Now(), by, false
	s.keepLocked(c)
}

// Note 写下原因和解决办法；nil 是不改这一项，空串是清空。AI 按服务器名写（id 为空，写进最近一条还没提交的），人按编号改。
func (s *Service) Note(inst, id string, cause, fix *string) error {
	s.mu.Lock()
	c := s.pickLocked(inst, id)
	if c == nil {
		s.mu.Unlock()
		return ErrNoCase
	}
	id, inst = c.ID, c.Inst
	s.mu.Unlock()
	pub := s.public(inst)
	s.mu.Lock()
	defer s.mu.Unlock()
	if c = s.findLocked(id); c == nil {
		return ErrNoCase
	}
	if cause != nil {
		c.Cause = clip(pub.Text(tidy(*cause)), maxNote)
	}
	if fix != nil {
		c.Fix = clip(pub.Text(tidy(*fix)), maxNote)
	}
	c.NotedAt = s.o.Now()
	s.keepLocked(c)
	return nil
}

func (s *Service) pickLocked(inst, id string) *Case {
	if id != "" {
		if c := s.findLocked(id); c != nil && c.Inst == inst && c.Bug == nil {
			return c
		}
		return nil
	}
	return s.lastLocked(inst, func(c *Case) bool { return c.Bug == nil && !c.sent() })
}

// 多久以内还提醒写原因：再久，做验收的 AI 多半没有参与那次修复，写出来的是猜的。
const (
	noteWindow     = 15 * time.Minute // 修好以后
	openNoteWindow = 2 * time.Hour    // 还没修好的，从最近一次故障或改动算起
)

// NeedNote 这台服务器正在修（或刚修好）的故障还没写原因和解决办法，或者写了以后又出过故障：返回故障的名字，
// 验收操作据此提醒 AI 补上。没有、或者什么都还没改时是空串。
func (s *Service) NeedNote(inst string) string {
	s.mu.Lock()
	p := s.pickLocked(inst, "")
	if p == nil {
		s.mu.Unlock()
		return ""
	}
	c := p.clone()
	s.mu.Unlock()
	now := s.o.Now()
	if c.Hidden || c.State == Fixed && now.Sub(c.FixedAt) > noteWindow || c.State == Open && now.Sub(c.Updated) > openNoteWindow {
		return ""
	}
	if c.Cause != "" && c.Fix != "" && c.NotedAt.After(c.Faults[len(c.Faults)-1].At) {
		return ""
	}
	if c.State == Open {
		if _, env, err := s.look(inst); err != nil || len(c.changes(&env)) == 0 {
			return ""
		}
	}
	return c.title()
}

// look 取服务器此刻的样子，设置已经匿名化，可以直接和案例里存的比。
func (s *Service) look(inst string) (Probe, Env, error) {
	p, err := s.o.Probe(inst)
	if err != nil {
		return p, Env{}, err
	}
	return p, publicEnv(NewPublic(s.o.Redact(), p.Known), p.Env), nil
}

// Hide 收起控制台上的横幅；记录还在。
func (s *Service) Hide(id string) error { return s.edit(id, func(c *Case) { c.Hidden = true }) }

func (s *Service) edit(id string, fn func(*Case)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.findLocked(id)
	if c == nil {
		return ErrNoCase
	}
	fn(c)
	s.keepLocked(c)
	return nil
}

// retireLocked 按服务器清理记录或超过保留上限时，不让已经发出去的报告失去撤回入口。
// 原文件内已保存凭证。原子替换失败时保留它，重启时仍可从未匹配的记录中撤回。
func (s *Service) retireLocked(c *Case) {
	if !c.sent() {
		if err := s.dropLocked(c); err != nil {
			log.Println("删除故障记录失败:", err)
		}
		return
	}
	title := "反馈问题"
	if c.Bug == nil {
		title = c.title()
	}
	if title == "" {
		title = "故障报告"
	}
	receipt := &Case{V: fileVersion, ID: c.ID, Opened: c.Opened, Updated: c.Updated, Token: c.Token, SubmittedAt: c.SubmittedAt, ReceiptTitle: title}
	if err := s.saveLocked(receipt); err != nil {
		log.Println("保存撤回信息失败:", err)
	}
	s.cases = slices.DeleteFunc(s.cases, func(x *Case) bool { return x == c })
	s.parked[c.ID] = receipt
}

func (s *Service) submittedLocked(id string) *Case {
	if c := s.findLocked(id); c != nil {
		return c
	}
	if c := s.parked[id]; c != nil && c.sent() {
		return c
	}
	return nil
}

// Delete 删掉一条。
func (s *Service) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.submittedLocked(id)
	if c == nil {
		return ErrNoCase
	}
	if s.sending[id] {
		return ErrBusy
	}
	return s.dropLocked(c)
}

// Forget 服务器删掉了，故障记录不能留给同名的新实例。已提交报告仍可撤回。
func (s *Service) Forget(inst string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	for _, c := range slices.Clone(s.cases) {
		if c.Inst != inst {
			continue
		}
		if c.Bug != nil { // 反馈说的是 MineDeck，不跟着服务器走
			c.detachInstance()
			s.keepLocked(c)
			continue
		}
		s.retireLocked(c)
	}
	s.endRunLocked(inst)
	delete(s.idle, inst)
	s.gone[inst] = s.o.Now()
}
