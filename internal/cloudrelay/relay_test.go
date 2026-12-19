package cloudrelay

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const parent = "http://127.0.0.1:27333"

func upstream(next http.HandlerFunc) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/auth/probe", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"ok":true,"data":{"needLogin":true,"headless":true}}`)
	})
	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if string(b) != `{"password":"test"}` || r.Header.Get("Content-Type") != "application/json" ||
			r.Referer() != r.Header.Get("Origin")+"/" || !strings.HasSuffix(r.Header.Get("Origin"), "://"+r.Host) {
			w.WriteHeader(401)
			return
		}
		name := "amh_session"
		if r.TLS != nil {
			name = "__Host-minedeck_session"
		}
		http.SetCookie(w, &http.Cookie{Name: name, Value: "first", HttpOnly: true, Path: "/", Secure: r.TLS != nil, MaxAge: 3600})
		http.SetCookie(w, &http.Cookie{Name: "amh_local_media_27333", Value: "remote", Path: "/"})
	})
	mux.HandleFunc("/", next)
	return mux
}

func login(t *testing.T, target Target) *Session {
	t.Helper()
	s, err := Login(t.Context(), target, "test")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func startSession(t *testing.T, s *Session, callback func()) *Relay {
	t.Helper()
	r, err := Start(s.target, s, Options{ParentOrigin: parent, OnUnauthorized: callback})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	})
	return r
}

func start(t *testing.T, next http.HandlerFunc) *Relay {
	t.Helper()
	srv := httptest.NewServer(upstream(next))
	t.Cleanup(srv.Close)
	return startSession(t, login(t, Target{BaseURL: srv.URL}), nil)
}

func newEntry(t *testing.T, s *Relay) string {
	t.Helper()
	entry, err := s.NewEntry()
	if err != nil {
		t.Fatal(err)
	}
	return entry
}

func request(method, endpoint, site, origin string, c *http.Cookie) *http.Request {
	r := httptest.NewRequest(method, endpoint, nil)
	if site != "" {
		r.Header.Set("Sec-Fetch-Site", site)
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if c != nil {
		r.AddCookie(c)
	}
	r.RequestURI = r.URL.RequestURI()
	return r
}

func serve(s *Relay, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.serve(w, r)
	return w
}

func enter(t *testing.T, s *Relay) *http.Cookie {
	t.Helper()
	return useEntry(t, s, newEntry(t, s))
}

func useEntry(t *testing.T, s *Relay, entry string) *http.Cookie {
	t.Helper()
	w := serve(s, request("GET", entry, "same-site", "", nil))
	cs := w.Result().Cookies()
	u, _ := url.Parse(entry)
	if u.Hostname() != "127.0.0.1" || u.Port() != fmt.Sprint(s.Port()) || w.Header().Get("Referrer-Policy") != "no-referrer" ||
		w.Header().Get("Content-Security-Policy") != "frame-ancestors "+parent || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") || w.Code != 200 || !strings.Contains(w.Body.String(), `location.replace("/?embed=cloud")`) ||
		len(cs) != 1 || !cs[0].HttpOnly || cs[0].Name != "md_relay_"+u.Port() || len(cs[0].Value) < 22 || cs[0].Path != "/" || cs[0].SameSite != http.SameSiteStrictMode || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("entry failed: %d, cookies=%d", w.Code, len(cs))
	}
	return cs[0]
}

func TestEntry(t *testing.T) {
	s := start(t, func(w http.ResponseWriter, r *http.Request) { t.Error("entry forwarded") })
	entry := newEntry(t, s)
	for _, tc := range []struct{ method, suffix, site string }{
		{"GET", "", "cross-site"}, {"GET", "", ""}, {"GET", "x", "same-site"}, {"GET", "?extra", "same-origin"}, {"HEAD", "", "same-site"}, {"POST", "", "same-site"},
	} {
		r := request(tc.method, entry+tc.suffix, tc.site, "http://"+s.host, nil)
		if w := serve(s, r); w.Code != 403 || len(w.Result().Cookies()) > 0 {
			t.Fatalf("%+v accepted", tc)
		}
	}
	r := request("GET", entry, "same-site", "", nil)
	r.Host = "localhost"
	if serve(s, r).Code != 403 {
		t.Fatal("entry accepted bad host")
	}
	cookie := useEntry(t, s, entry)
	for _, site := range []string{"same-site", "same-origin", "none"} {
		if serve(s, request("GET", entry, site, "", cookie)).Code != 403 {
			t.Fatal("entry replayed")
		}
	}
	useEntry(t, s, newEntry(t, s))
}

func TestEntryAtomic(t *testing.T) {
	s := start(t, func(http.ResponseWriter, *http.Request) {})
	entry := newEntry(t, s)
	second := newEntry(t, s)
	if entry == second {
		t.Fatal("entry reused")
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if serve(s, request("GET", entry, "same-site", "", nil)).Code == 200 {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatal(wins.Load())
	}
	useEntry(t, s, second)
}

func TestIndependentRelays(t *testing.T) {
	noop := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }
	a, b := start(t, noop), start(t, noop)
	ca, cb := enter(t, a), enter(t, b)
	if ca.Name == cb.Name || ca.Value == cb.Value || newEntry(t, a) == newEntry(t, b) {
		t.Fatal("capabilities shared between listeners")
	}
	r := request("GET", "http://"+b.host+"/", "same-origin", "", ca)
	if serve(b, r).Code != 403 {
		t.Fatal("other listener's cookie accepted")
	}
	r.AddCookie(cb)
	if serve(b, r).Code != 204 {
		t.Fatal("legitimate cookies for two ports should coexist")
	}
}

func TestRevokedSession(t *testing.T) {
	srv := httptest.NewServer(upstream(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/logout" {
			http.SetCookie(w, &http.Cookie{Name: "amh_session", MaxAge: -1, Path: "/"})
			return
		}
		if _, err := r.Cookie("amh_session"); err == nil {
			t.Error("revoked session sent")
		}
		w.WriteHeader(401)
	}))
	t.Cleanup(srv.Close)
	var notices atomic.Int32
	s := startSession(t, login(t, Target{BaseURL: srv.URL}), func() { notices.Add(1) })
	c := enter(t, s)
	self := "http://" + s.host
	w := serve(s, request("POST", self+"/api/logout", "same-origin", self, c))
	if w.Code != 200 || len(w.Result().Cookies()) != 0 {
		t.Fatal("logout cookie leaked")
	}
	if notices.Load() != 1 {
		t.Fatal("logout did not notify on the 200 response")
	}
	for range 2 {
		if serve(s, request("GET", self+"/api/app", "same-origin", "", c)).Code != 401 {
			t.Fatal("expected 401")
		}
	}
	if notices.Load() != 1 {
		t.Fatal("duplicate notice after logout")
	}
}

func TestRequestGuard(t *testing.T) {
	s := start(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	c := enter(t, s)
	self := "http://" + s.host
	for _, tc := range []struct {
		name, method, site, origin string
		want                       int
	}{
		{"double-cookie-header", "GET", "same-origin", "", 403},
		{"read-duplicate-origin", "GET", "same-origin", self, 403},
		{"same-referer", "POST", "same-origin", "", 403},
		{"options-without-origin", "OPTIONS", "same-origin", "", 403},
		{"joined-site", "GET", "same-origin, none", "", 403},
		{"joined-origin", "POST", "same-origin", self + ", " + self, 403},
		{"trace", "TRACE", "same-origin", self, 403},
		{"read", "GET", "same-origin", "", 204}, {"direct", "HEAD", "none", "", 204},
		{"write", "POST", "same-origin", self, 204}, {"options", "OPTIONS", "none", self, 204},
		{"missing-cookie", "GET", "none", "", 403}, {"wrong-cookie", "GET", "none", "", 403}, {"duplicate-cookie", "GET", "none", "", 403},
		{"wrong-host", "GET", "same-origin", "", 403}, {"wrong-port", "GET", "same-origin", "", 403},
		{"other-port", "GET", "same-site", "", 403}, {"cross-site", "HEAD", "cross-site", "", 403}, {"missing-site", "GET", "", "", 403},
		{"duplicate-site", "GET", "same-origin", "", 403}, {"unknown-site", "GET", "bogus", "", 403},
		{"missing-origin", "POST", "same-origin", "", 403}, {"foreign-origin", "PUT", "same-origin", "http://127.0.0.1:1", 403},
		{"wrong-scheme", "DELETE", "none", "https://" + s.host, 403}, {"opaque", "PATCH", "same-origin", "null", 403},
		{"duplicate-origin", "OPTIONS", "same-origin", self, 403}, {"write-same-site", "POST", "same-site", self, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := request(tc.method, self+"/", tc.site, tc.origin, c)
			switch tc.name {
			case "missing-cookie":
				r.Header.Del("Cookie")
			case "wrong-cookie":
				r.Header.Set("Cookie", c.Name+"=forged")
			case "duplicate-cookie":
				r.AddCookie(c)
			case "wrong-host":
				r.Host = "localhost:" + r.URL.Port()
			case "wrong-port":
				r.Host = "127.0.0.1:1"
			case "duplicate-site":
				r.Header.Add("Sec-Fetch-Site", "cross-site")
			case "same-referer":
				r.Header.Set("Referer", self+"/")
			case "double-cookie-header":
				r.Header.Add("Cookie", "other=foo")
			case "duplicate-origin", "read-duplicate-origin":
				r.Header.Add("Origin", "null")
			}
			if got := serve(s, r).Code; got != tc.want {
				t.Fatalf("got %d want %d", got, tc.want)
			}
		})
	}
}

func TestRequestGuardWire(t *testing.T) {
	r := start(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	c := enter(t, r)
	for _, tc := range []struct {
		first, host string
		want        int
	}{
		{"GET /", r.host + "\r\nHost: " + r.host, 400},
		{"GET http://" + r.host + "/", "127.0.0.1:1", 403},
		{"OPTIONS *", r.host, 403},
	} {
		conn, err := net.DialTimeout("tcp4", r.host, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		fmt.Fprintf(conn, "%s HTTP/1.1\r\nHost: %s\r\nSec-Fetch-Site: same-origin\r\nCookie: %s=%s\r\nConnection: close\r\n\r\n", tc.first, tc.host, c.Name, c.Value)
		res, err := http.ReadResponse(bufio.NewReader(conn), nil)
		conn.Close()
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tc.want {
			t.Errorf("%s: got %d", tc.first, res.StatusCode)
		}
	}
}

func TestClose(t *testing.T) {
	s := start(t, func(http.ResponseWriter, *http.Request) { t.Error("forwarded after Close") })
	c := enter(t, s)
	entry := newEntry(t, s)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if _, err := s.NewEntry(); err != nil && !errors.Is(err, net.ErrClosed) {
				t.Error(err)
			}
			if err := s.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if _, err := s.NewEntry(); !errors.Is(err, net.ErrClosed) {
		t.Fatal(err)
	}
	for _, addr := range []string{entry, "http://" + s.host + "/"} {
		if serve(s, request("GET", addr, "same-origin", "", c)).Code != 403 {
			t.Error("accepted after Close")
		}
	}
	if conn, err := net.DialTimeout("tcp4", s.host, time.Second); err == nil {
		conn.Close()
		t.Fatal("listener still active")
	}
}
