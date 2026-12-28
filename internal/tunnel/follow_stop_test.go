package tunnel

import (
	"os/exec"
	"testing"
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
			n := m.stopBound("s", func(string) string { return state })
			if n != 1 || !m.running[game.ID].stopped || m.running[voice.ID].stopped || len(m.Console(voice.ID).Lines()) != 0 {
				t.Fatalf("实际停了 %d 条，后一条不应被停止或留下停服日志", n)
			}
		})
	}
}
