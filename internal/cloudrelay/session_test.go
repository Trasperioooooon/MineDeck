package cloudrelay

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSessionRoundTrip(t *testing.T) {
	s := start(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/update" {
			http.SetCookie(w, &http.Cookie{Name: "amh_session", Value: "rotated", Path: "/", HttpOnly: true, MaxAge: 3600})
			http.SetCookie(w, &http.Cookie{Name: "path", Value: "scoped"})
			http.SetCookie(w, &http.Cookie{Name: "past", Value: "ignored", Expires: time.Unix(1, 0)})
			return
		}
		if c, err := r.Cookie("amh_session"); err != nil || c.Value != "rotated" {
			t.Error("missing rotation")
		}
		if c, err := r.Cookie("amh_local_media_27333"); err != nil || c.Value != "remote" {
			t.Error("lost second cookie")
		}
		_, err := r.Cookie("path")
		if (err == nil) != strings.HasPrefix(r.URL.Path, "/api/") {
			t.Error("default path changed")
		}
		if _, err := r.Cookie("past"); err == nil {
			t.Error("expired cookie")
		}
	})
	self := "http://" + s.host
	if serve(s, request("POST", self+"/api/update", "same-origin", self, enter(t, s))).Code != 200 {
		t.Fatal("update failed")
	}
	data, err := s.session.Export()
	if err != nil {
		t.Fatal(err)
	}
	target := s.session.target
	for _, bad := range [][]byte{nil, []byte("{}"), []byte("truncated")} {
		if _, err := ImportSession(target, bad); err == nil {
			t.Fatal("malformed import")
		}
	}
	if _, err := ImportSession(Target{BaseURL: "http://127.0.0.1:1"}, data); err == nil {
		t.Fatal("wrong origin accepted")
	}
	restored, err := ImportSession(target, data)
	if err != nil {
		t.Fatal(err)
	}
	reopened := startSession(t, restored, nil)
	c := enter(t, reopened)
	for _, path := range []string{"/api/me", "/api2", "/"} {
		if serve(reopened, request("GET", "http://"+reopened.host+path, "same-origin", "", c)).Code != 200 {
			t.Error("request failed")
		}
	}
	var saved snapshot
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	for i, c := range saved.Cookies {
		if c.Name != "amh_session" {
			continue
		}
		if c.MaxAge != 0 || time.Until(c.Expires) < 30*time.Minute || !restored.cookies[i].Expires.Equal(c.Expires) {
			t.Fatal("expiry reset")
		}
		saved.Cookies[i].Expires = time.Unix(1, 0)
	}
	expired, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ImportSession(target, expired); !errors.Is(err, ErrNoSession) {
		t.Fatal("expired session imported")
	}
}

func TestUnauthorizedOnce(t *testing.T) {
	var notices, calls atomic.Int32
	srv := httptest.NewServer(upstream(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.SetCookie(w, &http.Cookie{Name: "aux", Value: "new", Path: "/"})
		w.Header().Set("Location", "http://127.0.0.1:1/")
		w.Header().Set("Retry-After", "9")
		w.WriteHeader(401)
		io.WriteString(w, "expired")
	}))
	t.Cleanup(srv.Close)
	target := Target{BaseURL: srv.URL}
	s := login(t, target)
	notify := func() {
		notices.Add(1)
		// 回调期间可以重新取得会话锁。
		if _, err := s.Export(); err != nil {
			t.Error(err)
		}
	}
	a, b := startSession(t, s, notify), startSession(t, s, notify)
	run := func(r *Relay, c *http.Cookie) {
		w := serve(r, request("GET", "http://"+r.host+"/api/app", "same-origin", "", c))
		if w.Code != 401 || w.Body.String() != "expired" || w.Header().Get("Retry-After") != "9" ||
			w.Header().Get("Set-Cookie") != "" || w.Header().Get("Location") != "" {
			t.Error("401 not preserved")
		}
	}
	var wg sync.WaitGroup
	for _, r := range []*Relay{a, b} {
		c := enter(t, r)
		for range 10 {
			wg.Go(func() {
				run(r, c)
				if _, err := s.Export(); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	if notices.Load() != 1 || calls.Load() != 20 {
		t.Fatalf("got %d calls, %d notices", calls.Load(), notices.Load())
	}
	data, err := s.Export()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := ImportSession(target, data)
	if err != nil {
		t.Fatal(err)
	}
	r := startSession(t, restored, notify)
	run(r, enter(t, r))
	if notices.Load() != 1 {
		t.Error("notified again after import")
	}
	r = startSession(t, login(t, target), notify)
	run(r, enter(t, r))
	if notices.Load() != 2 {
		t.Error("no notice after new login")
	}
}

func TestUnauthorizedWithDeletion(t *testing.T) {
	var notices atomic.Int32
	srv := httptest.NewServer(upstream(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "amh_session", MaxAge: -1, Path: "/"})
		w.WriteHeader(401)
	}))
	t.Cleanup(srv.Close)
	target := Target{BaseURL: srv.URL}
	s := login(t, target)
	r := startSession(t, s, func() { notices.Add(1) })
	c := enter(t, r)
	for range 2 {
		if serve(r, request("GET", fmt.Sprintf("http://127.0.0.1:%d/api/app", r.Port()), "same-origin", "", c)).Code != 401 {
			t.Error("expected 401")
		}
	}
	if notices.Load() != 1 {
		t.Error("lost notification on 401 clearing session")
	}
	if _, err := s.Export(); !errors.Is(err, ErrNoSession) {
		t.Error("exported revoked session")
	}
	if reopened, err := Start(target, s, Options{ParentOrigin: parent}); !errors.Is(err, ErrNoSession) {
		if reopened != nil {
			reopened.Close()
		}
		t.Fatal("reopened revoked session")
	}
}

func TestUnauthorizedAfterExpiry(t *testing.T) {
	srv := httptest.NewServer(upstream(func(w http.ResponseWriter, r *http.Request) {
		if _, err := r.Cookie("amh_session"); err == nil {
			t.Error("sent expired session")
		}
		w.WriteHeader(401)
	}))
	t.Cleanup(srv.Close)
	s := login(t, Target{BaseURL: srv.URL})
	var notices atomic.Int32
	r := startSession(t, s, func() {
		notices.Add(1)
		if _, err := s.Export(); !errors.Is(err, ErrNoSession) {
			t.Error("expired session still available")
		}
	})
	c := enter(t, r)
	// 中转口已启动，缩短有效期并让本机时间跨过 Expires。
	s.mu.Lock()
	expires := time.Now().Add(10 * time.Millisecond)
	for i := range s.cookies {
		if s.cookies[i].Name == "amh_session" {
			s.cookies[i].Expires = expires
		}
	}
	s.mu.Unlock()
	time.Sleep(time.Until(expires))
	for range 2 {
		if w := serve(r, request("GET", "http://"+r.host+"/api/app", "same-origin", "", c)); w.Code != 401 || notices.Load() != 1 {
			t.Fatalf("status %d, notices %d", w.Code, notices.Load())
		}
	}
}

func TestUnauthorizedLogin(t *testing.T) {
	srv := httptest.NewServer(upstream(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
	}))
	t.Cleanup(srv.Close)
	var notices atomic.Int32
	r := startSession(t, login(t, Target{BaseURL: srv.URL}), func() { notices.Add(1) })
	c := enter(t, r)
	self := "http://" + r.host
	req := request("POST", self+"/api/login", "same-origin", self, c)
	req.Header.Set("Content-Type", "application/json")
	body := `{"password":"wrong"}`
	req.Body, req.ContentLength = io.NopCloser(strings.NewReader(body)), int64(len(body))
	if w := serve(r, req); w.Code != 401 || notices.Load() != 0 {
		t.Fatalf("bad password: status %d, notices %d", w.Code, notices.Load())
	}
	if w := serve(r, request("GET", self+"/api/app", "same-origin", "", c)); w.Code != 401 || notices.Load() != 1 {
		t.Fatalf("session failure: status %d, notices %d", w.Code, notices.Load())
	}
}

func TestUnauthorizedAfterFrameRelogin(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var logins, notices atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			http.SetCookie(w, &http.Cookie{Name: "amh_session", Value: fmt.Sprint(logins.Add(1)), HttpOnly: true, Path: "/"})
			return
		case "/refresh":
			http.SetCookie(w, &http.Cookie{Name: "amh_session", Value: "1", HttpOnly: true, Path: "/", MaxAge: 3600})
			return
		case "/slow":
			close(started)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "amh_session", MaxAge: -1, Path: "/"})
		case "/new":
			if c, err := r.Cookie("amh_session"); err != nil || c.Value != "2" {
				t.Error("old response cleared new login")
			}
		}
		w.WriteHeader(401)
	}))
	t.Cleanup(srv.Close)
	r := startSession(t, login(t, Target{BaseURL: srv.URL}), func() { notices.Add(1) })
	c := enter(t, r)
	self := "http://" + r.host
	get := func(path string) int {
		return serve(r, request("GET", self+path, "same-origin", "", c)).Code
	}
	// 旧会话的两笔请求，一笔先报失效，另一笔等框内登录成功后才返回。
	done := make(chan int, 1)
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	go func() { done <- get("/slow") }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("old request did not start")
	}
	if get("/old") != 401 || notices.Load() != 1 {
		t.Fatal("missing first notice")
	}
	if get("/refresh") != 200 || get("/old") != 401 || notices.Load() != 1 {
		t.Fatal("same token reset the notification count")
	}
	if serve(r, request("POST", self+"/api/login", "same-origin", self, c)).Code != 200 {
		t.Fatal("relogin failed")
	}
	unblock()
	if <-done != 401 || notices.Load() != 1 {
		t.Fatal("late 401 invalidated new login")
	}
	for range 2 {
		if get("/new") != 401 || notices.Load() != 2 {
			t.Fatalf("notices after new login: %d", notices.Load())
		}
	}
}
