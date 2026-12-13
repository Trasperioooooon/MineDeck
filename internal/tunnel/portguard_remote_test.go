package tunnel

import (
	"fmt"
	"strings"
	"testing"

	"minedeck/internal/app"
)

func TestCheckNonLocalIPAndPortGuard(t *testing.T) {
	for _, okIP := range []string{"", "127.0.0.1", " 127.0.0.1 "} {
		if err := CheckNonLocalIP(okIP); err != nil {
			t.Errorf("CheckNonLocalIP(%q) = %v, want nil", okIP, err)
		}
	}
	for _, badIP := range []string{"192.168.1.50", "10.0.0.2", "::1", "0.0.0.0", "169.254.169.254"} {
		if err := CheckNonLocalIP(badIP); err == nil {
			t.Errorf("CheckNonLocalIP(%q) should fail", badIP)
		}
	}

	tempBase(t)
	m := NewManager()
	m.SetGuardPort(27333)
	app.SetLocalAdminPort(17333)
	t.Cleanup(func() { app.SetLocalAdminPort(0) })

	for _, badPort := range []int{0, 1, 22, 80, 443, 1023, 27333, 17333, 65536} {
		if err := m.CheckNonLocalPort(badPort); err == nil {
			t.Errorf("CheckNonLocalPort(%d) should fail", badPort)
		}
	}
	for _, okPort := range []int{1024, 24454, 25565, 65535} {
		if err := m.CheckNonLocalPort(okPort); err != nil {
			t.Errorf("CheckNonLocalPort(%d) = %v, want nil", okPort, err)
		}
	}

	// Add/Start must also reject targeting LocalAdminPort when configured
	_, err := m.Add(Tunnel{Provider: "custom", Name: "bad-admin", ServerAddr: "frp.example.com", ServerPort: 7000, RemotePort: 30001, LocalPort: 17333})
	if err == nil || !strings.Contains(err.Error(), "本机管理端口") {
		t.Errorf("Add targeting LocalAdminPort = %v, want guard error", err)
	}

	// validateKeep 必须校验 custom 隧道非空 LocalIP 格式（含使用全局 frps 的分支）
	for i, badIP := range []string{"not-an-ip", "localhost", "192.168.1.50:80", "[::1]", "fe80::1%eth0", "127.0.0.1\nlocalPort = 22"} {
		if _, err := m.Add(Tunnel{Provider: "custom", Name: fmt.Sprintf("bad-ip-%d", i), ServerAddr: "frp.example.com", ServerPort: 7000, RemotePort: 30001, LocalIP: badIP, LocalPort: 25565}); err == nil || !strings.Contains(err.Error(), "本地目标 IP 格式无效") {
			t.Errorf("Add custom with invalid LocalIP %q = %v, want format error", badIP, err)
		}
		if _, err := m.Add(Tunnel{Provider: "custom", Name: fmt.Sprintf("bad-g-%d", i), RemotePort: 30002, LocalIP: badIP, LocalPort: 25565}); err == nil || !strings.Contains(err.Error(), "本地目标 IP 格式无效") {
			t.Errorf("Add global-frps custom with invalid LocalIP %q = %v, want format error", badIP, err)
		}
	}
	for i, okIP := range []string{"", "127.0.0.1", "10.0.0.5", "::1"} {
		tun := Tunnel{Provider: "custom", Name: fmt.Sprintf("ok-ip-%d", i), ServerAddr: "frp.example.com", ServerPort: 7000, RemotePort: 30010 + i, LocalIP: okIP, LocalPort: 25565}
		if err := validateKeep(&tun, false); err != nil {
			t.Errorf("validateKeep custom with valid LocalIP %q = %v, want nil", okIP, err)
		}
	}
}
