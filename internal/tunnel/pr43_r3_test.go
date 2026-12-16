package tunnel

import (
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/secret"
)

// TestPR43R3_N5_SetAutoStartPreservesBound 验证 N5：
// SetAutoStart 仅更新 AutoStart 并落盘，绝不覆盖隧道当前的 Bound 绑定实例。
func TestPR43R3_N5_SetAutoStartPreservesBound(t *testing.T) {
	origBase := app.Base
	oldKeyDir := secret.KeyDir()
	app.Base = t.TempDir()
	secret.SetKeyDir(app.Base)
	t.Cleanup(func() {
		app.Base = origBase
		secret.SetKeyDir(oldKeyDir)
	})

	m := NewManager()
	added, err := m.Add(Tunnel{
		Provider:   "custom",
		Name:       "跟随测试",
		ServerAddr: "frp.example.com",
		ServerPort: 7000,
		RemotePort: 30011,
		LocalPort:  25565,
		Bound:      "旧服务器",
		AutoStart:  false,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 先把绑定改到「新服务器」，再单独调 SetAutoStart(true)
	if err := m.BindActive(added.ID, "新服务器", nil); err != nil {
		t.Fatal(err)
	}
	if err := m.SetAutoStart(added.ID, true); err != nil {
		t.Fatalf("SetAutoStart(true) failed: %v", err)
	}

	// 重新从盘上加载确认 Bound 与 AutoStart 均正确落盘
	reloaded := NewManager()
	list := reloaded.List()
	if len(list) != 1 || list[0].Bound != "新服务器" || !list[0].AutoStart {
		t.Fatalf("reloaded tunnel mismatch: %+v", list)
	}

	if err := m.SetAutoStart("no-such-id", true); err == nil {
		t.Fatalf("SetAutoStart on missing tunnel expected error")
	}
}
