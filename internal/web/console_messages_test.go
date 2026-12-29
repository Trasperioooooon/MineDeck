package web

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"minedeck/internal/mclog"
	"minedeck/internal/msg"
	"minedeck/internal/procutil"
)

func TestConsoleLineMessageReplayAndLive(t *testing.T) {
	c := procutil.NewConsole()
	m := msg.New("start.closed", nil, mclog.CleanExit.Line(""))
	c.Append(m.Text)
	c.AppendEventMessage(mclog.CleanExit, "", m)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := httptest.NewRequest("GET", "/console?expand=1", nil).WithContext(ctx)
	rec := newSyncFlushRecorder()
	done := make(chan struct{})
	go func() { defer close(done); new(Server).streamConsole(rec, r, c) }()
	wait := func() {
		t.Helper()
		select {
		case <-rec.flushed:
		case <-time.After(3 * time.Second):
			t.Fatal("推送超时")
		}
	}
	wait()
	c.AppendMessage(m)
	wait()
	cancel()
	<-done
	raw := "data: \"[MineDeck] 服务器已正常关闭\"\n\n"
	event := func(idx string) string {
		return "event: lineMsg\ndata: " + `{"index":` + idx + `,"msg":{"id":"start.closed"}}` + "\n\n"
	}
	want := raw + raw + event("1") + raw + event("2")
	if got := rec.String(); got != want || strings.Count(got, "event: lineMsg") != 2 {
		t.Fatal(got)
	}
}
