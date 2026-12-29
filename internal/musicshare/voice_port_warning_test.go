package musicshare

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/mcsrc"
)

func TestBeforeStartVoicePortWarning(t *testing.T) {
	for _, tc := range []struct {
		name, status, local, other     string
		installed, peerInstalled, warn bool
	}{
		{"两台同时还在检查启动条件", "preparing", "", "", true, true, true},
		{"首次开服默认端口", "running", "", "", true, true, true},
		{"显式配置和默认相同", "running", "24454", "", true, true, true},
		{"语音跟随游戏端口", "starting", "", "-1", true, true, true},
		{"相同端口但另一台已停止", "stopped", "24454", "24454", true, true, false},
		{"另一台使用不同端口", "running", "24454", "24455", true, true, false},
		{"本机端口不同", "running", "24455", "24454", true, true, false},
		{"本机没有语音模组", "running", "24454", "", false, true, false},
		{"另一台只留下配置", "running", "", "24454", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			if tc.installed {
				e.addSVC()
			}
			peer := InstInfo{Name: "另一台", Dir: t.TempDir(), Core: mcsrc.CorePaper, Status: tc.status, Port: defaultVoicePort}
			if tc.status == "preparing" {
				peer.Preparing, peer.Status = true, "stopped"
			}
			e.inst.add(peer)
			if tc.peerInstalled {
				writeZip(t, filepath.Join(peer.Dir, "plugins", "renamed.jar"), map[string]string{"plugin.yml": "name: voicechat\nversion: 2.6.27\n"})
			}
			here, _ := e.inst.Info(instName)
			configs := map[string]string{svcConfigPath(e.dir, here.Core): tc.local, svcConfigPath(peer.Dir, peer.Core): tc.other}
			for path, port := range configs {
				if port == "" {
					continue
				}
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("port="+port+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			e.s.BeforeStart(instName)
			c, _ := e.inst.Console(instName)
			log := strings.Join(c.Lines(), "\n")
			if got := strings.Contains(log, "24454") && strings.Contains(log, peer.Name) && strings.Contains(log, "Simple Voice Chat"); got != tc.warn {
				t.Fatalf("启动前提示=%v，期望 %v，控制台 %q", got, tc.warn, log)
			}
			for path, port := range configs {
				b, err := os.ReadFile(path)
				if port == "" && !os.IsNotExist(err) || port != "" && (err != nil || string(b) != "port="+port+"\n") {
					t.Errorf("端口检查不应写配置：%q %v", b, err)
				}
			}
		})
	}
}
