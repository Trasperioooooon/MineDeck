package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"minedeck/internal/procutil"
)

func (s *Server) handleTunnelConsole(w http.ResponseWriter, r *http.Request) {
	s.streamConsole(w, r, s.tun.Console(r.PathValue("id")))
}

// handleConsole 通过 SSE 推送实例控制台输出（先回放历史，再实时跟踪）。
// 带 ?expand=1 时流式展开 Java「... N more」省略堆栈（展开行带 \x01 前缀，旧界面不带此参数保持原样）。
func (s *Server) handleConsole(w http.ResponseWriter, r *http.Request) {
	i, err := s.mgr.Get(r.PathValue("name"))
	if err != nil {
		writeErr(w, 404, err)
		return
	}
	s.streamConsole(w, r, i.Console)
}

func (s *Server) streamConsole(w http.ResponseWriter, r *http.Request, con *procutil.Console) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, fmt.Errorf("streaming unsupported"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")

	var exp *procutil.StackExpander
	if r.URL.Query().Get("expand") == "1" {
		exp = procutil.NewStackExpander(true)
	}

	poll, wake, cancel := con.SubscribeCursor()
	defer cancel()

	sseCtx, sseCancel := context.WithCancel(r.Context())
	defer sseCancel()
	info, _ := authInfoOf(r)
	sessID := ""
	if info.Session != nil {
		sessID = info.Session.ID
	}
	unregSSE := sessions.RegisterSSE(sessID, callerOfStream(r).Local, sseCancel)
	defer unregSSE()

	sendRaw := func(line string) bool {
		b, _ := json.Marshal(line)
		_, err := fmt.Fprintf(w, "data: %s\n\n", b)
		return err == nil
	}
	send := func(line string) bool {
		if exp == nil {
			return sendRaw(line)
		}
		for _, out := range exp.Push(line) {
			if !sendRaw(out) {
				return false
			}
		}
		return true
	}

	replay, _ := poll()
	for _, l := range replay {
		if !send(l) {
			return
		}
	}
	fl.Flush()

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-sseCtx.Done():
			return
		case <-wake:
			lines, _ := poll()
			if len(lines) == 0 {
				continue
			}
			for _, l := range lines {
				if !send(l) {
					return
				}
			}
			fl.Flush()
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}
