// Package frpacct 穿透平台账户：OpenFrp 和樱花穿透（SakuraFrp）两家的账户连接、账户概览、节点、平台上的隧道，
// 在平台上新建隧道并落进本机的隧道列表、导入平台上已有的隧道、连平台上的那条一起删除，以及签到、购买的官方入口。
//
// 依据两家官方公开的 API 文档（OpenFrp：github.com/ZGIT-Network/OPENFRP-APIDOC；樱花：api.natfrp.com/docs），
// 每个接口的用途、参数和文档与实际不一致的地方记在 docs/设计与参考/穿透平台官方接口笔记.md（2026-11-29 查阅）。
//
// 本机的 frpc 进程和隧道列表归 internal/tunnel 管，这个包只用它（新建、导入落进它的列表，删除也经过它），反过来不引用。
//
// 凭据（OpenFrp 远程授权得到的 Authorization、樱花访问密钥）只进密钥存储（secrets.json，DPAPI 加密），不进 config.json，
// 不出现在任何返回值、日志、操作记录和报错原文里；平台在报错里回显凭据时也遮掉（见 maskSecrets）。
// 樱花选了「不记住」的访问密钥只留在进程内存里，断开、更换、退出时清掉。
//
// 凭据写回（授权轮询成功、业务接口响应头带回新的 Authorization）和认定凭据失效后删掉，都要过同一道闸：
// 每家平台有一个代际号，连接、断开、更换、取消授权时加一；请求出发时记下代际号和当时的凭据，回来时两样都没变才算数。
package frpacct

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"minedeck/internal/msg"
	"minedeck/internal/secret"
	"minedeck/internal/tunnel"
)

// 两家平台的编号，同 internal/tunnel 里隧道的 provider。
const (
	OpenFrp = "openfrp"
	NatFrp  = "natfrp"
)

// 密钥存储里的键名。
const (
	keyOpenFrp = "frp.openfrp.authorization"
	keyNatFrp  = "frp.natfrp.accesskey"
)

// legacyKeys 老版本存这两样凭据的键名，值的写法和现在一样（OpenFrp 是放进 Authorization 请求头的那一串，
// 樱花是访问密钥本身）。升级上来的挪到现在的键名下，见 migrateLocked。
var legacyKeys = map[string]string{OpenFrp: "tunnel.openfrp.authorization", NatFrp: "tunnel.sakura.token"}

// KeyStore 密钥的存放处（产品里是 app.Secrets()，见 internal/secret）。State 不解出明文，只说有没有、解不解得开
// （存储文件读不了时也算解不开）；Get 遇到存着却解不开的，返回的错误 errors.Is secret.ErrUnreadable，
// 存储本身读不了时返回别的错误。
type KeyStore interface {
	Get(name string) (string, error)
	Set(name, plain string) error
	State(name string) (set, unreadable bool)
}

// Options New 的参数。
type Options struct {
	Keys KeyStore
	Tun  *tunnel.Manager
	// HTTP 发往平台的请求用的客户端；nil 时用默认的。不管传哪个，都不跟跳转（见 newClient）。
	HTTP *http.Client
	// WebPort MineDeck 这次的网页端口：新建、导入时拒绝本地端口是它的隧道（映射到公网就等于把管理界面摆上公网）。
	WebPort int

	// 下面几项给测试调小，零值用默认。
	PollEvery   time.Duration // OpenFrp 授权的轮询间隔，默认 5 秒（官方文档推荐 1 次 / 5 秒）
	AuthTimeout time.Duration // 授权最多等多久，默认 5 分钟（request_uuid 的有效期）
	Now         func() time.Time
}

// localTunnels 本机的隧道列表（产品里只有 *tunnel.Manager 这一种）：新建、导入落进它，删除也经过它。
// 写成接口是为了测试里摆得出「运行中」「正在启动」——测试里起不了真的 frpc。
type localTunnels interface {
	List() []tunnel.Status
	LoadErr() error
	Add(tunnel.Tunnel) (*tunnel.Tunnel, error)
	Delete(id string) error
	CheckDelete(id string) error
	CheckProxyDelete(provider string, id int) error
	ReserveProxyDelete(provider string, id int) (func(), error)
}

// Service 两家平台的账户。零值不能用，用 New 建。
type Service struct {
	keys        KeyStore
	tun         localTunnels // 没给 Options.Tun 时为 nil
	client      *http.Client
	webPort     int
	pollEvery   time.Duration
	authTimeout time.Duration
	now         func() time.Time

	mu     sync.Mutex
	closed bool
	acct   map[string]*account // OpenFrp、NatFrp 各一份
	busy   map[string]bool     // 新建、导入和平台删除共用，每家同时只许一个
	cache  map[string]*cacheEntry
	polls  sync.WaitGroup // 在等的授权轮询

	hooks testHooks
}

// testHooks 只给测试换的几处（New 里填好默认的，测试在用之前改）。
type testHooks struct {
	beforeAuthSave func()                                  // 授权轮询拿到结果、写回之前（在这里取消、断开，看晚到的结果有没有被存下）
	newAuthKey     func() (pub, priv *[32]byte, err error) // 生成授权用的临时密钥对（看私钥最后有没有清零）
	pollWait       func(time.Duration)                     // 授权轮询下一次要等多久（看 429 有没有放慢）
}

// account 一家平台在内存里的状态。只有不导出的字段，不会被编成 JSON。
type account struct {
	lastMsg *msg.Message
	gen     uint64       // 代际号：连接、断开、更换、取消授权、认定失效时加一
	mark    string       // 这次连接的不透明标记，只在内存里，续期不换
	pending *authRequest // OpenFrp 正在等的授权（同一时间最多一个）
	session string       // 樱花「不记住」的访问密钥：只在内存里
	reason  string       // 上一次为什么断开或没连上（机器认的短代码，见 Reason*）
	lastErr string       // 给人看的那一句（已遮蔽、限长）
	seen    []string     // 从平台拿到的另几份凭据（OpenFrp 的用户密钥）：报错里一律遮掉，见 learnSecret
	// migrated 老版本键名下的那份已经处理完（挪过来了、删掉了，或者本来就没有），之后不再查
	migrated bool
	// changed 这次运行里这家的账户变过（连上了新的、断开、平台认定失效）：老版本键名下的那份之后只删、不挪、不顶上
	changed bool
}

// New 建好账户服务。不联网；只动密钥存储：把老版本键名下的凭据挪过来（见 migrateLocked）。
func New(o Options) *Service {
	s := &Service{
		keys: o.Keys, client: newClient(o.HTTP), webPort: o.WebPort,
		pollEvery: o.PollEvery, authTimeout: o.AuthTimeout, now: o.Now,
		acct:  map[string]*account{OpenFrp: {}, NatFrp: {}},
		busy:  map[string]bool{},
		cache: map[string]*cacheEntry{},
		hooks: testHooks{beforeAuthSave: func() {}, newAuthKey: newAuthKey, pollWait: func(time.Duration) {}},
	}
	if o.Tun != nil { // 不直接赋：nil 的 *tunnel.Manager 放进接口就不是 nil 了
		s.tun = o.Tun
	}
	if s.pollEvery <= 0 {
		s.pollEvery = 5 * time.Second
	}
	if s.authTimeout <= 0 {
		s.authTimeout = 5 * time.Minute
	}
	if s.now == nil {
		s.now = time.Now
	}
	s.mu.Lock()
	for _, p := range []string{OpenFrp, NatFrp} {
		s.migrateLocked(p) // 挪不成的（存储读不了、写不进去）以后每次用到凭据时再试
	}
	s.mu.Unlock()
	return s
}

// migrateLocked 把老版本键名下的凭据挪到现在的键名下，再删掉旧的；不联网、不向平台核对，升级上来的用户不用重新连接。
//   - 现在的键名下已经有值（解不开的也算；樱花还包括只记在这次运行里的那把）时以现在的为准，旧的照样删掉；
//   - 旧的解不开时直接删掉，状态照「未连接」，不报成「凭据解不开」（那不是这一版存坏的）；
//   - 密钥存储读不了、写不进去时什么都不删，旧的留着，下次用到凭据时再试。这时旧的读得出来、又没能挪过去，
//     就返回它，这次先照「已连接」用它（currentLocked）；
//   - 这次运行里账户变过（account.changed）以后，旧的那份只删、不挪、不顶上：不能让它把用户刚断开的、换掉的凭据带回来。
//
// 调用方持有 s.mu。
func (s *Service) migrateLocked(p string) (fallback string) {
	a := s.acct[p]
	if a.migrated {
		return ""
	}
	old := legacyKeys[p]
	if set, bad := s.keys.State(old); !set && !bad {
		a.migrated = true
		return ""
	}
	if a.changed { // 账户变过了：旧的那份不是这家现在的凭据，删掉就是（删不掉下次再删）
		if s.keys.Set(old, "") == nil {
			a.migrated = true
		}
		return ""
	}
	v, err := s.keys.Get(old)
	if err != nil && (!errors.Is(err, secret.ErrUnreadable) || (runtime.GOOS == "darwin" && errors.Is(err, secret.ErrKeyUnusable))) {
		return "" // 存储本身读不了，或钥匙串暂时未解锁/未授权时绝不删掉旧键
	}
	if v = strings.TrimSpace(v); v != "" { // 解不开的 v 是空的：不挪，下面直接删
		cur, err := s.keys.Get(keyName(p))
		switch {
		case err != nil && (!errors.Is(err, secret.ErrUnreadable) || (runtime.GOOS == "darwin" && errors.Is(err, secret.ErrKeyUnusable))):
			return ""
		case err == nil && cur == "" && !(p == NatFrp && a.session != ""):
			if err := s.keys.Set(keyName(p), v); err != nil {
				return v
			}
		}
	}
	if err := s.keys.Set(old, ""); err != nil {
		return "" // 删不掉：下次再删（现在的键名下已经有值，到时以它为准）
	}
	a.migrated = true
	return ""
}

// dropLegacyLocked 删掉老版本键名下的那份：断开、认定失效时连它一起删，免得没挪完的旧凭据下次又被挪回来。调用方持有 s.mu。
func (s *Service) dropLegacyLocked(p string) error {
	if set, bad := s.keys.State(legacyKeys[p]); set || bad {
		if err := s.keys.Set(legacyKeys[p], ""); err != nil {
			return err
		}
	}
	s.acct[p].migrated = true
	return nil
}

// Close 程序退出时调：停掉在等的授权，清掉只在内存里的访问密钥和缓存。最多等 2 秒让轮询退出。
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	for _, a := range s.acct {
		if a.pending != nil {
			a.pending.cancel()
			a.pending = nil
		}
		a.session = ""
		a.seen = nil
		a.gen++
	}
	clear(s.cache)
	s.mu.Unlock()
	done := make(chan struct{})
	go func() { s.polls.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

func knownProvider(p string) bool { return p == OpenFrp || p == NatFrp }

func keyName(p string) string {
	if p == OpenFrp {
		return keyOpenFrp
	}
	return keyNatFrp
}

func providerArg(p string) any {
	if p == OpenFrp {
		return "OpenFrp"
	}
	return msg.New("network.credentials.sakura", nil, "樱花穿透")
}

func platformName(p string) string {
	if p == OpenFrp {
		return "OpenFrp"
	}
	return "樱花穿透"
}

// cred 一次请求出发时拍下的凭据：代际号和凭据本身。
type cred struct {
	provider string
	gen      uint64
	mark     string
	value    string
}

// currentLocked 这家平台现在用的凭据（调用方持有 s.mu）：没连上返回空串；存着的解不开时 unreadable 为 true。
func (s *Service) currentLocked(p string) (value string, unreadable bool, err error) {
	legacy := s.migrateLocked(p)
	a := s.acct[p]
	if p == NatFrp && a.session != "" {
		return a.session, false, nil
	}
	set, bad := s.keys.State(keyName(p))
	if bad {
		return "", true, nil
	}
	if !set {
		return legacy, false, nil // 老版本存的还没能挪过来时，先用它
	}
	v, err := s.keys.Get(keyName(p))
	return v, false, err
}

// credOf 拍下这家平台现在的凭据；没连上、读不出来时报 409。
func (s *Service) credOf(p string) (cred, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.credLocked(p)
}

func (s *Service) credLocked(p string) (cred, error) {
	if s.closed {
		return cred{}, errClosed
	}
	if s.acct[p].pending != nil {
		return cred{}, messageError(409, msg.Sprintf("network.credentials.pending", msg.Args{"provider": providerArg(p)}, "%s 正在等待授权，完成后再试", platformName(p)), nil)
	}
	v, bad, err := s.currentLocked(p)
	switch {
	case err != nil:
		return cred{}, messageError(409, msg.Sprintf("network.credentials.unreadable", msg.Args{"provider": providerArg(p)}, "读不出保存的 %s 凭据，请重新连接", platformName(p)), err)
	case bad:
		return cred{}, messageError(409, msg.Sprintf("network.credentials.invalid", msg.Args{"provider": providerArg(p)}, "保存的 %s 凭据在这台电脑上解不开，请重新连接", platformName(p)), nil).withHint(hintUnreadableMsg)
	case v == "":
		return cred{}, messageError(409, msg.Sprintf("network.credentials.missing", msg.Args{"provider": providerArg(p)}, "%s 账户未连接", platformName(p)), nil)
	}
	a := s.acct[p]
	if a.mark == "" {
		a.mark = rand.Text()
	}
	return cred{provider: p, gen: a.gen, mark: a.mark, value: v}, nil
}

// sameAccountLocked 拍下凭据以后账户没变（没断开、没更换、没认定失效）。OpenFrp 续期换了 Authorization 不算换账户。
// 调用方持有 s.mu。
func (s *Service) sameAccountLocked(c cred) bool {
	return !s.closed && s.acct[c.provider].gen == c.gen
}

// stillLocked 同 sameAccountLocked，而且现在用的还是拍下的那份凭据（中途续期换过的也不算）：
// 写回续期的新值、认定失效删凭据，都只认这一种。调用方持有 s.mu。
func (s *Service) stillLocked(c cred) bool {
	if !s.sameAccountLocked(c) {
		return false
	}
	v, _, err := s.currentLocked(c.provider)
	return err == nil && v == c.value
}

// invalidateAccountLocked 账户换了（连接、断开、更换、认定失效）：这家平台现在的一切作废——代际号加一（在途请求的结果不再采用）、
// 清掉从平台记下的另几份凭据（learnSecret）、缓存全部丢掉（里面可能有 OpenFrp 的用户密钥）。调用方持有 s.mu。
func (s *Service) invalidateAccountLocked(p string) {
	s.acct[p].changed = true
	s.acct[p].gen++
	s.acct[p].mark = ""
	s.acct[p].seen = nil
	s.dropCacheLocked(p)
}

// Disconnect 断开：删掉存着的凭据（樱花连同只在内存里的那份），取消在等的授权，在途请求的结果作废。
// 已导入本机的隧道不动（它们各自存着自己的凭据）。
func (s *Service) Disconnect(p string) error {
	if !knownProvider(p) {
		return errUnknownProvider(p)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// 先删老版本键名下的那份：删不掉就整个不算断开、现在的凭据不动（不然它下次又被挪回来，账户自己连回去）
	if err := s.dropLegacyLocked(p); err != nil {
		return newErr(500, "没能删掉保存的 "+platformName(p)+" 凭据", err)
	}
	a := s.acct[p]
	if a.pending != nil {
		a.pending.cancel()
		a.pending = nil
	}
	a.session = ""
	a.setLast("", nil)
	s.invalidateAccountLocked(p)
	if set, bad := s.keys.State(keyName(p)); set || bad {
		if err := s.keys.Set(keyName(p), ""); err != nil {
			return newErr(500, "没能删掉保存的 "+platformName(p)+" 凭据", err)
		}
	}
	return nil
}

// expire 平台明确说这份凭据不认了：只有拍下它以后账户没变时才删（旧凭据晚到的「无效」不能删掉刚换上的新凭据）。
// 返回这次请求该报的错误。
func (s *Service) expire(c cred) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	text := msg.Sprintf("network.credentials.openExpired", msg.Args{"provider": providerArg(c.provider)}, "%s 授权已失效，请重新连接", platformName(c.provider))
	if c.provider == NatFrp {
		text = msg.New("network.credentials.sakuraExpired", nil, "樱花穿透访问密钥无效或已重置，请重新连接")
	}
	if s.stillLocked(c) {
		a := s.acct[c.provider]
		if a.session != "" {
			a.session = ""
		} else if err := s.keys.Set(keyName(c.provider), ""); err != nil {
			return messageError(500, msg.Sprintf("network.credentials.cleanup", msg.Args{"message": text}, "%s（没能删掉保存的凭据）", text), err)
		}
		_ = s.dropLegacyLocked(c.provider) // 删不掉也不要紧：下面就作废这个账户（invalidateAccountLocked），之后只删不用，下次用到凭据时再删
		a.setLast(ReasonExpired, text)
		s.invalidateAccountLocked(c.provider)
	}
	return messageError(409, text, nil).withHint(hintReconnectMsg).withReason(ReasonExpired)
}

// 上一次为什么断开或没连上（状态里的 reason，界面按它写字）。
const (
	ReasonExpired     = "expired"     // 平台明确说凭据不认了（过期、被重置），已删掉
	ReasonAuthTimeout = "authTimeout" // 授权等了 5 分钟没完成
	ReasonAuthFailed  = "authFailed"  // 授权被平台拒绝，或拿到的结果用不了
)

// PlatformStatus 一家平台的连接状态（不联网、不带凭据，局域网里也看得到）。
type PlatformStatus struct {
	LastErrorMsg *msg.Message `json:"lastErrorMsg,omitempty"`
	// State none 未连接、pending 等待在浏览器中授权（只有 OpenFrp）、connected 已连接、unreadable 存着的凭据在这台电脑上解不开
	State string `json:"state"`
	// Session 樱花的访问密钥只记在这次运行里（连接时选了不记住），重启以后要重新连接
	Session      bool   `json:"session,omitempty"`
	PendingUntil string `json:"pendingUntil,omitempty"` // 授权最晚等到什么时候（RFC 3339）
	Reason       string `json:"reason,omitempty"`       // 见 Reason*
	LastError    string `json:"lastError,omitempty"`    // 给人看的那一句：已遮蔽、限长，不带授权地址
}

// 截断后不附加消息，避免参数把已丢弃的内容带回网页。
func (a *account) setLast(reason string, m *msg.Message) {
	a.reason, a.lastErr, a.lastMsg = reason, "", nil
	if m != nil {
		a.lastErr = clipText(m.Text, maxLastErr)
		if a.lastErr == m.Text {
			a.lastMsg = m
		}
	}
}

// Status 两家的连接状态和官方入口。
type Status struct {
	OpenFrp PlatformStatus `json:"openfrp"`
	NatFrp  PlatformStatus `json:"natfrp"`
	Links   Links          `json:"links"`
}

// Status 只看本机：不联网。
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Status{OpenFrp: s.statusLocked(OpenFrp), NatFrp: s.statusLocked(NatFrp), Links: officialLinks}
}

// ForLAN 局域网里看的那一份：不带 lastError（那句话里可能有平台说的原话），state、reason 这些照给。
func (st Status) ForLAN() Status {
	st.OpenFrp.LastError, st.NatFrp.LastError = "", ""
	st.OpenFrp.LastErrorMsg, st.NatFrp.LastErrorMsg = nil, nil
	return st
}

// PlatformStatus 一家平台的连接状态；不认识的平台名回未连接。
func (s *Service) PlatformStatus(p string) PlatformStatus {
	if !knownProvider(p) {
		return PlatformStatus{State: "none"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusLocked(p)
}

func (s *Service) statusLocked(p string) PlatformStatus {
	a := s.acct[p]
	st := PlatformStatus{State: "none", Reason: a.reason, LastError: a.lastErr, LastErrorMsg: a.lastMsg}
	switch v, bad, err := s.currentLocked(p); {
	case a.pending != nil:
		st.State = "pending"
		st.PendingUntil = a.pending.until.Format(time.RFC3339)
	case bad || err != nil:
		st.State = "unreadable"
	case v != "":
		st.State = "connected"
		st.Session = p == NatFrp && a.session != ""
	}
	if st.State == "connected" || st.State == "pending" {
		st.Reason, st.LastError, st.LastErrorMsg = "", "", nil
	}
	return st
}

// Link 一个官方页面。
type Link struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Links 签到、购买这些只打开官方页面，由界面交给系统浏览器；MineDeck 不代签到、不代下单。
type Links struct {
	OpenFrp struct {
		Console string `json:"console"` // 「在 OpenFrp 控制台打开」：平台没有单条隧道的页面，给控制台首页
		Sign    string `json:"sign"`    // 签到在官方控制台完成（要人机验证）
		Buy     []Link `json:"buy"`
	} `json:"openfrp"`
	NatFrp struct {
		Console string `json:"console"` // 「在樱花穿透控制台打开」：官网的隧道列表
		Sign    string `json:"sign"`    // 签到在官网管理面板完成
		GetKey  string `json:"getKey"`  // 「去官网复制」访问密钥：用户信息页（作者 11-30 定，同草图）
		Buy     []Link `json:"buy"`
	} `json:"natfrp"`
}

// officialLinks 都是两家官方域名下的 https 地址（测试里逐个查）。每一条的出处、哪几条没法核实，见接口笔记「交给浏览器打开的官方页面」一节。
var officialLinks = func() Links {
	var l Links
	l.OpenFrp.Console = "https://console.openfrp.net/"
	l.OpenFrp.Sign = "https://console.openfrp.net/"
	l.OpenFrp.Buy = []Link{
		{"增值服务 / 会员与加量", "https://console.openfrp.net/premium"},
		{"账户中心", "https://account.naids.com/dashboard"},
	}
	l.NatFrp.Console = "https://www.natfrp.com/tunnel/"
	l.NatFrp.Sign = "https://www.natfrp.com/user/"
	l.NatFrp.GetKey = "https://www.natfrp.com/user/profile" // 用户信息页（作者 11-30 定，同草图）
	l.NatFrp.Buy = []Link{
		{"SakuraFrp 商店", "https://www.natfrp.com/shop"},
		{"隧道套餐", "https://www.natfrp.com/tunnel/shop"},
		{"用户中心", "https://www.natfrp.com/user/"},
		{"获取访问密钥", "https://www.natfrp.com/user/profile"},
		{"付款说明", "https://doc.natfrp.com/faq/payment.html"},
	}
	return l
}()

// requestTimeout 发往平台的每个请求最多等多久。
const requestTimeout = 20 * time.Second

// withTimeout 给一个请求套上 requestTimeout。
func withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, requestTimeout)
}
