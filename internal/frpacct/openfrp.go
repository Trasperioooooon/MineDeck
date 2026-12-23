package frpacct

// OpenFrp 的业务接口。依据 OpenFrp 官方仓库 github.com/ZGIT-Network/OPENFRP-APIDOC 的 README.md 和 api.markdown
// （提交 5bae21a，2026-11-29 查阅）。两份文档有出入的地方见 docs/设计与参考/穿透平台官方接口笔记.md。

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ofReply OpenFrp 业务接口的外层（api.markdown「通用响应结构」）：flag 是成不成，msg 是平台的话。
// 失败时（包括凭证失效）HTTP 状态也是 200，只能看 flag 和 msg。
type ofReply struct {
	Data json.RawMessage `json:"data"`
	Flag bool            `json:"flag"`
	Msg  string          `json:"msg"`
}

// ofCall 调一个要 Authorization 的业务接口（POST，请求体 JSON，没有参数时发 {}），data 解进 out（可为 nil）。
// 响应头带回新的 Authorization 时写回（api.markdown「Authorization 的自动续期」）；平台明说凭证无效时认定失效。
func (s *Service) ofCall(ctx context.Context, c cred, name string, body, out any) error {
	if body == nil {
		body = struct{}{}
	}
	r, err := s.send(ctx, OpenFrp, http.MethodPost, openfrpAPI+name, http.Header{"Authorization": {c.value}}, body)
	if err != nil {
		return err
	}
	if r.status != http.StatusOK {
		return platformBroken(OpenFrp, r.status)
	}
	var rep ofReply
	if json.Unmarshal(r.body, &rep) != nil {
		return platformBroken(OpenFrp, r.status)
	}
	if nv := strings.TrimSpace(r.header.Get("Authorization")); nv != "" && nv != c.value {
		s.renewOpenFrp(c, nv)
	}
	if !rep.Flag {
		if openfrpCredRejected(rep.Msg) {
			return s.expire(c)
		}
		return platformRejected(OpenFrp, rep.Msg, s.secretsOf(c)...)
	}
	if out != nil && len(rep.Data) > 0 && string(rep.Data) != "null" {
		if json.Unmarshal(rep.Data, out) != nil {
			return platformBroken(OpenFrp, r.status)
		}
	}
	return nil
}

// openfrpCredRejected 平台明说凭证无效（api.markdown「未登录与凭证失效」：「登入凭证无效，请先登入」）。
// 只认这一种明确的说法：连不上、5xx、看不懂的返回都不算，不会因此删掉存着的凭据。
func openfrpCredRejected(msg string) bool {
	return strings.Contains(msg, "凭证无效") || strings.Contains(msg, "请先登入")
}

// renewOpenFrp 写回业务接口响应头里带回的新 Authorization：只有拍下的那份还是现在用的（没断开、没更换、
// 没被别的请求先续期）才写。写不进去就留着旧的，下次请求平台还可能再给。
func (s *Service) renewOpenFrp(c cred, nv string) {
	if !headerSafe(nv) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stillLocked(c) {
		_ = s.keys.Set(keyOpenFrp, nv)
	}
}

// headerSafe 放得进请求头的值：可打印的 ASCII（可以有空格，不能有换行这类控制字符），不太长。
func headerSafe(v string) bool {
	if v == "" || len(v) > 4096 || strings.TrimSpace(v) != v {
		return false
	}
	for i := 0; i < len(v); i++ {
		if v[i] < 0x20 || v[i] > 0x7e {
			return false
		}
	}
	return true
}

// ---------- 用户信息（getUserInfo） ----------

// ofUserInfo getUserInfo 里用到的几项。邮箱、注册时间、带宽这些不解出来。
type ofUserInfo struct {
	Username      string    `json:"username"`
	FriendlyGroup string    `json:"friendlyGroup"`
	Group         string    `json:"group"`
	Realname      flexBool  `json:"realname"`
	Token         string    `json:"token"` // 用户密钥：frpc -u 用的就是它，只在内存里
	Traffic       flexFloat `json:"traffic"`
	Used          flexFloat `json:"used"`
	Proxies       flexInt   `json:"proxies"`
}

// openfrpUsage OpenFrp 用户信息里的流量和隧道上限换算成概览的两项。traffic、used、proxies 的含义两份官方文档说法不一
// （见接口笔记）：这里照较新的 api.markdown——traffic 是总流量、used 是已用流量、proxies 是隧道数量（当上限用），
// 单位照 README 按 MiB。没有经过真账号核实，以后改只动这里。照 README 的解释（used 是已用隧道条数）算，剩余流量也只差几 MiB。
func openfrpUsage(u ofUserInfo) (leftMiB int64, limit int) {
	left := float64(u.Traffic)
	if used := float64(u.Used); used > 0 && used <= left {
		left -= used
	}
	return int64(left), int(u.Proxies)
}

// openfrpTier 用户组标识换成卡片上的标签：vip、svip；普通用户（normal）和认不出的为空。
func openfrpTier(group string) string {
	switch g := strings.ToLower(strings.TrimSpace(group)); g {
	case "vip", "svip":
		return g
	}
	return ""
}

func (s *Service) ofUser(ctx context.Context, c cred) (*userInfo, error) {
	var u ofUserInfo
	if err := s.ofCall(ctx, c, "getUserInfo", nil, &u); err != nil {
		return nil, err
	}
	left, limit := openfrpUsage(u)
	info := &userInfo{
		name: clipText(u.Username, 64), group: clipText(u.FriendlyGroup, 32), groupID: strings.ToLower(strings.TrimSpace(u.Group)),
		tier: openfrpTier(u.Group), realname: bool(u.Realname), token: strings.TrimSpace(u.Token),
		trafficLeftMiB: left, tunnelLimit: limit,
	}
	s.learnSecret(c, info.token)
	return info, nil
}

// ---------- 节点（getNodeList） ----------

type ofNode struct {
	ID                     flexInt    `json:"id"`
	Name                   string     `json:"name"`
	Comments               string     `json:"comments"`
	Description            string     `json:"description"`
	Classify               flexInt    `json:"classify"`
	Group                  string     `json:"group"`
	NeedRealname           flexBool   `json:"needRealname"`
	Bandwidth              flexFloat  `json:"bandwidth"`
	BandwidthMagnification flexFloat  `json:"bandwidthMagnification"`
	Status                 flexInt    `json:"status"`
	FullyLoaded            flexBool   `json:"fullyLoaded"`
	AllowPort              flexString `json:"allowPort"`
	HostnameExt            flexString `json:"hostnameExt"`
	ProtocolSupport        struct {
		TCP   flexBool `json:"tcp"`
		UDP   flexBool `json:"udp"`
		HTTPS flexBool `json:"https"`
	} `json:"protocolSupport"`
}

// reAllowPort 节点允许的远程端口范围，官方文档的例子是「(50000,60000)」；空或 null 表示不限。
var reAllowPort = regexp.MustCompile(`^\s*[(\[]?\s*(\d{1,5})\s*[,，~-]\s*(\d{1,5})\s*[)\]]?\s*$`)

func parsePortRange(s string) []int {
	m := reAllowPort.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	if a < 1 || b > 65535 || a > b {
		return nil
	}
	return []int{a, b}
}

// openfrpNodeTier 节点最低要什么用户组（卡片左上角的标签）：允许 normal 的为空，否则 vip、svip，都不是的（只给管理员这类）为 other。
func openfrpNodeTier(groups []string) string {
	switch {
	case len(groups) == 0 || slices.Contains(groups, "normal"):
		return ""
	case slices.Contains(groups, "vip"):
		return "vip"
	case slices.Contains(groups, "svip"):
		return "svip"
	}
	return "other"
}

func (s *Service) ofNodes(ctx context.Context, c cred) ([]Node, error) {
	var d struct {
		List []ofNode `json:"list"`
	}
	if err := s.ofCall(ctx, c, "getNodeList", nil, &d); err != nil {
		return nil, err
	}
	out := make([]Node, 0, len(d.List))
	for _, n := range d.List {
		if n.ID <= 0 {
			continue
		}
		var groups []string
		for _, g := range strings.Split(n.Group, ";") {
			if g = strings.ToLower(strings.TrimSpace(g)); g != "" {
				groups = append(groups, g)
			}
		}
		out = append(out, Node{
			ID: int(n.ID), Name: clipText(n.Name, 64), Comments: clipText(n.Comments, 120), Description: clipText(n.Description, 200),
			Region: int(n.Classify), Tier: openfrpNodeTier(groups), Bandwidth: float64(n.Bandwidth), BandwidthMul: float64(n.BandwidthMagnification),
			UDP: bool(n.ProtocolSupport.UDP), HTTPS: bool(n.ProtocolSupport.HTTPS), NeedRealname: bool(n.NeedRealname),
			ExtAddress: strings.TrimSpace(string(n.HostnameExt)) != "", PortRange: parsePortRange(string(n.AllowPort)),
			tcp: bool(n.ProtocolSupport.TCP), groups: groups, offline: n.Status != 200, full: bool(n.FullyLoaded),
		})
	}
	return out, nil
}

// ---------- 用户的隧道（getUserProxies） ----------

type ofProxy struct {
	ID             flexInt         `json:"id"`
	ProxyName      string          `json:"proxyName"`
	ProxyType      string          `json:"proxyType"`
	Nid            flexInt         `json:"nid"`
	FriendlyNode   string          `json:"friendlyNode"`
	LocalIP        string          `json:"localIp"`
	LocalIPSnake   string          `json:"local_ip"`
	LocalPort      flexInt         `json:"localPort"`
	ConnectAddress string          `json:"connectAddress"`
	ExtAddress     json.RawMessage `json:"extAddress"` // api.markdown：字符串数组
}

// extAddresses extAddress 是字符串数组（api.markdown）；写成单个字符串的也认。
func extAddresses(raw json.RawMessage) []string {
	var list []string
	if json.Unmarshal(raw, &list) != nil {
		var one string
		if json.Unmarshal(raw, &one) != nil || one == "" {
			return nil
		}
		list = []string{one}
	}
	out := make([]string, 0, len(list))
	for _, a := range list {
		if a = strings.TrimSpace(a); a != "" && len(out) < 8 {
			out = append(out, clipText(a, 255))
		}
	}
	return out
}

func (s *Service) ofProxies(ctx context.Context, c cred) ([]PlatformTunnel, error) {
	var d struct {
		List []ofProxy `json:"list"`
	}
	if err := s.ofCall(ctx, c, "getUserProxies", nil, &d); err != nil {
		return nil, err
	}
	out := make([]PlatformTunnel, 0, len(d.List))
	for _, p := range d.List {
		if p.ID <= 0 {
			continue
		}
		localIP := strings.TrimSpace(p.LocalIP)
		if localIP == "" {
			localIP = strings.TrimSpace(p.LocalIPSnake)
		}
		out = append(out, PlatformTunnel{
			ProxyID: strconv.FormatInt(int64(p.ID), 10), Name: clipText(p.ProxyName, 64), Type: strings.ToLower(p.ProxyType),
			NodeID: int(p.Nid), NodeName: clipText(p.FriendlyNode, 64), LocalIP: clipText(localIP, 64), LocalPort: int(p.LocalPort), Address: clipText(p.ConnectAddress, 255),
			ExtAddresses: extAddresses(p.ExtAddress),
		})
	}
	return out, nil
}

// ---------- 新建、删除（newProxy、removeProxy） ----------

// ofNewProxy newProxy 的请求体（api.markdown 第 11 节）。名字、节点、类型、本地端口、远程端口以外的几项一律用平台的默认（关）：
// Minecraft 用不上，开错了反而连不上（比如 Proxy Protocol）。
type ofNewProxy struct {
	Name                 string `json:"name"`
	NodeID               int    `json:"node_id"`
	Type                 string `json:"type"`
	LocalAddr            string `json:"local_addr"`
	LocalPort            int    `json:"local_port"`
	RemotePort           int    `json:"remote_port"`
	DataEncrypt          bool   `json:"dataEncrypt"`
	DataGzip             bool   `json:"dataGzip"`
	DomainBind           string `json:"domain_bind"`
	Custom               string `json:"custom"`
	AutoTLS              string `json:"autoTls"`
	ForceHTTPS           bool   `json:"forceHttps"`
	ProxyProtocolVersion bool   `json:"proxyProtocolVersion"`
}

// ofCreate 在 OpenFrp 上新建一条隧道。newProxy 成功时不回隧道编号（官方文档），建完再列一次、按名字和节点找回编号和连接地址。
// 远程端口在节点允许的范围里随机挑；平台以端口被占拒绝时换一个，最多 3 次，别的失败不重发。
// 结果不明（请求发出去了却没等到回音、平台没有正常响应，见 send）时不重发，先列一次：找到了照常往下走，
// 列不出来、列得出来却没有，都按「平台上可能已经有了」报（findCreated）。
func (s *Service) ofCreate(ctx context.Context, c cred, n Node, name, proto string, localPort int) (made, error) {
	body := ofNewProxy{Name: name, NodeID: n.ID, Type: proto, LocalAddr: "127.0.0.1", LocalPort: localPort, AutoTLS: "false"}
	var err error
	for try := 0; try < 3; try++ {
		body.RemotePort = pickPort(n.PortRange)
		err = s.ofCall(ctx, c, "newProxy", body, nil)
		if err == nil {
			return s.findCreated(ctx, c, name, n.ID, true, nil)
		}
		if uncertainErr(err) {
			return s.findCreated(ctx, c, name, n.ID, false, err)
		}
		if !portTaken(err) {
			return made{}, err
		}
	}
	return made{}, err
}

func (s *Service) ofRemove(ctx context.Context, c cred, id int64) error {
	return s.ofCall(ctx, c, "removeProxy", map[string]int64{"proxy_id": id}, nil)
}
