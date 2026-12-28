package tunnel

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"minedeck/internal/app"
)

// SetGuardPort 告诉隧道层 MineDeck 自己的网页端口：新增、修改、启动（包括跟随实例启动）时，拒绝本地端口是它的自定义
// frps 隧道。经 frpc 转发进来的请求在 MineDeck 看来都来自 127.0.0.1，网页端口映射到公网，就等于把管理界面摆到了公网上。
// 樱花、OpenFrp 的本地端口在服务商后台填，这里看不到：在 MineDeck 里新建、导入时由 internal/frpacct 向平台查过，
// 之后在服务商后台改了 MineDeck 不知道；「仅本机」靠的是本机令牌（web.callerOf），不靠这一条。
func (m *Manager) SetGuardPort(port int) {
	m.mu.Lock()
	m.guardPort = port
	m.mu.Unlock()
}

// checkGuardPort 隧道是不是指向 MineDeck 自己的网页端口 guard 或本机管理端口。只有自定义 frps 的本地端口由 MineDeck 写进 frpc 配置。
func checkGuardPort(t *Tunnel, guard int) error {
	if t.Provider != "custom" {
		return nil
	}
	if guard > 0 && t.LocalPort == guard {
		return fmt.Errorf("本地端口 %d 是 MineDeck 自己的网页端口，不能映射到公网：要填的是 Minecraft 服务器的端口", guard)
	}
	if lp := app.LocalAdminPort(); lp > 0 && t.LocalPort == lp {
		return fmt.Errorf("本地端口 %d 是 MineDeck 自己的本机管理端口，不能映射到公网：要填的是 Minecraft 服务器的端口", lp)
	}
	return nil
}

// CheckNonLocalIP 校验非本机请求传入的本地目标 IP（只允许留空或 127.0.0.1）。
func CheckNonLocalIP(ip string) error {
	s := strings.TrimSpace(ip)
	if s == "" || s == "127.0.0.1" {
		return nil
	}
	return fmt.Errorf("非本机请求不允许将隧道本地地址设为 %q（只允许留空或 127.0.0.1）", s)
}

// CheckNonLocalPort 校验非本机请求使用的本地端口：禁止 1-1023 系统特权端口和 MineDeck 自身监听端口。
func (m *Manager) CheckNonLocalPort(port int) error {
	if port < 1024 || port > 65535 {
		return fmt.Errorf("非本机请求禁止使用特权或无效端口 %d（必须在 1024 到 65535 之间）", port)
	}
	m.mu.Lock()
	guard := m.guardPort
	m.mu.Unlock()
	if guard > 0 && port == guard {
		return fmt.Errorf("本地端口 %d 是 MineDeck 自己的网页端口，不能映射到公网", guard)
	}
	if lp := app.LocalAdminPort(); lp > 0 && port == lp {
		return fmt.Errorf("本地端口 %d 是 MineDeck 自己的本机管理端口，不能映射到公网", lp)
	}
	return nil
}

// reHostname 域名：几段用点隔开，每段是字母（中文这类也算）、数字、连字符、下划线。比 DNS 的规矩宽：
// 这里只为挡住模板的花括号、引号、空白这类字符，域名写得对不对交给 frpc 去解析；中文域名、带下划线的旧配置照常能用。
var reHostname = regexp.MustCompile(`^[\p{L}\p{M}\p{N}_-]+(\.[\p{L}\p{M}\p{N}_-]+)*\.?$`)

// checkServerAddr 自定义 frps 的地址只认域名或 IP。地址会原样写进 frpc 的配置，frpc 读配置时把整份文件当模板渲染：
// 地址里写 {{ .Envs.MINEDECK_FRP_TOKEN }} 这类东西，令牌就被拼进主机名，frpc 一解析这个域名就带出去了
// （v3.1.0 正式版前检查 B-5）。顺带挡住把 http:// 和端口一起填进地址的常见误填。
func checkServerAddr(addr string) error {
	if net.ParseIP(strings.Trim(addr, "[]")) != nil {
		return nil
	}
	if utf8.RuneCountInString(addr) <= 253 && reHostname.MatchString(addr) {
		return nil
	}
	return fmt.Errorf("frps 地址只能填域名或 IP，比如 frp.example.com，不要带 http:// 和端口")
}

// CheckServerAddr 校验自定义 frps 的服务器地址（域名或 IP），供操作层全局设置复用。
func CheckServerAddr(addr string) error { return checkServerAddr(addr) }

// NormServerAddr 规范化自定义 frps 的服务器地址（去首尾空白与 IPv6 方括号），供操作层全局设置复用。
func NormServerAddr(addr string) string { return normServerAddr(addr) }

// normServerAddr 去掉前后空格和 IPv6 的方括号（frpc 自己会加）。保存时和启动时用同一个写法。
func normServerAddr(addr string) string {
	return strings.Trim(strings.TrimSpace(addr), "[]")
}

// needsCredential 这家服务商启动时必须带凭据（OpenFrp 的用户密钥、樱花的访问密钥）。自定义 frps 可以不设 token。
func needsCredential(provider string) bool { return provider == "openfrp" || provider == "natfrp" }

var errNeedCredential = errors.New("请填写凭据与隧道 ID（在服务商官网创建隧道后获取）")

var errBadProxyID = errors.New("隧道 ID 只能是数字（在服务商官网的隧道列表里看）")

// ParseProxyID 平台的隧道编号（OpenFrp、樱花都是正整数）。「007」「+7」都能被 Atoi 认成 7，带正负号的另外拒掉；
// 调用方按 strconv.Itoa(id) 存，同一条隧道只有一种写法，查重才查得出来。internal/frpacct 也用它。
func ParseProxyID(s string) (int, bool) {
	s = strings.TrimSpace(s)
	id, err := strconv.Atoi(s)
	return id, err == nil && id > 0 && !strings.ContainsAny(s, "+-")
}

// checkProxyID OpenFrp、樱花的隧道 ID 只收数字，存成十进制形式。编号原样交给 frpc（樱花拼成 -f 凭据:编号），
// 以前什么都收：局域网会话沿用存着的凭据时能把它改成「8,9」这种，frpc 自己怎么解析逗号、冒号没查清（A60）。
// old 是改之前存着的那份（新增时为 nil）：编号和服务商都没变的不查，以前存下的不是数字的编号照常能改别的、能启动。
func checkProxyID(t, old *Tunnel) error {
	if !needsCredential(t.Provider) || old != nil && t.ProxyID == old.ProxyID && t.Provider == old.Provider {
		return nil
	}
	id, ok := ParseProxyID(t.ProxyID)
	if !ok {
		return errBadProxyID
	}
	t.ProxyID = strconv.Itoa(id)
	return nil
}

func validate(t *Tunnel) error { return validateKeep(t, false) }

// checkDupNameLocked 检查隧道名称是否与已有隧道重名（不分大小写；skipID 为正在编辑的自身编号）。
func (m *Manager) checkDupNameLocked(name, skipID string) error {
	for _, x := range m.tunnels {
		if x.ID == skipID {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(x.Name), name) {
			return fmt.Errorf("已有同名隧道「%s」", x.Name)
		}
	}
	return nil
}

// validateKeep 同 validate；keepCred 为 true 时凭据留空不算缺（修改时沿用存着的那份，由 UpdateOpt 拿锁后核对）。
func validateKeep(t *Tunnel, keepCred bool) error {
	t.Name = strings.TrimSpace(t.Name)
	t.LocalIP = strings.TrimSpace(t.LocalIP)
	t.Credential = strings.TrimSpace(t.Credential)
	if t.Name == "" {
		return fmt.Errorf("请填写隧道名称")
	}
	if utf8.RuneCountInString(t.Name) > 30 {
		return fmt.Errorf("隧道名称最多 30 个字")
	}
	switch t.Purpose {
	case "", PurposeGame:
		t.Purpose = PurposeGame
	case PurposeVoice:
	default:
		return fmt.Errorf("未知的用途：%s（可选 game 游戏、voice 语音）", t.Purpose)
	}
	if t.Provider != "custom" {
		t.Proto = ""
	} else {
		switch t.Proto {
		case "", "tcp", "udp":
			if t.Proto == "" {
				t.Proto = "tcp"
			}
		default:
			return fmt.Errorf("自定义 frps 的协议只能是 tcp 或 udp")
		}
	}
	switch t.Provider {
	case "openfrp", "natfrp":
		if (t.Credential == "" && !keepCred) || strings.TrimSpace(t.ProxyID) == "" {
			return errNeedCredential
		}
		clearUnusedPorts(t)
		t.PlatformName, t.NodeName = clipRunes(strings.TrimSpace(t.PlatformName), 64), clipRunes(strings.TrimSpace(t.NodeName), 64)
		t.NodeID = max(t.NodeID, 0)
	case "custom":
		t.PlatformName, t.NodeID, t.NodeName = "", 0, "" // 平台上的名字和节点只有樱花、OpenFrp 有
		if t.LocalIP != "" {
			addr, err := netip.ParseAddr(t.LocalIP)
			if err != nil || addr.Zone() != "" {
				return fmt.Errorf("本地目标 IP 格式无效：%q（请填写合法 IP 地址，留空默认 127.0.0.1）", t.LocalIP)
			}
		}
		t.ServerAddr = normServerAddr(t.ServerAddr)
		global := t.UsesGlobalFrps()
		if !global && (t.ServerAddr == "" || t.ServerPort < 1 || t.ServerPort > 65535) {
			return fmt.Errorf("自定义 frps 需填写服务器地址、端口与公网远程端口")
		}
		if t.RemotePort < 1 || t.RemotePort > 65535 {
			return fmt.Errorf("公网端口需在 1–65535 之间")
		}
		if t.LocalPort < 1 || t.LocalPort > 65535 {
			return fmt.Errorf("本地端口需在 1–65535 之间")
		}
		if global {
			t.Credential = ""
		} else if err := checkServerAddr(t.ServerAddr); err != nil {
			return err
		}
	default:
		return fmt.Errorf("未知服务商: %s", t.Provider)
	}
	return nil
}

// clearUnusedPorts 樱花、OpenFrp 的隧道清掉 frps 地址、端口这几项：启动时只传「凭据 + 隧道 ID」，端口在服务商后台填，
// 存着的数和后台不一致时会让人误判。返回有没有清掉东西。
func clearUnusedPorts(t *Tunnel) bool {
	if t.Provider != "openfrp" && t.Provider != "natfrp" || t.ServerAddr == "" && t.ServerPort == 0 && t.RemotePort == 0 && t.LocalPort == 0 && t.LocalIP == "" {
		return false
	}
	t.ServerAddr, t.ServerPort, t.RemotePort, t.LocalPort, t.LocalIP = "", 0, 0, 0, ""
	return true
}

// clipRunes 按字符截到 n 个。平台上的隧道名、节点名是平台给的，存之前限个长。
func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
