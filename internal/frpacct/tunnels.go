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
}

// ImportRequest 把平台上已经建好的一条隧道导入本机的隧道列表。
type ImportRequest struct {
	Provider  string
	ProxyID   string // 平台上的隧道 ID（见 PlatformTunnels）
	Purpose   string // game（默认，要 TCP 隧道）或 voice（要 UDP 隧道）
	Bound     string
	LocalPort int // 给了就核对平台上这条的本地端口和它一样（服务器的端口）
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

// checkLocalPort 本地端口要合法，而且不能是 MineDeck 自己的网页端口：经 frpc 转发进来的请求在 MineDeck 看来都来自本机，
// 网页端口映射到公网，就等于把管理界面摆到了公网上。
func (s *Service) checkLocalPort(port int) error {
	if port < 1 || port > 65535 {
		return newErr(400, "本地端口要在 1 到 65535 之间", nil)
	}
	if s.webPort > 0 && port == s.webPort {
		return newErr(400, fmt.Sprintf("本地端口 %d 是 MineDeck 自己的网页端口，不能映射到公网：要填的是 Minecraft 服务器的端口", port), nil)
	}
	return nil
}

func checkBound(b string) (string, error) {
	b = strings.TrimSpace(b)
	if utf8.RuneCountInString(b) > 100 {
		return "", newErr(400, "服务器名称太长", nil)
	}
	return b, nil
}

// localReady 本机的隧道列表这会儿存得进去：tunnels.json 在却没读出来时，新建、导入一律先拒绝，不去动平台。
func (s *Service) localReady() error {
	if s.tun == nil {
		return newErr(500, "隧道管理还没准备好", nil)
	}
	if err := s.tun.LoadErr(); err != nil {
		return newErr(503, err.Error(), err)
	}
	return nil
}

// beginWrite 拍下凭据，占住这家平台：同一平台同时只许一个新建或导入在途（连点不会建出两条）。
func (s *Service) beginWrite(p string) (cred, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[p] {
		return cred{}, nil, newErr(409, "正在新建或导入另一条 "+platformName(p)+" 隧道，请等它完成", nil)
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
// 平台上建好了却没落进本机时返回 *OnPlatformError。不经 HTTP 的调用方（比如新建服务器的任务）也用它。
func (s *Service) CreateTunnel(ctx context.Context, r CreateRequest) (tunnel.Status, error) {
	ctx = context.WithoutCancel(ctx) // 发出去就做完：页面关掉、请求断开也不半途而废（每个请求仍有自己的时限）
	p := r.Provider
	if !knownProvider(p) {
		return tunnel.Status{}, errUnknownProvider(p)
	}
	purpose, proto, err := purposeOf(r.Purpose)
	if err != nil {
		return tunnel.Status{}, err
	}
	if r.Node <= 0 {
		return tunnel.Status{}, newErr(400, "请先选择节点", nil)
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
		return tunnel.Status{}, err
	}
	nodes, err := s.nodes(ctx, c, 0)
	if err != nil {
		return tunnel.Status{}, err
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
		return tunnel.Status{}, newErr(400, "平台上没有这个节点（可能已下线），请刷新节点列表", nil)
	case nodeBlock(p, node, u) != "":
		return tunnel.Status{}, newErr(400, blockText(nodeBlock(p, node, u)), nil)
	case proto == "udp" && !node.UDP:
		return tunnel.Status{}, newErr(400, "这个节点不支持 UDP，建不了语音隧道", nil)
	case proto == "tcp" && !node.tcp:
		return tunnel.Status{}, newErr(400, "这个节点不支持 TCP，建不了游戏隧道", nil)
	case p == NatFrp && r.PublicGame && !node.PublicGame:
		return tunnel.Status{}, newErr(400, "公开招人的服务器只能使用公开游戏节点（樱花穿透的规定）", nil)
	}
	credential := c.value
	if p == OpenFrp {
		if credential = u.token; credential == "" {
			return tunnel.Status{}, newErrHint(502, "OpenFrp 没有给出用户密钥，建不了隧道", hintPlatformBad, nil)
		}
	}

	name := tunnelName(r.NameHint, r.LocalPort, purpose)
	var m made
	if p == OpenFrp {
		m, err = s.ofCreate(ctx, c, node, name, proto, r.LocalPort)
	} else {
		m, err = s.nfCreate(ctx, c, node, name, proto, r.LocalPort)
	}
	if err != nil {
		return tunnel.Status{}, err
	}
	created := &OnPlatformError{Kind: OnPlatformCreated, Provider: p, ProxyID: m.id, Name: name, NodeID: node.ID}
	return s.store(c, tunnel.Tunnel{Provider: p, Name: name, Credential: credential, ProxyID: m.id, Bound: bound,
		PublicAddr: m.addr, Purpose: purpose, PlatformName: name, NodeID: node.ID, NodeName: node.Name}, created)
}

// findCreated 新建以后按名字和节点在平台的隧道列表里找回编号和连接地址。sure 为 true 表示平台说建成了：
// 这时列不出来、找不到都按「平台上已经有了」报。sure 为 false（结果不明）时找不到返回零值、不报错。
func (s *Service) findCreated(ctx context.Context, c cred, name string, nodeID int, sure bool) (made, error) {
	ts, err := s.tunnels(ctx, c, 0)
	if err != nil {
		e := &OnPlatformError{Provider: c.provider, Name: name, NodeID: nodeID, cause: err}
		if sure {
			e.Code, e.Kind = 502, OnPlatformCreatedNoID
			e.msg = "隧道已经在 " + platformName(c.provider) + " 上建好，但没能取回它的编号（" + err.Error() + "）"
		} else {
			e.Code, e.Kind = 504, OnPlatformMaybe
			e.msg = "没能确认隧道有没有在 " + platformName(c.provider) + " 上建好（" + err.Error() + "），请先到「已有隧道」里查看，不要直接再建"
		}
		return made{}, e
	}
	for _, t := range ts {
		if t.Name == name && t.NodeID == nodeID {
			return made{id: t.ProxyID, addr: t.Address}, nil // 编号和平台给的连接地址
		}
	}
	if sure {
		return made{}, &OnPlatformError{Code: 502, Kind: OnPlatformCreatedNoID, Provider: c.provider, Name: name, NodeID: nodeID,
			msg: "隧道已经在 " + platformName(c.provider) + " 上建好，但平台的隧道列表里暂时找不到它"}
	}
	return made{}, nil
}

// store 把隧道落进本机列表。拍下凭据以后账户被断开或换了时不存（不把用户刚断开的凭据又存回去）。
// created 不为 nil 表示平台上的那条是这次新建的：存不进去时报 *OnPlatformError，让界面分得出「平台上已经有了」。
func (s *Service) store(c cred, t tunnel.Tunnel, created *OnPlatformError) (tunnel.Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.sameAccountLocked(c) {
		if created != nil {
			created.Code = 409
			created.msg = platformName(c.provider) + " 账户在这期间被断开或更换了：隧道已经在平台上建好，没有存进 MineDeck"
			return tunnel.Status{}, created
		}
		return tunnel.Status{}, errAccountChanged(c.provider)
	}
	added, err := s.tun.Add(t)
	if err != nil {
		if created != nil {
			created.Code, created.cause = tunnelErrCode(err), err
			created.msg = "隧道已经在 " + platformName(c.provider) + " 上建好，但没能存进 MineDeck：" + scrub(err.Error(), t.Credential, c.value)
			return tunnel.Status{}, created
		}
		return tunnel.Status{}, newErr(tunnelErrCode(err), scrub(err.Error(), t.Credential, c.value), err)
	}
	s.dropCacheLocked(c.provider) // 「已有隧道」里的已导入标记、概览里的已用条数跟着变
	for _, st := range s.tun.List() {
		if st.ID == added.ID {
			return st, nil
		}
	}
	st := tunnel.Status{Tunnel: *added, HasCredential: added.Credential != ""}
	st.Credential = "" // 同 tunnel.List：凭据不下发
	return st, nil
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
func (s *Service) ImportTunnel(ctx context.Context, r ImportRequest) (tunnel.Status, error) {
	ctx = context.WithoutCancel(ctx) // 发出去就做完：页面关掉、请求断开也不半途而废（每个请求仍有自己的时限）
	p := r.Provider
	if !knownProvider(p) {
		return tunnel.Status{}, errUnknownProvider(p)
	}
	purpose, proto, err := purposeOf(r.Purpose)
	if err != nil {
		return tunnel.Status{}, err
	}
	id, ok := parseID(r.ProxyID)
	if !ok {
		return tunnel.Status{}, newErr(400, "隧道 ID 只能是数字", nil)
	}
	if r.LocalPort != 0 && (r.LocalPort < 1 || r.LocalPort > 65535) {
		return tunnel.Status{}, newErr(400, "本地端口要在 1 到 65535 之间", nil)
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
	pid := strconv.FormatInt(id, 10)
	for _, st := range s.tun.List() {
		if st.Provider == p && st.ProxyID == pid {
			return tunnel.Status{}, newErr(409, fmt.Sprintf("这条隧道已经导入过了（MineDeck 里叫「%s」）", st.Name), nil)
		}
	}
	ts, err := s.tunnels(ctx, c, 0)
	if err != nil {
		return tunnel.Status{}, err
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
		return tunnel.Status{}, newErr(404, "平台上没有这条隧道（可能已经删除，或属于别的账户），请刷新隧道列表", nil)
	case pt.Banned != "":
		return tunnel.Status{}, newErr(400, "这条隧道已被平台封禁："+pt.Banned, nil)
	case pt.Type != proto && proto == "tcp":
		return tunnel.Status{}, newErr(400, "这是一条 "+strings.ToUpper(pt.Type)+" 隧道，游戏联机要用 TCP 隧道", nil)
	case pt.Type != proto:
		return tunnel.Status{}, newErr(400, "这是一条 "+strings.ToUpper(pt.Type)+" 隧道，语音要用 UDP 隧道", nil)
	case r.LocalPort != 0 && pt.LocalPort != r.LocalPort:
		return tunnel.Status{}, newErr(400, fmt.Sprintf("平台上这条隧道的本地端口是 %d，和服务器端口 %d 不一致；请先在平台把本地端口改成 %d",
			pt.LocalPort, r.LocalPort, r.LocalPort), nil)
	}
	if s.webPort > 0 && pt.LocalPort == s.webPort {
		return tunnel.Status{}, newErr(400, fmt.Sprintf("平台上这条隧道的本地端口 %d 是 MineDeck 自己的网页端口，不能映射到公网", pt.LocalPort), nil)
	}
	credential := c.value
	if p == OpenFrp {
		u, err := s.user(ctx, c, ttlUser)
		if err != nil {
			return tunnel.Status{}, err
		}
		if credential = u.token; credential == "" {
			return tunnel.Status{}, newErrHint(502, "OpenFrp 没有给出用户密钥，导入不了隧道", hintPlatformBad, nil)
		}
	}
	name := clipText(strings.TrimSpace(pt.Name), 30)
	if name == "" {
		name = platformName(p) + " " + pid
	}
	return s.store(c, tunnel.Tunnel{Provider: p, Name: name, Credential: credential, ProxyID: pid, Bound: bound,
		PublicAddr: pt.Address, Purpose: purpose, PlatformName: pt.Name, NodeID: pt.NodeID, NodeName: pt.NodeName}, nil)
}

// DeleteWithPlatform 删除本机的一条隧道，连平台上的那条一起删。先查本机这条能不能删（列表读得出来、在、不在运行），
// 再确认它在当前连接的账户下：在就先删平台上的（失败就停，本机记录不动），不在就只删本机记录（Platform 为 missing）。
// 平台上删了、本机却没删掉时返回 *PartialDeleteError。账户没连着时回 409，只删本机记录走 tunnel.delete。
func (s *Service) DeleteWithPlatform(ctx context.Context, id string) (DeleteResult, error) {
	ctx = context.WithoutCancel(ctx) // 发出去就做完：页面关掉、请求断开也不半途而废（每个请求仍有自己的时限）
	if s.tun == nil {
		return DeleteResult{}, newErr(500, "隧道管理还没准备好", nil)
	}
	if err := s.tun.LoadErr(); err != nil {
		return DeleteResult{}, newErr(503, err.Error(), err)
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
	case st.Running:
		return DeleteResult{}, newErr(400, "请先停止隧道再删除", nil)
	}
	p := st.Provider
	c, err := s.credOf(p)
	if err != nil {
		return DeleteResult{}, err
	}
	res := DeleteResult{Platform: "missing"}
	if pid, ok := parseID(st.ProxyID); ok {
		ts, err := s.tunnels(ctx, c, 0)
		if err != nil {
			return DeleteResult{}, err
		}
		for _, t := range ts {
			if t.ProxyID != st.ProxyID {
				continue
			}
			if p == OpenFrp {
				err = s.ofRemove(ctx, c, pid)
			} else {
				err = s.nfDelete(ctx, c, pid)
			}
			if err != nil {
				return DeleteResult{}, err
			}
			res.Platform = "deleted"
			break
		}
	}
	if err := s.tun.Delete(id); err != nil {
		if res.Platform == "deleted" {
			return DeleteResult{}, &PartialDeleteError{Code: tunnelErrCode(err), cause: err,
				msg: platformName(p) + " 上的隧道已经删除，但 MineDeck 里的这条没能删掉：" + err.Error()}
		}
		return DeleteResult{}, newErr(tunnelErrCode(err), err.Error(), err)
	}
	s.mu.Lock()
	s.dropCacheLocked(p)
	s.mu.Unlock()
	return res, nil
}

// parseID 平台的隧道编号：正整数，不带正负号（同 internal/tunnel 存的写法）。
func parseID(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n > 0 && !strings.ContainsAny(s, "+-")
}

// tunnelName 新建隧道的名字：提示里的字母、数字（最多 16 个，其余换成下划线），没有就用 mc；语音的加 _voice；
// 后面是本地端口和 4 位随机字符。OpenFrp 新建以后要按名字找回编号，名字不能和账户里已有的撞上；
// 两家文档都没写名字的规矩，只说 OpenFrp 不支持中文，这里只用小写字母、数字和下划线。
func tunnelName(hint string, port int, purpose string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(hint) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "_"):
			b.WriteByte('_')
		}
		if b.Len() >= 16 {
			break
		}
	}
	base := strings.Trim(b.String(), "_")
	if len(base) > 16 {
		base = strings.Trim(base[:16], "_")
	}
	if base == "" {
		base = "mc"
	}
	if purpose == tunnel.PurposeVoice {
		base += "_voice"
	}
	return fmt.Sprintf("%s_%d_%s", base, port, randSuffix(4))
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
