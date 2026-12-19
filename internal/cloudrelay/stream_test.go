package cloudrelay

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"testing"
	"time"
)

func TestEventsBeforeEOF(t *testing.T) {
	next := make(chan struct{})
	s := start(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		for i := range 3 {
			fmt.Fprintf(w, "data: %d\n\n", i)
			w.(http.Flusher).Flush()
			select {
			case <-next:
			case <-r.Context().Done():
				return
			}
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	r, _ := http.NewRequestWithContext(ctx, "GET", "http://"+s.host+"/events", nil)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.AddCookie(enter(t, s))
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	rd := bufio.NewReader(res.Body)
	for i := range 3 {
		line, err := rd.ReadString('\n')
		if err != nil || line != fmt.Sprintf("data: %d\n", i) {
			t.Fatalf("%q %v", line, err)
		}
		if _, err := rd.ReadString('\n'); err != nil {
			t.Fatal(err)
		}
		select {
		case next <- struct{}{}:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	t.Log("3 events individually acknowledged before upstream EOF")
}

// 同一进程里跑两端和中转口，TotalAlloc 也算上 GC 已经回收的分配。
// 用管道和固定大小的缓冲区生成数据，测试本身也不整块分配。
func TestStreaming50MiB(t *testing.T) {
	const size = 50 << 20
	chunk := make([]byte, 32<<10)
	write := func(w io.Writer) error {
		for range size / len(chunk) {
			if _, err := w.Write(chunk); err != nil {
				return err
			}
		}
		return nil
	}
	s := start(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			n, err := io.Copy(io.Discard, r.Body)
			if err != nil || n != size {
				t.Errorf("upload %d %v", n, err)
			}
			return
		}
		w.Header().Set("Content-Disposition", "attachment; filename=test.bin")
		if err := write(w); err != nil {
			t.Error(err)
		}
	})
	c := enter(t, s)
	for _, method := range []string{"POST", "GET"} {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		var body io.Reader
		if method == "POST" {
			pr, pw := io.Pipe()
			body = pr
			go func() { pw.CloseWithError(write(pw)) }()
		}
		r, _ := http.NewRequestWithContext(ctx, method, "http://"+s.host+"/file", body)
		if body != nil {
			r.ContentLength = size
		}
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("Origin", "http://"+s.host)
		r.AddCookie(c)
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		n, err := io.Copy(io.Discard, res.Body)
		res.Body.Close()
		runtime.ReadMemStats(&after)
		if err != nil || res.StatusCode != 200 || method == "GET" && (n != size || res.Header.Get("Content-Disposition") != "attachment; filename=test.bin") {
			t.Fatalf("transfer %d %d %v", res.StatusCode, n, err)
		}
		delta := after.TotalAlloc - before.TotalAlloc
		t.Logf("%s %d bytes; process TotalAlloc delta %d bytes", method, size, delta)
		if delta > size/3 {
			t.Errorf("excess allocation: %d", delta)
		}
	}
}

func TestCloseCancelsInflight(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("events=%t", stream), func(t *testing.T) {
			started, canceled := make(chan struct{}), make(chan struct{})
			s := start(t, func(w http.ResponseWriter, r *http.Request) {
				if stream {
					w.Header().Set("Content-Type", "text/event-stream")
					w.(http.Flusher).Flush()
				}
				close(started)
				<-r.Context().Done()
				close(canceled)
			})
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			r, _ := http.NewRequestWithContext(ctx, "GET", "http://"+s.host+"/events", nil)
			r.Header.Set("Sec-Fetch-Site", "same-origin")
			r.AddCookie(enter(t, s))
			received, done := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(done)
				resp, err := http.DefaultClient.Do(r)
				if err == nil {
					defer resp.Body.Close()
					close(received)
					io.Copy(io.Discard, resp.Body)
				}
			}()
			wait := func(ch <-chan struct{}) {
				t.Helper()
				select {
				case <-ch:
				case <-time.After(3 * time.Second):
					t.Fatal("timeout waiting for request lifecycle")
				}
			}
			wait(started)
			if stream {
				wait(received)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			wait(canceled)
			wait(done)
		})
	}
}

func TestTransportTimeouts(t *testing.T) {
	tr := Target{}.transport()
	if tr.Proxy != nil || tr.DialContext == nil || tr.TLSHandshakeTimeout <= 0 || tr.ResponseHeaderTimeout <= 0 {
		t.Fatal("missing deadline or proxy enabled")
	}
	s := start(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	if s.server.ReadTimeout != 0 || s.server.WriteTimeout != 0 {
		t.Fatal("total timeout on file or stream")
	}
	s.transport.ResponseHeaderTimeout = 100 * time.Millisecond
	if got := serve(s, request("GET", "http://"+s.host+"/slow", "same-origin", "", enter(t, s))).Code; got != 502 {
		t.Fatalf("response header timeout returned %d", got)
	}
}

func TestHandshakeTimeout(t *testing.T) {
	// 回环 TCP 建连成功，但对端始终不回 TLS ServerHello。
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	target := Target{BaseURL: "https://" + ln.Addr().String()}
	tr := target.transport()
	defer tr.CloseIdleConnections()
	tr.TLSHandshakeTimeout = 100 * time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", target.BaseURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tr.RoundTrip(req)
	var timeout net.Error
	if !errors.As(err, &timeout) || !timeout.Timeout() || ctx.Err() != nil {
		t.Fatalf("expected handshake timeout, got %v", err)
	}
}
