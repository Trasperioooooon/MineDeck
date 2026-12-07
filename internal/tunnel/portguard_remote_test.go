package tunnel

import (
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
}
