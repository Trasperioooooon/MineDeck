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
