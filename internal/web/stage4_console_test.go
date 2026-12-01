package web

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncFlushRecorder struct {
	mu      sync.Mutex
	hdr     http.Header
	buf     bytes.Buffer
	flushed chan struct{}
}

func newSyncFlushRecorder() *syncFlushRecorder {
	return &syncFlushRecorder{hdr: make(http.Header), flushed: make(chan struct{}, 8)}
}

func (r *syncFlushRecorder) Header() http.Header { return r.hdr }
func (r *syncFlushRecorder) WriteHeader(int)     {}
func (r *syncFlushRecorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.Write(p)
}
func (r *syncFlushRecorder) Flush() {
	select {
	case r.flushed <- struct{}{}:
	default:
	}
}
func (r *syncFlushRecorder) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

func TestStage4ConsoleExpandAndText(t *testing.T) {
	h, mgr, _ := setupStage4BackupServer(t)
	instObj, err := mgr.Get("生存服")
	if err != nil {
		t.Fatal(err)
	}
	instObj.Console.Append("java.lang.RuntimeException: boom")
	instObj.Console.Append("\tat a.B.first(B.java:1)")
	instObj.Console.Append("\tat a.B.second(B.java:2)")
	instObj.Console.Append("Caused by: java.io.IOException: io")
	instObj.Console.Append("\tat c.D.read(D.java:3)")
	instObj.Console.Append("\t... 2 more")

	// 1. GET .../console/text 自动展开省略堆栈且不带 \x01
	u := "/api/instances/" + url.PathEscape("生存服") + "/console/text?download=1"
	req := httptest.NewRequest("GET", u, nil)
	req.Host = "127.0.0.1"
	req.RemoteAddr = "127.0.0.1:52010"
	req.Header.Set("X-Token", Token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("console/text HTTP %d: %s", rec.Code, rec.Body)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment;") {
		t.Fatalf("带 download=1 应为附件，实际 %q", cd)
	}
	body := rec.Body.String()
	if strings.Contains(body, "... 2 more") || strings.Contains(body, "\x01") {
		t.Fatalf("console/text 应为纯文本展开结果: %q", body)
	}
	if strings.Count(body, "\tat a.B.second(B.java:2)") != 2 {
		t.Fatalf("展开后应含两处 a.B.second: %q", body)
	}

	// 2. SSE ?expand=1 以 \x01 标记展开行；不带 ?expand=1 保持原样兼容旧界面
	for _, expand := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		sseURL := "/api/instances/" + url.PathEscape("生存服") + "/console"
		if expand {
			sseURL += "?expand=1"
		}
		r := httptest.NewRequest("GET", sseURL, nil).WithContext(ctx)
		r.Host = "127.0.0.1"
		r.RemoteAddr = "127.0.0.1:52011"
		r.Header.Set("X-Token", Token)
		rw := newSyncFlushRecorder()
		done := make(chan struct{})
		go func() {
			defer close(done)
			h.ServeHTTP(rw, r)
		}()
		select {
		case <-rw.flushed:
		case <-time.After(2 * time.Second):
			t.Fatal("等待 SSE 首次回放超时")
		}
		cancel()
		<-done
		sseBody := rw.String()
		if expand {
			if !strings.Contains(sseBody, `\u0001\tat a.B.second(B.java:2)`) {
				t.Fatalf("?expand=1 应带 \\x01 展开行，实际: %s", sseBody)
			}
		} else {
			if !strings.Contains(sseBody, `... 2 more`) || strings.Contains(sseBody, `\u0001`) {
				t.Fatalf("不带 expand 应原样输出 ... 2 more，实际: %s", sseBody)
			}
		}
	}
}
