package catalog

import (
	"net"
	"sort"
	"strings"
)

// NetIface 检测到的虚拟局域网网卡及其 IPv4 地址（B3-08）。
type NetIface struct {
	Name string `json:"name"`
	IP   string `json:"ip"`
}

// NetInterfacesInfo GET /api/net/interfaces 的返回结构。
type NetInterfacesInfo struct {
	LanIPs []string   `json:"lanIps"`
	VLANs  []NetIface `json:"vlans"`
}

type rawNetIface struct {
	Name  string
	Flags net.Flags
	Addrs []net.IP
}

// netIfacesProbe 网卡采集钩子，单测里可替换为确定性假数据。
var netIfacesProbe = systemRawNetIfaces

func systemRawNetIfaces() []rawNetIface {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	out := make([]rawNetIface, 0, len(ifaces))
	for _, ifc := range ifaces {
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		var ips []net.IP
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP != nil {
				ips = append(ips, ipn.IP)
			}
		}
		out = append(out, rawNetIface{Name: ifc.Name, Flags: ifc.Flags, Addrs: ips})
	}
	return out
}

func collectNetIfaces() NetInterfacesInfo {
	lanIps, vlans := classifyNetIfaces(netIfacesProbe())
	return NetInterfacesInfo{LanIPs: lanIps, VLANs: vlans}
}

func classifyNetIfaces(raw []rawNetIface) (lanIps []string, vlans []NetIface) {
	lanIps = []string{}
	vlans = []NetIface{}
	seenLan := map[string]bool{}
	seenVlan := map[string]bool{}

	type lanCand struct {
		ip   string
		rank int
		seq  int
	}
	var cands []lanCand
	seq := 0

	for _, ifc := range raw {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		for _, ip := range ifc.Addrs {
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsUnspecified() || ip4.IsLinkLocalUnicast() || ip4.IsLinkLocalMulticast() || ip4.IsMulticast() {
				continue
			}
			ipStr := ip4.String()
			if label := detectVLANName(ifc.Name, ip4); label != "" {
				if !seenVlan[ipStr] {
					seenVlan[ipStr] = true
					vlans = append(vlans, NetIface{Name: label, IP: ipStr})
				}
				continue
			}
			if isVirtualHostAdapter(ifc.Name) {
				continue
			}
			if !seenLan[ipStr] {
				seenLan[ipStr] = true
				cands = append(cands, lanCand{ip: ipStr, rank: lanIPRank(ip4), seq: seq})
				seq++
			}
		}
	}

	sort.Slice(cands, func(i, j int) bool {
		if cands[i].rank != cands[j].rank {
			return cands[i].rank < cands[j].rank
		}
		return cands[i].seq < cands[j].seq
	})
	for _, c := range cands {
		lanIps = append(lanIps, c.ip)
	}
	return lanIps, vlans
}

func detectVLANName(ifaceName string, ip4 net.IP) string {
	low := strings.ToLower(strings.TrimSpace(ifaceName))
	switch {
	case strings.Contains(low, "radmin") || strings.Contains(low, "famatech"):
		return "Radmin VPN"
	case strings.Contains(low, "zerotier") || hasIfacePrefix(low, "zt"):
		return "ZeroTier"
	case strings.Contains(low, "tailscale") || (strings.HasPrefix(low, "utun") && isCGNAT(ip4)):
		return "Tailscale"
	case strings.Contains(low, "easytier"):
		return "EasyTier"
	case strings.Contains(low, "hamachi"):
		return "Hamachi"
	case strings.Contains(low, "oray") || strings.Contains(low, "pgy") || strings.Contains(ifaceName, "蒲公英"):
		return "蒲公英"
	case strings.Contains(low, "wireguard") || hasIfacePrefix(low, "wg"):
		return "WireGuard"
	default:
		return ""
	}
}

func hasIfacePrefix(low, prefix string) bool {
	if !strings.HasPrefix(low, prefix) {
		return false
	}
	if len(low) == len(prefix) {
		return true
	}
	ch := low[len(prefix)]
	return ch == ' ' || ch == '-' || ch == '_' || (ch >= '0' && ch <= '9')
}

func isCGNAT(ip4 net.IP) bool {
	return len(ip4) == 4 && ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127
}

func isVirtualHostAdapter(ifaceName string) bool {
	low := strings.ToLower(ifaceName)
	for _, kw := range []string{
		"wsl", "hyper-v", "vethernet", "vmware", "vmnet",
		"virtualbox", "vbox", "docker", "npcap", "loopback",
		"teredo", "isatap", "virbr",
	} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return strings.HasPrefix(low, "veth") || strings.HasPrefix(low, "br-")
}

func lanIPRank(ip4 net.IP) int {
	switch {
	case ip4[0] == 192 && ip4[1] == 168:
		return 0
	case ip4[0] == 10:
		return 1
	case ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31:
		return 2
	default:
		return 3
	}
}
