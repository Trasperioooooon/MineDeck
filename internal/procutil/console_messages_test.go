package procutil

import (
	"minedeck/internal/mclog"
	"minedeck/internal/msg"
	"slices"
	"testing"
)

func TestMessageCursorEviction(t *testing.T) {
	c := NewConsole()
	poll, _, cancel := c.SubscribeMessages()
	defer cancel()
	legacy, _, closeLegacy := c.SubscribeCursor()
	defer closeLegacy()
	c.AppendMessage(msg.New("test.first", nil, "first"))
	poll()
	legacy()
	c.AppendMessage(msg.New("test.removed", nil, "gone"))
	for range consoleMaxLines - 2 {
		c.Append("log")
	}
	m := msg.New("start.closed", nil, mclog.CleanExit.Line(""))
	c.Append(m.Text)
	c.AppendEventMessage(mclog.CleanExit, "", m)
	lines, meta, dropped := poll()
	plain, missed := legacy()
	if !dropped || !missed || !slices.Equal(lines, plain) || len(meta) != 1 || meta[consoleMaxLines-1] != m || len(c.messages) != 1 {
		t.Fatalf("淘汰后消息或原文错位 %d %v", len(lines), meta)
	}
	c.Append("log")
	c.AppendMessage(m)
	lines, meta, dropped = poll()
	if len(lines) != 2 || dropped || len(meta) != 1 || meta[1] != m {
		t.Fatalf("后续批次错位 %v", meta)
	}
}
