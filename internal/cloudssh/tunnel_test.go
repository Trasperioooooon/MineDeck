package cloudssh

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func testMineDeck(t *testing.T, https bool, h http.HandlerFunc) (LocalURL, string) {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		local := r.Context().Value(http.LocalAddrContextKey).(net.Addr).String()
		if r.Method != http.MethodGet || r.RequestURI != "/api/auth/me" || r.Host != local ||
			len(r.Header.Values("X-Token")) != 1 || r.Header.Get("X-Token") != testToken {
			t.Error("wrong check method, path, host or token")
		}
		for key := range r.Header {
			k := strings.ToLower(key)
			if k == "cookie" || k == "forwarded" || strings.HasPrefix(k, "x-forwarded-") {
				t.Error("unexpected cookie or forwarding header")
			}
		}
		if https && (r.TLS == nil || r.TLS.Version < tls.VersionTLS12) {
			t.Error("missing TLS 1.2+")
		}
		h(w, r)
	})
	var srv *httptest.Server
	scheme := "http"
	if https {
		srv = httptest.NewTLSServer(handler)
		scheme = "https"
	} else {
		srv = httptest.NewServer(handler)
	}
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().(*net.TCPAddr)
	if addr.IP.String() != "127.0.0.1" {
		t.Fatal("expected IPv4 loopback listener")
	}
	return LocalURL{Scheme: scheme, Port: addr.Port, Token: testToken}, addr.String()
}

func TestCheck(t *testing.T) {
	// 真服务器的回答外面有一层 {"ok":true,"data":{...}}（internal/web 的 writeJSON）
	const success = `{"ok":true,"data":{"authMode":"token","local":true,"https":false}}`
	for _, tc := range []struct {
		name   string
		https  bool
		status int
		body   string
		ok     bool
	}{
		{"http", false, 200, success, true},
		{"https", true, 200, success, true},
		{"unauthorized", false, 401, success, false},
		{"redirect", false, 302, success, false},
		{"unavailable", false, 503, testToken, false},
		{"no-content", false, 204, "", false},
		{"not-local", false, 200, `{"ok":true,"data":{"local":false}}`, false},
		{"wrong-case", false, 200, `{"ok":true,"data":{"Local":true}}`, false},
		{"wrong-type", false, 200, `{"ok":true,"data":{"local":"true"}}`, false},
		{"no-envelope", false, 200, `{"local":true}`, false},
		{"not-ok", false, 200, `{"ok":false,"data":{"local":true}}`, false},
		{"session-identity", false, 200, `{"ok":true,"data":{"authMode":"session","local":false}}`, false},
		{"invalid-json", false, 200, "unexpected", false},
		{"trailing", false, 200, success + success, false},
		{"large", false, 200, success + strings.Repeat(" ", 65536), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			u, target := testMineDeck(t, tc.https, func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if tc.status == 302 {
					w.Header().Set("Location", "/unexpected")
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			})
			s := newServer(t, serverOptions{Password: testPassword, Target: target})
			c := s.connect(t)
			err := c.Check(t.Context(), u)
			if hits.Load() != 1 || s.Forwards.Load() != 1 {
				t.Fatal("expected exactly one request over one channel")
			}
			switch {
			case tc.ok:
				if err != nil {
					t.Fatalf("unexpected check failure: %T", err)
				}
			case tc.status == 401:
				wantError[*TokenRejectedError](t, err)
			default:
				e := wantError[*MineDeckUnavailableError](t, err)
				if !e.WrongResponse || !strings.Contains(e.Detail, strconv.Itoa(tc.status)) || strings.Contains(e.Detail, testToken) {
					t.Fatal("wrong status detail")
				}
			}
		})
	}
}

func TestForwardingErrors(t *testing.T) {
	u := LocalURL{Scheme: "http", Port: 27333, Token: testToken}
	for _, reason := range []ssh.RejectionReason{ssh.Prohibited, ssh.ConnectionFailed} {
		s := newServer(t, serverOptions{Password: testPassword, Reject: reason, RejectText: "denied\n" + localLine()})
		c := s.connect(t)
		_, dialErr := c.DialLocal(t.Context(), u.Port)
		for _, err := range []error{dialErr, c.Check(t.Context(), u)} {
			var detail string
			if reason == ssh.Prohibited {
				detail = wantError[*ForwardingDisabledError](t, err).Detail
			} else {
				e := wantError[*MineDeckUnavailableError](t, err)
				if e.WrongResponse {
					t.Fatal("connection refusal is not a response")
				}
				detail = e.Detail
			}
			if !strings.Contains(detail, "denied") || strings.ContainsAny(detail, "\r\n") || strings.Contains(detail, testToken) {
				t.Fatal("unsafe forwarding detail")
			}
		}
	}
}

func TestRejectInvalidDestination(t *testing.T) {
	s := newServer(t, serverOptions{Password: testPassword})
	c := s.connect(t)
	for _, port := range []int{0, -1, 65536} {
		_, err := c.DialLocal(t.Context(), port)
		wantError[*MineDeckUnavailableError](t, err)
	}
	for _, u := range []LocalURL{
		{Scheme: "http", Port: 65536, Token: testToken},
		{Scheme: "https://other", Port: 1, Token: testToken},
		{Scheme: "http", Port: 1, Token: testToken + "\r\nCookie: x"},
	} {
		wantError[*NeedTokenError](t, c.Check(t.Context(), u))
	}
	if s.Forwards.Load() != 0 {
		t.Fatal("opened a tunnel to an invalid destination")
	}
}

func TestCancelCheck(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	u, target := testMineDeck(t, false, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	})
	defer close(release)
	s := newServer(t, serverOptions{Password: testPassword, Target: target})
	c := s.connect(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- c.Check(ctx, u) }()
	await(t, started)
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) || wantError[*MineDeckUnavailableError](t, err).WrongResponse {
			t.Fatal("lost cancellation")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("HTTP check did not stop")
	}
}

func TestCheckInterruptedBody(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	u, target := testMineDeck(t, false, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"ok":`)
		w.(http.Flusher).Flush()
		close(started)
		<-release
	})
	s := newServer(t, serverOptions{Password: testPassword, Target: target})
	c := s.connect(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- c.Check(ctx, u) }()
	await(t, started)
	select {
	case err := <-result:
		e := wantError[*MineDeckUnavailableError](t, err)
		if e.WrongResponse || !errors.Is(e, context.DeadlineExceeded) {
			t.Fatal("读取 200 响应体超时不能当作身份不匹配")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("核对未按时结束")
	}
}
