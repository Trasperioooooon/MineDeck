package inst

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"minedeck/internal/mcsrc"
	"minedeck/internal/serverprops"
)

// 局域网广播参数（B3-07）：同 Minecraft 单人游戏「对局域网开放」协议，每 1.5 秒向 224.0.2.60:4445 发送 UDP 数据包。
// 单测里可替换为本机回环地址与短间隔。
var (
	lanBroadcastTarget   = &net.UDPAddr{IP: net.IPv4(224, 0, 2, 60), Port: 4445}
	lanBroadcastInterval = 1500 * time.Millisecond
)

const proxySubServerHoldMsg = "该服务器已开启群组子服转发（位于代理端之后），应由代理端在局域网列表中显示，子服无需单独广播"

func cloneBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// LanBroadcastEnabled 未显式设置时默认开启。
func (s Settings) LanBroadcastEnabled() bool {
	return s.LanBroadcast == nil || *s.LanBroadcast
}

// LanBroadcastSnapshot 加锁读取是否启用局域网列表广播。
func (i *Instance) LanBroadcastSnapshot() bool {
	i.procMu.Lock()
	defer i.procMu.Unlock()
	return i.LanBroadcastEnabled()
}

// ProxySubServerReason 若该游戏服务器在配置中开启了群组子服转发（spigot.yml bungeecord: true 或 Paper velocity 转发），
// 返回不可单独开启局域网广播的中文原因；代理端或独立服务器返回空串。
func (i *Instance) ProxySubServerReason() string {
	if i == nil || mcsrc.KindOf(i.Core) == mcsrc.KindProxy || strings.TrimSpace(i.Dir) == "" {
		return ""
	}
	if b, ok := readSafeConfigFile(filepath.Join(i.Dir, "spigot.yml")); ok {
		if yamlHasBungeeCordTrue(b) {
			return proxySubServerHoldMsg
		}
	}
	if b, ok := readSafeConfigFile(filepath.Join(i.Dir, "config", "paper-global.yml")); ok {
		if yamlHasVelocityEnabled(b) {
			return proxySubServerHoldMsg
		}
	}
	if b, ok := readSafeConfigFile(filepath.Join(i.Dir, "paper.yml")); ok {
		if yamlHasVelocityEnabled(b) {
			return proxySubServerHoldMsg
		}
	}
	return ""
}

func readSafeConfigFile(path string) (string, bool) {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return "", false
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 256*1024))
	if err != nil {
		return "", false
	}
	return string(b), true
}

func stripYAMLComment(line string) string {
	inSingle, inDouble := false, false
	for idx := 0; idx < len(line); idx++ {
		switch line[idx] {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case '#':
			if !inSingle && !inDouble {
				return line[:idx]
			}
		}
	}
	return line
}

func yamlIndent(line string) int {
	n := 0
	for n < len(line) && (line[n] == ' ' || line[n] == '\t') {
		n++
	}
	return n
}

func yamlHasBungeeCordTrue(src string) bool {
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(stripYAMLComment(raw))
		if line == "" {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(k), "bungeecord") && strings.EqualFold(strings.TrimSpace(v), "true") {
			return true
		}
	}
	return false
}

// yamlHasVelocityEnabled 识别 Paper paper-global.yml 的 proxies.velocity.enabled: true 或旧版 paper.yml 的 velocity-support.enabled: true。
func yamlHasVelocityEnabled(src string) bool {
	inVelocity := false
	velIndent := -1
	for _, raw := range strings.Split(src, "\n") {
		clean := stripYAMLComment(raw)
		trimmed := strings.TrimSpace(clean)
		if trimmed == "" {
			continue
		}
		indent := yamlIndent(clean)
		if inVelocity && indent <= velIndent {
			inVelocity = false
			velIndent = -1
		}
		k, v, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.ToLower(strings.TrimSpace(v))
		if (key == "velocity" || key == "velocity-support") && val == "" {
			inVelocity = true
			velIndent = indent
			continue
		}
		if inVelocity && key == "enabled" && val == "true" {
			return true
		}
	}
	return false
}

var (
	reVelocityMotd = regexp.MustCompile(`(?m)^\s*motd\s*=\s*"([^"\r\n]*)"`)
	reBungeeMotd   = regexp.MustCompile(`(?m)^\s*motd\s*:\s*['"]?([^'"\r\n]+)['"]?`)
)

func cleanLanMOTD(motd, fallback string) string {
	clean := func(s string) string {
		s = strings.ReplaceAll(s, "\r", " ")
		s = strings.ReplaceAll(s, "\n", " ")
		for _, tok := range []string{"[MOTD]", "[/MOTD]", "[AD]", "[/AD]"} {
			s = strings.ReplaceAll(s, tok, "")
		}
		return strings.TrimSpace(s)
	}
	if s := clean(motd); s != "" {
		return s
	}
	if s := clean(fallback); s != "" {
		return s
	}
	return "Minecraft Server"
}

func (i *Instance) lanMOTD() string {
	motd := ""
	if mcsrc.KindOf(i.Core) == mcsrc.KindProxy {
		if i.Core == mcsrc.CoreVelocity {
			if b, ok := readSafeConfigFile(filepath.Join(i.Dir, "velocity.toml")); ok {
				if m := reVelocityMotd.FindStringSubmatch(b); len(m) > 1 {
					motd = m[1]
				}
			}
		} else {
			if b, ok := readSafeConfigFile(filepath.Join(i.Dir, "config.yml")); ok {
				if m := reBungeeMotd.FindStringSubmatch(b); len(m) > 1 {
					motd = m[1]
				}
			}
		}
	} else if p, err := serverprops.LoadProps(i.PropsPath()); err == nil {
		motd, _ = p.Get("motd")
	}
	return cleanLanMOTD(motd, i.Name)
}

// lanAnnouncePayload 构造 Minecraft 局域网广播报文：[MOTD]简介[/MOTD][AD]端口[/AD]。
func (i *Instance) lanAnnouncePayload() ([]byte, int) {
	port := i.ConnectPort()
	if port <= 0 {
		return nil, 0
	}
	msg := fmt.Sprintf("[MOTD]%s[/MOTD][AD]%d[/AD]", i.lanMOTD(), port)
	return []byte(msg), port
}

// syncLanBroadcast 根据实例当前运行状态、开关与子服检查结果，启动或停止局域网 UDP 广播协程。
func (i *Instance) syncLanBroadcast() {
	if i == nil {
		return
	}
	active := i.Status() == "running" && i.LanBroadcastSnapshot() && i.ProxySubServerReason() == "" && i.ConnectPort() > 0
	i.lanMu.Lock()
	defer i.lanMu.Unlock()
	if !active {
		if i.lanStop != nil {
			close(i.lanStop)
			i.lanStop = nil
		}
		return
	}
	if i.lanStop != nil {
		return
	}
	stop := make(chan struct{})
	i.lanStop = stop
	go i.runLanBroadcastLoop(stop)
}

func (i *Instance) stopLanBroadcast() {
	if i == nil {
		return
	}
	i.lanMu.Lock()
	if i.lanStop != nil {
		close(i.lanStop)
		i.lanStop = nil
	}
	i.lanMu.Unlock()
}

func (i *Instance) runLanBroadcastLoop(stop <-chan struct{}) {
	i.sendLanAnnounce()
	interval := lanBroadcastInterval
	if interval <= 0 {
		interval = 1500 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			i.sendLanAnnounce()
		}
	}
}

func (i *Instance) sendLanAnnounce() {
	payload, port := i.lanAnnouncePayload()
	if port <= 0 || len(payload) == 0 {
		return
	}
	dst := lanBroadcastTarget
	if dst == nil {
		return
	}
	// 单测使用的回环单播目标：直接发送，避免多网卡组播在沙箱里受限
	if !dst.IP.IsMulticast() {
		if c, err := net.DialUDP("udp4", nil, dst); err == nil {
			_, _ = c.Write(payload)
			_ = c.Close()
		}
		return
	}
	ips := broadcastLocalIPv4s()
	sent := false
	for _, ip := range ips {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip, Port: 0})
		if err != nil {
			continue
		}
		if _, err := c.WriteToUDP(payload, dst); err == nil {
			sent = true
		}
		_ = c.Close()
	}
	if !sent {
		if c, err := net.DialUDP("udp4", nil, dst); err == nil {
			_, _ = c.Write(payload)
			_ = c.Close()
		}
	}
}

func broadcastLocalIPv4s() []net.IP {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []net.IP
	seen := map[string]bool{}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		if isBroadcastIgnoredAdapter(ifc.Name) {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP == nil {
				continue
			}
			ip4 := ipn.IP.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsUnspecified() || ip4.IsLinkLocalUnicast() || ip4.IsMulticast() {
				continue
			}
			key := ip4.String()
			if !seen[key] {
				seen[key] = true
				out = append(out, ip4)
			}
		}
	}
	return out
}

func isBroadcastIgnoredAdapter(name string) bool {
	low := strings.ToLower(name)
	for _, kw := range []string{"wsl", "hyper-v", "vethernet", "vmware", "vmnet", "virtualbox", "vbox", "docker", "npcap", "loopback"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

// SetLanBroadcast 开关单台服务器的局域网列表广播，落盘并立即生效。
func (m *Manager) SetLanBroadcast(name string, enabled bool) error {
	i, err := m.Get(name)
	if err != nil {
		return err
	}
	if enabled {
		if why := i.ProxySubServerReason(); why != "" {
			return fmt.Errorf("%s", why)
		}
	}
	release, err := m.UseWorldInstance(i, "修改局域网广播")
	if err != nil {
		return err
	}
	defer release()
	i.procMu.Lock()
	old := i.LanBroadcast
	v := enabled
	i.LanBroadcast = &v
	if err := m.saveInstance(i); err != nil {
		i.LanBroadcast = old
		i.procMu.Unlock()
		return err
	}
	i.procMu.Unlock()
	i.syncLanBroadcast()
	return nil
}
