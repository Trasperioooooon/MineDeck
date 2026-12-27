package main

import (
	"encoding/json"
	"testing"
	"time"

	"minedeck/internal/machost"
)

type fakeMacShell struct{ calls []string }

func (f *fakeMacShell) Run(machost.Config, machost.Handler) bool { return false }
func (f *fakeMacShell) Post(op, arg string)                      { f.calls = append(f.calls, op+arg) }

func macMessage(fn string, args ...any) machost.Event {
	if args == nil {
		args = []any{}
	}
	body, _ := json.Marshal(map[string]any{"fn": fn, "args": args})
	return machost.Event{Kind: "bridge", Main: true, Scheme: "http", Host: "127.0.0.1", Port: 27333, Body: body}
}
func TestMacBridgeOrigin(t *testing.T) {
	s := &fakeMacShell{}
	w := newMacWindow(s, uiURL(27333, ""), nil)
	for _, change := range []func(*machost.Event){
		func(e *machost.Event) { e.Main = false }, func(e *machost.Event) { e.Host = "localhost" },
		func(e *machost.Event) { e.Scheme = "https" }, func(e *machost.Event) { e.Port++ }, func(e *machost.Event) { e.Port = 0 },
	} {
		e := macMessage("hostReady")
		change(&e)
		if _, err := w.event(e); err == nil {
			t.Errorf("unexpected source accepted: %+v", e)
		}
	}
	if len(s.calls) > 0 {
		t.Fatal(s.calls)
	}
	if newMacWindow(s, "https://example.com", nil) != nil {
		t.Fatal("non-local base")
	}
}
func TestMacBridgeDispatch(t *testing.T) {
	s := &fakeMacShell{}
	w := newMacWindow(s, uiURL(27333, ""), nil)
	for _, e := range []machost.Event{macMessage("hostDefenderTargets"), macMessage("hostWinMin", nil), macMessage("appearance", 1), macMessage("stop")} {
		if _, err := w.event(e); err == nil {
			t.Fatal(e)
		}
	}
	e := macMessage("hostWinIsMax")
	e.Zoomed = true
	if value, err := w.event(e); err != nil || value != true {
		t.Fatal(value, err)
	}
	if _, err := w.event(macMessage("hostWinDrag")); err != nil {
		t.Fatal(err)
	}
	if len(s.calls) != 1 || s.calls[0] != "hostWinDrag" {
		t.Fatal(s.calls)
	}
}
func TestMacRevealOnce(t *testing.T) {
	for _, timeoutFirst := range []bool{true, false} {
		s := &fakeMacShell{}
		w := newMacWindow(s, uiURL(27333, ""), nil)
		if timeoutFirst {
			w.reveal()
		}
		if _, err := w.event(macMessage("hostReady")); err != nil {
			t.Fatal(err)
		}
		w.reveal()
		if len(s.calls) != 1 || s.calls[0] != "reveal" {
			t.Fatal(s.calls)
		}
	}
}
func TestMacRecoveryLimit(t *testing.T) {
	var w macWindow
	start := time.Now()
	for i, want := range []bool{true, true, true, false, true} {
		if w.recoverPage(start.Add(time.Duration(i)*3*time.Second)) != want {
			t.Fatal(i)
		}
	}
}

func TestMacZoom(t *testing.T) {
	var w macWindow
	for _, c := range []struct{ width, height, want float64 }{{1280, 800, 1}, {1024, 640, 0.799}, {0, 0, 0}} {
		v, err := w.event(machost.Event{Kind: "zoom", Width: c.width, Height: c.height})
		if err != nil || v != c.want {
			t.Fatal(v, err)
		}
	}
}
