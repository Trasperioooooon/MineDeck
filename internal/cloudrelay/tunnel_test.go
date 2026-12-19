package cloudrelay

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/cloudssh"
	"minedeck/internal/cloudssh/sshtest"
)

func TestTunnelRelay(t *testing.T) {
	for _, scheme := range []string{"http", "https"} {
		t.Run(scheme, func(t *testing.T) {
			token := strings.Repeat("d", 32)
			next := make(chan struct{})
			var hits, notified atomic.Int32
			back := httptest.NewUnstartedServer(nil)
			target := back.Listener.Addr().String()
			origin := scheme + "://" + target
			back.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if r.Host != target || r.Header.Get("Origin") != origin || r.Referer() != origin || r.Header.Get("X-Token") != token || len(r.Header.Values("X-Token")) != 1 {
					t.Error("incorrect tunnel identity or origin")
				}
				if scheme == "https" && (r.TLS == nil || r.TLS.Version < tls.VersionTLS12) {
					t.Error("TLS missing")
				}
				for k := range r.Header {
					if k == "Cookie" || k == "Authorization" || k == "Forwarded" || k == "Proxy-Authorization" || strings.HasPrefix(k, "X-Forwarded-") {
						t.Error("forwarded browser credentials or proxy headers")
					}
				}
				http.SetCookie(w, &http.Cookie{Name: "amh_local_media_" + strings.Split(target, ":")[1], Value: "fixture"})
				http.SetCookie(w, &http.Cookie{Name: "amh_session", Value: "fixture", HttpOnly: true})
				w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
				switch r.URL.Path {
				case "/redirect":
					w.Header().Set("Location", origin+"/next/?q=1")
					w.WriteHeader(http.StatusFound)
				case "/expired":
					w.WriteHeader(http.StatusUnauthorized)
				case "/events", "/file":
					if r.URL.Path == "/events" {
						w.Header().Set("Content-Type", "text/event-stream")
					} else {
						w.Header().Set("Content-Type", "application/octet-stream")
					}
					for i := range 2 {
						if r.URL.Path == "/events" {
							fmt.Fprintf(w, "data: %d\n\n", i)
						} else {
							w.Write(make([]byte, 1<<20))
						}
						w.(http.Flusher).Flush()
						select {
						case <-next:
						case <-r.Context().Done():
							return
						case <-time.After(5 * time.Second):
							return
						}
					}
				default:
					w.WriteHeader(http.StatusNoContent)
				}
			})
			if scheme == "https" {
				back.StartTLS()
			} else {
				back.Start()
			}
			t.Cleanup(back.Close)
			server := sshtest.New(t, sshtest.Options{Password: sshtest.TestPassword, Target: target})
			client, err := cloudssh.Dial(t.Context(), cloudssh.Config{Host: "127.0.0.1", Port: server.Port(), Auth: "password", User: "root", HostKey: server.HostKey()}, cloudssh.Secret{Password: sshtest.TestPassword})
			if err != nil {
				t.Fatal("SSH setup failed")
			}
			t.Cleanup(func() { client.Close() })
			port := back.Listener.Addr().(*net.TCPAddr).Port
			relay, err := StartTunnel(scheme, port, token, client.DialLocal, Options{ParentOrigin: parent, OnUnauthorized: func() { notified.Add(1) }})
			if err != nil {
				t.Fatal("relay setup failed")
			}
			t.Cleanup(func() { relay.Close() })
			entry := newEntry(t, relay)
			cookie := useEntry(t, relay, entry)
			base := "http://" + relay.host
			for _, bad := range []*http.Request{
				request("GET", entry, "same-site", "", nil),
				request("GET", base+"/", "same-origin", "", nil),
				request("GET", base+"/", "cross-site", "", cookie),
				request("GET", parent+"/", "same-origin", "", cookie),
				request("POST", base+"/", "same-origin", parent+"/wrong", cookie),
			} {
				if serve(relay, bad).Code != 403 {
					t.Fatal("unauthenticated request reached tunnel")
				}
			}
			if hits.Load() != 0 {
				t.Fatal("unexpected upstream call")
			}
			for _, path := range []string{"/redirect", "/", "/expired", "/expired"} {
				r := request("POST", base+path, "same-origin", base, cookie)
				r.AddCookie(&http.Cookie{Name: "untrusted", Value: "browser"})
				for _, k := range []string{"X-Token", "Authorization", "Proxy-Authorization", "X-Forwarded-For", "X-Forwarded-Proto", "Forwarded", "Referer"} {
					r.Header.Set(k, "untrusted")
				}
				w := serve(relay, r)
				if len(w.Header().Values("Set-Cookie")) != 0 || w.Header().Get("Content-Security-Policy") != "default-src 'self'; frame-ancestors "+parent {
					t.Fatal("response headers escaped tunnel")
				}
				switch path {
				case "/redirect":
					if w.Code != 302 || w.Header().Get("Location") != "/next/?q=1" {
						t.Fatal("redirect escaped")
					}
				case "/":
					if w.Code != 204 {
						t.Fatal("bad upstream response")
					}
				case "/expired":
					if w.Code != 401 {
						t.Fatal("missing rejection")
					}
				}
			}
			if notified.Load() != 1 || server.Forwards.Load() == 0 {
				t.Fatal("notification count or forwarding mismatch")
			}
			for _, path := range []string{"/events", "/file"} {
				ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
				defer cancel()
				r, _ := http.NewRequestWithContext(ctx, "GET", base+path, nil)
				r.AddCookie(cookie)
				r.Header.Set("Sec-Fetch-Site", "same-origin")
				res, err := http.DefaultClient.Do(r)
				if err != nil {
					t.Fatal("stream did not open")
				}
				defer res.Body.Close()
				reader := bufio.NewReader(res.Body)
				for i := range 2 {
					if path == "/events" {
						line, err := reader.ReadString('\n')
						if err != nil || line != fmt.Sprintf("data: %d\n", i) {
							t.Fatal("event was buffered or lost")
						}
						reader.ReadString('\n')
					} else if n, err := io.CopyN(io.Discard, reader, 1<<20); n != 1<<20 || err != nil {
						t.Fatal("file chunk was buffered or lost")
					}
					select {
					case next <- struct{}{}:
					case <-ctx.Done():
						t.Fatal("response did not stream before EOF")
					}
				}
				res.Body.Close()
				cancel()
			}
		})
	}
}
