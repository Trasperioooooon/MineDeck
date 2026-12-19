package cloudrelay

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestProbe(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   ProbeResult
	}{
		{"linux", 200, `{"ok":true,"data":{"needLogin":true,"headless":true,"https":true}}`, ProbeResult{NeedLogin: true, Headless: true, HTTPS: true}},
		{"windows", 200, `{"ok":true,"data":{"needLogin":false}}`, ProbeResult{}},
		{"old", 404, "", ProbeResult{}},
		{"page", 200, "<html>", ProbeResult{}},
		{"missing-field", 200, `{"ok":true,"data":{}}`, ProbeResult{}},
		{"failure", 200, `{"ok":false,"data":{"needLogin":true}}`, ProbeResult{}},
		{"oversize", 200, `{"ok":true,"data":{"needLogin":true}}` + strings.Repeat(" ", 64<<10), ProbeResult{}},
		{"redirect", 302, "", ProbeResult{}},
		{"offline", 503, "", ProbeResult{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "GET" || r.URL.Path != "/api/auth/probe" || r.ContentLength != 0 {
					t.Error("wrong probe")
				}
				w.Header().Set("Location", "/another")
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			result, err := Probe(t.Context(), Target{BaseURL: srv.URL})
			if calls.Load() != 1 || result != tc.want {
				t.Fatalf("calls %d, result %+v", calls.Load(), result)
			}
			switch tc.name {
			case "linux", "windows":
				if err != nil {
					t.Fatal(err)
				}
			case "redirect", "offline":
				if err == nil || errors.Is(err, ErrUnsupportedProbe) {
					t.Fatal(err)
				}
			default:
				if !errors.Is(err, ErrUnsupportedProbe) {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestProbeUnauthorized(t *testing.T) {
	const old = `{"ok":false,"error":"需要登录"}`
	for _, tc := range []struct {
		name, body  string
		challenge   []string
		unsupported bool
	}{
		{"legacy", old, nil, true},
		{"legacy-extra", `{"ok":false,"error":"登录失效","headless":true}`, nil, true},
		{"basic", old, []string{`Basic realm="proxy"`}, false},
		{"empty-challenge", old, []string{""}, false},
		{"html", "<html>Unauthorized</html>", nil, false},
		{"missing-ok", `{"error":"需要登录"}`, nil, false},
		{"null-ok", `{"ok":null,"error":"需要登录"}`, nil, false},
		{"true-ok", `{"ok":true,"error":"需要登录"}`, nil, false},
		{"missing-error", `{"ok":false}`, nil, false},
		{"null-error", `{"ok":false,"error":null}`, nil, false},
		{"number-error", `{"ok":false,"error":401}`, nil, false},
		{"trailing-data", old + "{}", nil, false},
		{"oversize", old + strings.Repeat(" ", 64<<10), nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				for _, challenge := range tc.challenge {
					w.Header().Add("WWW-Authenticate", challenge)
				}
				w.WriteHeader(401)
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			_, err := Probe(t.Context(), Target{BaseURL: srv.URL})
			if tc.unsupported {
				if !errors.Is(err, ErrUnsupportedProbe) {
					t.Fatalf("expected unsupported probe, got %v", err)
				}
			} else if err == nil || err.Error() != "登录探测失败，HTTP 401" {
				t.Fatalf("expected HTTP 401 failure, got %v", err)
			}
		})
	}
}

func TestLoginFailure(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		cookie string
	}{
		{"password", 401, ""}, {"rate", 429, ""}, {"redirect", 307, ""}, {"server", 500, ""},
		{"missing", 200, ""}, {"unrelated", 200, "other=test; Path=/; HttpOnly"},
		{"unsafe", 200, "amh_session=test; Path=/"},
		{"deleted", 200, "amh_session=test; Path=/; HttpOnly; Max-Age=0"},
		{"wrong-domain", 200, "amh_session=test; HttpOnly; Path=/; Domain=other.invalid"},
		{"secure-on-http", 200, "__Host-minedeck_session=test; HttpOnly; Path=/; Secure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "POST" || r.URL.Path != "/api/login" {
					t.Error("unexpected request")
				}
				w.Header().Set("Location", "/elsewhere")
				w.Header().Set("Retry-After", "42")
				if tc.cookie != "" {
					w.Header().Set("Set-Cookie", tc.cookie)
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, "sensitive upstream detail")
			}))
			defer srv.Close()
			s, err := Login(t.Context(), Target{BaseURL: srv.URL}, "bad")
			if s != nil || err == nil || strings.Contains(err.Error(), "sensitive") || calls.Load() != 1 {
				t.Fatalf("login err=%v calls=%d", err, calls.Load())
			}
			if (tc.status == 401) != errors.Is(err, ErrBadPassword) {
				t.Fatal(err)
			}
			var bad *BadPasswordError
			if tc.status == 401 && (!errors.As(err, &bad) || bad.RetryAfter != "42") {
				t.Fatal("lost Retry-After on bad password")
			}
			var rate *RateLimitedError
			if tc.status == 429 && (!errors.As(err, &rate) || rate.RetryAfter != "42") {
				t.Fatal("lost Retry-After")
			}
		})
	}
}

func TestPinnedHTTPS(t *testing.T) {
	var requests atomic.Int32
	next := upstream(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("__Host-minedeck_session"); err != nil || c.Value != "first" {
			t.Error("session missing")
		}
		w.Header().Set("Connection", "close")
		w.WriteHeader(204)
	})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		next.ServeHTTP(w, r)
	}))
	defer srv.Close()
	target := Target{BaseURL: srv.URL}
	actual := fmt.Sprintf("%x", sha256.Sum256(srv.Certificate().Raw))
	_, err := Probe(t.Context(), target)
	var unknown *UnknownCertError
	if !errors.As(err, &unknown) || unknown.Fingerprint != actual {
		t.Fatalf("missing fingerprint: %v", err)
	}
	if _, err := Login(t.Context(), target, "test"); err == nil {
		t.Fatal("missing pin allowed")
	}
	target.Fingerprint = strings.Repeat("00", 32)
	checkChanged := func(err error) {
		t.Helper()
		var changed *CertChangedError
		if !errors.As(err, &changed) || changed.Expected != target.Fingerprint || changed.Actual != actual {
			t.Fatalf("change not reported: %v", err)
		}
	}
	_, err = Probe(t.Context(), target)
	checkChanged(err)
	_, err = Login(t.Context(), target, "test")
	checkChanged(err)
	if requests.Load() != 0 {
		t.Fatal("HTTP sent before verification")
	}

	target.Fingerprint = actual
	if _, err = Probe(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	session := login(t, target)
	data, err := session.Export()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := ImportSession(target, data)
	if err != nil {
		t.Fatal(err)
	}
	other := Target{BaseURL: srv.URL, Fingerprint: strings.Repeat("01", 32)}
	if _, err = ImportSession(other, data); err == nil {
		t.Fatal("session survived a pin change")
	}
	if r, err := Start(other, restored, Options{ParentOrigin: parent}); err == nil {
		r.Close()
		t.Fatal("changed target accepted")
	}

	r := startSession(t, restored, nil)
	var handshakes atomic.Int32
	verify := r.transport.TLSClientConfig.VerifyConnection
	r.transport.TLSClientConfig.VerifyConnection = func(cs tls.ConnectionState) error {
		if handshakes.Add(1) == 2 {
			// 模拟下一次握手看到不同的叶证书。
			cert := *cs.PeerCertificates[0]
			cert.Raw = []byte("changed")
			cs.PeerCertificates = []*x509.Certificate{&cert}
		}
		return verify(cs)
	}
	c := enter(t, r)
	for _, want := range []int{204, 502} {
		req := request("POST", "http://"+r.host+"/write", "same-origin", "http://"+r.host, c)
		req.Body = io.NopCloser(strings.NewReader("private"))
		req.ContentLength = 7
		if got := serve(r, req).Code; got != want {
			t.Fatalf("got %d want %d", got, want)
		}
	}
	if handshakes.Load() != 2 || requests.Load() != 3 {
		t.Fatalf("handshakes %d, requests %d", handshakes.Load(), requests.Load())
	}
}

func TestTargetValidation(t *testing.T) {
	pin := strings.Repeat("ab", 32)
	for _, target := range []Target{
		{BaseURL: "http://127.0.0.1", Fingerprint: pin},
		{BaseURL: "https://127.0.0.1", Fingerprint: "broken"},
		{BaseURL: "https://127.0.0.1", Fingerprint: strings.ToUpper(pin)},
		{BaseURL: "ftp://127.0.0.1"}, {BaseURL: "http://u@127.0.0.1"},
		{BaseURL: "http://127.0.0.1/path"}, {BaseURL: "http://127.0.0.1?"}, {BaseURL: "http://127.0.0.1#"},
		{BaseURL: "http://127.0.0.1:0"}, {BaseURL: "http://127.0.0.1:99999"},
	} {
		if _, err := target.validate(true); err == nil {
			t.Errorf("accepted %+v", target)
		}
	}
	s := start(t, func(http.ResponseWriter, *http.Request) {})
	for _, origin := range []string{"", "*", "http://127.0.0.1;script-src", "http://127.0.0.1:1/", "http://127.0.0.1,other"} {
		if r, err := Start(s.session.target, s.session, Options{ParentOrigin: origin}); err == nil {
			r.Close()
			t.Errorf("accepted parent %s", origin)
		}
	}
	if r, err := Start(s.session.target, nil, Options{ParentOrigin: parent}); err == nil {
		r.Close()
		t.Fatal("nil session")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Probe(ctx, s.session.target); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := Login(ctx, s.session.target, "test"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
