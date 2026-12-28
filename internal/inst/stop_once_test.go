package inst

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"minedeck/internal/mcsrc"
)

// MineDeck 自己的停服命令对同一个进程只发一次；用户在控制台打的一律照发。
func TestStopCommandSentOnce(t *testing.T) {
	for _, core := range []mcsrc.Core{mcsrc.CoreVanilla, mcsrc.CoreWaterfall} {
		t.Run(string(core), func(t *testing.T) {
			var input strings.Builder
			p := &proc{stdin: bufio.NewWriter(&input)}
			i := &Instance{Settings: Settings{Name: "stopping", Core: core}, state: "running", Console: newConsole(), proc: p}
			t.Cleanup(func() { i.procMu.Lock(); i.proc = nil; i.procMu.Unlock() })
			m := autoManager(i)
			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() {
					if err := m.Stop(i.Name); err != nil {
						t.Error(err)
					}
				})
			}
			wg.Wait()
			if err := m.StopAndWait(i.Name, 0); !errors.Is(err, ErrStopTimeout) {
				t.Fatalf("已发过命令仍应等待退出：%v", err)
			}
			m.ShutdownForExit(0)
			once := stopLine(core) + "\n"
			if input.String() != once || strings.Count(strings.Join(i.Console.Lines(), "\n"), "正在保存") != 1 {
				t.Fatalf("MineDeck 只应发一次停止命令：%q %v", input.String(), i.Console.Lines())
			}
			if err := m.Command(i.Name, stopLine(core)); err != nil {
				t.Fatal(err)
			}
			if input.String() != once+once || i.Console.Lines()[len(i.Console.Lines())-1] != "> "+stopLine(core) {
				t.Fatalf("用户打的命令应照发并回显：%q %v", input.String(), i.Console.Lines())
			}
		})
	}
}

// 服务端不一定认得用户打的那一句（实测 Paper 1.20.1 不认 /stop，原版 1.21.1 不认大写的 STOP），MineDeck 却已经记成「停止中」。
// 之后无论再打一次、点停止、换地图还是退出程序，都要真的把停服命令发出去。
func TestUnrecognizedConsoleStopDoesNotBlock(t *testing.T) {
	for name, stop := range map[string]func(*Manager, *Instance) error{
		"再打 stop": func(m *Manager, i *Instance) error { return m.Command(i.Name, "stop") },
		"点停止":     func(m *Manager, i *Instance) error { return m.Stop(i.Name) },
		"换地图":     func(m *Manager, i *Instance) error { return m.StopAndWait(i.Name, 20*time.Second) },
		"退出程序":    func(m *Manager, i *Instance) error { m.ShutdownForExit(20 * time.Second); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			m, l := exitServers(t, "slash")
			i := l[0]
			startAndWait(t, m, i)
			if err := m.Command(i.Name, "/stop"); err != nil {
				t.Fatal(err)
			}
			if i.Status() != "stopping" || i.PID() == 0 {
				t.Fatalf("应记成停止中、进程还在：%s %d", i.Status(), i.PID())
			}
			if err := stop(m, i); err != nil {
				t.Fatal(err)
			}
			waitStatus(t, i, "stopped")
			if i.LastExit() != "clean" {
				t.Fatalf("应正常停下，不是强制结束：%q", i.LastExit())
			}
		})
	}
}

// hangingServer 收到 stop、说了正在停止，进程却不退出（插件或模组留着线程）。
func hangingServer(t *testing.T) (*Manager, *Instance) {
	t.Helper()
	if os.PathSeparator == '\\' {
		t.Skip("假服务端是 shell 脚本")
	}
	old := stopKillAfter
	stopKillAfter = time.Second
	t.Cleanup(func() { stopKillAfter = old })
	m, l := exitServers(t, "hanging")
	sh := filepath.Join(t.TempDir(), "java")
	script := "#!/bin/sh\necho '[12:00:00] [Server thread/INFO]: Done (1.0s)! For help, type \"help\"'\n" +
		"while read -r l; do [ \"$l\" = stop ] && break; done\nexec sleep 600\n"
	if err := os.WriteFile(sh, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	l[0].JavaPath = sh
	startAndWait(t, m, l[0])
	return m, l[0]
}

// 控制台的 stop 和换地图停服都不起强制结束的计时。之后点停止或退出程序要补上，不能因为已经是「停止中」就什么也不做。
func TestHangingServerIsKilledAfterOtherStops(t *testing.T) {
	first := map[string]func(*testing.T, *Manager, *Instance){
		"控制台": func(t *testing.T, m *Manager, i *Instance) {
			if err := m.Command(i.Name, "stop"); err != nil {
				t.Fatal(err)
			}
		},
		"换地图": func(t *testing.T, m *Manager, i *Instance) {
			if err := m.StopAndWait(i.Name, 100*time.Millisecond); !errors.Is(err, ErrStopTimeout) {
				t.Fatalf("应等到超时：%v", err)
			}
		},
	}
	then := map[string]func(*Manager, *Instance){
		"点停止":  func(m *Manager, i *Instance) { _ = m.Stop(i.Name) },
		"退出程序": func(m *Manager, i *Instance) { m.ShutdownForExit(20 * time.Second) },
	}
	for a, begin := range first {
		for b, stop := range then {
			t.Run(a+"以后"+b, func(t *testing.T) {
				m, i := hangingServer(t)
				begin(t, m, i)
				if i.Status() != "stopping" {
					t.Fatalf("应是停止中：%s", i.Status())
				}
				stop(m, i)
				waitStatus(t, i, "stopped")
				if !consoleHas(i, "停止超时，强制结束进程") {
					t.Fatalf("应写明强制结束：%v", i.Console.Lines())
				}
			})
		}
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

// 换地图的停服命令写失败时要把状态改回去。写的途中用户又点了停止的，强制结束的计时已经开始，就不能再改回「运行中」。
func TestFailedWorldStopKeepsLaterStop(t *testing.T) {
	for _, taken := range []bool{false, true} {
		i := &Instance{Settings: Settings{Name: "world", Core: mcsrc.CoreVanilla}, state: "running", Console: newConsole()}
		m := autoManager(i)
		p := &proc{stdin: bufio.NewWriter(writerFunc(func([]byte) (int, error) {
			if taken {
				if err := m.Stop(i.Name); err != nil {
					t.Error(err)
				}
			}
			return 0, errors.New("管道断了")
		}))}
		i.proc = p
		t.Cleanup(func() { i.procMu.Lock(); i.proc = nil; i.procMu.Unlock() })
		if err := m.StopAndWait(i.Name, time.Second); err == nil || errors.Is(err, ErrStopTimeout) {
			t.Fatalf("命令没发出去应报错：%v", err)
		}
		i.procMu.Lock()
		state, user, sent := i.state, i.userStop, p.stopSent
		i.procMu.Unlock()
		if want := map[bool]string{false: "running", true: "stopping"}[taken]; state != want || user != taken || sent != taken {
			t.Fatalf("途中又点了停止=%v：状态 %s，应为 %s（%v %v）", taken, state, want, user, sent)
		}
	}
}
