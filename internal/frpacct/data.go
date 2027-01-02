package frpacct

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"minedeck/internal/msg"
	"minedeck/internal/tunnel"
)

// userInfo 两家的用户信息整理成同一个样子，只在内存里（不导出，不会被编成 JSON）。
type userInfo struct {
	name, group string
	// OpenFrp
	tier           string // vip、svip，普通用户为空
	groupID        string // 用户组标识（和节点允许的用户组比）
	realname       bool
	token          string // OpenFrp 的用户密钥：新建、导入的隧道存的凭据就是它
	trafficLeftMiB int64
	// 樱花
	level      int
	natTraffic *NatTraffic
	sign       *SignState
	frozen     *Frozen

	tunnelLimit int
}

// NatTraffic 樱花的流量：本日消耗、总剩余（/user/info 的 traffic，单位文档没写，原样给）。
type NatTraffic struct {
	Today float64 `json:"today"`
	Left  float64 `json:"left"`
}

// SignState 樱花的签到状态（只看，签到要到官网去）。
type SignState struct {
	Enabled bool `json:"enabled"` // 平台的签到系统开着
	Signed  bool `json:"signed"`  // 今日已签
	Days    int  `json:"days"`    // 连续签到天数
}

// Frozen 樱花账户被冻结（/user/info 返回的冻结状态）。
type Frozen struct {
	Title  string `json:"title"`
	Reason string `json:"reason"`
	Until  int64  `json:"until"` // 解冻时间（Unix 秒）
}

// Overview 账户概览：只带「设置 → 内网穿透」账户块里显示的几样。邮箱、实名信息这些不透传。
type Overview struct {
	Provider       string      `json:"provider"`
	Account        string      `json:"account"`
	Name           string      `json:"name"`
	Group          string      `json:"group"`
	Tier           string      `json:"tier,omitempty"`           // OpenFrp：vip、svip
	TrafficLeftMiB *int64      `json:"trafficLeftMiB,omitempty"` // OpenFrp：剩余流量（见 openfrpUsage）
	Traffic        *NatTraffic `json:"traffic,omitempty"`        // 樱花
	TunnelLimit    int         `json:"tunnelLimit"`
	// 已用几条（作者 11-29 定从隧道列表里数，界面用哪个还没定，两个都给）：
	// TunnelsLocal 本机隧道列表里这一家的条数，列表读不出来时为 null；
	// TunnelsOnPlatform 平台上现在有几条（平台的隧道列表，和「已有隧道」共用缓存），这次没取到时为 null。
	TunnelsLocal      *int       `json:"tunnelsLocal"`
	TunnelsOnPlatform *int       `json:"tunnelsOnPlatform"`
	Sign              *SignState `json:"sign,omitempty"`   // 樱花
	Frozen            *Frozen    `json:"frozen,omitempty"` // 樱花
}

// Node 节点面板里的一个节点。Block 不为空时不能在上面新建隧道：offline 离线、full 满载、
// tier 用户组不够（OpenFrp）、realname 要先实名（OpenFrp）、vip 等级不够（樱花）。
type Node struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	UDP         bool   `json:"udp"`
	Block       string `json:"block,omitempty"`
	// OpenFrp
	Comments     string  `json:"comments,omitempty"`
	Region       int     `json:"region,omitempty"` // classify：1 中国大陆、2 港澳台、3 海外（README）
	Tier         string  `json:"tier,omitempty"`   // 节点最低要的用户组：vip、svip、other（只给管理员这类），不限为空
	Bandwidth    float64 `json:"bandwidth,omitempty"`
	BandwidthMul float64 `json:"bandwidthMul,omitempty"`
	HTTPS        bool    `json:"https,omitempty"`
	NeedRealname bool    `json:"needRealname,omitempty"`
	ExtAddress   bool    `json:"extAddress,omitempty"` // 主地址受限时要用扩展地址连
	PortRange    []int   `json:"portRange,omitempty"`  // 允许的远程端口范围 [起, 止]，不限时没有
	// 樱花
	VIP        int  `json:"vip,omitempty"`
	Inland     bool `json:"inland,omitempty"`
	Beta       bool `json:"beta,omitempty"`
	PublicGame bool `json:"publicGame,omitempty"` // 公开招人的服务器只能用这种节点

	tcp           bool
	host          string   // 樱花的节点地址：拼连接地址用，不下发
	groups        []string // OpenFrp 允许的用户组
	offline, full bool
}

// PlatformTunnel 平台上已经建好的一条隧道（「已有隧道」）。
type PlatformTunnel struct {
	ProxyID   string `json:"proxyId"`
	Name      string `json:"name"`
	Type      string `json:"type"` // tcp、udp……
	NodeID    int    `json:"nodeId"`
	NodeName  string `json:"nodeName,omitempty"`
	LocalIP   string `json:"localIp,omitempty"`
	LocalPort int    `json:"localPort"`
	Address   string `json:"address,omitempty"` // 连接地址（OpenFrp 的 connectAddress；樱花是节点地址加远程端口）
	// ExtAddresses OpenFrp 的扩展地址（api.markdown 的 extAddress）。文档没说游戏、语音隧道各该用哪个，MineDeck 一律用 Address，
	// 这一项只给界面看（未核实）
	ExtAddresses    []string     `json:"extAddresses,omitempty"`
	BannedMsg       *msg.Message `json:"bannedMsg,omitempty"`
	BannedReasonMsg *msg.Message `json:"bannedReasonMsg,omitempty"`
	BannedReason    string       `json:"bannedReason"`     // 平台提供的原因，缺失时留空
	Banned          string       `json:"banned,omitempty"` // 樱花：被平台封禁时的原因
	// Imported 已经导入本机的话是本机那条隧道的编号，没导入是空串；本机隧道列表读不出来时为 null
	Imported *string `json:"imported"`
}

func (t PlatformTunnel) bannedDetail() any {
	if t.BannedReasonMsg != nil {
		return t.BannedReasonMsg
	}
	return t.BannedReason
}

// made 平台上刚建好的一条：编号和连接地址。
type made struct{ id, addr string }

// nodeBlock 这个用户能不能在这个节点上新建隧道（见 Node.Block）。
func nodeBlock(p string, n Node, u *userInfo) string {
	switch {
	case n.offline:
		return "offline"
	case n.full:
		return "full"
	case p == OpenFrp && len(n.groups) > 0 && !slices.Contains(n.groups, u.groupID):
		return "tier"
	case p == OpenFrp && n.NeedRealname && !u.realname:
		return "realname"
	case p == NatFrp && n.VIP > u.level:
		return "vip"
	}
	return ""
}

// blockText 新建时被节点拦下的那一句。
func blockMessage(b string) *msg.Message {
	switch b {
	case "offline":
		return msg.New("network.block.offline", nil, "这个节点已离线，请换一个节点")
	case "full":
		return msg.New("network.block.full", nil, "节点已满载，暂无法创建隧道")
	case "tier":
		return msg.New("network.block.tier", nil, "当前用户组不能使用这个节点")
	case "realname":
		return msg.New("network.block.verified", nil, "这个节点需要先完成 OpenFrp 实名认证")
	case "vip":
		return msg.New("network.block.vip", nil, "VIP 等级不足，不能使用这个节点")
	}
	return msg.New("network.block.unavailable", nil, "这个节点暂时不能用")
}

// ---------- 凭据遮蔽用的名单 ----------

// learnSecret 记下从平台拿到的另一份凭据（OpenFrp 的用户密钥、樱花 /user/info 里的 token），之后这家平台的报错都遮掉它。
// 账户换了（invalidateAccountLocked）就清掉。
func (s *Service) learnSecret(c cred, v string) {
	if v == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.sameAccountLocked(c) {
		return
	}
	a := s.acct[c.provider]
	if !slices.Contains(a.seen, v) {
		a.seen = append(a.seen, v)
	}
}

// secretsOf 平台的话拼进报错之前要遮掉的凭据：这次请求拍下的那份，加上两家现在存着的、只记在内存里的，
// 和从平台拿到的另几份（OpenFrp 的用户密钥）。新建、导入的隧道各自存的 frpc 凭据就是其中的用户密钥或访问密钥。
func (s *Service) secretsOf(c cred) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []string{c.value}
	for _, p := range []string{OpenFrp, NatFrp} {
		out = append(out, s.acct[p].seen...)
		if v, _, err := s.currentLocked(p); err == nil && v != "" {
			out = append(out, v)
		}
	}
	return out
}

// ---------- 缓存 ----------

// 界面会轮询、用户会连点刷新，同一样东西在这么久里只向平台要一次（同一时刻的几个请求也只发一个）。
// 带 refresh 的请求把时限缩到 refreshFloor：刷新按钮点了有用，连点也打不到平台上去。
// 新建、导入、连平台一起删要看平台现在的样子，时限为 0：结果一定来自这次调用开始以后才向平台发出的请求，
// 不用缓存里的，也不等更早发出、还没回来的那一次（同一平台同时只许一个写在途，见 beginWrite）。
const (
	ttlUser      = 30 * time.Second
	ttlNodes     = 60 * time.Second
	ttlTunnels   = 15 * time.Second
	refreshFloor = 5 * time.Second
)

type cacheEntry struct {
	gen  uint64
	at   time.Time
	done chan struct{} // 取完时关闭
	val  any
	err  error
}

// cached 取这家平台的 what（user、nodes、tunnels）。
//   - ttl > 0（界面的读）：代际号对得上、没过 ttl 的直接用；正在取的就等它，合用这一次在途的读；都没有就取一次。
//   - ttl == 0（要看平台现在的样子）：自己取一次，不用缓存里的、不等更早发出去的；取到的照样放进缓存给后面的读用。
//
// 取数用的上下文不随哪一个调用方取消：几个调用方合用一次取时，头一个页面关掉不连累后面的（每个请求仍有自己的时限）。
// 每个调用方各自等，自己的 ctx 取消了就先回去。取失败的不留（下次再取）。
func (s *Service) cached(ctx context.Context, c cred, what string, ttl time.Duration, fetch func(context.Context) (any, error)) (any, error) {
	if err := ctx.Err(); err != nil { // 调用方已经取消：不换缓存里的条目、不白发请求
		return nil, err
	}
	key := c.provider + "/" + what
	s.mu.Lock()
	e := s.cache[key]
	reuse := ttl > 0 && e != nil && e.gen == c.gen
	if reuse {
		select {
		case <-e.done:
			reuse = e.err == nil && s.now().Sub(e.at) < ttl
		default: // 还在取：等它
		}
	}
	if !reuse {
		e = &cacheEntry{gen: c.gen, done: make(chan struct{})}
		s.cache[key] = e
		go s.fill(key, e, context.WithoutCancel(ctx), fetch)
	}
	s.mu.Unlock()
	select {
	case <-e.done:
		return e.val, e.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// fill 取一次，结果记进 e、通知等着的调用方。
func (s *Service) fill(key string, e *cacheEntry, ctx context.Context, fetch func(context.Context) (any, error)) {
	v, err := fetch(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	e.val, e.err, e.at = v, err, s.now()
	close(e.done)
	if err != nil && s.cache[key] == e {
		delete(s.cache, key)
	}
}

// dropCacheLocked 这家平台的缓存全部作废（账户换了、隧道列表变了）。调用方持有 s.mu。
func (s *Service) dropCacheLocked(p string) {
	for k := range s.cache {
		if strings.HasPrefix(k, p+"/") {
			delete(s.cache, k)
		}
	}
}

func ttlOf(ttl time.Duration, refresh bool) time.Duration {
	if refresh {
		return refreshFloor
	}
	return ttl
}

func (s *Service) user(ctx context.Context, c cred, ttl time.Duration) (*userInfo, error) {
	v, err := s.cached(ctx, c, "user", ttl, func(ctx context.Context) (any, error) {
		if c.provider == OpenFrp {
			return s.ofUser(ctx, c)
		}
		return s.nfUser(ctx, c)
	})
	if err != nil {
		return nil, err
	}
	return v.(*userInfo), nil
}

func (s *Service) nodes(ctx context.Context, c cred, ttl time.Duration) ([]Node, error) {
	v, err := s.cached(ctx, c, "nodes", ttl, func(ctx context.Context) (any, error) {
		if c.provider == OpenFrp {
			return s.ofNodes(ctx, c)
		}
		return s.nfNodes(ctx, c)
	})
	if err != nil {
		return nil, err
	}
	return v.([]Node), nil
}

func (s *Service) tunnels(ctx context.Context, c cred, ttl time.Duration) ([]PlatformTunnel, error) {
	v, err := s.cached(ctx, c, "tunnels", ttl, func(ctx context.Context) (any, error) {
		if c.provider == OpenFrp {
			return s.ofProxies(ctx, c)
		}
		// 樱花的节点只用来拼节点名和连接地址：取不到时隧道照样给，这两项留空
		n, err := s.nodes(ctx, c, ttlNodes)
		if err != nil {
			n = nil
		}
		return s.nfTunnels(ctx, c, n)
	})
	if err != nil {
		return nil, err
	}
	return v.([]PlatformTunnel), nil
}

// ---------- 给界面的三样读 ----------

// beginRead 拍下凭据，准备一次要联网的读。
func (s *Service) beginRead(p string) (cred, error) {
	if !knownProvider(p) {
		return cred{}, errUnknownProvider(p)
	}
	return s.credOf(p)
}

// settle 读回来以后账户还是那个：断开、更换以后在途的结果作废。
func (s *Service) settle(c cred) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.sameAccountLocked(c) {
		return errAccountChanged(c.provider)
	}
	return nil
}

// Overview 账户概览（联网，有缓存，见 ttlUser）。
func (s *Service) Overview(ctx context.Context, p string, refresh bool) (*Overview, error) {
	c, err := s.beginRead(p)
	if err != nil {
		return nil, err
	}
	u, err := s.user(ctx, c, ttlOf(ttlUser, refresh))
	if err != nil {
		return nil, err
	}
	if err := s.settle(c); err != nil {
		return nil, err
	}
	o := &Overview{Provider: p, Account: c.mark, Name: u.name, Group: u.group, Tier: u.tier, TunnelLimit: u.tunnelLimit,
		Traffic: u.natTraffic, Sign: u.sign, Frozen: u.frozen}
	if p == OpenFrp {
		left := u.trafficLeftMiB
		o.TrafficLeftMiB = &left
	}
	if n, ok := s.localCount(p); ok {
		o.TunnelsLocal = &n
	}
	// 平台上的条数用隧道列表的缓存（时限同用户信息），取不到就为 null：不为这个数让概览失败，也不让每次取概览都多打一次平台
	if ts, err := s.tunnels(ctx, c, ttlOf(ttlUser, refresh)); err == nil {
		n := len(ts)
		o.TunnelsOnPlatform = &n
	}
	if err := s.settle(c); err != nil {
		return nil, err
	}
	return o, nil
}

// localCount 本机隧道列表里这一家的条数；列表读不出来时 ok 为 false。
func (s *Service) localCount(p string) (int, bool) {
	if s.tun == nil || s.tun.LoadErr() != nil {
		return 0, false
	}
	n := 0
	for _, t := range s.tun.List() {
		if t.Provider == p {
			n++
		}
	}
	return n, true
}

// Nodes 节点列表，按这个用户算好能不能用（联网，有缓存，见 ttlNodes）。
func (s *Service) Nodes(ctx context.Context, p string, refresh bool) ([]Node, error) {
	c, err := s.beginRead(p)
	if err != nil {
		return nil, err
	}
	u, err := s.user(ctx, c, ttlUser)
	if err != nil {
		return nil, err
	}
	ns, err := s.nodes(ctx, c, ttlOf(ttlNodes, refresh))
	if err != nil {
		return nil, err
	}
	if err := s.settle(c); err != nil {
		return nil, err
	}
	out := slices.Clone(ns)
	for i := range out {
		out[i].Block = nodeBlock(p, out[i], u)
	}
	return out, nil
}

// PlatformTunnels 平台上已经建好的隧道，标出哪几条已经导入本机（联网，有缓存，见 ttlTunnels）。
func (s *Service) PlatformTunnels(ctx context.Context, p string, refresh bool) ([]PlatformTunnel, error) {
	c, err := s.beginRead(p)
	if err != nil {
		return nil, err
	}
	return s.platformTunnels(ctx, c, refresh)
}

func (s *Service) platformTunnels(ctx context.Context, c cred, refresh bool) ([]PlatformTunnel, error) {
	ts, err := s.tunnels(ctx, c, ttlOf(ttlTunnels, refresh))
	if err != nil {
		return nil, err
	}
	if err := s.settle(c); err != nil {
		return nil, err
	}
	out := append([]PlatformTunnel{}, ts...)
	local, ok := s.importedIDs(c.provider)
	for i := range out {
		if ok {
			id := local[out[i].ProxyID]
			out[i].Imported = &id
		}
	}
	return out, nil
}

// PlatformList 是当前账户的隧道和该账户下查不到的本机隧道编号。
type PlatformList struct {
	Provider string           `json:"provider"`
	Account  string           `json:"account"`
	Tunnels  []PlatformTunnel `json:"tunnels"`
	Missing  []string         `json:"missing"` // 本机列表不可读时为 null
}

func (s *Service) PlatformList(ctx context.Context, p string, refresh bool) (*PlatformList, error) {
	c, err := s.beginRead(p)
	if err != nil {
		return nil, err
	}
	// 只用发起读取前已有的记录判断缺失，避免把途中刚创建或导入的隧道标为未找到。
	// Imported 仍按读完时的本机列表填写，避免重复导入。
	var before []tunnel.Status
	readable := s.tun != nil && s.tun.LoadErr() == nil
	if readable {
		before = s.tun.List()
	}
	ts, err := s.platformTunnels(ctx, c, refresh)
	if err != nil {
		return nil, err
	}
	out := &PlatformList{Provider: p, Account: c.mark, Tunnels: ts}
	if readable {
		present := make(map[int]bool, len(ts))
		for _, t := range ts {
			if id, ok := tunnel.ParseProxyID(t.ProxyID); ok {
				present[id] = true
			}
		}
		out.Missing = []string{}
		for _, t := range before {
			if id, ok := tunnel.ParseProxyID(t.ProxyID); t.Provider == p && ok && !present[id] {
				out.Missing = append(out.Missing, t.ID)
			}
		}
	}
	return out, nil
}

// importedIDs 本机隧道列表里这一家的平台隧道编号 → 本机的隧道编号；列表读不出来时 ok 为 false。
func (s *Service) importedIDs(p string) (map[string]string, bool) {
	if s.tun == nil || s.tun.LoadErr() != nil {
		return nil, false
	}
	m := map[string]string{}
	for _, t := range s.tun.List() {
		// 键是规范成十进制的编号（平台给的就是这种写法）：老版本留下的记录可能带前导零或空白
		if id, ok := tunnel.ParseProxyID(t.ProxyID); t.Provider == p && ok {
			m[strconv.Itoa(id)] = t.ID
		}
	}
	return m, true
}
