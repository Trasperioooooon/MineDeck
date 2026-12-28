package frpacct

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"strconv"
	"strings"
	"unicode/utf8"

	"minedeck/internal/app"
	"minedeck/internal/msg"
	"minedeck/internal/tunnel"
)

// CreateRequest 在平台上新建一条隧道、落进本机的隧道列表。
type CreateRequest struct {
	Provider  string
	Node      int    // 节点 ID（见 Nodes）
	LocalPort int    // 本地端口：服务器的端口（语音隧道是 Simple Voice Chat 的端口）
	Purpose   string // game（默认，TCP）或 voice（UDP）
	Bound     string // 绑定到哪台服务器（实例名），可以为空
	NameHint  string // 隧道名的提示，只取其中的字母、数字（平台的隧道名不支持中文），可以为空
	// PublicGame 樱花：公开招人的服务器（发到论坛、服务器列表、群里招人），平台规定只能用公开游戏节点
	PublicGame bool
	// NonLocal 与 CheckAllowedPort：非本机请求必须验证端口非特权/非 MineDeck 端口且命中已登记实例端口
	NonLocal         bool            `json:"-"`
	CheckAllowedPort func(int) error `json:"-"`
}

// ImportRequest 把平台上已经建好的一条隧道导入本机的隧道列表。
type ImportRequest struct {
	Provider  string
	ProxyID   string // 平台上的隧道 ID（见 PlatformTunnels）
	Purpose   string // game（默认，要 TCP 隧道）或 voice（要 UDP 隧道）
	Bound     string
	LocalPort int // 给了就核对平台上这条的本地端口和它一样（服务器的端口）
	// NonLocal 与 CheckAllowedPort：非本机请求必须验证平台返回的 localIp 与 localPort
	NonLocal         bool            `json:"-"`
	CheckAllowedPort func(int) error `json:"-"`
}

// DeleteResult 连平台一起删的结果：deleted 平台上的那条也删了；missing 当前连接的账户下没有这条，只删了本机记录。
type DeleteResult struct {
	Platform string `json:"platform"`
}

// purposeOf 用途换成隧道包的写法和平台上的隧道类型。
func purposeOf(p string) (purpose, proto string, err error) {
	switch strings.TrimSpace(p) {
	case "", tunnel.PurposeGame:
		return tunnel.PurposeGame, "tcp", nil
	case tunnel.PurposeVoice:
		return tunnel.PurposeVoice, "udp", nil
	}
	return "", "", newErr(400, fmt.Sprintf("未知的用途：%q（可选 game 游戏、voice 语音）", clipText(p, 20)), nil)
}

// checkLocalPort 本地端口要合法，而且不能是 MineDeck 自己的网页/管理端口：经 frpc 转发进来的请求在 MineDeck 看来都来自本机，
// 网页端口映射到公网，就等于把管理界面摆到了公网上。
func (s *Service) checkLocalPort(port int) error {
	if port < 1 || port > 65535 {
		return messageError(400, msg.New("network.tunnel.port", nil, "本地端口要在 1 到 65535 之间"), nil)
	}
	if s.webPort > 0 && port == s.webPort {
		return messageError(400, msg.Sprintf("network.tunnel.webPort", msg.Args{"port": msg.ID(port)}, "本地端口 %d 是 MineDeck 自己的网页端口，不能映射到公网：要填的是 Minecraft 服务器的端口", port), nil)
	}
	if lp := app.LocalAdminPort(); lp > 0 && port == lp {
		return messageError(400, msg.Sprintf("network.tunnel.reserved", msg.Args{"port": msg.ID(port)}, "本地端口 %d 是 MineDeck 自己的本机管理端口，不能映射到公网", port), nil)
	}
	return nil
}

// checkNonLocalTarget 非本机隧道目标端口守卫：禁止任意内网地址、1-1023 特权端口、MineDeck 自身端口及未关联实例端口。
func (s *Service) checkNonLocalTarget(localIP string, port int, checkPort func(int) error) error {
	if err := tunnel.CheckNonLocalIP(localIP); err != nil {
		return newErr(403, err.Error(), nil)
	}
	if port < 1024 || port > 65535 {
		return messageError(403, msg.Sprintf("network.tunnel.remote", msg.Args{"port": msg.ID(port)}, "非本机请求禁止映射系统特权或无效本地端口 %d（只允许 1024 到 65535）", port), nil)
	}
	if s.webPort > 0 && port == s.webPort {
		return messageError(403, msg.Sprintf("network.tunnel.restricted", msg.Args{"port": msg.ID(port)}, "本地端口 %d 是 MineDeck 自己的网页端口，不能映射到公网", port), nil)
	}
	if lp := app.LocalAdminPort(); lp > 0 && port == lp {
		return messageError(403, msg.Sprintf("network.tunnel.inUse", msg.Args{"port": msg.ID(port)}, "本地端口 %d 是 MineDeck 自己的本机管理端口，不能映射到公网", port), nil)
	}
	if checkPort != nil {
		if err := checkPort(port); err != nil {
			return newErr(403, err.Error(), err)
		}
	}
	return nil
}

// VerifyPlatformTunnelNonLocal 在 Linux 远程管理启动或开启跟随平台隧道前，实时向平台核验该隧道当前的
// local_ip 与 local_port，防止导入后在平台后台篡改目标地址或端口绕过端口守卫。
func (s *Service) VerifyPlatformTunnelNonLocal(ctx context.Context, provider, proxyID string, checkPort func(int) error) error {
	p := strings.ToLower(strings.TrimSpace(provider))
	if !knownProvider(p) {
		return errUnknownProvider(p)
	}
	id, ok := tunnel.ParseProxyID(proxyID)
	if !ok {
		return newErr(403, "平台隧道编号无效，远程管理无法核验目标端口", nil)
	}
	c, err := s.beginRead(p)
	if err != nil {
		return newErr(403, "远程管理操作平台隧道前须连接对应穿透账户并实时核验目标端口："+err.Error(), err)
	}
	ts, err := s.tunnels(ctx, c, 0)
	if err != nil {
		return newErr(403, "远程管理操作平台隧道前须连接对应穿透账户并实时核验目标端口："+err.Error(), err)
	}
	if err := s.settle(c); err != nil {
		return newErr(403, "远程管理操作平台隧道前须连接对应穿透账户并实时核验目标端口："+err.Error(), err)
	}
	pid := strconv.Itoa(id)
	for i := range ts {
		if ts[i].ProxyID == pid {
			if ts[i].Banned != "" {
				if ts[i].BannedReason == "" {
					return messageError(403, msg.New("network.tunnel.bannedExisting", nil, "这条平台隧道已被封禁"), nil)
				}
				return messageError(403, msg.Sprintf("network.tunnel.bannedReason", msg.Args{"reason": ts[i].bannedDetail()}, "这条平台隧道已被封禁：%s", ts[i].BannedReason), nil)
			}
			return s.checkNonLocalTarget(ts[i].LocalIP, ts[i].LocalPort, checkPort)
		}
	}
	return newErr(403, "当前穿透账户下找不到这条隧道，远程管理无法核验本地目标端口", nil)
}

func checkBound(b string) (string, error) {
	b = strings.TrimSpace(b)
	if utf8.RuneCountInString(b) > 100 {
		return "", messageError(400, msg.New("network.tunnel.name", nil, "服务器名称太长"), nil)
	}
	return b, nil
}

// localReady 本机的隧道列表这会儿存得进去：tunnels.json 在却没读出来时，新建、导入一律先拒绝，不去动平台。
func (s *Service) localReady() error {
	if s.tun == nil {
		return messageError(500, msg.New("network.tunnel.manager", nil, "隧道管理还没准备好"), nil)
	}
	if err := s.tun.LoadErr(); err != nil {
		return newErr(503, err.Error(), err)
	}
	return nil
}

// beginWrite 拍下凭据，占住这家平台：同一平台同时只许一个新建、导入或连平台一起删在途
// （连点不会建出两条，同一条连点两次删除也不会两个都走到平台）。
func (s *Service) beginWrite(p string) (cred, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[p] {
		return cred{}, nil, messageError(409, msg.Sprintf("network.tunnel.processing", msg.Args{"provider": providerArg(p)}, "正在处理另一条 %s 隧道（新建、导入或删除），请等它完成", platformName(p)), nil)
	}
	c, err := s.credLocked(p)
	if err != nil {
		return cred{}, nil, err
	}
	s.busy[p] = true
	return c, func() {
		s.mu.Lock()
		delete(s.busy, p)
		s.mu.Unlock()
	}, nil
}

// CreateTunnel 在平台上新建一条隧道，落进本机的隧道列表（凭据和平台的隧道编号按 internal/tunnel 现在认的方式存：
// OpenFrp 存用户密钥，樱花存访问密钥；「跟随服务器启动」一律关）。返回本机列表里的那一条（不带凭据）。
// 平台上建好了却没落进本机时返回 *OnPlatformError。不依赖 HTTP：以后新建服务器的任务这类调用方也会直接用它。
// 取消：向平台发出新建请求之前（校验、取用户信息和节点），ctx 取消了就停下、什么都不建；发出以后这个请求和后面的
// 找回编号、存进本机不随 ctx 取消，做完为止（每个请求仍有自己的时限）。
func (s *Service) CreateTunnel(ctx context.Context, r CreateRequest) (tunnel.Status, error) {
	what := msg.New("network.tunnel.missing", nil, "已取消，没有在平台上新建隧道")
	p := r.Provider
	if !knownProvider(p) {
		return tunnel.Status{}, errUnknownProvider(p)
	}
	purpose, proto, err := purposeOf(r.Purpose)
	if err != nil {
		return tunnel.Status{}, err
	}
	if r.Node <= 0 {
		return tunnel.Status{}, messageError(400, msg.New("network.tunnel.node", nil, "请先选择节点"), nil)
	}
	if r.NonLocal {
		if err := s.checkNonLocalTarget("127.0.0.1", r.LocalPort, r.CheckAllowedPort); err != nil {
			return tunnel.Status{}, err
		}
	}
	if err := s.checkLocalPort(r.LocalPort); err != nil {
		return tunnel.Status{}, err
	}
	bound, err := checkBound(r.Bound)
	if err != nil {
		return tunnel.Status{}, err
	}
	if err := s.localReady(); err != nil {
		return tunnel.Status{}, err
	}
	c, done, err := s.beginWrite(p)
	if err != nil {
		return tunnel.Status{}, err
	}
	defer done()

	u, err := s.user(ctx, c, 0)
	if err != nil {
		return tunnel.Status{}, orCanceled(ctx, err, what)
	}
	nodes, err := s.nodes(ctx, c, 0)
	if err != nil {
		return tunnel.Status{}, orCanceled(ctx, err, what)
	}
	var node Node
	found := false
	for _, n := range nodes {
		if n.ID == r.Node {
			node, found = n, true
			break
		}
	}
	switch {
	case !found:
		return tunnel.Status{}, messageError(400, msg.New("network.tunnel.noNode", nil, "平台上没有这个节点（可能已下线），请刷新节点列表"), nil)
	case nodeBlock(p, node, u) != "":
		return tunnel.Status{}, messageError(400, blockMessage(nodeBlock(p, node, u)), nil)
	case proto == "udp" && !node.UDP:
		return tunnel.Status{}, messageError(400, msg.New("network.tunnel.noUdp", nil, "这个节点不支持 UDP，建不了语音隧道"), nil)
	case proto == "tcp" && !node.tcp:
		return tunnel.Status{}, messageError(400, msg.New("network.tunnel.noTcp", nil, "这个节点不支持 TCP，建不了游戏隧道"), nil)
	case p == NatFrp && r.PublicGame && !node.PublicGame:
		return tunnel.Status{}, messageError(400, msg.New("network.tunnel.public", nil, "公开招人的服务器只能使用公开游戏节点（樱花穿透的规定）"), nil)
	}
	credential := c.value
	if p == OpenFrp {
		if credential = u.token; credential == "" {
			return tunnel.Status{}, messageError(502, msg.New("network.tunnel.noKey", nil, "OpenFrp 没有给出用户密钥，建不了隧道"), nil).withHint(hintPlatformBadMsg)
		}
	}

	if err := orCanceled(ctx, nil, what); err != nil {
		return tunnel.Status{}, err
	}
	wctx := context.WithoutCancel(ctx) // 从这里起向平台发出了写请求：页面关掉、任务取消也做完
	name := tunnelName(r.NameHint, r.LocalPort, purpose)
	var m made
	if p == OpenFrp {
		m, err = s.ofCreate(wctx, c, node, name, proto, r.LocalPort)
	} else {
		m, err = s.nfCreate(wctx, c, node, name, proto, r.LocalPort)
	}
	s.dropCache(p) // 平台上可能已经变了：不管本机那一步成没成，「已有隧道」和概览都要重新取
	if err != nil {
		return tunnel.Status{}, err
	}
	created := &OnPlatformError{Kind: OnPlatformCreated, Provider: p, ProxyID: m.id, Name: name, NodeID: node.ID}
	localName := disambiguateTunnelName(name, s.tun.List())
	return s.store(c, tunnel.Tunnel{Provider: p, Name: localName, Credential: credential, ProxyID: m.id, Bound: bound,
		PublicAddr: m.addr, Purpose: purpose, PlatformName: name, NodeID: node.ID, NodeName: node.Name}, created)
}

// findCreated 新建以后按名字和节点在平台的隧道列表里找回编号和连接地址。列表是这次才向平台要的（时限 0，见 cached），
// 不是新建之前就发出去的那一次。sure 为 true 表示平台说建成了：列不出来、找不到都按「建好了、取不回编号」报。
// sure 为 false 表示新建的结果不明：列不出来、列得出来却没有，都按「平台上可能已经有了」报——平台慢的时候可能稍后才处理完，
// 一次立刻的列表下不了「没建成」的结论。找到了就照常返回。
func (s *Service) findCreated(ctx context.Context, c cred, name string, nodeID int, sure bool, cause error) (made, error) {
	ts, err := s.tunnels(ctx, c, 0)
	if err == nil {
		for _, t := range ts {
			if t.Name == name && t.NodeID == nodeID {
				return made{id: t.ProxyID, addr: t.Address}, nil // 编号和平台给的连接地址
			}
		}
	}
	e := &OnPlatformError{Provider: c.provider, Name: name, NodeID: nodeID, cause: err}
	switch {
	case sure && err != nil:
		// 同 maybe：不接底层那句「请检查网络后重试」，平台上已经有了，引到「已有隧道」（见 hintOnPlatform）
		e.Code, e.Kind = 502, OnPlatformCreatedNoID
		e.setMessage(msg.Sprintf("network.tunnel.created", msg.Args{"provider": providerArg(c.provider)}, "隧道已经在 %s 上建好，但回头去列平台上的隧道没列出来，没能取回它的编号", platformName(c.provider)))
	case sure:
		e.Code, e.Kind = 502, OnPlatformCreatedNoID
		e.setMessage(msg.Sprintf("network.tunnel.exists", msg.Args{"provider": providerArg(c.provider)}, "隧道已经在 %s 上建好，但平台的隧道列表里暂时找不到它", platformName(c.provider)))
	default:
		// 不接底层那句「请检查网络后重试」：这时不该让人直接再建一次
		e.Code, e.Kind = 504, OnPlatformMaybe
		if err != nil {
			e.setMessage(msg.Sprintf("network.tunnel.check", msg.Args{"provider": providerArg(c.provider)}, "没能确认隧道有没有在 %s 上建好（新建的请求发出去了，没有等到确定的回音，回头去列平台上的隧道也没列出来）：请稍后到「已有隧道」里查看，没有再重建", platformName(c.provider)))
		} else {
			e.setMessage(msg.Sprintf("network.tunnel.retry", msg.Args{"provider": providerArg(c.provider)}, "没能确认隧道有没有在 %s 上建好（新建的请求发出去了，没有等到确定的回音，回头去列，列表里暂时没有它）：请稍后到「已有隧道」里查看，没有再重建", platformName(c.provider)))
		}
		if e.cause == nil {
			e.cause = cause
		}
	}
	return made{}, e
}

// store 把隧道落进本机列表。拍下凭据以后账户被断开或换了时不存（不把用户刚断开的凭据又存回去）。
// created 不为 nil 表示平台上的那条是这次新建的：存不进去时报 *OnPlatformError，让界面分得出「平台上已经有了」。
func (s *Service) store(c cred, t tunnel.Tunnel, created *OnPlatformError) (tunnel.Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.sameAccountLocked(c) {
		if created != nil {
			created.Code = 409
			created.setMessage(msg.Sprintf("network.tunnel.account", msg.Args{"provider": providerArg(c.provider)}, "%s 账户在这期间被断开或更换了：隧道已经在平台上建好，没有存进 MineDeck", platformName(c.provider)))
			return tunnel.Status{}, created
		}
		return tunnel.Status{}, errAccountChanged(c.provider)
	}
	added, err := s.tun.Add(t)
	if err != nil {
		if created != nil {
			created.Code, created.cause = tunnelErrCode(err), err
			detail := maskSecrets(err.Error(), t.Credential, c.value)
			created.setMessage(msg.Sprintf("network.tunnel.conflict", msg.Args{"provider": providerArg(c.provider), "error": detail}, "隧道已经在 %s 上建好，但没能存进 MineDeck：%s", platformName(c.provider), detail))
			return tunnel.Status{}, created
		}
		return tunnel.Status{}, newErr(tunnelErrCode(err), maskSecrets(err.Error(), t.Credential, c.value), err)
	}
	s.dropCacheLocked(c.provider) // 「已有隧道」里的已导入标记、概览里的已用条数跟着变
	for _, st := range s.tun.List() {
		if st.ID == added.ID {
			return st, nil
		}
	}
	// 刚存进去、列表里一时找不到（被别处删了）：照 Add 返回的那份给（它已经清掉了凭据），凭据是这次存的那份
	return tunnel.Status{Tunnel: *added, HasCredential: t.Credential != ""}, nil
}

// tunnelErrCode 隧道包报的错用什么状态码：读不出来 503、写不进去 500，别的（填错了）400。
func tunnelErrCode(err error) int {
	var le *tunnel.LoadError
	var se *tunnel.SaveError
	switch {
	case errors.As(err, &le):
		return 503
	case errors.As(err, &se):
		return 500
	}
	return 400
}

// ImportTunnel 把平台上已经建好的一条隧道导入本机的隧道列表。核对：在当前连接的账户下、类型和用途对得上、
// 本地端口对得上（给了的话）、不是 MineDeck 的网页端口、本机还没导入过。「跟随服务器启动」一律关。
// 导入不改平台：存进本机之前 ctx 取消了都停下。
func (s *Service) ImportTunnel(ctx context.Context, r ImportRequest) (tunnel.Status, error) {
	what := msg.New("network.tunnel.importSkipped", nil, "已取消，没有导入")
	p := r.Provider
	if !knownProvider(p) {
		return tunnel.Status{}, errUnknownProvider(p)
	}
	purpose, proto, err := purposeOf(r.Purpose)
	if err != nil {
		return tunnel.Status{}, err
	}
	id, ok := tunnel.ParseProxyID(r.ProxyID) // 同 internal/tunnel 认的写法
	if !ok {
		return tunnel.Status{}, messageError(400, msg.New("network.tunnel.invalid", nil, "隧道 ID 须为正整数，不能带正负号"), nil)
	}
	if r.LocalPort != 0 {
		if r.NonLocal {
			if err := s.checkNonLocalTarget("127.0.0.1", r.LocalPort, r.CheckAllowedPort); err != nil {
				return tunnel.Status{}, err
			}
		}
		if err := s.checkLocalPort(r.LocalPort); err != nil { // 同新建：合法、不是 MineDeck 自己的网页端口
			return tunnel.Status{}, err
		}
	}
	bound, err := checkBound(r.Bound)
	if err != nil {
		return tunnel.Status{}, err
	}
	if err := s.localReady(); err != nil {
		return tunnel.Status{}, err
	}
	c, done, err := s.beginWrite(p)
	if err != nil {
		return tunnel.Status{}, err
	}
	defer done()
	pid := strconv.Itoa(id)
	for _, st := range s.tun.List() {
		// 按解析出来的数字比：老版本留下的记录可能带前导零或空白
		if lid, ok := tunnel.ParseProxyID(st.ProxyID); st.Provider == p && ok && lid == id {
			return tunnel.Status{}, messageError(409, msg.Sprintf("network.tunnel.duplicate", msg.Args{"tunnelName": st.Name}, "这条隧道已经导入过了（MineDeck 里叫「%s」）", st.Name), nil)
		}
	}
	ts, err := s.tunnels(ctx, c, 0)
	if err != nil {
		return tunnel.Status{}, orCanceled(ctx, err, what)
	}
	var pt *PlatformTunnel
	for i := range ts {
		if ts[i].ProxyID == pid {
			pt = &ts[i]
			break
		}
	}
	switch {
	case pt == nil:
		return tunnel.Status{}, messageError(404, msg.New("network.tunnel.notFound", nil, "平台上没有这条隧道（可能已经删除，或属于别的账户），请刷新隧道列表"), nil)
	case pt.Banned != "":
		if pt.BannedReason == "" {
			return tunnel.Status{}, messageError(400, msg.New("network.tunnel.banned", nil, "这条隧道已被平台封禁"), nil)
		}
		return tunnel.Status{}, messageError(400, msg.Sprintf("network.tunnel.used", msg.Args{"reason": pt.bannedDetail()}, "这条隧道已被平台封禁：%s", pt.BannedReason), nil)
	case pt.Type != proto && proto == "tcp":
		return tunnel.Status{}, messageError(400, msg.Sprintf("network.tunnel.udp", msg.Args{"protocol": strings.ToUpper(pt.Type)}, "这是一条 %s 隧道，游戏联机要用 TCP 隧道", strings.ToUpper(pt.Type)), nil)
	case pt.Type != proto:
		return tunnel.Status{}, messageError(400, msg.Sprintf("network.tunnel.voice", msg.Args{"protocol": strings.ToUpper(pt.Type)}, "这是一条 %s 隧道，语音要用 UDP 隧道", strings.ToUpper(pt.Type)), nil)
	case r.LocalPort != 0 && pt.LocalPort != r.LocalPort:
		return tunnel.Status{}, messageError(400, msg.Sprintf("network.tunnel.mismatch", msg.Args{"tunnelPort": msg.ID(pt.LocalPort), "serverPort": msg.ID(r.LocalPort), "targetPort": msg.ID(r.LocalPort)}, "平台上这条隧道的本地端口是 %d，和服务器端口 %d 不一致；请先在平台把本地端口改成 %d", pt.LocalPort, r.LocalPort, r.LocalPort), nil)
	}
	if r.NonLocal {
		if err := s.checkNonLocalTarget(pt.LocalIP, pt.LocalPort, r.CheckAllowedPort); err != nil {
			return tunnel.Status{}, err
		}
	}
	if s.webPort > 0 && pt.LocalPort == s.webPort {
		return tunnel.Status{}, messageError(400, msg.Sprintf("network.tunnel.webConflict", msg.Args{"port": msg.ID(pt.LocalPort)}, "平台上这条隧道的本地端口 %d 是 MineDeck 自己的网页端口，不能映射到公网", pt.LocalPort), nil)
	}
	if lp := app.LocalAdminPort(); lp > 0 && pt.LocalPort == lp {
		return tunnel.Status{}, messageError(400, msg.Sprintf("network.tunnel.localConflict", msg.Args{"port": msg.ID(pt.LocalPort)}, "平台上这条隧道的本地端口 %d 是 MineDeck 自己的本机管理端口，不能映射到公网", pt.LocalPort), nil)
	}
	credential := c.value
	if p == OpenFrp {
		u, err := s.user(ctx, c, 0) // 同新建：用户密钥现取，不用缓存里的
		if err != nil {
			return tunnel.Status{}, orCanceled(ctx, err, what)
		}
		if credential = u.token; credential == "" {
			return tunnel.Status{}, messageError(502, msg.New("network.tunnel.missingKey", nil, "OpenFrp 没有给出用户密钥，导入不了隧道"), nil).withHint(hintPlatformBadMsg)
		}
	}
	name := clipText(strings.TrimSpace(pt.Name), 30)
	if name == "" {
		name = platformName(p) + " " + pid
	}
	name = disambiguateTunnelName(name, s.tun.List())
	if err := orCanceled(ctx, nil, what); err != nil {
		return tunnel.Status{}, err
	}
	return s.store(c, tunnel.Tunnel{Provider: p, Name: name, Credential: credential, ProxyID: pid, Bound: bound,
		PublicAddr: pt.Address, Purpose: purpose, PlatformName: pt.Name, NodeID: pt.NodeID, NodeName: pt.NodeName}, nil)
}

// disambiguateTunnelName 确保导入或新建的隧道名不超过 30 字且不与现有本地隧道重名（不分大小写）。
func disambiguateTunnelName(base string, list []tunnel.Status) string {
	base = clipText(strings.TrimSpace(base), 30)
	if base == "" {
		base = "隧道"
	}
	taken := func(cand string) bool {
		for _, st := range list {
			if strings.EqualFold(strings.TrimSpace(st.Name), cand) {
				return true
			}
		}
		return false
	}
	if !taken(base) {
		return base
	}
	for n := 2; n < 1000; n++ {
		suf := fmt.Sprintf(" (%d)", n)
		cand := clipText(base, max(1, 30-len([]rune(suf)))) + suf
		if !taken(cand) {
			return cand
		}
	}
	return base
}

// DeleteWithPlatform 删除本机的一条隧道，连平台上的那条一起删。先查本机这条能不能删（列表读得出来、在、不在运行），
// 再确认它在当前连接的账户下：在就先删平台上的（失败就停，本机记录不动），不在就只删本机记录（Platform 为 missing）。
// 平台上删了、本机却没删掉时返回 *PartialDeleteError。账户没连着时回 409，只删本机记录走 tunnel.delete。
// 和新建、导入共用「同一平台同时只许一个」（beginWrite）。取消：向平台发出删除请求之前 ctx 取消了就停下、什么都不删；
// 发出以后这个请求和后面的删本机记录不随 ctx 取消。
func (s *Service) DeleteWithPlatform(ctx context.Context, id string) (DeleteResult, error) {
	what := &msg.Message{Text: "已取消，什么都没有删"}
	if err := s.localReady(); err != nil {
		return DeleteResult{}, err
	}
	var st *tunnel.Status
	for _, t := range s.tun.List() {
		if t.ID == id {
			st = &t
			break
		}
	}
	switch {
	case st == nil:
		return DeleteResult{}, newErr(404, "隧道不存在", nil)
	case !knownProvider(st.Provider):
		return DeleteResult{}, newErr(400, "这条隧道不在 OpenFrp 或樱花穿透上，没有平台上的那一条可删", nil)
	}
	if err := s.busyLocally(id); err != nil {
		return DeleteResult{}, err
	}
	p := st.Provider
	c, done, err := s.beginWrite(p)
	if err != nil {
		return DeleteResult{}, err
	}
	defer done()
	res := DeleteResult{Platform: "missing"}
	pid, hasID := tunnel.ParseProxyID(st.ProxyID)
	onPlatform := false
	if hasID {
		ts, err := s.tunnels(ctx, c, 0)
		if err != nil {
			return DeleteResult{}, orCanceled(ctx, err, what)
		}
		for _, t := range ts {
			// 按解析出来的数字比：老版本留下的记录可能带前导零或空白，原样比会对不上
			if tid, ok := tunnel.ParseProxyID(t.ProxyID); ok && tid == pid {
				onPlatform = true
				break
			}
		}
	}
	// 平台列表回来以后、动平台或本机之前再看一次：调用方没取消；账户还是拍下的那个（这期间断开、换了的，
	// 拿着旧凭据去删不对，「平台上没有」也说明不了新账户下有没有）；隧道没被启动
	if err := orCanceled(ctx, nil, what); err != nil {
		return DeleteResult{}, err
	}
	if err := s.settle(c); err != nil {
		return DeleteResult{}, err
	}
	if err := s.busyLocally(id); err != nil {
		return DeleteResult{}, err
	}
	if onPlatform {
		wctx := context.WithoutCancel(ctx) // 从这里起向平台发出了删除请求：页面关掉也做完
		if p == OpenFrp {
			err = s.ofRemove(wctx, c, int64(pid))
		} else {
			err = s.nfDelete(wctx, c, int64(pid))
		}
		s.dropCache(p) // 平台上可能已经变了：不管成没成，都重新取
		// 删除的请求发出去了却没有确定的回音：不能当成确定没删
		if uncertainErr(err) {
			return DeleteResult{}, newErrHint(504, "没能确认 "+platformName(p)+" 上的这条隧道删掉没有（删除的请求发出去了，没有等到确定的回音）："+
				"平台上那条可能已经删了，MineDeck 里的记录还在", hintMaybeDeleted, err).withHint(hintMaybeDeletedMsg)
		}
		if err != nil {
			return DeleteResult{}, err
		}
		res.Platform = "deleted"
	}
	if err := s.tun.Delete(id); err != nil {
		if res.Platform == "deleted" {
			return DeleteResult{}, &PartialDeleteError{Code: tunnelErrCode(err), cause: err,
				msg: platformName(p) + " 上的隧道已经删除，但 MineDeck 里的这条没能删掉：" + err.Error()}
		}
		return DeleteResult{}, newErr(tunnelErrCode(err), err.Error(), err)
	}
	s.dropCache(p)
	return res, nil
}

// busyLocally 本机这条隧道在运行或正在启动时删不掉（说法就是 tunnel.Manager.Delete 的那两句）：连平台一起删之前查，
// 免得平台上的删了、本机的删不掉，稍后 frpc 又照着一条平台上已经没有的隧道起来。都不是时返回 nil。
// 两样由 CheckDelete 在同一次加锁里查，不分开问（见它的说明）。
func (s *Service) busyLocally(id string) error {
	if err := s.tun.CheckDelete(id); err != nil {
		return newErr(400, err.Error(), nil)
	}
	return nil
}

// dropCache 同 dropCacheLocked，自己拿锁。
func (s *Service) dropCache(p string) {
	s.mu.Lock()
	s.dropCacheLocked(p)
	s.mu.Unlock()
}

// orCanceled 还没向平台发出写请求时用：ctx 取消了就报「已取消，…」（错误链上认得出 context.Canceled），没取消就原样返回 err。
func orCanceled(ctx context.Context, err error, what *msg.Message) error {
	if cerr := ctx.Err(); cerr != nil {
		if what.ID == "" {
			return newErr(400, what.Text, cerr)
		}
		return messageError(400, what, cerr)
	}
	return err
}

// maxTunnelName 新建隧道的名字最长几个字符。两家文档都没写名字的规矩（只说 OpenFrp 不支持中文），名字越长越可能被拒，
// 而名字是 MineDeck 拼的、用户改不了，所以取得短一些（要真账号核对，见接口笔记）。
const maxTunnelName = 20

// tunnelName 新建隧道的名字：总长不超过 maxTunnelName，以字母开头，只用小写字母、数字和下划线。
// 写法是「提示_本地端口_4 位随机字符」，语音的在提示后面加 _voice；提示取 hint 里的字母和数字（别的换成下划线、
// 去掉开头的数字和下划线），放不下的截掉，没有就用 mc。OpenFrp 新建以后要按名字找回编号，所以带上随机字符，免得和账户里已有的撞上。
func tunnelName(hint string, port int, purpose string) string {
	suffix := fmt.Sprintf("_%d_%s", port, randSuffix(4)) // 端口最多 5 位：最长 11 个字符
	tag := ""
	if purpose == tunnel.PurposeVoice {
		tag = "_voice"
	}
	room := maxTunnelName - len(suffix) - len(tag) // 最少还有 3 个字符，放得下 mc
	var b strings.Builder
	for _, r := range strings.ToLower(hint) {
		switch {
		case r >= 'a' && r <= 'z' || (r >= '0' && r <= '9') && b.Len() > 0:
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "_"):
			b.WriteByte('_')
		}
	}
	base := b.String()
	if len(base) > room {
		base = base[:room]
	}
	if base = strings.Trim(base, "_"); base == "" {
		base = "mc"
	}
	return base + tag + suffix
}

const suffixChars = "abcdefghijkmnpqrstuvwxyz23456789"

func randSuffix(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = suffixChars[int(b[i])%len(suffixChars)]
	}
	return string(b)
}

// pickPort OpenFrp 新建时的远程端口：节点限了范围就在范围里挑，没限就在 20000～60000 里挑（界面不让人填）。
func pickPort(r []int) int {
	lo, hi := 20000, 60000
	if len(r) == 2 {
		lo, hi = r[0], r[1]
	}
	return lo + mrand.IntN(hi-lo+1)
}
