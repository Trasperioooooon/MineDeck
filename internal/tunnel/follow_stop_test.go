package tunnel

import (
	"errors"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFollowStopRechecksEachTunnel(t *testing.T) {
	for _, tc := range []string{"服务器重新启动", "语音隧道重启", "语音隧道改绑", "取消跟随"} {
		t.Run(tc, func(t *testing.T) {
			tempBase(t)
			m := NewManager()
			game := &Tunnel{ID: "game", Name: "游戏", Bound: "s", AutoStart: true}
			voice := &Tunnel{ID: "voice", Name: "语音", Bound: "s", AutoStart: true, Purpose: PurposeVoice}
			m.tunnels = []*Tunnel{game, voice}
			// 不创建真实进程。只观察被选中的运行记录是否被标记为已停止。
			m.running[game.ID] = &runState{cmd: &exec.Cmd{}}
			m.running[voice.ID] = &runState{cmd: &exec.Cmd{}}
			state := "stopped"
			m.SetAutoHook(func(a AutoAction) {
				if a.Args["id"] != "game" {
					return
				}
				m.mu.Lock()
				defer m.mu.Unlock()
				switch tc {
				case "服务器重新启动":
					state = "starting"
				case "语音隧道重启":
					m.running[voice.ID] = &runState{cmd: &exec.Cmd{}}
				case "语音隧道改绑":
					voice.Bound = "new"
				case "取消跟随":
					voice.AutoStart = false
				}
			})
			n := m.stopBound(m.newFollowEvent("s", func(string) string { return state }))
			if n != 1 || !m.running[game.ID].stopped || m.running[voice.ID].stopped || len(m.Console(voice.ID).Lines()) != 0 {
				t.Fatalf("实际停了 %d 条，后一条不应被停止或留下停服日志", n)
			}
		})
	}
}

func TestFollowStopDuringStart(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		auto, restart, failed, rebind bool
	}{
		{name: "停服", auto: true},
		{name: "改绑以后新服务器停服", auto: true, rebind: true},
		{name: "服务器又启动", auto: true, restart: true},
		{name: "没有开启跟随"},
		{name: "启动失败后手动重试", auto: true, failed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tempBase(t)
			useSelfAsFrpc(t, lineConnected)
			m := NewManager()
			oldWait := stopWait
			stopWait = 10 * time.Second
			t.Cleanup(func() { m.StopAll(); stopWait = oldWait })
			tun, err := m.Add(Tunnel{Provider: "custom", Name: "MC", ServerAddr: "frp.example.com", ServerPort: 7000, RemotePort: 25566, LocalPort: 25565, Bound: "s", AutoStart: tc.auto})
			if err != nil {
				t.Fatal(err)
			}
			var notes []AutoAction
			m.SetAutoHook(func(a AutoAction) { notes = append(notes, a) })
			// 停服检查恰好落在启动已登记、进程还没交给管理器的间隙。
			launch := startFrpc
			startFrpc = func(cmd *exec.Cmd) error {
				state, bound := "stopped", "s"
				if tc.rebind {
					bound = "other"
					if err := m.BindActive(tun.ID, bound, nil); err != nil {
						return err
					}
				}
				m.stopBound(m.newFollowEvent(bound, func(string) string { return state }))
				if tc.restart {
					state = "starting"
				}
				if tc.failed {
					return errors.New("测试启动失败")
				}
				return launch(cmd)
			}
			err = m.Start(tun.ID)
			if tc.failed {
				if err == nil {
					t.Fatal("没有触发启动失败")
				}
				startFrpc = launch
				err = m.Start(tun.ID)
			}
			wantStop := tc.auto && !tc.restart && !tc.failed
			if wantStop && err != errStartStopped || !wantStop && err != nil {
				t.Fatalf("启动结果 %v", err)
			}
			if st := m.List()[0]; st.Running == wantStop {
				t.Errorf("运行状态不符，running=%v", st.Running)
			}
			if tc.rebind {
				log := strings.Join(m.Console(tun.ID).Lines(), "\n")
				if !strings.Contains(log, "服务器「other」停了") || strings.Contains(log, "服务器「s」停了") {
					t.Errorf("停服日志应指向新绑定的服务器：%q", log)
				}
			}
			if len(notes) != 0 {
				t.Errorf("跟随记录不符: %+v", notes)
			}
		})
	}
}

// 把同一服务商准备 frpc 的锁占住，经过真实跟随启动路径，验证退出、重启和操作记录。
func TestFollowStopWhilePreparingFrpc(t *testing.T) {
	for _, tc := range []string{"仍在停服", "重启后再次停服", "旧延时到期"} {
		t.Run(tc, func(t *testing.T) {
			tempBase(t)
			useSelfAsFrpc(t, lineConnected)
			oldDelay, oldWait := startDelay, stopWait
			startDelay = 0
			t.Cleanup(func() { startDelay, stopWait = oldDelay, oldWait })
			m := NewManager()
			tun, err := m.Add(Tunnel{Provider: "custom", Name: "game", ServerAddr: "frp.example.com", ServerPort: 7000, RemotePort: 25566, LocalPort: 25565, Bound: "s", AutoStart: true})
			if err != nil {
				t.Fatal(err)
			}
			launch := startFrpc
			launched := false
			startFrpc = func(cmd *exec.Cmd) error { launched = true; return launch(cmd) }
			t.Cleanup(func() { stopWait = 10 * time.Second; m.StopAll() })
			notes := make(chan AutoAction, 4)
			m.SetAutoHook(func(a AutoAction) { notes <- a })
			frpcLocks["custom"].Lock()
			release := sync.OnceFunc(frpcLocks["custom"].Unlock)
			defer release()
			m.StartBound("s")
			for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
				m.mu.Lock()
				pending := m.starting[tun.ID] != nil
				m.mu.Unlock()
				if pending {
					break
				}
				if time.Now().After(end) {
					t.Fatal("没有进入准备阶段")
				}
			}
			// 同服已运行的语音隧道应当场停止，另一台服务器不受影响。
			voice, other := &runState{cmd: &exec.Cmd{}}, &runState{cmd: &exec.Cmd{}}
			m.mu.Lock()
			m.tunnels = append(m.tunnels, &Tunnel{ID: "v", Bound: "s", AutoStart: true, Purpose: PurposeVoice}, &Tunnel{ID: "o", Bound: "other", AutoStart: true})
			m.running["v"], m.running["o"] = voice, other
			m.mu.Unlock()
			e := m.newFollowEvent("s", func(string) string { return "stopped" })
			if tc == "旧延时到期" {
				m.newFollowEvent("s", nil)
			}
			n := m.stopBound(e)
			if tc == "重启后再次停服" {
				m.newFollowEvent("s", nil)
				m.newFollowEvent("s", func(string) string { return "stopped" })
			}
			wantStop := tc != "旧延时到期"
			if (n == 1) != wantStop || voice.stopped != wantStop || other.stopped {
				t.Error("影响了其他隧道或漏停了语音隧道")
			}
			if wantStop {
				select {
				case a := <-notes:
					if a.Op != "tunnel.stop" || a.Args["id"] != "v" {
						t.Errorf("操作记录错误: %+v", a)
					}
				default:
					t.Error("没有记录停止语音隧道")
				}
			}
			m.mu.Lock()
			delete(m.running, "v")
			delete(m.running, "o")
			m.mu.Unlock()
			release()
			select {
			case a := <-notes:
				canceled := tc == "仍在停服"
				if a.Op != "tunnel.start" || a.Args["id"] != tun.ID || (a.Err != nil) != canceled || launched == canceled || len(notes) != 0 {
					t.Fatalf("启动记录或进程状态不符：%+v launched=%v", a, launched)
				}
				if canceled {
					if err := m.CheckDelete(tun.ID); err != nil {
						t.Fatal("启动结束后仍占位", err)
					}
					if err := m.Start(tun.ID); err != nil {
						t.Fatal("启动取消后应能立即重试", err)
					}
				}
			case <-time.After(10 * time.Second):
				t.Fatal("跟随启动没有结束")
			}
		})
	}
}

func TestFollowStopRechecksPendingBinding(t *testing.T) {
	for _, rebind := range []bool{true, false} {
		tempBase(t)
		m := NewManager()
		tun, err := m.Add(Tunnel{Provider: "custom", Name: "MC", ServerAddr: "frp.example.com", ServerPort: 7000, RemotePort: 25566, LocalPort: 25565, Bound: "s", AutoStart: true})
		if err != nil {
			t.Fatal(err)
		}
		pending := &startState{}
		m.starting[tun.ID] = pending
		m.stopBound(m.newFollowEvent("s", nil))
		if pending.stop == nil {
			t.Fatal("没有登记停服")
		}
		if rebind {
			err = m.BindActive(tun.ID, "other", nil)
		} else {
			err = m.SetAutoStart(tun.ID, false)
		}
		if err != nil {
			t.Fatal(err)
		}
		m.mu.Lock()
		stop := m.cancelStartLocked(pending, m.get(tun.ID))
		m.mu.Unlock()
		if stop != nil {
			t.Fatal("不再跟随这台服务器，不应因其停服而取消")
		}
	}
}
