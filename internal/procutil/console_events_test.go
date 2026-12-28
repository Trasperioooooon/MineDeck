package procutil

import (
	"maps"
	"slices"
	"testing"

	"minedeck/internal/mclog"
)

func TestConsoleEventsEviction(t *testing.T) {
	c := NewConsole()
	c.AppendEvent(mclog.Start, "java old")
	for i := 0; i < consoleMaxLines-2; i++ {
		c.Append("log")
	}
	c.AppendEvent(mclog.Start, "java new")
	c.AppendEvent(mclog.ForceStop, "")
	lines, events := c.Snapshot()
	if !maps.Equal(events, mclog.Events{consoleMaxLines - 2: mclog.Start, consoleMaxLines - 1: mclog.ForceStop}) ||
		lines[consoleMaxLines-2] != "[MineDeck] 启动: java new" {
		t.Fatalf("淘汰首行后事件错位：%v", events)
	}
	replay, marks, ch, cancel := c.SubscribeEvents()
	defer cancel()
	if !slices.Equal(replay, lines) || !maps.Equal(events, marks) {
		t.Fatal("订阅回放与快照不一致")
	}
	c.AppendEvent(mclog.CleanExit, "")
	if got := <-ch; got != "[MineDeck] 服务器已正常关闭" {
		t.Fatalf("实时通道：%q", got)
	}
	delete(marks, consoleMaxLines-2)
	_, current := c.Snapshot()
	if len(current) != 3 || len(events) != 2 || current[consoleMaxLines-3] != mclog.Start {
		t.Fatal("快照互相影响")
	}
}
