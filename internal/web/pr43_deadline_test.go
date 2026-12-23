package web

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
)

// 只缩短生产中已有的测试变量。清理顺序保证先关服务器，后恢复变量。
func pr43ShortDeadline(t *testing.T) time.Duration {
	t.Helper()
	before := nonUploadBodyReadTimeout
	t.Cleanup(func() { nonUploadBodyReadTimeout = before })
	nonUploadBodyReadTimeout = 200 * time.Millisecond
	return nonUploadBodyReadTimeout
}

func TestPR43Audit_Verified_HTTP1IdleReuse(t *testing.T) {
	limit := pr43ShortDeadline(t)
	ts := httptest.NewServer(pr43Web(t))
	defer ts.Close()
	client := ts.Client()
	client.Timeout = 4 * time.Second
	var first net.Conn
	for round := 0; round < 2; round++ {
		if round > 0 {
			time.Sleep(2 * limit)
		}
		// 两次都经过正式路由并验证配置写入，自动重连不能算成功。
		var got httptrace.GotConnInfo
		trace := &httptrace.ClientTrace{GotConn: func(c httptrace.GotConnInfo) { got = c }}
		body := fmt.Sprintf(`{"backupKeep":%d}`, 3+round)
		req, err := http.NewRequestWithContext(httptrace.WithClientTrace(t.Context(), trace),
			http.MethodPut, ts.URL+"/api/config", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Token", getLocalToken())
		req.Header.Set("Origin", ts.URL)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, readErr := io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if readErr != nil || resp.Proto != "HTTP/1.1" || resp.StatusCode != 200 || got.Conn == nil || app.GetConfig().BackupKeep != 3+round {
			t.Fatalf("round=%d protocol=%s status=%d conn=%v read=%v keep=%d", round, resp.Proto, resp.StatusCode, got.Conn, readErr, app.GetConfig().BackupKeep)
		}
		if round == 0 {
			first = got.Conn
		} else {
			t.Logf("%s reused=%v sameConn=%v idle=%v limit=%v", resp.Proto, got.Reused, first == got.Conn, got.IdleTime, limit)
			if !got.Reused || first != got.Conn || got.IdleTime <= limit {
				t.Fatal("second PUT must reuse the same idle connection beyond the old read deadline")
			}
		}
	}
}

func TestPR43Audit_Verified_MCPEventStream(t *testing.T) {
	limit := pr43ShortDeadline(t)
	env := pr43WebEnv(t)
	ts := httptest.NewServer(env.h)
	defer ts.Close()
	client := ts.Client()
	client.Timeout = 4 * time.Second
	r, err := http.NewRequestWithContext(t.Context(), "GET", ts.URL+"/api/mcp/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("X-Token", getLocalToken())
	resp, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("status=%d content-type=%s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	rd := bufio.NewReader(resp.Body)
	readEvent := func() {
		t.Helper()
		line, err := rd.ReadString('\n')
		if err != nil || !strings.HasPrefix(line, "data: ") || !strings.Contains(line, `"type":"pending"`) {
			t.Fatalf("pending event missing: %q err=%v", line, err)
		}
		if blank, err := rd.ReadString('\n'); err != nil || blank != "\n" {
			t.Fatalf("incomplete frame: %q err=%v", blank, err)
		}
	}
	readEvent()
	time.Sleep(2 * limit)
	if err := env.mcp.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	readEvent()
}

func TestPR43Audit_Verified_StreamBeyondReadDeadline(t *testing.T) {
	limit := pr43ShortDeadline(t)
	ts := httptest.NewServer(guardRequestBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil || (r.Method == http.MethodPost && string(b) != "test-sentinel") {
			http.Error(w, "body read failed", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: first\n\n")
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
			return
		}
		select {
		case <-r.Context().Done():
			t.Errorf("context ended after EOF: %v", r.Context().Err())
		case <-time.After(2 * limit):
			io.WriteString(w, "data: second\n\n")
		}
	})))
	defer ts.Close()
	client := ts.Client()
	client.Timeout = 4 * time.Second
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		t.Run(method, func(t *testing.T) {
			var body io.Reader
			if method == http.MethodPost {
				body = strings.NewReader("test-sentinel")
			}
			req, err := http.NewRequestWithContext(t.Context(), method, ts.URL+"/stream", body)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, err := io.ReadAll(resp.Body)
			if resp.StatusCode != http.StatusOK || err != nil || string(b) != "data: first\n\ndata: second\n\n" {
				t.Fatalf("status=%d stream=%q err=%v", resp.StatusCode, b, err)
			}
		})
	}
}

type pr43DeadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
}

func (w *pr43DeadlineRecorder) SetReadDeadline(d time.Time) error {
	w.deadlines = append(w.deadlines, d)
	return nil
}

func TestPR43Audit_Verified_DeadlineLifecycle(t *testing.T) {
	if nonUploadBodyReadTimeout != 30*time.Second {
		t.Fatalf("production timeout = %v", nonUploadBodyReadTimeout)
	}
	for _, tc := range []struct {
		name, method, path                 string
		chunked, hasBody, readBody, upload bool
	}{
		{"fixed", "POST", "/api/config", false, true, true, false},
		{"chunked", "POST", "/mcp", true, true, true, false},
		{"early-return", "POST", "/api/login", false, true, false, false},
		{"empty", "GET", "/api/events", false, false, false, false},
		{"upload", "POST", "/api/transfer/upload", false, true, true, true},
		{"modpack-json", "POST", "/api/import/modpack/upload", false, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body io.Reader
			if tc.hasBody {
				body = strings.NewReader("test-sentinel")
			}
			r := httptest.NewRequest(tc.method, tc.path, body)
			r.Header.Set("Content-Type", "application/json")
			if tc.chunked {
				r.ContentLength = -1
				r.TransferEncoding = []string{"chunked"}
			}
			w := &pr43DeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
			start := time.Now()
			guardUploads(guardRequestBody(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
				_, tracked := req.Body.(*bodyEOFTracker)
				if (uploadOf(req) != nil) != tc.upload || tracked != (tc.hasBody && !tc.upload) {
					t.Fatalf("upload=%v tracked=%v", uploadOf(req) != nil, tracked)
				}
				if tc.readBody {
					if _, err := io.Copy(io.Discard, req.Body); err != nil {
						t.Fatal(err)
					}
				}
			}))).ServeHTTP(w, r)
			end := time.Now()
			ds := w.deadlines
			switch {
			case !tc.hasBody:
				if len(ds) != 0 {
					t.Fatalf("unexpected read deadlines: %v", ds)
				}
			case tc.upload:
				if w.Header().Get("Connection") != "close" || len(ds) == 0 {
					t.Error("missing separate HTTP/1 upload lifecycle")
				}
			default:
				if len(ds) < 2 || ds[0].Before(start.Add(30*time.Second)) || ds[0].After(end.Add(30*time.Second)) {
					t.Fatalf("unexpected initial deadline: %v", ds)
				}
				last := ds[len(ds)-1]
				if tc.readBody && !last.IsZero() || !tc.readBody && (last.Before(start) || last.After(end)) {
					t.Fatalf("unexpected final deadline: %v", last)
				}
			}
		})
	}
}
