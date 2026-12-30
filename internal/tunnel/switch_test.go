package tunnel

import (
	"errors"
	"os/exec"
	"sync"
	"testing"
	"time"
)

func switchFixture(t *testing.T) (*Manager, *Switch) {
	t.Helper()
	tempBase(t)
	m := NewManager()
	for _, item := range []Tunnel{
		{Name: "game", Provider: "custom", LocalPort: 25565, RemotePort: 30001, AutoStart: true},
		{Name: "voice", Provider: "custom", Purpose: PurposeVoice, Proto: "udp", LocalPort: 24454, RemotePort: 30001, AutoStart: true},
		openfrpTunnel("target"),
	} {
		if item.Provider == "custom" {
			item.Bound = "s"
		}
		if _, err := m.Add(item); err != nil {
			t.Fatal(err)
		}
	}
	for _, tun := range m.tunnels[:2] {
		m.running[tun.ID] = &runState{cmd: &exec.Cmd{}, online: true}
	}
	list := m.List()
	x, err := m.PrepareSwitch("test", list[:2], list[2], 25565, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	return m, x
}

func TestSwitchKeepsOldUntilOnlineAndSaved(t *testing.T) {
	for _, mode := range []string{"未上线", "保存失败", "语音改绑", "原隧道配置改变", "连接断开", "成功"} {
		t.Run(mode, func(t *testing.T) {
			m, x := switchFixture(t)
			id := x.before.ID
			st := m.List()
			if st[2].SwitchTask == "" || st[2].SwitchFrom != st[0].ID || st[2].AutoStart {
				t.Fatalf("缺少试连标记：%+v", st[2])
			}
			if m.CheckDelete(id) == nil || m.SetAutoStart(id, true) == nil || m.BindActive(id, "other", nil) == nil || m.Start(id) == nil {
				t.Fatal("试连时不应允许另一窗口删除、改绑或启动目标")
			}
			x.run = &runState{cmd: &exec.Cmd{}, online: mode != "未上线"}
			m.running[id] = x.run
			switch mode {
			case "保存失败":
				restore := blockSave(t)
				defer restore()
			case "语音改绑":
				if err := m.BindActive(st[1].ID, "other", nil); err != nil {
					t.Fatal(err)
				}
			case "原隧道配置改变":
				m.get(st[0].ID).RemotePort++
			case "连接断开":
				x.run.online = false
			}
			err := x.Commit()
			after := m.List()
			if mode == "成功" {
				if err != nil || after[2].SwitchFrom != "" || after[2].SwitchTask != "" || !after[2].Online || after[2].Bound != "s" {
					t.Fatalf("切换结果：%v %+v", err, after)
				}
				for _, st := range after[:2] {
					if st.Bound != "" || st.AutoStart || !m.running[st.ID].stopped {
						t.Fatalf("旧隧道未停止解绑：%+v", st)
					}
				}
				disk := NewManager().List()
				if len(disk) != 3 || disk[0].Bound != "" || disk[1].Bound != "" || disk[2].SwitchFrom != "" {
					t.Fatal("重载后绑定不符")
				}
				return
			}
			if err == nil {
				t.Fatal("不应提交")
			}
			for i, old := range after[:2] {
				bound := "s"
				if mode == "语音改绑" && i == 1 {
					bound = "other"
				}
				if old.Bound != bound || !old.AutoStart || m.running[old.ID].stopped {
					t.Fatalf("动了原隧道：%+v", old)
				}
			}
		})
	}
}

func TestSwitchRetryAfterReload(t *testing.T) {
	m, x := switchFixture(t)
	if err := x.Abort(); err != nil {
		t.Fatal(err)
	}
	m = NewManager()
	list := m.List()
	if len(list) != 3 || list[2].SwitchFrom != list[0].ID || list[2].SwitchTask != "" {
		t.Fatalf("重试关系没有保留：%+v", list)
	}
	if _, err := m.PrepareSwitch("test", list[:2], list[2], 25565, 0, nil); err != nil {
		t.Fatal(err)
	}
}

func TestSwitchAbortCustomTrial(t *testing.T) {
	tempBase(t)
	useSelfAsFrpc(t, lineConnected)
	oldWait := stopWait
	stopWait = 10 * time.Second
	m := NewManager()
	t.Cleanup(func() { m.StopAll(); stopWait = oldWait })
	old := openfrpTunnel("platform")
	old.Bound = "s"
	if _, err := m.Add(old); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Add(Tunnel{Provider: "custom", Name: "trial", Bound: "s", LocalPort: 25566, RemotePort: 30002, ServerAddr: "frp.example.com", ServerPort: 7000}); err != nil {
		t.Fatal(err)
	}
	list := m.List()
	x, err := m.PrepareSwitch("test", list[:1], list[1], 25565, 30003, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := x.Start(); err != nil {
		t.Fatal(err)
	}
	if trial := m.List()[1]; !trial.Running || trial.AutoStart || trial.RemotePort != 30003 {
		t.Fatalf("试连配置：%+v", trial)
	}
	if err := x.Abort(); err != nil {
		t.Fatal(err)
	}
	got := m.List()
	if got[1].SwitchTask != "" || got[1].Running || got[1].LocalPort != 25566 || got[1].RemotePort != 30002 || got[0].Bound != "s" {
		t.Fatalf("没有恢复已有配置：%+v", got)
	}
}

func TestSwitchVoiceRejectsNewBinding(t *testing.T) {
	tempBase(t)
	m := NewManager()
	v, err := m.Add(Tunnel{Provider: "custom", Name: "voice", Purpose: PurposeVoice, Proto: "udp", Bound: "s", LocalPort: 24454, RemotePort: 30001})
	if err != nil {
		t.Fatal(err)
	}
	before := m.List()[0]
	if err := m.BindActive(v.ID, "other", nil); err != nil {
		t.Fatal(err)
	}
	if err := m.ResumeSwitchVoice("task", before, 30002); err == nil {
		t.Fatal("不应启用已改绑的语音隧道")
	}
	if now := m.List()[0]; now.Bound != "other" || now.RemotePort != 30001 || now.AutoStart || now.Running {
		t.Fatalf("不应改变其他实例的语音配置：%+v", now)
	}
}

// 试连期间目标不会自动启动，但成功后将跟随服务器。此时发生的停服也必须生效。
func TestSwitchFollowStop(t *testing.T) {
	for _, when := range []string{"试连前", "试连中", "快速重启"} {
		t.Run(when, func(t *testing.T) {
			tempBase(t)
			useSelfAsFrpc(t, lineConnected)
			m := NewManager()
			t.Cleanup(m.StopAll)
			old := openfrpTunnel("platform")
			old.Bound = "s"
			for _, st := range []Tunnel{
				{Provider: "custom", Name: "trial", Bound: "s", LocalPort: 25565, RemotePort: 30001, ServerAddr: "frp.example.com", ServerPort: 7000},
				old,
			} {
				if _, err := m.Add(st); err != nil {
					t.Fatal(err)
				}
			}
			list := m.List()
			x, err := m.PrepareSwitch("test", list[1:], list[0], 25565, 30002, nil)
			if err != nil {
				t.Fatal(err)
			}
			stop := func() { m.stopBound(m.newFollowEvent("s", func(string) string { return "stopped" })) }
			if when != "试连中" {
				stop()
				if when == "快速重启" {
					m.newFollowEvent("s", nil)
				}
			}
			err = x.Start()
			if err == nil {
				waitStatus(t, m, "试连成功", func(st Status) bool { return st.Online })
				if when == "试连中" {
					stop()
				}
				err = x.Commit()
			}
			if when == "快速重启" {
				if err != nil || !m.List()[0].Online || !m.List()[0].AutoStart {
					t.Fatalf("旧停服事件影响重启后的试连 %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("停服后仍然接管并开启了新隧道")
			}
			if err = x.Abort(); err != nil {
				t.Fatal(err)
			}
			if after := m.List(); after[0].Running || after[0].SwitchTask != "" || after[0].RemotePort != 30001 || after[1].Bound != "s" {
				t.Fatalf("停服应撤回试连并保留原绑定 %+v", after)
			}
		})
	}
}

// 等待平台答复和试连期间，原来停着的服务器都可能开服，原隧道随之启动。
func TestSwitchSourceStartsDuringSwitch(t *testing.T) {
	for _, phase := range []string{"创建中", "试连中", "原进程重启", "另一次试连"} {
		t.Run(phase, func(t *testing.T) {
			tempBase(t)
			m := NewManager()
			old, err := m.Add(Tunnel{Name: "game", Provider: "custom", Bound: "s", LocalPort: 25565, RemotePort: 30001, AutoStart: true})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := m.Add(openfrpTunnel("next")); err != nil {
				t.Fatal(err)
			}
			first := &runState{cmd: &exec.Cmd{}, online: true}
			if phase == "原进程重启" {
				m.running[old.ID] = first
			}
			list := m.List()
			current := &runState{cmd: &exec.Cmd{}, online: true}
			if phase == "创建中" {
				m.running[old.ID] = current
			}
			x, err := m.PrepareSwitch("switch", list[:1], list[1], 25565, 0, nil)
			if err != nil {
				t.Fatal(err)
			}
			m.running[old.ID] = current
			if phase == "另一次试连" {
				m.trials[old.ID] = &Switch{}
			}
			x.run = &runState{cmd: &exec.Cmd{}, online: true}
			m.running[x.before.ID] = x.run
			err = x.Commit()
			if phase == "另一次试连" {
				if err == nil || current.stopped || m.get(old.ID).Bound != "s" {
					t.Error("不能接管另一任务的试连")
				}
				return
			}
			if err != nil || !current.stopped || first.stopped || m.get(old.ID).Bound != "" || m.get(x.before.ID).Bound != "s" {
				t.Fatalf("应停止当前进程并完成切换：%v，已停止=%v", err, current.stopped)
			}
		})
	}
}

func TestSwitchSourceStartsWhilePreparingFrpc(t *testing.T) {
	tempBase(t)
	useSelfAsFrpc(t, lineConnected)
	m := NewManager()
	old, err := m.Add(Tunnel{Name: "game", Provider: "custom", ServerAddr: "frp.example.com", ServerPort: 7000, Bound: "s", LocalPort: 25565, RemotePort: 30001, AutoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Add(openfrpTunnel("next")); err != nil {
		t.Fatal(err)
	}
	list := m.List()
	x, err := m.PrepareSwitch("test", list[:1], list[1], 25565, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	x.run = &runState{cmd: &exec.Cmd{}, online: true}
	m.running[x.before.ID] = x.run
	startFrpc = func(*exec.Cmd) error { return errors.New("原隧道已经解绑，不应创建进程") }
	event := m.newFollowEvent("s", nil)
	frpcLocks["custom"].Lock()
	release := sync.OnceFunc(frpcLocks["custom"].Unlock)
	defer release()
	done := make(chan error, 1)
	go func() { done <- m.start(old.ID, "", event, nil) }()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		m.mu.Lock()
		starting := m.starting[old.ID] != nil
		m.mu.Unlock()
		if starting {
			break
		}
		if time.Now().After(end) {
			t.Fatal("未进入准备阶段")
		}
	}
	err = x.Commit()
	release()
	if got := <-done; err != nil || got != errSkipStart {
		t.Errorf("提交=%v，原隧道跟随启动=%v", err, got)
	}
}
