package ai

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"minedeck/internal/secret"
)

const maxProfiles = 32

var (
	ErrProfileNotFound = errors.New("找不到这家 AI 服务商")
	ErrProfileExists   = errors.New("这家 AI 服务商已经添加过了")
	profileID          = regexp.MustCompile("^[a-z0-9]{1,16}$")
)

type globalSettings struct {
	Quota  map[Feature]int64 `json:"quota,omitempty"` // 每日 token 上限，0 或没有 = 不限
	Prices []CustomPrice     `json:"prices,omitempty"`

	// LANAssistant 局域网登录的设备能不能用应用内助手（§10.3）；没有 = 默认开
	LANAssistant *bool `json:"lanAssistant,omitempty"`

	// ReadFiles 应用内 AI 助手读取 MineDeck 文件夹以外本机文件的权限档位（v3.3.0 B6-05）；空 = 默认 ask（每次询问）
	ReadFiles ReadFilesMode `json:"readFiles,omitempty"`

	// Disabled 用户显式点击过「停用 AI」（v3.3.0 B5-13），用于区分「从未配过」和「已停用」：
	// 已停用时底栏胶囊隐藏 AI 助手，重新保存服务商配置后清回 false。
	Disabled bool `json:"disabled,omitempty"`
}

// Settings 是一家服务商的配置。取请求快照时才附上全局设置，避免在每一项里重复持久化。
type Settings struct {
	globalSettings `json:"-"`
	ID             string   `json:"id"`
	Preset         string   `json:"preset,omitempty"` // 空 = 没配置
	Protocol       Protocol `json:"protocol,omitempty"`
	BaseURL        string   `json:"baseUrl,omitempty"`
	Model          string   `json:"model,omitempty"`
	MaxOutput      int      `json:"maxOutput,omitempty"` // 模型列表给的输出上限（Claude 的 max_tokens 不超过它）
	Effort         string   `json:"effort,omitempty"`    // Claude 的思考深度；空 = 模型默认（claude-opus-5-5 是 medium）
	// Claude 走中转时这两项默认不开，测试连接时试过、能用才打开；官方地址默认开
	Eager    *bool `json:"eager,omitempty"`
	Fallback *bool `json:"fallback,omitempty"`

	ToolCapability ToolCapability `json:"toolCapability,omitempty"`
	ToolScope      string         `json:"toolScope,omitempty"` // 仅服务商、地址、协议和模型的指纹
	toolRevision   uint64         // 防止切换配置又切回后，旧请求迟到的结论生效
	noEcho         bool           // 只在内存中记住本配置对 reasoning_content 的拒绝
	// 只对自定义服务商有意义：鉴权头、思考内容回传。空 = 默认（鉴权按协议的默认，回传是自动）
	Auth string `json:"auth,omitempty"`
	Echo string `json:"echo,omitempty"`
}

type settingsFile struct {
	globalSettings
	Active   string     `json:"active"`
	Profiles []Settings `json:"profiles"`
}

func (f settingsFile) index(id string) int {
	return slices.IndexFunc(f.Profiles, func(p Settings) bool { return p.ID == id })
}

// 只在启动和提交完成时更换整份设置。st 指向列表里的使用中项，未启用时指向空配置。
func (s *Service) installLocked(f settingsFile) {
	s.file = f
	s.st = &Settings{}
	if i := f.index(f.Active); i >= 0 {
		s.st = &f.Profiles[i]
	}
}

func (s *Service) loadSettings() {
	b, _ := os.ReadFile(s.settingsPath())
	f := decodeSettings(b)
	s.usedIDs = make(map[string]bool)
	for _, p := range f.Profiles {
		s.usedIDs[p.ID] = true
	}
	s.installLocked(f)
}

// 单独解析每一项，坏掉的 id（包括类型不对）不应使全局额度和其他服务商失效。
// profiles 即使是空列表或 null 也不能退回旧字段，否则会把残留的 ai.key 重新启用。
func decodeSettings(b []byte) settingsFile {
	f := settingsFile{Profiles: []Settings{}}
	var raw struct {
		globalSettings
		Active   string          `json:"active"`
		Profiles json.RawMessage `json:"profiles"`
	}
	if json.Unmarshal(b, &raw) != nil {
		return f
	}
	f.globalSettings = sanitizeGlobals(raw.globalSettings)
	if raw.Profiles == nil {
		var old Settings
		if !f.Disabled && json.Unmarshal(b, &old) == nil {
			old.ID = "main"
			if old = sanitize(old); old.Preset != "" {
				f.Profiles = append(f.Profiles, old)
				f.Active = old.ID
			}
		}
		return f
	}
	var rows []json.RawMessage
	if json.Unmarshal(raw.Profiles, &rows) != nil {
		return f
	}
	for _, row := range rows {
		var st Settings
		if json.Unmarshal(row, &st) != nil || !profileID.MatchString(st.ID) || f.index(st.ID) >= 0 {
			continue
		}
		if st = sanitize(st); st.Preset == "" {
			continue
		}
		f.Profiles = append(f.Profiles, st)
		if len(f.Profiles) == maxProfiles {
			break
		}
	}
	if !f.Disabled && f.index(raw.Active) >= 0 {
		f.Active = raw.Active
	}
	return f
}

func (s *Service) newIDLocked() string {
	for {
		var b [10]byte
		rand.Read(b[:])
		id := strings.ToLower(base32.StdEncoding.EncodeToString(b[:]))
		if !s.usedIDs[id] {
			s.usedIDs[id] = true
			return id
		}
	}
}

func keyName(id string) string {
	if id == "main" {
		return KeyName
	}
	return KeyName + "." + id
}

// StoredKeys 仅供发送前脱敏。个别密钥无法解密时，其他密钥仍须遮蔽。
func (s *Service) StoredKeys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys := []string{}
	for _, p := range s.file.Profiles {
		if k := s.key(p.ID); k != "" {
			keys = append(keys, k)
		}
	}
	// 两把密钥可能拥有相同的前缀，先替换短串会暴露长串的尾部。
	slices.SortFunc(keys, func(a, b string) int { return len(b) - len(a) })
	return keys
}

func (s *Service) snapshotOfLocked(p Settings) Settings {
	p.globalSettings = s.file.globalSettings
	p.Quota = maps.Clone(p.Quota)
	p.Prices = slices.Clone(p.Prices)
	return p
}

// 地址与 Key 始终在同一把锁下读取。显式指定的配置不存在时绝不回退到使用中项。
func (s *Service) selected(id string) (Settings, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.st
	if id != "" {
		i := s.file.index(id)
		if i < 0 {
			return Settings{}, "", ErrProfileNotFound
		}
		p = &s.file.Profiles[i]
	}
	return s.snapshotOfLocked(*p), s.key(p.ID), nil
}

// protocolAllowed 非自定义预设：协议要么是默认的，要么是当前地址那一条变体声明的（MiMo 的 /anthropic）。
func protocolAllowed(p Preset, st Settings) bool {
	if st.Protocol == p.Protocol {
		return true
	}
	ep, ok := p.matchURL(st.BaseURL)
	return ok && ep.Protocol == st.Protocol
}

// sanitize 读回来的设置不合规的部分当作没配置（文件可能被手改过）。
func sanitize(st Settings) Settings {
	p, ok := PresetByID(st.Preset)
	if !ok || !st.Protocol.valid() || (p.ID != CustomID && !protocolAllowed(p, st)) {
		st.Preset, st.Protocol, st.BaseURL, st.Model = "", "", "", ""
	}
	if !AuthMode(st.Auth).valid() {
		st.Auth = ""
	}
	if !EchoMode(st.Echo).valid() {
		st.Echo = ""
	}
	if st.Preset != CustomID {
		st.Auth, st.Echo = "", ""
	}
	if _, err := ParseBaseURL(st.BaseURL); err != nil {
		st.BaseURL = ""
	}
	if !validEffort(st.Effort) {
		st.Effort = ""
	}
	if !st.ToolCapability.known() || st.Preset == "" || st.ToolScope != st.target().scope() {
		st.ToolCapability, st.ToolScope = ToolsUnknown, ""
	}
	return st
}

func sanitizeGlobals(st globalSettings) globalSettings {
	if !st.ReadFiles.valid() {
		st.ReadFiles = ""
	}
	q := map[Feature]int64{}
	for _, f := range QuotaFeatures {
		if v := st.Quota[f]; v > 0 {
			q[f] = v
		}
	}
	st.Quota = q
	var prices []CustomPrice
	for _, cp := range st.Prices {
		if checkCustomPrice(cp) == nil {
			prices = append(prices, cp)
		}
	}
	st.Prices = prices
	return st
}

// ProfilePatch 修改服务商设置：只改传了的字段（指针为 nil 表示没传）。
// Key 只写：非空保存，空串清除，不传不动。换了服务商、或者接口地址换到了别的网站，旧 Key 自动清掉、必须重填（§4.5：
// 防止有人把地址改成自己的服务器，把 Key 骗过去）；同一个网站只改路径或协议，Key 照旧（见 SameSite）。
type ProfilePatch struct {
	ID        string    `json:"id"`
	Activate  bool      `json:"activate"`
	Preset    *string   `json:"preset"`
	Protocol  *Protocol `json:"protocol"`
	BaseURL   *string   `json:"baseUrl"`
	Model     *string   `json:"model"`
	MaxOutput *int      `json:"maxOutput"`
	Effort    *string   `json:"effort"`
	Key       *string   `json:"key"`
	Auth      *string   `json:"auth"`
	Echo      *string   `json:"echo"`
	// Rev 页面读到的服务商设置的指纹（View 里的 provider.rev）。给了而且和现在的不一样就什么都不改，返回 ErrStale。
	// 两个窗口同时开着「设置 → AI」时，没刷新的那一边保存会把服务商、地址、模型整组写回去，把另一边刚换的改回原样；
	// 这一组彼此相关（换服务商连带地址、模型、Key），不适合逐项合并，所以干脆拒绝，让它重新读取（2026-11-17）。
	Rev *string `json:"rev"`
}

// providerRev 服务商设置的指纹：存着的预设、协议、地址、模型、思考深度、鉴权、思考回传这七项。
// 不含输出上限、Eager、Fallback、Key、额度、单价、局域网助手开关：界面不提交它们，测试连接、设额度这些地方改了它们，
// 不能让还开着的设置页自己跟自己冲突。用存着的值（不是 View 里按协议默认值补过的），编码固定成 JSON 数组。
func providerRev(st Settings) string {
	b, _ := json.Marshal([]string{st.Preset, string(st.Protocol), st.BaseURL, st.Model, st.Effort, st.Auth, st.Echo})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:16]
}

// ProviderSavedHook 测试用：服务商设置存好、放开锁以后，交回保存结果之前调用（在这里模拟别的窗口紧接着又存了一次）。
var ProviderSavedHook func()

// changeProfile 在锁内生成返回视图。放锁后再取 rev 可能读到别的窗口的新版本，
// 使本窗口的旧表单下次保存时绕过版本检查。
func (s *Service) changeProfile(change func() error) (View, error) {
	s.mu.Lock()
	err := change()
	if err != nil {
		s.mu.Unlock()
		return View{}, err
	}
	v := s.viewLocked()
	s.mu.Unlock()
	if v.PriceNeeded {
		s.prices.MaybeRefresh()
	}
	return v, nil
}

// SaveProfile 新建或修改一项。未指定 activate 的新连接先供测试，不替换使用中项。
func (s *Service) SaveProfile(pt ProfilePatch) (View, error) {
	v, err := s.changeProfile(func() error { return s.saveProfileLocked(pt) })
	if err == nil && ProviderSavedHook != nil {
		ProviderSavedHook()
	}
	return v, err
}

func (s *Service) saveProfileLocked(pt ProfilePatch) error {
	f := s.file
	i := f.index(pt.ID)
	var old Settings
	if pt.ID != "" {
		if i < 0 {
			return ErrProfileNotFound
		}
		old = f.Profiles[i]
	}
	if pt.Rev != nil && *pt.Rev != providerRev(old) {
		return ErrStale
	}
	if pt.Preset != nil && *pt.Preset != CustomID {
		for j, p := range f.Profiles {
			if j != i && p.Preset == *pt.Preset {
				return ErrProfileExists
			}
		}
	}
	if i < 0 && len(f.Profiles) >= maxProfiles {
		return errors.New("最多保存 32 家 AI 服务商")
	}
	st := old
	if err := s.applyProfile(&st, pt); err != nil {
		return err
	}
	key, err := profileKey(pt, old, st)
	if err != nil {
		return err
	}
	if st.target().scope() != old.target().scope() || key != nil || st.Echo != old.Echo || st.Auth != old.Auth {
		// 同一地址的不同套餐、鉴权与回传方式也可能影响工具调用。
		st.ToolCapability, st.ToolScope, st.noEcho = ToolsUnknown, "", false
	}
	if key != nil || providerRev(st) != providerRev(old) || st.MaxOutput != old.MaxOutput {
		st.toolRevision++
	}
	f.Profiles = slices.Clone(f.Profiles)
	if i < 0 {
		st.ID = s.newIDLocked()
		f.Profiles = append(f.Profiles, st)
	} else {
		f.Profiles[i] = st
	}
	if pt.Activate {
		f.Active = st.ID
	}
	f.Disabled = false
	return s.commitLocked(f, st.ID, key, pt.Key == nil)
}

// UseProfile 只切换使用中的服务商，不移动密钥，也不使在途的能力测试失效。
func (s *Service) UseProfile(id string) (View, error) {
	return s.changeProfile(func() error {
		f := s.file
		if f.index(id) < 0 {
			return ErrProfileNotFound
		}
		f.Active, f.Disabled = id, false
		return s.commitLocked(f, id, nil, false)
	})
}

// RemoveProfile 先清密钥再删除配置。删掉的是使用中的那一家时，从它后面开始找一家配置齐全的接上（到末尾就回到开头）；
// 一家齐全的都没有，就用紧挨着的下一家，界面会写明还缺什么。
func (s *Service) RemoveProfile(id string, rev *string) (View, error) {
	return s.changeProfile(func() error {
		f := s.file
		i := f.index(id)
		if i < 0 {
			return ErrProfileNotFound
		}
		if rev != nil && *rev != providerRev(f.Profiles[i]) {
			return ErrStale
		}
		f.Profiles = slices.Delete(slices.Clone(f.Profiles), i, i+1)
		if len(f.Profiles) == 0 {
			f.Active, f.Disabled = "", true
		} else if f.Active == id {
			n := len(f.Profiles)
			f.Active = f.Profiles[i%n].ID
			for k := range n {
				if p := f.Profiles[(i+k)%n]; s.missing(p) == "" {
					f.Active = p.ID
					break
				}
			}
		}
		empty := ""
		return s.commitLocked(f, id, &empty, false)
	})
}

func (s *Service) applyProfile(st *Settings, pt ProfilePatch) error {
	old := *st
	if pt.Preset != nil {
		st.Preset = *pt.Preset
	} else if st.Preset == "" {
		return errors.New("先选择服务商")
	}
	p, ok := PresetByID(st.Preset)
	if !ok {
		return fmt.Errorf("未知的服务商：%q", st.Preset)
	}
	changedPreset := st.Preset != old.Preset
	if pt.BaseURL != nil {
		st.BaseURL = strings.TrimSpace(*pt.BaseURL)
	} else if changedPreset {
		st.BaseURL = p.BaseURL
	}
	if st.BaseURL == "" && p.ID != CustomID {
		st.BaseURL = p.BaseURL
	}
	if _, err := ParseBaseURL(st.BaseURL); err != nil {
		return err
	}
	if err := validateOutboundTarget(p, st.BaseURL, s.customHTTP); err != nil {
		return err
	}
	if err := applyProtocol(st, pt, p, changedPreset); err != nil {
		return err
	}
	if pt.Model != nil {
		st.Model = strings.TrimSpace(*pt.Model)
	} else if changedPreset {
		st.Model = p.Model
	}
	if len([]rune(st.Model)) > 200 || hasControl(st.Model) {
		return errors.New("模型名不对（最长 200 个字）")
	}
	if pt.MaxOutput != nil {
		st.MaxOutput = max(0, *pt.MaxOutput)
	}
	if pt.Effort != nil {
		st.Effort = *pt.Effort
	}
	if !validEffort(st.Effort) {
		return errors.New("思考深度只能是 low、medium、high、xhigh、max，或留空用模型默认值")
	}
	if st.Protocol != Anthropic {
		st.Effort, st.MaxOutput = "", 0
	}
	// 换了服务商、协议或地址：Claude 中转的功能探测要重来
	moved := changedPreset || st.Protocol != old.Protocol || st.BaseURL != old.BaseURL
	if moved {
		st.Eager, st.Fallback = nil, nil
		if pt.MaxOutput == nil {
			st.MaxOutput = 0
		}
	}
	return nil
}

// 同一预设不同地址的协议可能不同（MiMo 的 /anthropic），需要先确定地址。
func applyProtocol(st *Settings, pt ProfilePatch, p Preset, changedPreset bool) error {
	if p.ID != CustomID {
		if ep, ok := p.matchURL(st.BaseURL); ok {
			st.Protocol = ep.Protocol
		} else {
			st.Protocol = p.Protocol
		}
		st.Auth, st.Echo = "", ""
	} else {
		if pt.Protocol != nil {
			st.Protocol = *pt.Protocol
		} else if !st.Protocol.valid() || changedPreset {
			st.Protocol = OpenAI
		}
		if pt.Auth != nil {
			st.Auth = *pt.Auth
		} else if changedPreset {
			st.Auth = string(p.Auth)
		}
		if pt.Echo != nil {
			st.Echo = *pt.Echo
		} else if changedPreset {
			st.Echo = string(p.Echo)
		}
		// 鉴权留空 = 按协议的默认（OpenAI 兼容发 Bearer，Claude 协议发 x-api-key、中转另带 Bearer）
		if st.Echo == "" {
			st.Echo = string(EchoAuto)
		}
		if !AuthMode(st.Auth).valid() {
			return errors.New("鉴权只能是默认（留空）、bearer、api-key 或 both")
		}
		if !EchoMode(st.Echo).valid() || st.Echo == "" {
			return errors.New("思考回传只能是 auto、on 或 off")
		}
	}
	if !st.Protocol.valid() {
		return errors.New("协议只能是 openai 或 anthropic")
	}
	return nil
}

func profileKey(pt ProfilePatch, old, st Settings) (*string, error) {
	if pt.Key != nil {
		k := strings.TrimSpace(*pt.Key)
		if len(k) > 4096 || hasControl(k) || strings.ContainsAny(k, " \t") {
			return nil, errors.New("Key 的格式不对（不能有空格，最长 4096 个字符）")
		}
		return &k, nil
	}
	// 新建也必须清除同名残留；只有同一预设同一网站的路径或接口协议调整才可沿用。
	if old.ID == "" || old.Preset != st.Preset || !SameSite(st.BaseURL, old.BaseURL) {
		empty := ""
		return &empty, nil
	}
	return nil, nil
}

// commitLocked 把新设置 st 和与它配对的 Key 一起存好，都存好了才换掉内存里的设置；newKey 为 nil 表示 Key 不动。
// 调用时持有 s.mu，存完才放开：要发请求的从 selected 一起取设置和 Key，也要这把锁，看不到存到一半的样子。
//
// 中途写盘失败就退回原样（v3.1.0 正式版前检查 B-10）。以前先改内存再写盘：写设置失败的话，内存里已经是新地址、
// Key 还是旧的，后面的请求会把旧 Key 发到新地址；设置存好了、新 Key 没存上的话，盘上也是这样，重启以后照旧。
// 现在 Key 要变时先清掉旧 Key，再写设置，最后存新 Key；退回时先写回旧设置，写回成功了才放回旧 Key。
// 哪一步失败、退回时又失败，最坏也只是「某个地址 + 没有 Key」（要重填），不会是「新地址 + 旧 Key」。
func (s *Service) commitLocked(st settingsFile, id string, newKey *string, automatic bool) error {
	if newKey == nil {
		if err := s.save(st); err != nil {
			return fmt.Errorf("保存设置失败：%w", err)
		}
		s.installLocked(st)
		return nil
	}
	oldKey := ""
	if s.keys != nil {
		k, err := s.keys.Get(keyName(id))
		// 一时解不开的密钥可能仍可恢复。自动清除和写入新值都先停下，否则回退时没有旧值可放回。
		// 用户主动清除或删除无需解密，钥匙串锁定时也允许。
		if (*newKey != "" || automatic) && errors.Is(err, secret.ErrKeyUnusable) {
			return fmt.Errorf("保存 Key 失败：%w", err)
		}
		// 不恢复没有对应配置的残留密钥。
		if err == nil && s.file.index(id) >= 0 {
			oldKey = k
		}
	}
	if err := s.setKey(id, ""); err != nil {
		return err
	}
	if err := s.save(st); err != nil {
		if oldKey != "" {
			_ = s.setKey(id, oldKey)
		}
		return fmt.Errorf("保存设置失败：%w", err)
	}
	if *newKey != "" {
		if err := s.setKey(id, *newKey); err != nil {
			if s.save(s.file) == nil {
				if oldKey != "" {
					_ = s.setKey(id, oldKey)
				}
			} else {
				s.installLocked(st) // 写不回旧设置时与磁盘一致，留空密钥，等待重填
			}
			return err
		}
	}
	s.installLocked(st)
	return nil
}

func (s *Service) setKey(id, k string) error {
	if s.keys == nil {
		if k == "" {
			return nil
		}
		return errors.New("没有地方存 Key")
	}
	if err := s.keys.Set(keyName(id), k); err != nil {
		return fmt.Errorf("保存 Key 失败：%w", err)
	}
	return nil
}
