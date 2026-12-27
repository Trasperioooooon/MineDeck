package main

import (
	"minedeck/internal/machost"
	"testing"
	"time"
)

func TestMacQuitDecision(t *testing.T) {
	for _, c := range []struct {
		running   int
		held, ask bool
	}{{0, false, false}, {0, true, true}, {2, false, true}, {2, true, true}} {
		shell := &fakeMacShell{}
		stopped := make(chan struct{})
		w := newMacWindow(shell, uiURL(27333, ""), func() { close(stopped) })
		w.running = func() int { return c.running }
		if _, err := w.event(macMessage("hostPageHeld", c.held)); err != nil {
			t.Fatal(err)
		}
		w.requestQuit(time.Now())
		if c.ask {
			if len(shell.calls) != 1 || shell.calls[0] != "ask"+closeAskJS(false, c.running, false) {
				t.Fatal(shell.calls)
			}
			if _, err := w.event(macMessage("hostCloseAck")); err != nil || !w.ask.acked {
				t.Fatal("未收到确认回应")
			}
		} else {
			select {
			case <-stopped:
			case <-time.After(time.Second):
				t.Fatal("未执行停服")
			}
		}
		close(w.done)
	}
}
func TestMacQuitTimeoutAndSession(t *testing.T) {
	for _, reason := range []string{"rlgo", "rest", "shut", ""} {
		shell := &fakeMacShell{}
		stopped := make(chan struct{})
		w := newMacWindow(shell, uiURL(27333, ""), func() { close(stopped) })
		w.running = func() int { return 1 }
		if system := w.systemQuit(reason); system != (reason != "") {
			t.Fatal(reason)
		}
		if reason == "" {
			now := time.Now()
			w.requestQuit(now)
			w.requestQuit(now.Add(time.Second))
			w.requestQuit(now.Add(closeAckTimeout))
		}
		select {
		case <-stopped:
		case <-time.After(time.Second):
			t.Fatal(reason)
		}
		close(w.done)
	}
}

func TestMacOtherQuitReasonsRequireConfirmation(t *testing.T) {
	for _, reason := range []string{"logo", "rrst", "rsdn", "quia", ""} {
		w := newMacWindow(&fakeMacShell{}, uiURL(27333, ""), func() {})
		w.running = func() int { return 1 }
		if w.systemQuit(reason) {
			t.Fatalf("unexpected system termination %q", reason)
		}
		w.held = true
		if _, err := w.event(machost.Event{Kind: "crash"}); err != nil || w.held {
			t.Fatal("未清理失效页面状态")
		}
	}
}
