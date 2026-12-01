package inst

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/mcsrc"
)

func TestLanBroadcastDefaultAndProxySubServerHold(t *testing.T) {
	dir := t.TempDir()
	i := &Instance{
		Settings: Settings{Name: "生存服", Core: mcsrc.CorePaper, MC: "1.21.4"},
		Dir:      dir,
		Console:  newConsole(),
	}
	if !i.LanBroadcastEnabled() {
		t.Fatalf("nil LanBroadcast should default to true")
	}
	if why := i.ProxySubServerReason(); why != "" {
		t.Fatalf("standalone paper server should not be held: %q", why)
	}

	// 默认 Paper config/paper-global.yml 里 bungee-cord.online-mode: true 但 velocity.enabled: false 不得误报
	if err := os.MkdirAll(filepath.Join(dir, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	defaultPaperGlobal := "proxies:\n  bungee-cord:\n    online-mode: true\n  velocity:\n    enabled: false\n"
	if err := os.WriteFile(filepath.Join(dir, "config", "paper-global.yml"), []byte(defaultPaperGlobal), 0o644); err != nil {
		t.Fatal(err)
	}
	if why := i.ProxySubServerReason(); why != "" {
		t.Fatalf("default paper-global.yml should not trigger sub-server hold: %q", why)
	}

	// spigot.yml bungeecord: true 应识别为群组子服
	if err := os.WriteFile(filepath.Join(dir, "spigot.yml"), []byte("settings:\n  bungeecord: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if why := i.ProxySubServerReason(); why == "" {
		t.Fatalf("spigot.yml bungeecord: true should trigger sub-server hold")
	}

	// 去掉 spigot.yml，测 Paper velocity.enabled: true
	_ = os.Remove(filepath.Join(dir, "spigot.yml"))
	velPaperGlobal := "proxies:\n  velocity:\n    enabled: true\n    online-mode: true\n"
	if err := os.WriteFile(filepath.Join(dir, "config", "paper-global.yml"), []byte(velPaperGlobal), 0o644); err != nil {
		t.Fatal(err)
	}
	if why := i.ProxySubServerReason(); why == "" {
		t.Fatalf("paper-global.yml velocity.enabled: true should trigger sub-server hold")
	}

	// 代理端自身不受子服限制
	proxyInst := &Instance{
		Settings: Settings{Name: "代理服", Core: mcsrc.CoreVelocity, MC: "3.4.0"},
		Dir:      dir,
		Console:  newConsole(),
	}
	if why := proxyInst.ProxySubServerReason(); why != "" {
		t.Fatalf("proxy server itself should not be held: %q", why)
	}
}

func TestLanBroadcastUDPAnnounceAndToggle(t *testing.T) {
	oldBase, oldSrv := app.Base, app.ServersDir
	t.Cleanup(func() { app.Base, app.ServersDir = oldBase, oldSrv })
	app.Base = t.TempDir()
	app.ServersDir = filepath.Join(app.Base, "servers")

	pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()

	oldTarget, oldInt := lanBroadcastTarget, lanBroadcastInterval
	t.Cleanup(func() {
		lanBroadcastTarget = oldTarget
		lanBroadcastInterval = oldInt
	})
	lanBroadcastTarget = pc.LocalAddr().(*net.UDPAddr)
	lanBroadcastInterval = 80 * time.Millisecond

	dir := filepath.Join(app.ServersDir, "lan1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte("server-port=25577\nmotd=Hello\\n[MOTD]World\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	i := &Instance{
		Settings: Settings{Name: "lan1", Core: mcsrc.CorePaper, MC: "1.21.4"},
		Dir:      dir,
		Console:  newConsole(),
		state:    "running",
	}
	m := &Manager{insts: map[string]*Instance{"lan1": i}}
	t.Cleanup(func() { i.stopLanBroadcast() })

	i.syncLanBroadcast()

	buf := make([]byte, 512)
	_ = pc.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, _, err := pc.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("expected UDP announce packet, got error: %v", err)
	}
	got := string(buf[:n])
	if !strings.HasPrefix(got, "[MOTD]") || !strings.HasSuffix(got, "[/MOTD][AD]25577[/AD]") {
		t.Fatalf("unexpected LAN announce payload: %q", got)
	}
	if strings.Contains(got, "\n") || strings.Count(got, "[MOTD]") != 1 {
		t.Fatalf("MOTD should be sanitized to single line without injected tags: %q", got)
	}

	// 关闭广播后应停止发送并写盘
	if err := m.SetLanBroadcast("lan1", false); err != nil {
		t.Fatalf("SetLanBroadcast(false) failed: %v", err)
	}
	if i.LanBroadcastSnapshot() {
		t.Fatalf("expected LanBroadcastSnapshot false after disabling")
	}
	// 排空通道里可能刚发出的旧包后确认不再收到新包
	time.Sleep(120 * time.Millisecond)
	for {
		_ = pc.SetReadDeadline(time.Now().Add(30 * time.Millisecond))
		if _, _, err := pc.ReadFromUDP(buf); err != nil {
			break
		}
	}
	_ = pc.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	if n2, _, err := pc.ReadFromUDP(buf); err == nil {
		t.Fatalf("expected no UDP packet after disabling, got %q", string(buf[:n2]))
	}
}
