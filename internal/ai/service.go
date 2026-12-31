package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"minedeck/internal/secret"
)

// KeyStore Key 的存放处（Windows 上是 secret.Store：DPAPI 加密存进 secrets.json）。Key 不落盘明文，
// 不进 settings.json，接口也不下发，只告诉「是否已设置」。
type KeyStore interface {
	Get(name string) (string, error)
	Set(name, plain string) error
	State(name string) (set, unreadable bool)
}

// KeyName 是旧配置迁移后的密钥名，也是新配置密钥名的前缀。
const KeyName = "ai.key"

// ErrDisabled 没配置 AI：AI 部分不初始化，不联网，不取价格（§4.5）。
var ErrDisabled = errors.New("AI 未启用：先在「设置 → AI」里选择服务商，填好 Key 和模型")

// ErrStale 保存服务商设置时带的 rev 和现在的对不上：别的窗口刚改过，这一页还是旧的（操作层按 409 报）。
var ErrStale = errors.New("AI 设置刚在别的窗口改过，这一页显示的还是旧的。重新读取以后再改")

// Options Service 的依赖。
type Options struct {
	Dir      string                // 数据目录，一般是 <程序目录>/data/ai
	Keys     KeyStore              // Key 的存放处
	HTTP     *http.Client          // nil 用 DefaultHTTPClient（测试里换成一拨号就报错的）
	Mirrors  func(string) []string // 价格文件的候选地址（dl.PriceMirrors）；nil 只直连
	PriceURL string                // 价格文件地址，默认 PriceURL
	Now      func() time.Time
}

// ReadFilesMode 应用内 AI 助手读取 MineDeck 文件夹以外本机文件的权限档位（仅对本机助手生效）。
type ReadFilesMode string

const (
	ReadFilesAsk    ReadFilesMode = "ask"    // 每次询问（默认）
	ReadFilesAlways ReadFilesMode = "always" // 总是允许（存放密钥与密码的文件仍拦截）
	ReadFilesNever  ReadFilesMode = "never"  // 不允许
)

func (m ReadFilesMode) valid() bool {
	return m == ReadFilesAsk || m == ReadFilesAlways || m == ReadFilesNever
}

func effectiveReadFiles(m ReadFilesMode) ReadFilesMode {
	if m.valid() {
		return m
	}
	return ReadFilesAsk
}

// CustomPrice 用户自填的单价（每百万 token），优先于公开数据，也能补上查不到的模型。
type CustomPrice struct {
	Model      string   `json:"model"`
	Currency   string   `json:"currency"` // CNY / USD
	Input      float64  `json:"input"`
	Output     float64  `json:"output"`
	CacheRead  *float64 `json:"cacheRead,omitempty"`
	CacheWrite *float64 `json:"cacheWrite,omitempty"`
}

// Service AI 接入层的门面：设置、Key、客户端、测试连接、模型列表、价格、记账和额度。
type Service struct {
	dir        string
	keys       KeyStore
	http       *http.Client
	customHTTP bool
	now        func() time.Time
	prices     *PriceBook
	ledger     *Ledger

	mu      sync.Mutex
	file    settingsFile
	st      *Settings // 指向 file.Profiles 中的使用中项，见 installLocked
	usedIDs map[string]bool

	retryDelay time.Duration // 测试里调小
}

// NewService 读设置，不联网。
func NewService(o Options) *Service {
	customHTTP := o.HTTP != nil && o.HTTP.Transport != nil
	if o.HTTP == nil {
		o.HTTP = DefaultHTTPClient()
	} else if o.HTTP.Transport == nil && linuxSSRFActive() {
		hc := *o.HTTP
		def := DefaultHTTPClient()
		hc.Transport = def.Transport
		if hc.CheckRedirect == nil {
			hc.CheckRedirect = def.CheckRedirect
		}
		o.HTTP = &hc
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.PriceURL == "" {
		o.PriceURL = PriceURL
	}
	urls := []string{o.PriceURL}
	if o.Mirrors != nil {
		urls = o.Mirrors(o.PriceURL)
	}
	s := &Service{dir: o.Dir, keys: o.Keys, http: o.HTTP, customHTTP: customHTTP, now: o.Now,
		prices: newPriceBook(filepath.Join(o.Dir, "prices.json"), o.HTTP, urls, o.Now),
		ledger: newLedger(filepath.Join(o.Dir, "usage.json"), o.Now)}
	s.loadSettings()
	return s
}

func (s *Service) settingsPath() string { return filepath.Join(s.dir, "settings.json") }

func (s *Service) saveLocked() error { return s.save(s.file) }

// save 把 st 写进 settings.json（先写临时文件再改名），不动内存里的设置。调用时持有 s.mu。
func (s *Service) save(st settingsFile) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(st); err != nil {
		return err
	}
	return writeFileAtomic(s.settingsPath(), buf.Bytes())
}

func (s *Service) keyState(id string) (set, broken bool) {
	if s.keys == nil || id == "" {
		return false, false
	}
	return s.keys.State(keyName(id))
}

// missing 还差什么没配好；空串表示已启用。
func (s *Service) missing(st Settings) string {
	return missingWith(st, func() (bool, bool) { return s.keyState(st.ID) })
}

// missingWithKey 同 missing，Key 用调用方手里那个来判断：Client、Test 用 current 和设置一起取到的 Key，
// 不另去问 Key 现在的状态——换服务商的保存可能正好夹在中间，问到的是换过以后的那个，和手里的设置配不上对。
func missingWithKey(st Settings, key string) string {
	return missingWith(st, func() (bool, bool) { return key != "", false }) // 解不开的 Key 取出来就是空的，按没填算
}

func missingWith(st Settings, keyState func() (set, broken bool)) string {
	p, ok := PresetByID(st.Preset)
	switch {
	case !ok:
		return "选择服务商"
	case st.BaseURL == "":
		return "填写接口地址"
	}
	if !p.NoKey && p.ID != CustomID {
		if set, broken := keyState(); broken {
			if problem := secret.KeyFileProblem(); problem != "" {
				return problem
			}
			return "重新填写 Key（原来的 Key 解不开，" + secret.UnreadableReason() + "）"
		} else if !set {
			return "填写 Key"
		}
	}
	if st.Model == "" {
		return "选择模型"
	}
	return ""
}

func (s *Service) snapshot() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotOfLocked(*s.st)
}

// current 使用中那一家的设置和与它配对的 Key，在锁里一起取（见 selected）。要发请求的都从这里取。
func (s *Service) current() (Settings, string) {
	st, key, _ := s.selected("")
	return st, key
}

// Enabled 是否已配置好（选了服务商、填了 Key 和模型）。
func (s *Service) Enabled() bool { return s.missing(s.snapshot()) == "" }

// Disabled 用户是否显式停用了 AI（B5-13）。从未配过返回 false。
func (s *Service) Disabled() bool { return s.snapshot().Disabled }

// LANAssistant 局域网登录的设备能不能用应用内助手（设置里的开关，默认开）。
func (s *Service) LANAssistant() bool { return boolOr(s.snapshot().LANAssistant, true) }

// SetLANAssistant 打开或关闭「局域网可用 AI 助手」。
func (s *Service) SetLANAssistant(on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.file.LANAssistant = &on
	return s.saveLocked()
}

// ReadFiles 返回当前「读取本机其他文件」档位（未设置时默认 ReadFilesAsk），供阶段 6 AI 助手工具读取。
func (s *Service) ReadFiles() ReadFilesMode {
	return effectiveReadFiles(s.snapshot().ReadFiles)
}

// SetReadFiles 设置「读取本机其他文件」档位（ask / always / never）。
func (s *Service) SetReadFiles(mode ReadFilesMode) error {
	if !mode.valid() {
		return fmt.Errorf("参数 mode 只能是 ask、always、never 之一")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.file
	next.ReadFiles = mode
	if err := s.save(next); err != nil {
		return err
	}
	s.file = next
	return nil
}

// Current 当前的服务商、协议、地址和模型（会话据此判断设置是不是改过了：改了就要开新会话）。
type Current struct {
	ID             string         `json:"id,omitempty"`
	Preset         string         `json:"preset"`
	Protocol       Protocol       `json:"protocol"`
	BaseURL        string         `json:"baseUrl"`
	Model          string         `json:"model"`
	ToolCapability ToolCapability `json:"-"`
	revision       uint64
}

func (st Settings) target() Current {
	return Current{ID: st.ID, Preset: st.Preset, Protocol: st.Protocol, BaseURL: st.BaseURL, Model: st.Model,
		ToolCapability: st.ToolCapability, revision: st.toolRevision}
}

// Current 见 Current 类型；没配置时为空。
func (s *Service) Current() Current {
	st := s.snapshot()
	if s.missing(st) != "" {
		return Current{}
	}
	return st.target()
}

// Usage 某项功能今天的用量和每日额度（0 表示不限）。不联网。
func (s *Service) Usage(f Feature) (today Totals, limit int64) {
	return s.ledger.Today(f), s.snapshot().Quota[f]
}

// paid 配置好了、而且不是本机模型：只有这时才去取价格数据（只配了 Ollama 的不取）。
func (s *Service) paid(st Settings) bool {
	p, _ := PresetByID(st.Preset)
	return s.missing(st) == "" && !p.Local
}

// Start 程序启动时调用：配置了要花钱的服务商，才在后台检查价格数据（缓存超过 7 天才真的去下载）。
// 没配置 AI 时什么也不做，不联网。
func (s *Service) Start() {
	if s.paid(s.snapshot()) {
		s.prices.MaybeRefresh()
	}
}

func validEffort(e string) bool {
	switch e {
	case "", "low", "medium", "high", "xhigh", "max":
		return true
	}
	return false
}

func boolOr(p *bool, d bool) bool {
	if p == nil {
		return d
	}
	return *p
}

// config 按设置和预设生成客户端配置。
func (s *Service) config(st Settings, key string, stream bool) Config {
	p, _ := PresetByID(st.Preset)
	// 鉴权留空就是「这个协议的默认」，不要在这里补成 bearer：Claude 协议的默认是 x-api-key（中转另带 Bearer），
	// 补成 bearer 会让官方预设和 Claude 中转都只发 Bearer。
	auth, echo := p.Auth, p.Echo
	if p.ID == CustomID {
		if AuthMode(st.Auth).valid() {
			auth = AuthMode(st.Auth)
		}
		if EchoMode(st.Echo).valid() && st.Echo != "" {
			echo = EchoMode(st.Echo)
		}
	}
	if echo == "" {
		echo = EchoOff
	}
	cfg := Config{Protocol: st.Protocol, BaseURL: st.BaseURL, Key: key, Model: st.Model, Stream: stream,
		HTTP: s.http, RetryDelay: s.retryDelay, Auth: auth, Echo: echo, EchoPadAll: p.echoPadAll, ToolResultName: p.toolResultName}
	if echo == EchoAuto && st.ID != "" {
		cfg.DropReasoning = st.noEcho
		target := st.target()
		cfg.OnDropReasoning = func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if i := s.matchLocked(target); i >= 0 {
				s.file.Profiles[i].noEcho = true
			}
		}
	}
	if st.Protocol == Anthropic {
		off := officialClaude(st.BaseURL)
		cfg.Official = off
		cfg.Eager = boolOr(st.Eager, off)
		cfg.Fallback = boolOr(st.Fallback, off)
		cfg.Effort = st.Effort
		cfg.MaxTokens = 16000
		if st.MaxOutput > 0 && st.MaxOutput < cfg.MaxTokens {
			cfg.MaxTokens = st.MaxOutput
		}
	}
	return cfg
}

func (s *Service) key(id string) string {
	if s.keys == nil || id == "" {
		return ""
	}
	k, err := s.keys.Get(keyName(id))
	if err != nil {
		return ""
	}
	return k
}

// Client 按当前设置建一个客户端（第三、四阶段用）。没配置 AI 返回 ErrDisabled。
func (s *Service) Client(stream bool) (*Client, error) {
	cl, _, err := s.ClientWithCurrent(stream)
	return cl, err
}

// ClientWithCurrent 客户端和能力结论取自同一次快照。请求返回后也只更新这个配置。
func (s *Service) ClientWithCurrent(stream bool) (*Client, Current, error) {
	st, key := s.current()
	if missingWithKey(st, key) != "" {
		return nil, Current{}, ErrDisabled
	}
	p, _ := PresetByID(st.Preset)
	if err := validateOutboundTarget(p, st.BaseURL, s.customHTTP); err != nil {
		return nil, Current{}, err
	}
	cl, err := NewClient(s.config(st, key, stream))
	if err != nil {
		return nil, Current{}, err
	}
	cl.source = st.target()
	return cl, cl.source, nil
}

// Begin 用 AI 之前先调：没配置报 ErrDisabled，今天的额度用完了报 *QuotaError。
func (s *Service) Begin(f Feature) error {
	st := s.snapshot()
	if s.missing(st) != "" {
		return ErrDisabled
	}
	return s.ledger.Check(f, st.Quota[f])
}

// Record 记一次请求的用量（不管成没成功，花了的都要记），返回估算的费用（查不到价格时为 nil，界面上只显示 token）。
func (s *Service) Record(f Feature, r *Result) *Cost {
	if r == nil || !f.valid() {
		return nil
	}
	st := s.snapshot()
	// 收到回复前可能已经切换或删除配置。用发起请求的服务商与模型计费，额度仍全局共用。
	pricing := st
	if r.source.Preset != "" {
		pricing.Preset, pricing.Model = r.source.Preset, r.source.Model
	}
	c := s.estimate(pricing, r)
	s.ledger.Add(f, r.Usage, c)
	if s.paid(st) {
		s.prices.MaybeRefresh() // 程序开着超过 7 天时在这里刷新
	}
	return c
}

// estimate 估算一次请求的费用。Claude 发生服务端回退时，每次尝试按各自模型的价格算。
func (s *Service) estimate(st Settings, r *Result) *Cost {
	p, ok := PresetByID(st.Preset)
	if !ok {
		return nil
	}
	if p.Local {
		return &Cost{Currency: "USD", Source: "local"} // 本机模型不花钱
	}
	if len(r.Attempts) > 0 {
		var total *Cost
		for _, a := range r.Attempts {
			c := s.costFor(st, p, []string{a.Model}, a.Usage)
			if c == nil || (total != nil && total.Currency != c.Currency) {
				return nil
			}
			if total == nil {
				total = c
			} else {
				total.Amount += c.Amount
				if c.Source != total.Source {
					total.Source = "mixed"
				}
			}
		}
		return total
	}
	return s.costFor(st, p, []string{st.Model, r.Model}, r.Usage)
}

// costFor 依次用候选的模型名找单价：自填的优先，然后是公开数据。
func (s *Service) costFor(st Settings, p Preset, models []string, u Usage) *Cost {
	for _, m := range models {
		if m == "" {
			continue
		}
		for _, cp := range st.Prices {
			if cp.Model == m {
				return &Cost{Amount: cp.price().Cost(u), Currency: cp.Currency, Source: "custom"}
			}
		}
	}
	for _, m := range models {
		if m == "" {
			continue
		}
		if pr, ok := s.prices.Lookup(p.litellm, m); ok {
			return &Cost{Amount: pr.Cost(u), Currency: "USD", Source: "litellm"}
		}
	}
	return nil
}

func (cp CustomPrice) price() Price {
	per := func(v float64) float64 { return v / 1e6 }
	p := Price{Input: per(cp.Input), Output: per(cp.Output)}
	if cp.CacheRead != nil {
		v := per(*cp.CacheRead)
		p.CacheRead = &v
	}
	if cp.CacheWrite != nil {
		v := per(*cp.CacheWrite)
		p.CacheWrite = &v
	}
	return p
}

func checkCustomPrice(cp CustomPrice) error {
	if m := strings.TrimSpace(cp.Model); m == "" || m != cp.Model || len([]rune(m)) > 200 || hasControl(m) {
		return errors.New("模型名不对（不能为空，前后不能有空格，最长 200 个字）")
	}
	if cp.Currency != "CNY" && cp.Currency != "USD" {
		return errors.New("币种只能是 CNY（元）或 USD（美元）")
	}
	ok := func(v float64) bool { return v >= 0 && v <= 100000 }
	if !ok(cp.Input) || !ok(cp.Output) || (cp.CacheRead != nil && !ok(*cp.CacheRead)) || (cp.CacheWrite != nil && !ok(*cp.CacheWrite)) {
		return errors.New("单价要在 0 到 100000 之间（每百万 token）")
	}
	return nil
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// ---------- 设置接口 ----------

// SetQuota 设每日额度（token）。只改传了的功能；0 表示不限。
func (s *Service) SetQuota(q map[Feature]int64) error {
	for f, v := range q {
		ok := false
		for _, x := range QuotaFeatures {
			ok = ok || x == f
		}
		if !ok {
			return fmt.Errorf("不能给 %q 设额度", f)
		}
		if v < 0 || v > 1e12 {
			return errors.New("额度要在 0 到 1 万亿 token 之间（0 表示不限）")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file.Quota == nil {
		s.file.Quota = map[Feature]int64{}
	}
	for f, v := range q {
		if v == 0 {
			delete(s.file.Quota, f)
		} else {
			s.file.Quota[f] = v
		}
	}
	return s.saveLocked()
}

// maxCustomPrices 自填单价最多几条。
const maxCustomPrices = 100

// PricesPatch 改自填单价。两个窗口同时开着「设置 → AI」时，以前每次保存都把整张表发过来、整个换掉，
// 没刷新的那一边一保存，另一边刚加的就没了、刚删的又回来（2026-11-17）。现在界面按条发：
// 加或改一条发 Add，删一条发 Remove；Prices 是老写法，给了就整张替换。
type PricesPatch struct {
	Prices *[]CustomPrice `json:"prices"`       // 给了就整张替换
	Add    []CustomPrice  `json:"addPrices"`    // 按模型名添加，已经有这个模型的就换掉它
	Remove []string       `json:"removePrices"` // 按模型名（完全一致）删，找不到的不算错
}

// checkPrices 逐条检查；同一张表里同一个模型出现两次算错。
func checkPrices(ps []CustomPrice) error {
	seen := map[string]bool{}
	for _, cp := range ps {
		if err := checkCustomPrice(cp); err != nil {
			return fmt.Errorf("%s：%w", cp.Model, err)
		}
		if seen[cp.Model] {
			return fmt.Errorf("模型 %s 填了两次", cp.Model)
		}
		seen[cp.Model] = true
	}
	return nil
}

// PatchPrices 改自填单价（见 PricesPatch）。顺序：整张替换 → 按条删 → 按条加；合并、数条数、存盘在 s.mu 里一次做完，
// 后到的那次合在先到的那次存好的结果上。出错（含写盘失败）不改。
func (s *Service) PatchPrices(p PricesPatch) error {
	if p.Prices == nil && len(p.Add) == 0 && len(p.Remove) == 0 {
		return nil // 什么都没给：不改，也不重写设置文件
	}
	if p.Prices != nil {
		if len(*p.Prices) > maxCustomPrices {
			return errors.New("自填单价最多 100 条")
		}
		if err := checkPrices(*p.Prices); err != nil {
			return err
		}
	}
	if err := checkPrices(p.Add); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := slices.Clone(s.file.Prices)
	if p.Prices != nil {
		next = slices.Clone(*p.Prices)
	}
	next = slices.DeleteFunc(next, func(cp CustomPrice) bool { return slices.Contains(p.Remove, cp.Model) })
	for _, cp := range p.Add {
		if k := slices.IndexFunc(next, func(x CustomPrice) bool { return x.Model == cp.Model }); k >= 0 {
			next[k] = cp // 已经有这个模型：原地换掉，表里的位置不动
		} else {
			next = append(next, cp)
		}
	}
	if len(next) > maxCustomPrices {
		return errors.New("自填单价最多 100 条")
	}
	st := s.file
	st.Prices = next
	if err := s.save(st); err != nil {
		return err
	}
	s.file = st
	return nil
}

// SetPrices 整体替换自填的单价（等于只给了 Prices 的 PatchPrices）。
func (s *Service) SetPrices(ps []CustomPrice) error {
	return s.PatchPrices(PricesPatch{Prices: &ps})
}

// RefreshPrices 手动刷新公开价格。没配置 AI，或者只配了本机模型时不取。
func (s *Service) RefreshPrices(ctx context.Context) error {
	st := s.snapshot()
	if s.missing(st) != "" {
		return ErrDisabled
	}
	if !s.paid(st) {
		return errors.New("本机模型不花钱，不需要价格数据")
	}
	return s.prices.Refresh(ctx)
}

// ---------- 给界面看的状态 ----------

// ProviderView 服务商设置（不含 Key）。
type ProviderView struct {
	Preset         string         `json:"preset"`
	Protocol       Protocol       `json:"protocol"`
	BaseURL        string         `json:"baseUrl"`
	Model          string         `json:"model"`
	MaxOutput      int            `json:"maxOutput,omitempty"`
	Effort         string         `json:"effort"`
	Eager          bool           `json:"eager"`    // Claude：工具参数边生成边推（中转默认不开，测试连接后确定）
	Fallback       bool           `json:"fallback"` // Claude：服务端回退
	Auth           string         `json:"auth,omitempty"`
	Echo           string         `json:"echo,omitempty"`
	Rev            string         `json:"rev"` // 服务商设置的指纹（见 providerRev），保存时带回来，别的窗口改过就拒绝
	ToolCapability ToolCapability `json:"toolCapability,omitempty"`
}

// ModelPrice 当前模型的单价（每百万 token），给设置页显示。
type ModelPrice struct {
	Found      bool     `json:"found"`
	Local      bool     `json:"local,omitempty"` // 本机模型不计费
	Source     string   `json:"source,omitempty"`
	Currency   string   `json:"currency,omitempty"`
	Input      float64  `json:"input,omitempty"`
	Output     float64  `json:"output,omitempty"`
	CacheRead  *float64 `json:"cacheRead,omitempty"`
	CacheWrite *float64 `json:"cacheWrite,omitempty"`
	Tiered     bool     `json:"tiered,omitempty"` // 按输入长度分档（显示的是最低一档）
	Note       string   `json:"note,omitempty"`
}

// View GET /api/ai/settings 的内容。
type View struct {
	Active       string             `json:"active"`
	Profiles     []ProfileView      `json:"profiles"`
	Presets      []Preset           `json:"presets"`
	Provider     ProviderView       `json:"provider"`
	KeySet       bool               `json:"keySet"`
	KeyBroken    bool               `json:"keyBroken"`
	Enabled      bool               `json:"enabled"`
	Disabled     bool               `json:"disabled"`
	Missing      string             `json:"missing,omitempty"`
	Quota        map[Feature]int64  `json:"quota"`
	Today        map[Feature]Totals `json:"today"`
	Month        map[Feature]Totals `json:"month"`
	PriceNeeded  bool               `json:"priceNeeded"` // 配置了要花钱的服务商（才会去取价格数据）
	Prices       PriceStatus        `json:"prices"`
	ModelPrice   *ModelPrice        `json:"modelPrice,omitempty"`
	CustomPrices []CustomPrice      `json:"customPrices"`
	LANAssistant bool               `json:"lanAssistant"` // 局域网登录的设备能不能用应用内助手
	ReadFiles    ReadFilesMode      `json:"readFiles"`    // 本机 AI 助手读取本机其他文件的权限档位（ask / always / never）
	Local        bool               `json:"local"`        // 请求来自本机（只有本机能改 AI 设置），由调用方填
	CanManage    bool               `json:"canManage"`    // 当前会话能否修改 AI 设置（本机或 Linux 远程管理员）
}

// DomesticNote 国内四家的费用提示（§4.4）。
const DomesticNote = "按国际站美元价估算，国内站按人民币计费，会有出入"

// View 当前的设置和状态，不含 Key、不联网。
func (s *Service) View() View {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.viewLocked()
}

// ProfileView 只公开配置和密钥状态，保留未知的能力和空的缺失提示。
type ProfileView struct {
	ID             string         `json:"id"`
	Preset         string         `json:"preset"`
	Protocol       Protocol       `json:"protocol"`
	BaseURL        string         `json:"baseUrl"`
	Model          string         `json:"model"`
	Effort         string         `json:"effort"`
	Auth           string         `json:"auth"`
	Echo           string         `json:"echo"`
	KeySet         bool           `json:"keySet"`
	KeyBroken      bool           `json:"keyBroken"`
	ToolCapability ToolCapability `json:"toolCapability"`
	Missing        string         `json:"missing"`
	Rev            string         `json:"rev"`
}

func (s *Service) viewLocked() View {
	st := s.snapshotOfLocked(*s.st)
	v := View{Presets: Presets(), Active: st.ID, Profiles: []ProfileView{}, Quota: st.Quota, Prices: s.prices.Status(),
		CustomPrices: st.Prices, Today: map[Feature]Totals{}, Month: map[Feature]Totals{},
		LANAssistant: boolOr(st.LANAssistant, true), ReadFiles: effectiveReadFiles(st.ReadFiles)}
	if v.CustomPrices == nil {
		v.CustomPrices = []CustomPrice{}
	}
	if v.Quota == nil {
		v.Quota = map[Feature]int64{}
	}
	v.Missing = "选择服务商"
	for _, p := range s.file.Profiles {
		set, broken := s.keyState(p.ID)
		missing := missingWith(p, func() (bool, bool) { return set, broken })
		cfg := s.config(p, "", true)
		v.Profiles = append(v.Profiles, ProfileView{
			ID: p.ID, Preset: p.Preset, Protocol: p.Protocol, BaseURL: p.BaseURL, Model: p.Model,
			Effort: p.Effort, Auth: string(cfg.Auth), Echo: string(cfg.Echo), KeySet: set, KeyBroken: broken,
			ToolCapability: p.ToolCapability, Missing: missing, Rev: providerRev(p),
		})
		if p.ID == st.ID {
			v.KeySet, v.KeyBroken, v.Missing = set, broken, missing
		}
	}
	v.Enabled = v.Missing == ""
	v.Disabled = st.Disabled
	preset, _ := PresetByID(st.Preset)
	v.PriceNeeded = v.Enabled && !preset.Local
	cfg := s.config(st, "", true)
	v.Provider = ProviderView{Preset: st.Preset, Protocol: st.Protocol, BaseURL: st.BaseURL, Model: st.Model, MaxOutput: st.MaxOutput,
		Effort: st.Effort, Eager: cfg.Eager, Fallback: cfg.Fallback, Auth: string(cfg.Auth), Echo: string(cfg.Echo), Rev: providerRev(st),
		ToolCapability: st.ToolCapability}
	for _, f := range []Feature{FeatAssistant, FeatGameChat, FeatCompanion} {
		v.Today[f] = s.ledger.Today(f)
		v.Month[f] = s.ledger.Month(f)
	}
	if p, ok := PresetByID(st.Preset); ok && st.Model != "" {
		v.ModelPrice = s.modelPrice(st, p)
	}
	return v
}

func (s *Service) modelPrice(st Settings, p Preset) *ModelPrice {
	if p.Local {
		return &ModelPrice{Found: true, Local: true}
	}
	for _, cp := range st.Prices {
		if cp.Model == st.Model {
			return &ModelPrice{Found: true, Source: "custom", Currency: cp.Currency, Input: cp.Input, Output: cp.Output, CacheRead: cp.CacheRead, CacheWrite: cp.CacheWrite}
		}
	}
	pr, ok := s.prices.Lookup(p.litellm, st.Model)
	if !ok {
		return &ModelPrice{}
	}
	m := func(v float64) float64 { return v * 1e6 }
	mp := &ModelPrice{Found: true, Source: "litellm", Currency: "USD", Input: m(pr.Input), Output: m(pr.Output), Tiered: len(pr.Tiers) > 0}
	if pr.CacheRead != nil {
		v := m(*pr.CacheRead)
		mp.CacheRead = &v
	}
	if pr.CacheWrite != nil {
		v := m(*pr.CacheWrite)
		mp.CacheWrite = &v
	}
	if p.Domestic {
		mp.Note = DomesticNote
	}
	return mp
}

// SupportsVision 当前模型是否支持图片输入：只在公开价格数据里查得到且明确标了 supports_vision=false 时返回 false；
// 自定义服务商、本机模型、刚出的新模型或还没取到价格数据时默认当作支持（真不支持由服务商报错兜底）。
func (s *Service) SupportsVision() bool {
	st := s.snapshot()
	if st.Preset == "" || st.Model == "" || s.prices == nil {
		return true
	}
	p, ok := PresetByID(st.Preset)
	if !ok {
		return true
	}
	if pr, found := s.prices.Lookup(p.litellm, st.Model); found && pr.Vision != nil && !*pr.Vision {
		return false
	}
	return true
}

// ---------- 模型列表、测试连接 ----------

// ModelsRequest 取模型列表：可以用设置页里还没保存的服务商和地址。Key 不传时，只有服务商没换、地址还是同一个网站
// 才用已存的 Key（不把已存的 Key 发到别的网站去）。
type ModelsRequest struct {
	ID       string   `json:"id,omitempty"`
	Preset   string   `json:"preset"`
	Protocol Protocol `json:"protocol"`
	BaseURL  string   `json:"baseUrl"`
	Key      string   `json:"key"`
	// Auth 没传（nil）才沿用已存的；传了空串就是「按协议的默认」（界面上选了「默认」还没保存，不能退回旧值）
	Auth *string `json:"auth,omitempty"`
	Echo string  `json:"echo,omitempty"`
}

// ModelList 模型列表。Source=live 是服务商返回的；preset 是预设里的建议（对方没有 /models，或列表接口 404）。
type ModelList struct {
	Models  []Model `json:"models"`
	Source  string  `json:"source"`
	Warning string  `json:"warning,omitempty"`
}

// Models 取模型列表。这是用户在设置页点了按钮才发的请求。
// 文档写明没有 /models 的地址不发请求，直接给预设里的建议。404/405/501 同样退回建议，仍允许手填。
// 401/403 不兜底：那是 Key 或权限的问题，要让用户看到。
func (s *Service) Models(ctx context.Context, req ModelsRequest) (ModelList, error) {
	saved, savedKey, err := s.selected(req.ID)
	if err != nil {
		return ModelList{}, err
	}
	if req.ID != "" {
		if req.Preset == "" {
			req.Preset = saved.Preset
		}
		if req.Preset == saved.Preset {
			if req.BaseURL == "" {
				req.BaseURL = saved.BaseURL
			}
			if req.Protocol == "" {
				req.Protocol = saved.Protocol
			}
		}
	}
	p, ok := PresetByID(req.Preset)
	if !ok {
		return ModelList{}, errors.New("先选择服务商")
	}
	proto := p.Protocol
	if p.ID == CustomID && req.Protocol.valid() {
		proto = req.Protocol
	} else if ep, ok := p.matchURL(strings.TrimSpace(req.BaseURL)); ok && req.BaseURL != "" {
		proto = ep.Protocol
	} else if ep, ok := p.matchURL(p.BaseURL); ok && strings.TrimSpace(req.BaseURL) == "" {
		proto = ep.Protocol
	}
	base := strings.TrimSpace(req.BaseURL)
	if base == "" {
		base = p.BaseURL
	}
	if _, err := ParseBaseURL(base); err != nil {
		return ModelList{}, err
	}
	if err := validateOutboundTarget(p, base, s.customHTTP); err != nil {
		return ModelList{}, err
	}
	if ep, ok := p.matchURL(base); ok && ep.NoModels {
		return ModelList{Models: s.modelDetails(p, suggestedModels(p)), Source: "preset",
			Warning: "这个地址的官方文档没有模型列表，下面是预设里的建议，也可以直接填写模型名。"}, nil
	}
	// 只有同一家、同一个网站才沿用已存的 Key、鉴权和回传：正在连接的是另一家自定义接口时，
	// 拿使用中那一家的鉴权方式去问，Key 填对了也会被拒
	key, auth, echo := strings.TrimSpace(req.Key), "", req.Echo
	if saved.Preset == p.ID && SameSite(saved.BaseURL, base) {
		if key == "" {
			key = savedKey
		}
		if echo == "" {
			echo = saved.Echo
		}
		auth = saved.Auth
	}
	if key == "" && !p.NoKey && p.ID != CustomID {
		return ModelList{}, errors.New("先填写 Key")
	}
	if req.Auth != nil {
		auth = *req.Auth
	}
	st := Settings{Preset: p.ID, Protocol: proto, BaseURL: base, Auth: auth, Echo: echo}
	cl, err := NewClient(s.config(st, key, false))
	if err != nil {
		return ModelList{}, err
	}
	ms, err := cl.ListModels(ctx)
	if err != nil {
		var ae *APIError
		if errors.As(err, &ae) && (ae.Status == 404 || ae.Status == 405 || ae.Status == 501) {
			if sug := suggestedModels(p); len(sug) > 0 {
				return ModelList{Models: s.modelDetails(p, sug), Source: "preset",
					Warning: "这个地址没有模型列表，下面是预设里的建议，也可以直接填写模型名。"}, nil
			}
			// 有的中转只有对话接口。不算出错：给空的，界面改为手填，Key 对不对由后面的测试连接来验
			return ModelList{Models: []Model{}, Source: "preset", Warning: "这个地址没有模型列表。"}, nil
		}
		return ModelList{}, err
	}
	if len(ms) == 0 {
		if sug := suggestedModels(p); len(sug) > 0 {
			return ModelList{Models: s.modelDetails(p, sug), Source: "preset",
				Warning: "服务商没有返回模型，下面是预设里的建议，也可以直接填写模型名。"}, nil
		}
	}
	return ModelList{Models: s.modelDetails(p, ms), Source: "live"}, nil
}

func (s *Service) modelDetails(p Preset, ms []Model) []Model {
	if ms == nil {
		return []Model{}
	}
	if p.Local { // 本机模型不计费；公开数据里同名的是云端的，能力也不一定一样
		return ms
	}
	for i := range ms {
		if pr, ok := s.prices.Lookup(p.litellm, ms[i].ID); ok {
			ms[i].Tools, ms[i].Vision = pr.Tools, pr.Vision
			ms[i].Price = &ListPrice{Input: pr.Input * 1e6, Output: pr.Output * 1e6, Currency: "USD"}
		}
	}
	return ms
}

// TestResult 测试连接的结果。
type TestResult struct {
	OK             bool           `json:"ok"`
	LatencyMs      int64          `json:"latencyMs"` // 发出请求到收到第一个事件
	TotalMs        int64          `json:"totalMs"`
	Model          string         `json:"model,omitempty"`
	Tools          string         `json:"tools"` // yes：能调用工具；no：服务商说不支持；unknown：模型没调用
	ToolCapability ToolCapability `json:"toolCapability,omitempty"`
	Reply          string         `json:"reply,omitempty"`
	Usage          Usage          `json:"usage"`
	Cost           *Cost          `json:"cost,omitempty"`
	Eager          *bool          `json:"eager,omitempty"`    // Claude：eager_input_streaming 能不能用
	Fallback       *bool          `json:"fallback,omitempty"` // Claude：服务端回退能不能用
	Error          string         `json:"error,omitempty"`
	Hint           string         `json:"hint,omitempty"` // 失败原因里给人看的那一句（见 APIError.Hint），界面的正文接它；完整原文是 Error
	Stop           string         `json:"stop,omitempty"`
	Warn           string         `json:"warn,omitempty"`   // Key 前缀和地址对不上（不拦截，测试照样发）
	Rounds         int            `json:"rounds,omitempty"` // 实际请求了几轮（调用了工具就会有第二轮）
}

var pingTool = Tool{Name: "minedeck_ping", Description: "连接测试用的工具。收到连接测试的请求时调用它。",
	Schema: json.RawMessage(`{"type":"object","properties":{"ok":{"type":"boolean","description":"固定填 true"}},"required":["ok"]}`)}

// Test 测试连接：发一个最小的流式请求（带一个测试用的工具），看延迟、能不能调用工具。
// Claude 的中转：先打开 eager_input_streaming 和服务端回退试，不认的自动关掉，结果存进设置（§4.3）。
// 测试花的 token 不计入每日额度。
func (s *Service) Test(ctx context.Context) (*TestResult, error) {
	return s.TestProfile(ctx, "")
}

// TestProfile 测试指定配置，空 id 表示使用中项。
func (s *Service) TestProfile(ctx context.Context, id string) (*TestResult, error) {
	st, key, err := s.selected(id)
	if err != nil {
		return nil, err
	}
	if missingWithKey(st, key) != "" {
		return nil, ErrDisabled
	}
	p, _ := PresetByID(st.Preset)
	if err := validateOutboundTarget(p, st.BaseURL, s.customHTTP); err != nil {
		return nil, err
	}
	limit := 90 * time.Second
	if p.Local {
		limit = 2 * time.Minute // 本机模型可能要先加载进内存，再跑两轮
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cfg := s.config(st, key, true)
	if cfg.Protocol == Anthropic {
		cfg.Eager, cfg.Fallback = true, true
		cfg.MaxTokens = min(cfg.MaxTokens, 4096)
	}
	warn := KeyWarning(p, st.BaseURL, key)
	res, err := s.probe(ctx, cfg, []Tool{pingTool})
	tools := "yes"
	var ae *APIError
	var r2 *secondRoundError
	if err != nil && !errors.As(err, &r2) && ToolsUnsupported(err) {
		// 第一轮就说不支持工具（服务商或本机模型）：去掉工具再试一次，看基本的对话通不通。
		// 第二轮（工具结果交回之后）失败不走这里：那时已经证明能调用工具，要把第二轮的问题照实报出来。
		res, err = s.probe(ctx, cfg, nil)
		tools = "no"
	}
	if err != nil {
		tr := &TestResult{Error: err.Error(), Hint: hintOf(err), Tools: "unknown", Warn: warn}
		if errors.As(err, &r2) {
			tr.Tools, tr.Rounds = "yes", 2
			tr.ToolCapability = ToolsSingle
			if p.ID == CustomID && cfg.Echo != EchoOn && r2.rejected() {
				tr.Hint += "。可以把「思考回传」改成「总是回传」"
			}
		} else if tools == "no" {
			tr.Tools, tr.ToolCapability = "no", ToolsNone
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)) {
			// 这次测试的时限到了：原文只有「context deadline exceeded」（读到一半断的是「context canceled」），界面正文要一句中文结论
			tr.Hint = "等待响应超时"
			if r2 != nil {
				tr.Hint = r2.Hint() + "：" + tr.Hint
			}
		}
		if errors.As(err, &ae) && ae.Status == 401 && warn != "" {
			// Key 前缀和地址对不上：这比「Key 不对」更说到点子上。界面正文只接 60 字以内的一句，
			// 长的那段说明（warn）另外显示在这一行下面
			tr.Hint = "Key 和地址对不上：按量付费和套餐的 Key 不能混用"
		}
		if ctx.Err() == nil && tr.ToolCapability.known() {
			if err := s.saveCapability(st.target(), tr.ToolCapability, false, nil, nil); err != nil {
				return nil, err
			}
		}
		return tr, nil
	}
	out := res.out
	out.OK, out.Tools, out.Warn = true, tools, warn
	switch {
	case tools == "no":
		out.ToolCapability = ToolsNone
	case res.called:
		out.ToolCapability = ToolsMulti
	default:
		out.Tools = "unknown"
	}
	var saveEager, saveFallback *bool
	if cfg.Protocol == Anthropic {
		eager, fb := res.client.Features()
		out.Eager, out.Fallback = &eager, &fb
		// 中转：试出来能用的才打开，存进设置。官方地址不存：每个会话的第一次请求被拒时客户端自己会关掉
		if !cfg.Official {
			saveEager, saveFallback = &eager, &fb
		}
	}
	if err := s.saveCapability(st.target(), out.ToolCapability, true, saveEager, saveFallback); err != nil {
		return nil, err
	}
	out.Cost = s.estimate(st, res.result)
	return &out, nil
}

type probeResult struct {
	out    TestResult
	result *Result
	called bool
	client *Client
}

// secondRoundError 测试连接的第二轮（工具结果交回之后）失败了。第一轮已经证明能调用工具，
// Test 不能再把它当成「不支持工具」去掉工具重试，那样会把真正的问题（多半是思考内容没带回）说成连接正常。
type secondRoundError struct{ err error }

func (e *secondRoundError) Error() string {
	return "工具结果交回后的第二轮失败：" + e.err.Error()
}
func (e *secondRoundError) Unwrap() error { return e.err }

// rejected 第二轮是被服务商拒绝的（400），不是网络或额度之类的问题。
func (e *secondRoundError) rejected() bool {
	var ae *APIError
	return errors.As(e.err, &ae) && ae.Status == 400
}

// Hint 见 APIError.Hint。
func (e *secondRoundError) Hint() string {
	var ae *APIError
	if errors.As(e.err, &ae) && ae.Status == 400 {
		if reasoningField.MatchString(ae.lowerText()) {
			return "工具结果交回之后被拒：要把思考内容原样传回，或者服务商不认思考字段"
		}
		return "工具结果交回之后被拒：多半是思考内容没有原样传回"
	}
	if h := hintOf(e.err); h != "" {
		return "工具结果交回之后失败：" + h
	}
	return "工具结果交回之后失败"
}

func (s *Service) probe(ctx context.Context, cfg Config, tools []Tool) (*probeResult, error) {
	cl, err := NewClient(cfg)
	if err != nil {
		return nil, err
	}
	conv, err := cl.NewConversation("这是 MineDeck 的连接测试，请按用户的要求做。", tools)
	if err != nil {
		return nil, err
	}
	q := "这是连接测试。请回复「连接正常」四个字。"
	if len(tools) > 0 {
		q = "这是连接测试。请调用 minedeck_ping 工具，参数 ok 设为 true，不用回复其他内容。"
	}
	_ = conv.AddUser(q)
	start := time.Now()
	var first time.Duration
	res, err := cl.Chat(ctx, conv, func(e Event) {
		if first == 0 && e.Type != EvRetry {
			first = time.Since(start)
		}
	})
	if err != nil {
		return nil, err
	}
	total := time.Since(start)
	if first == 0 {
		first = total
	}
	pr := &probeResult{result: res, client: cl, out: TestResult{LatencyMs: first.Milliseconds(), TotalMs: total.Milliseconds(),
		Model: res.Model, Reply: truncate(strings.TrimSpace(res.Text), 200), Usage: res.Usage, Stop: string(res.Stop), Rounds: 1}}
	for _, tc := range res.ToolCalls {
		pr.called = pr.called || tc.Name == pingTool.Name
	}
	if pr.called {
		// 交回一个无害结果再发一轮：有的服务商第一轮能过，第二轮才因为没带回思考内容而 400。
		if err := conv.AddResult(res); err != nil {
			return nil, fmt.Errorf("测试的工具调用无法记入对话：%w", err)
		}
		rs := make([]ToolResult, len(res.ToolCalls))
		for i, tc := range res.ToolCalls {
			body := "（测试连接，没有执行）"
			if tc.Name == pingTool.Name {
				body = `{"ok":true}`
			}
			rs[i] = ToolResult{ID: tc.ID, Content: body}
		}
		if err := conv.AddToolResults(rs); err != nil {
			return nil, err
		}
		res2, err := cl.Chat(ctx, conv, func(Event) {})
		if err != nil {
			return nil, &secondRoundError{err: err}
		}
		pr.out.Rounds = 2
		u := res.Usage
		u.Add(res2.Usage)
		pr.out.Usage = u
		cost := *res
		cost.Usage = u
		if res2.Model != "" {
			cost.Model = res2.Model
		}
		pr.result = &cost
		if t := strings.TrimSpace(res2.Text); t != "" {
			pr.out.Reply = truncate(t, 200)
		}
		pr.out.TotalMs = time.Since(start).Milliseconds()
	}
	if pr.out.Model == "" {
		pr.out.Model = cfg.Model
	}
	return pr, nil
}
