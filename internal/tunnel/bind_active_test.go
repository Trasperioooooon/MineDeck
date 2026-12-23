package tunnel

import (
	"path/filepath"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/events"
	"minedeck/internal/secret"
)

func TestBindActiveUpdatesWhileRunningAndRepublishesUp(t *testing.T) {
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
		Name:       "迁移测试",
		ServerAddr: "frp.example.com",
		ServerPort: 7000,
		RemotePort: 30001,
		LocalPort:  25565,
		Purpose:    PurposeVoice,
	})
	if err != nil {
		t.Fatal(err)
	}
	// 模拟运行中且已在线、拿到公网地址
	m.mu.Lock()
	m.get(added.ID).PublicAddr = "frp.example.com:30001"
	m.running[added.ID] = &runState{online: true}
	m.mu.Unlock()

	ch := make(chan events.Event, 4)
	events.Subscribe(func(e events.Event) {
		if e.Type == "tunnel.up" && e.Data["id"] == added.ID {
			select {
			case ch <- e:
			default:
			}
		}
	})

	auto := true
	if err := m.BindActive(added.ID, "生存服", &auto); err != nil {
		t.Fatalf("BindActive 失败: %v", err)
	}

	// 验证落盘与内存状态
	if _, err := filepath.Abs(m.file()); err != nil {
		t.Fatal(err)
	}
	got := m.List()
	if len(got) != 1 || got[0].Bound != "生存服" || !got[0].AutoStart {
		t.Fatalf("BindActive 状态不对: %+v", got)
	}

	// 验证重发 tunnel.up 供 musicshare 同步 voice_host
	select {
	case ev := <-ch:
		if ev.Type != "tunnel.up" || ev.Data["id"] != added.ID || ev.Data["addr"] != "frp.example.com:30001" {
			t.Fatalf("tunnel.up 事件内容不对: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("在线隧道 BindActive 后应重发 tunnel.up 事件")
	}

	// 不存在的隧道报错
	if err := m.BindActive("tun999", "生存服", nil); err == nil {
		t.Fatal("不存在的隧道 BindActive 应返回错误")
	}
}
