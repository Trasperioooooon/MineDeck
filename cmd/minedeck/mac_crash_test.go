package main

import (
	"testing"
	"time"

	"minedeck/internal/machost"
)

// stop 由收尾协程发出，等到它以后才检查顺序。
type crashShell struct {
	fakeMacShell
	posted chan string
}

func (s *crashShell) Post(op, arg string) { s.posted <- op }

func TestMacCrashQuit(t *testing.T) {
	for _, tc := range []struct {
		running int
		action  string
	}{{0, "quit"}, {1, "stopAndQuit"}} {
		shell := &crashShell{posted: make(chan string, 8)}
		w := newMacWindow(shell, uiURL(0, ""), func() { shell.posted <- "stopAll" })
		defer close(w.done)
		w.running = func() int { return tc.running }
		for _, want := range []string{"reload", "reload", "reload", tc.action} {
			w.held, w.ask = true, closeAsker{askedAt: time.Now(), acked: true}
			got, err := w.event(machost.Event{Kind: "crash"})
			if err != nil || got != want || w.held || w.ask != (closeAsker{}) {
				t.Fatalf("网页进程退出后的动作应为 %s，得到 %v，%v，%+v", want, got, err, w.ask)
			}
		}
		if len(shell.posted) != 0 {
			t.Fatal("选择退出前不应开始收尾")
		}
		if _, err := w.event(machost.Event{Kind: "quitAfterCrash"}); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"ending", "stopAll", "stop"} {
			select {
			case got := <-shell.posted:
				if got != want {
					t.Fatalf("收尾应为 %s，实际为 %s", want, got)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("没有收到 %s", want)
			}
		}
	}
}

func TestMacCrashDoesNotBypassRegularQuit(t *testing.T) {
	shell := &fakeMacShell{}
	w := newMacWindow(shell, uiURL(27333, ""), func() {})
	defer close(w.done)
	w.running = func() int { return 1 }
	for range 4 {
		_, _ = w.event(machost.Event{Kind: "crash"})
	}
	if _, err := w.event(macMessage("quitAfterCrash")); err == nil {
		t.Fatal("网页不应能发送原生崩溃提示的选择")
	}
	if _, err := w.event(machost.Event{Kind: "quit"}); err != nil {
		t.Fatal(err)
	}
	if len(shell.calls) != 1 || shell.calls[0] != "ask"+closeAskJS(false, 1, false) {
		t.Fatalf("普通退出仍需页面确认：%v", shell.calls)
	}
}
