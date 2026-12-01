package catalog

import (
	"net"
	"slices"
	"testing"
)

func TestNetIfacesClassification(t *testing.T) {
	up := net.FlagUp | net.FlagBroadcast | net.FlagMulticast
	raw := []rawNetIface{
		{Name: "Loopback Pseudo-Interface 1", Flags: up | net.FlagLoopback, Addrs: []net.IP{net.ParseIP("127.0.0.1")}},
		{Name: "Disconnected", Flags: 0, Addrs: []net.IP{net.ParseIP("192.168.1.99")}},
		{Name: "vEthernet (WSL)", Flags: up, Addrs: []net.IP{net.ParseIP("172.22.48.1")}},
		{Name: "VMware Network Adapter VMnet8", Flags: up, Addrs: []net.IP{net.ParseIP("192.168.111.1")}},
		{Name: "VirtualBox Host-Only Network", Flags: up, Addrs: []net.IP{net.ParseIP("192.168.56.1")}},
		{Name: "DockerNAT", Flags: up, Addrs: []net.IP{net.ParseIP("10.0.75.1")}},
		{Name: "WLAN", Flags: up, Addrs: []net.IP{net.ParseIP("169.254.12.34"), net.ParseIP("10.0.0.5"), net.ParseIP("192.168.1.23")}},
		{Name: "Ethernet", Flags: up, Addrs: []net.IP{net.ParseIP("172.16.8.10")}},
		{Name: "Radmin VPN", Flags: up, Addrs: []net.IP{net.ParseIP("26.18.4.77")}},
		{Name: "ZeroTier One [a1b2c3]", Flags: up, Addrs: []net.IP{net.ParseIP("10.147.20.3")}},
		{Name: "utun4", Flags: up, Addrs: []net.IP{net.ParseIP("100.88.12.5")}},
		{Name: "OrayBoxVPN", Flags: up, Addrs: []net.IP{net.ParseIP("172.16.3.21")}},
		{Name: "EasyTier", Flags: up, Addrs: []net.IP{net.ParseIP("10.126.126.1")}},
		{Name: "wg0", Flags: up, Addrs: []net.IP{net.ParseIP("10.99.0.2")}},
	}

	lanIps, vlans := classifyNetIfaces(raw)
	wantLan := []string{"192.168.1.23", "10.0.0.5", "172.16.8.10"}
	if !slices.Equal(lanIps, wantLan) {
		t.Fatalf("lanIps = %v, want %v", lanIps, wantLan)
	}
	wantVlans := []NetIface{
		{Name: "Radmin VPN", IP: "26.18.4.77"},
		{Name: "ZeroTier", IP: "10.147.20.3"},
		{Name: "Tailscale", IP: "100.88.12.5"},
		{Name: "蒲公英", IP: "172.16.3.21"},
		{Name: "EasyTier", IP: "10.126.126.1"},
		{Name: "WireGuard", IP: "10.99.0.2"},
	}
	if !slices.Equal(vlans, wantVlans) {
		t.Fatalf("vlans = %+v, want %+v", vlans, wantVlans)
	}

	// 空输入返回非 nil 空切片
	emptyLan, emptyVlan := classifyNetIfaces(nil)
	if emptyLan == nil || len(emptyLan) != 0 || emptyVlan == nil || len(emptyVlan) != 0 {
		t.Fatalf("expected non-nil empty slices, got %#v / %#v", emptyLan, emptyVlan)
	}
}
