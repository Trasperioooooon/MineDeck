package frpacct

// 樱花穿透（SakuraFrp）的接口。依据官方 API 文档 api.natfrp.com/docs（openapi.yaml 4.1.0、schemas/UserInfo.yaml、
// schemas/Tunnel.yaml）和 doc.natfrp.com/frpc/usage.html，2026-11-29 查阅。

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"minedeck/internal/msg"
)

// nfFailure 樱花的出错返回（规格里的 ErrorResponse）：{code, msg}。实测访问密钥无效时是 HTTP 500、体里 code 401，
// 所以看体里的 code，不看 HTTP 状态。
type nfFailure struct {
	Code flexInt `json:"code"`
	Msg  string  `json:"msg"`
}

// errKeyRejected 樱花明说访问密钥无效（体里 code 401）。
type errKeyRejected struct{}

func (errKeyRejected) ErrorMessage() *msg.Message {
	return msg.New("network.sakura.key", nil, "访问密钥无效")
}
func (e errKeyRejected) Error() string { return e.ErrorMessage().Text }

// nfRaw 发一个带访问密钥的请求（Authorization: Bearer，规格里的 UserToken；不用查询参数 token，见接口笔记），
// 2xx 时把响应体解进 out（为 nil 时不看响应体；不为 nil 时响应体不能是空的）。访问密钥被拒返回 errKeyRejected，由调用方决定是「这把钥匙不对」还是「存着的失效了」。
func (s *Service) nfRaw(ctx context.Context, key, method, path string, body, out any) error {
	r, err := s.send(ctx, NatFrp, method, natfrpAPI+path, http.Header{"Authorization": {"Bearer " + key}}, body)
	if err != nil {
		return err
	}
	if r.status >= 200 && r.status < 300 {
		if out == nil {
			return nil
		}
		// 这个包调的樱花接口成功时都该有内容：2xx 却是空的，按没有正常响应处理（不当成空列表、不当成核对过了）
		if len(strings.TrimSpace(string(r.body))) == 0 || json.Unmarshal(r.body, out) != nil {
			return platformBroken(NatFrp, r.status)
		}
		return nil
	}
	var f nfFailure
	if json.Unmarshal(r.body, &f) != nil || (f.Code == 0 && f.Msg == "") {
		return platformBroken(NatFrp, r.status)
	}
	if f.Code == 401 {
		return errKeyRejected{}
	}
	return platformRejected(NatFrp, f.Msg, s.secretsOf(cred{provider: NatFrp, value: key})...)
}

// nfCall 用存着（或这次运行里记着）的访问密钥调接口；樱花明说它无效时认定失效。
func (s *Service) nfCall(ctx context.Context, c cred, method, path string, body, out any) error {
	err := s.nfRaw(ctx, c.value, method, path, body, out)
	if _, ok := err.(errKeyRejected); ok {
		return s.expire(c)
	}
	return err
}

// ---------- 连接 ----------

// ConnectNatFrp 用户粘贴的访问密钥：先用 /user/info 核对能用，再保存。remember 为 false 时只记在这次运行的内存里
// （「记住密钥」关），重启、断开、更换时就没了。核对期间账户被断开或换了，这次的结果不采用。
// 已经连着时就是更换：新的核对不过，原来的连接不动。
func (s *Service) ConnectNatFrp(ctx context.Context, key string, remember bool) (PlatformStatus, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return PlatformStatus{}, messageError(400, msg.New("network.sakura.empty", nil, "请粘贴访问密钥"), nil)
	}
	if len(key) > 128 || !headerSafe(key) || strings.ContainsRune(key, ' ') {
		return PlatformStatus{}, messageError(400, msg.New("network.sakura.format", nil, "访问密钥的格式不对，请从樱花穿透官网重新复制"), nil)
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return PlatformStatus{}, errClosed
	}
	gen := s.acct[NatFrp].gen
	s.mu.Unlock()

	var u nfUserInfo
	if err := s.nfRaw(ctx, key, http.MethodGet, "/user/info", nil, &u); err != nil {
		if _, ok := err.(errKeyRejected); ok {
			return PlatformStatus{}, messageError(400, msg.New("network.sakura.service", nil, "樱花穿透不认这个访问密钥，请从官网重新复制"), nil)
		}
		return PlatformStatus{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.acct[NatFrp]
	if s.closed || a.gen != gen {
		return PlatformStatus{}, errAccountChanged(NatFrp)
	}
	if remember {
		if err := s.keys.Set(keyNatFrp, key); err != nil {
			return PlatformStatus{}, messageError(500, msg.New("network.sakura.invalid", nil, "访问密钥没能保存"), err)
		}
		a.session = ""
	} else {
		a.session = key
		if set, bad := s.keys.State(keyNatFrp); set || bad {
			_ = s.keys.Set(keyNatFrp, "") // 换成只记这一次的：原来存着的那把不留
		}
	}
	a.setLast("", nil)
	s.invalidateAccountLocked(NatFrp)
	return s.statusLocked(NatFrp), nil
}

// ---------- 用户信息（/user/info） ----------

// nfUserInfo /user/info 里用到的几项（schemas/UserInfo.yaml）。账户被冻结时只有 name 和 ban。
type nfUserInfo struct {
	Name    string  `json:"name"`
	Token   string  `json:"token"` // 就是访问密钥本身
	Tunnels flexInt `json:"tunnels"`
	Group   struct {
		Name  string  `json:"name"`
		Level flexInt `json:"level"`
	} `json:"group"`
	Traffic []flexFloat `json:"traffic"` // [本日消耗流量, 总剩余流量]，单位文档没写
	Sign    *struct {
		Config json.RawMessage `json:"config"` // 签到流量范围；false 表示签到系统已禁用
		Signed flexBool        `json:"signed"`
		Days   flexInt         `json:"days"`
	} `json:"sign"`
	Ban *struct {
		Title   string  `json:"title"`
		Reason  string  `json:"reason"`
		Expires flexInt `json:"expires"`
	} `json:"ban"`
}

func (s *Service) nfUser(ctx context.Context, c cred) (*userInfo, error) {
	var u nfUserInfo
	if err := s.nfCall(ctx, c, http.MethodGet, "/user/info", nil, &u); err != nil {
		return nil, err
	}
	s.learnSecret(c, strings.TrimSpace(u.Token))
	info := &userInfo{name: clipText(u.Name, 64), group: clipText(u.Group.Name, 32), level: int(u.Group.Level), tunnelLimit: int(u.Tunnels)}
	if len(u.Traffic) == 2 {
		info.natTraffic = &NatTraffic{Today: float64(u.Traffic[0]), Left: float64(u.Traffic[1])}
	}
	if u.Sign != nil {
		info.sign = &SignState{Enabled: strings.TrimSpace(string(u.Sign.Config)) != "false", Signed: bool(u.Sign.Signed), Days: int(u.Sign.Days)}
	}
	if u.Ban != nil {
		secrets := s.secretsOf(c)
		info.frozen = &Frozen{Title: platformSays(u.Ban.Title, secrets...), Reason: platformSays(u.Ban.Reason, secrets...), Until: int64(u.Ban.Expires)}
	}
	return info, nil
}

// ---------- 节点（/nodes） ----------

// nfNode /nodes 返回的对象里的一项。对象的键文档没写，按节点 ID 的字符串认（新建隧道要传的 node 是整数节点 ID）。
type nfNode struct {
	Name        string  `json:"name"`
	Host        string  `json:"host"`
	Description string  `json:"description"`
	VIP         flexInt `json:"vip"`
	Flag        flexInt `json:"flag"`
}

// 节点 flag 的几位（规格原文）。
const (
	nfCanCreate  = 1 << 2  // 是否允许创建隧道（满载时为 0）
	nfInland     = 1 << 3  // 是否为内地节点
	nfUDP        = 1 << 5  // 允许 UDP 流量
	nfOffline    = 1 << 9  // 是否离线
	nfBeta       = 1 << 10 // 是否为 BETA 节点
	nfPublicGame = 1 << 11 // 是否允许穿透公开游戏
)

// natfrpPublicGame 能不能给公开招人的游戏服务器用：flag 带公开游戏那一位，或节点名里有「多线」（「三线」不算），
// 照 POST /tunnels 说明里的规则。
func natfrpPublicGame(name string, flag int64) bool {
	return flag&nfPublicGame != 0 || strings.Contains(name, "多线")
}

func (s *Service) nfNodes(ctx context.Context, c cred) ([]Node, error) {
	var m map[string]nfNode
	if err := s.nfCall(ctx, c, http.MethodGet, "/nodes", nil, &m); err != nil {
		return nil, err
	}
	out := make([]Node, 0, len(m))
	for k, n := range m {
		id, err := strconv.Atoi(k)
		if err != nil || id <= 0 {
			continue
		}
		f := int64(n.Flag)
		out = append(out, Node{
			ID: id, Name: clipText(n.Name, 64), Description: clipText(n.Description, 200), VIP: int(n.VIP),
			Inland: f&nfInland != 0, UDP: f&nfUDP != 0, Beta: f&nfBeta != 0, PublicGame: natfrpPublicGame(n.Name, f),
			tcp: true, host: strings.TrimSpace(n.Host), offline: f&nfOffline != 0, full: f&nfCanCreate == 0,
		})
	}
	if len(m) > 0 && len(out) == 0 { // 回了节点，键却一个也转不成节点编号：看不懂，不悄悄给空列表
		return nil, platformBroken(NatFrp, http.StatusOK)
	}
	slices.SortFunc(out, func(a, b Node) int { return a.ID - b.ID })
	return out, nil
}

// ---------- 隧道（/tunnels、/tunnel/delete） ----------

// nfTunnel schemas/Tunnel.yaml 里用到的几项。
type nfTunnel struct {
	ID           flexInt    `json:"id"`
	Name         string     `json:"name"`
	Type         string     `json:"type"`
	Node         flexInt    `json:"node"`
	LocalIP      flexString `json:"local_ip"`
	LocalPort    flexInt    `json:"local_port"`
	Remote       flexString `json:"remote"` // 远程信息：端口或绑定的域名
	Status       flexInt    `json:"status"` // 0 正常、2 封禁
	StatusReason flexString `json:"status_reason"`
}

// natfrpAddr 连接地址：节点地址加上远程端口（TCP、UDP 隧道的 remote 是端口）；拼不出来时为空。
func natfrpAddr(host, remote string) string {
	host, remote = strings.TrimSpace(host), strings.TrimSpace(remote)
	if p, err := strconv.Atoi(remote); err != nil || p < 1 || p > 65535 || host == "" {
		return ""
	}
	return host + ":" + remote
}

// nfTunnels 平台上的隧道。节点名和连接地址要用节点列表拼（nodes 由调用方给，可以是缓存里的）。
func (s *Service) nfTunnels(ctx context.Context, c cred, nodes []Node) ([]PlatformTunnel, error) {
	var list []nfTunnel
	if err := s.nfCall(ctx, c, http.MethodGet, "/tunnels", nil, &list); err != nil {
		return nil, err
	}
	byID := map[int]Node{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	out := make([]PlatformTunnel, 0, len(list))
	for _, t := range list {
		if t.ID <= 0 {
			continue
		}
		n := byID[int(t.Node)]
		pt := PlatformTunnel{
			ProxyID: strconv.FormatInt(int64(t.ID), 10), Name: clipText(t.Name, 64), Type: strings.ToLower(t.Type),
			NodeID: int(t.Node), NodeName: n.Name, LocalIP: clipText(strings.TrimSpace(string(t.LocalIP)), 64), LocalPort: int(t.LocalPort), Address: natfrpAddr(n.host, string(t.Remote)),
		}
		if t.Status == 2 {
			text, arg := platformDetail(string(t.StatusReason), s.secretsOf(c)...)
			pt.BannedReason = text
			pt.BannedReasonMsg, _ = arg.(*msg.Message)
			pt.Banned = pt.BannedReason
			if pt.Banned == "" {
				pt.BannedMsg = msg.New("network.sakura.disabled", nil, "已被平台封禁")
				pt.Banned = pt.BannedMsg.Text
			}
		}
		out = append(out, pt)
	}
	return out, nil
}

// nfCreate 在樱花上新建一条隧道（POST /tunnels，成功回 201 和新隧道的 id、remote）。remote 不传，由平台分配端口。
// 结果不明时先列一次，同 ofCreate。
func (s *Service) nfCreate(ctx context.Context, c cred, n Node, name, proto string, localPort int) (made, error) {
	body := map[string]any{"name": name, "type": proto, "node": n.ID, "local_ip": "127.0.0.1", "local_port": localPort}
	var got struct {
		ID     flexInt    `json:"id"`
		Remote flexString `json:"remote"`
	}
	err := s.nfCall(ctx, c, http.MethodPost, "/tunnels", body, &got)
	switch {
	case err == nil && got.ID > 0:
		return made{id: strconv.FormatInt(int64(got.ID), 10), addr: natfrpAddr(n.host, string(got.Remote))}, nil
	case err == nil:
		return s.findCreated(ctx, c, name, n.ID, true, nil) // 说成了却没给编号：照新建成功、按名字找
	case uncertainErr(err):
		return s.findCreated(ctx, c, name, n.ID, false, err)
	}
	return made{}, err
}

// nfDelete 删掉平台上的一条隧道。返回的 failed 是「已删除但未能成功踢下线」，也算删掉了。
func (s *Service) nfDelete(ctx context.Context, c cred, id int64) error {
	var got struct {
		Deleted []flexInt `json:"deleted"`
		Failed  []flexInt `json:"failed"`
	}
	if err := s.nfCall(ctx, c, http.MethodPost, "/tunnel/delete", map[string]string{"ids": strconv.FormatInt(id, 10)}, &got); err != nil {
		return err
	}
	if slices.Contains(got.Deleted, flexInt(id)) || slices.Contains(got.Failed, flexInt(id)) {
		return nil
	}
	return newErr(502, "樱花穿透没有删掉这条隧道，请到官网查看", nil)
}
