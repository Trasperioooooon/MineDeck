package inst

import (
	"bufio"
	"errors"
	"strings"
	"sync"
	"testing"

	"minedeck/internal/mcsrc"
)

func TestAlreadyStoppingOnlyWaits(t *testing.T) {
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
			if err := m.Command(i.Name, stopLine(core)); err != nil {
				t.Fatal(err)
			}
			if err := m.StopAndWait(i.Name, 0); !errors.Is(err, ErrStopTimeout) {
				t.Fatalf("已发过命令仍应等待退出：%v", err)
			}
			m.ShutdownForExit(0)
			if input.String() != stopLine(core)+"\n" || strings.Count(strings.Join(i.Console.Lines(), "\n"), "正在保存") != 1 {
				t.Fatalf("同一进程只能收到一次停止命令：%q %v", input.String(), i.Console.Lines())
			}
		})
	}
}

func TestExitAfterConsoleStop(t *testing.T) {
	var input strings.Builder
	p := &proc{stdin: bufio.NewWriter(&input)}
	i := &Instance{Settings: Settings{Name: "console", Core: mcsrc.CoreVanilla}, state: "running", Console: newConsole(), proc: p}
	t.Cleanup(func() { i.procMu.Lock(); i.proc = nil; i.procMu.Unlock() })
	m := autoManager(i)
	if err := m.Command(i.Name, "stop"); err != nil {
		t.Fatal(err)
	}
	m.ShutdownForExit(0)
	if input.String() != "stop\n" {
		t.Fatalf("退出时重复停止：%q", input.String())
	}
}
