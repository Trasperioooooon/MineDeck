package tunnel

import (
	"log"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"minedeck/internal/events"
)

// addrRe 从一行日志里找「主机:端口」或 IPv4。第一种写法也会配上 IP，是不是 IP 要再拆开看。
// 它不认下划线和斜杠，所以 frpc 日志前缀里的源码位置（client/control_ext.go:37）会被切成 ext.go:37。
// 不能拿 FindString 的第一处就当公网地址：同一行后面往往还有真正的域名:端口。
var addrRe = regexp.MustCompile(`([A-Za-z0-9][A-Za-z0-9.-]*\.[A-Za-z0-9.-]+:\d{2,5}|\d{1,3}(?:\.\d{1,3}){3}:\d{2,5})`)

// ipv6AddrRe 方括号里的 IPv6 加端口，例如 [2001:db8::1]:53981。源码位置是 file.go:数字，对不上这个形状。
var ipv6AddrRe = regexp.MustCompile(`\[(?:[0-9A-Fa-f]{0,4}:){2,7}[0-9A-Fa-f:.]*%?[0-9A-Za-z._~-]*\]:\d{2,5}`)

// goCallerRe 日志里的 Go 源码位置，不是可连接的地址。覆盖这几种写法：
//   - 带目录：client/control.go:168、client/control_ext.go:37、D:\src\client\control.go:37
//   - 文件名里有下划线：control_ext.go:37、proxy_manager.go:173（地址正则会从下划线后面再切一截）
//   - 单独放在方括号里的 file.go:行号：[control.go:37]
//
// 没有斜杠、也没有下划线的 name.go:端口（比如 example.go:25565）不在这里面，那是域名。
var goCallerRe = regexp.MustCompile(
	`(?:[A-Za-z]:[\\/])?(?:[A-Za-z0-9_.-]+[\\/])+[A-Za-z0-9_.-]+\.go:\d+` +
		`|[A-Za-z0-9_-]*_[A-Za-z0-9_-]*\.go:\d+` +
		`|\[[A-Za-z0-9_-]+(?:[\\/][A-Za-z0-9_-]+)*\.go:\d+\]`)

// isIPAddr 「主机:端口」的主机是不是 IP（含方括号里的 IPv6）。
func isIPAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	return err == nil && net.ParseIP(host) != nil
}

// publicAddrCandidates 一行里从左到右的公网地址候选。源码位置、粘在更长记号上的半截、
// 端口不在 1–65535 的都去掉。同一处 IPv6 套着的 IPv4 只留外面的完整写法。
func publicAddrCandidates(line string) []string {
	callers := goCallerSpans(line)
	type hit struct {
		start, end int
		addr       string
	}
	var hits []hit
	overlapsCaller := func(s, e int) bool {
		for _, c := range callers {
			if s < c[1] && e > c[0] {
				return true
			}
		}
		return false
	}
	// 前一个字符还是名字的一部分：control_ext.go 里切出来的 ext.go，或 my_node.example.com 里切出来的 node.example.com。
	glued := func(s int) bool {
		if s == 0 {
			return false
		}
		c := line[s-1]
		return c == '_' || (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
	}
	// 后一个字符还是数字或字母：端口被正则截短了，[2001:db8::1]:123456 取出来是 :12345，host.example:12345abc 取出来是
	// host.example:12345，都不是真的端口，整段不要。只看 ASCII：中文日志里地址后面直接接汉字（「…:12345连接」）是常见写法
	gluedRight := func(e int) bool {
		if e >= len(line) {
			return false
		}
		c := line[e]
		return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
	}
	for _, loc := range addrRe.FindAllStringIndex(line, -1) {
		if overlapsCaller(loc[0], loc[1]) || glued(loc[0]) || gluedRight(loc[1]) {
			continue
		}
		addr := line[loc[0]:loc[1]]
		if !portInRange(addr) {
			continue
		}
		hits = append(hits, hit{loc[0], loc[1], addr})
	}
	for _, loc := range ipv6AddrRe.FindAllStringIndex(line, -1) {
		addr := line[loc[0]:loc[1]]
		if gluedRight(loc[1]) || !isIPAddr(addr) || !portInRange(addr) {
			continue
		}
		hits = append(hits, hit{loc[0], loc[1], addr})
	}
	slices.SortFunc(hits, func(a, b hit) int {
		if a.start != b.start {
			return a.start - b.start
		}
		return (b.end - b.start) - (a.end - a.start)
	})
	var out []string
	var kept []hit
	for _, h := range hits {
		inside := false
		for _, k := range kept {
			if h.start >= k.start && h.end <= k.end && (h.start != k.start || h.end != k.end) {
				inside = true
				break
			}
		}
		if inside {
			continue
		}
		kept = append(kept, h)
		out = append(out, h.addr)
	}
	return out
}

func goCallerSpans(line string) [][2]int {
	var spans [][2]int
	for _, loc := range goCallerRe.FindAllStringIndex(line, -1) {
		// 「使用 [example.go:25565]」这种方括号里的单段 .go 域名是连接地址，不是调用方前缀。
		if goCallerIsConnectPayload(line, loc[0], loc[1]) {
			continue
		}
		spans = append(spans, [2]int{loc[0], loc[1]})
	}
	return spans
}

func goCallerIsConnectPayload(line string, start, end int) bool {
	if start >= end || line[start] != '[' || line[end-1] != ']' {
		return false
	}
	inner := line[start+1 : end-1]
	if strings.ContainsAny(inner, "/\\_") {
		return false
	}
	pre := strings.TrimRight(line[:start], " \t")
	return strings.HasSuffix(pre, "使用") || strings.HasSuffix(strings.ToLower(pre), "use")
}

func portInRange(addr string) bool {
	_, port, err := net.SplitHostPort(addr)
	if err != nil || len(port) < 2 || len(port) > 5 {
		return false
	}
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1 && n <= 65535
}

// ignoredTunnelAddr 本机回环和未指定地址不当成发给朋友的公网地址。
// IPv4 仍只排除 127. 和 0.0.0.0，内网地址（樱花可能打出来）照旧保留。
func ignoredTunnelAddr(addr string) bool {
	if strings.HasPrefix(addr, "127.") || strings.HasPrefix(addr, "0.0.0.0") {
		return true
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.To4() != nil && !strings.Contains(host, ":") {
		return false
	}
	return ip.IsLoopback() || ip.IsUnspecified()
}

func usablePublicAddrs(line string, mask func(string) string) []string {
	var out []string
	for _, addr := range publicAddrCandidates(line) {
		if mask(addr) != addr || ignoredTunnelAddr(addr) {
			continue
		}
		out = append(out, addr)
	}
	return out
}

// frpcLineNoise frpc 每行日志里给终端看的东西：颜色码，还有开头的时间、级别、源码位置、连接编号。
var (
	frpcColorCode = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	frpcLogPrefix = regexp.MustCompile(`^\s*\d{4}[-/]\d{2}[-/]\d{2} \d{2}:\d{2}:\d{2}(?:\.\d+)?\s+(?:\[[A-Z]\]\s*)?(?:\[[\w./-]+\.go:\d+\]\s*)?(?:\[[0-9a-f]{16}\]\s*)?`)
)

// frpcReason 从 frpc 的一行日志里留下说明本身，给卡片上的失败原因用；控制台里照旧是整行原文。
func frpcReason(line string) string {
	s := frpcColorCode.ReplaceAllString(line, "")
	if r := strings.TrimSpace(frpcLogPrefix.ReplaceAllString(s, "")); r != "" {
		return r
	}
	return strings.TrimSpace(s)
}

// handleLine 解析 frpc 输出：提取公网地址、自动应答服务条款确认。
func (m *Manager) handleLine(t *Tunnel, rs *runState, line string) {
	m.handleLineMasked(t, rs, line, func(s string) string { return s })
}

// 状态和交互信号从原文识别，但所有会保存或展示的文字先脱敏。
// 短凭据命中的整行可能被隐藏，不能让这改变隧道启动/条款应答行为。
func (m *Manager) handleLineMasked(t *Tunnel, rs *runState, line string, mask func(string) string) {
	low := strings.ToLower(line)
	// OpenFrp 把旧客户端标成不受支持以后，远程配置是空的，frpc 直接退出。这两句都不含「失败」「error」，
	// 不在这里记下来的话，退出时只能猜成凭据或隧道 ID 填错。
	if t.Provider == "openfrp" {
		if isOpenfrpOutdated(line) {
			rs.openfrpOutdated = true
		}
		if isOpenfrpNoConfig(line) {
			rs.openfrpNoConfig = true
		}
	}
	if m.continueLoginFailure(t, rs, line, low, mask) {
		return
	}
	// 樱花 frpc 首次运行的服务条款确认
	if isTermsPrompt(line, low) {
		rs.stdin.WriteString("y\n")
		rs.stdin.Flush()
		return
	}
	if t.Provider == "custom" {
		// 标准 frpc 的 proxy added 只表示本地已加载配置。frps 随后才会确认端口或报 start error。
		// 每个进程只管一条映射，地址只取这次启动的配置，不从日志猜测服务端或本地地址。
		if strings.Contains(low, "start proxy success") {
			host := rs.serverAddr
			if host == "" {
				host = normServerAddr(t.ServerAddr)
			}
			m.setPublicAddrForRun(t, net.JoinHostPort(host, strconv.Itoa(t.RemotePort)), rs)
			return
		}
		summary, disconnected := customFrpcFailure(low)
		if disconnected || strings.Contains(low, "try to connect to server") || strings.Contains(low, "proxy added") {
			// 重连可能一次就登录成功，但端口已经被占用。连接本机游戏失败则不影响映射状态。
			m.mu.Lock()
			rs.online = false
			m.mu.Unlock()
		}
		m.captureFrpcError(t, rs, line, low, summary, mask)
		return
	}
	// 登录失败的说明里常带节点地址，又有「连接」字样，不能往下当成公网地址，更不能算连上了
	if isLoginFailure(line, low) {
		m.captureFrpcError(t, rs, line, low, platformLoginSummary(t.Provider, low), mask)
		return
	}
	success := isFrpcSuccess(line, low)
	// 同一行可能先出现源码位置、再出现真正的地址；只认过滤后的候选，不要第一处。
	addrs := usablePublicAddrs(line, mask)
	if success {
		m.mu.Lock()
		rs.online = true
		m.mu.Unlock()
	}
	if len(addrs) > 0 && (success || strings.Contains(line, "连接") || strings.Contains(low, "remote")) {
		// 域名优先：樱花同时打「使用 >>域名:端口<< 连接」和「或使用节点 IP 连接（不推荐）>>IP:端口<<」两行，
		// IP 会随节点变，发给好友的要是域名。这次运行见过域名之后，后面的 IP 不再覆盖；先 IP 后域名照常换成域名。
		// 同一行里有好几处时按从左到右同样处理，后面的域名盖过前面的。
		// 只看这次运行（PublicAddr 跨次保存着，节点换了只给 IP 时不能卡在上次的域名上）。
		m.mu.Lock()
		rs.online = true
		m.mu.Unlock()
		// 先在这一行里挑出最后该用的那个，只写一次：setPublicAddr 每次都存盘、在控制台记一句、发 tunnel.up
		// （webhook 会往外推，语音隧道会去写 voice_host），不能让同一行里排在前面的 IP 先推出去、紧接着又被域名换掉。
		pick := ""
		for _, addr := range addrs {
			switch {
			case !isIPAddr(addr):
				rs.sawDomain = true
				pick = addr
			case !rs.sawDomain:
				pick = addr
			}
		}
		if pick != "" {
			m.setPublicAddr(t, pick)
		}
	}
	// 失败信息捕获（供隧道行内红字提示）；成功则清除
	if success {
		m.setLastErr(t.ID, "")
	} else {
		m.captureFrpcError(t, rs, line, low, "", mask)
	}
}

func isTermsPrompt(line, low string) bool {
	return strings.Contains(line, "同意") && (strings.Contains(low, "y/n") || strings.Contains(line, "请输入"))
}

func isOpenfrpOutdated(line string) bool {
	return strings.Contains(line, "版本不受支持") || strings.Contains(line, "发现新版本")
}

func isOpenfrpNoConfig(line string) bool {
	return strings.Contains(line, "未能获取到任何可用配置")
}

// isFrpcSuccess 平台的 frpc 说隧道起来了。
func isFrpcSuccess(line, low string) bool {
	return strings.Contains(low, "start proxy success") ||
		strings.Contains(line, "启动成功") || strings.Contains(line, "映射启动成功") ||
		strings.Contains(line, "创建成功") || strings.Contains(low, "proxy added")
}

// 只给标准 frpc 能识别的错误加结论。连不上本机服务和连不上 frps 的处理方式不同。
func customFrpcFailure(low string) (summary string, disconnected bool) {
	switch {
	case strings.Contains(low, "connect to server error"), strings.Contains(low, "login to server failed"), strings.Contains(low, "login to the server failed"):
		return "连接或登录自建 frps 失败：", true
	case strings.Contains(low, "start error"):
		return "自建 frps 映射启动失败：", true
	case strings.Contains(low, "connect to local service"):
		return "自建 frps 映射无法连接本机：", false
	}
	return "", false
}

func (m *Manager) captureFrpcError(t *Tunnel, rs *runState, line, low, summary string, mask func(string) string) {
	if isLoginFailure(line, low) {
		m.beginLoginFailure(t, rs, line, summary, mask)
		return
	}
	if strings.Contains(low, "error") || strings.Contains(low, "fail") || strings.Contains(line, "失败") ||
		strings.Contains(low, "shutdown") || strings.Contains(low, "rejected") || strings.Contains(low, "invalid") ||
		strings.Contains(line, "错误") {
		m.setLastErr(t.ID, mask(summary+frpcReason(line)))
	}
}

// setPublicAddr 记下这次运行的公网地址并存盘（下次打开 MineDeck 卡片上还看得到）。
// 存不进去时内存里照样换成新地址：隧道确实连上了，地址是对的；只在日志和这条隧道的控制台里说一声，
// 不记成卡片上的红字（隧道是好的）。之后哪次保存成功，这个地址会一起写进去。
func (m *Manager) setPublicAddr(t *Tunnel, addr string) {
	m.setPublicAddrForRun(t, addr, nil)
}

// 自建隧道在映射确认时一起更新在线状态和地址，让收到 tunnel.up 的调用方读到同一次连接的状态。
func (m *Manager) setPublicAddrForRun(t *Tunnel, addr string, connected *runState) {
	m.mu.Lock()
	if connected != nil {
		connected.online = true
		delete(m.lastErr, t.ID)
	}
	changed := t.PublicAddr != addr
	t.PublicAddr = addr
	var saveErr error
	if changed {
		saveErr = m.save()
	}
	m.mu.Unlock()
	// Console 自己要拿 m.mu，放到锁外
	if saveErr != nil {
		cause := saveCause(saveErr)
		log.Printf("隧道「%s」的公网地址没能存盘: %v", t.Name, cause)
		m.Console(t.ID).Append("[MineDeck] ⚠ 公网地址没能存进 tunnels.json（不影响这次运行；重启 MineDeck 前没存上的话，卡片上会显示上次的地址）。系统报错：" + cause.Error())
	}
	if changed {
		if t.IsVoice() {
			m.Console(t.ID).Append("[MineDeck] ✔ 语音公网地址: " + addr + "（MineDeck 会把它写进绑定服务器的 voice_host）")
		} else {
			m.Console(t.ID).Append("[MineDeck] ✔ 公网地址: " + addr + "（把它发给朋友直连）")
		}
		events.Publish("tunnel.up", map[string]any{"tunnel": t.Name, "id": t.ID, "addr": addr})
	}
}
