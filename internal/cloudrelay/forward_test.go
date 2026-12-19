package cloudrelay

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestForwardAndRotate(t *testing.T) {
	var calls atomic.Int32
	s := start(t, func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		remote := fmt.Sprint("http://", r.Context().Value(http.LocalAddrContextKey))
		if "http://"+r.Host != remote || r.Header.Get("Origin") != remote || r.Referer() != remote+"/" || r.Header.Get("X-CSRF-Token") != "csrf" || r.RequestURI != "/a%2Fb?q=1" {
			t.Error("origin, host, referer, CSRF or path")
		}
		for k := range r.Header {
			if strings.HasPrefix(k, "X-Forwarded-") || k == "Forwarded" || k == "X-Real-Ip" || k == "X-Token" || k == "Authorization" || k == "Proxy-Authorization" {
				t.Errorf("leaked %s", k)
			}
		}
		session, _ := r.Cookie("amh_session")
		media, _ := r.Cookie("amh_local_media_27333")
		if len(r.Cookies()) != 2 || media == nil || media.Value != "remote" || session == nil || session.Value != []string{"first", "rotated"}[n-1] {
			t.Error("cookie isolation or rotation failed")
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Clear-Site-Data", `"*"`)
		w.Header().Add("Content-Security-Policy", "script-src  'self' 'nonce-ab'; style-src 'none'")
		w.Header().Add("Content-Security-Policy", "frame-ancestors 'none'")
		w.Header().Add("Content-Security-Policy", "default-src 'self'; FRAME-ANCESTORS 'none', img-src data:; frame-ancestors *")
		w.Header().Set("Content-Security-Policy-Report-Only", "frame-ancestors 'none'")
		http.SetCookie(w, &http.Cookie{Name: "amh_session", Value: "rotated", Path: "/", HttpOnly: true})
		http.SetCookie(w, &http.Cookie{Name: "amh_local_media_27333", Value: "remote", Path: "/"})
		if n == 2 {
			w.WriteHeader(401)
		}
	})
	c := enter(t, s)
	for _, want := range []int{200, 401} {
		r := request("POST", "http://"+s.host+"/a%2Fb?q=1", "same-origin", "http://"+s.host, c)
		r.AddCookie(&http.Cookie{Name: "amh_local_media_27333", Value: "local"})
		r.AddCookie(&http.Cookie{Name: "browser", Value: "private"})
		for _, k := range []string{"X-Forwarded-For", "X-Forwarded-Proto", "X-Forwarded-Custom", "Forwarded", "X-Real-IP", "X-Token", "Referer", "Authorization", "Proxy-Authorization"} {
			r.Header.Set(k, "private")
		}
		r.Header.Set("X-CSRF-Token", "csrf")
		w := serve(s, r)
		if w.Code != want || len(w.Header().Values("Set-Cookie")) != 0 || w.Header().Get("X-Frame-Options") != "" || w.Header().Get("Clear-Site-Data") != "" ||
			w.Header().Get("Content-Security-Policy-Report-Only") != "frame-ancestors "+parent ||
			!slices.Equal(w.Header().Values("Content-Security-Policy"), []string{
				"script-src  'self' 'nonce-ab'; style-src 'none'",
				"frame-ancestors " + parent,
				"default-src 'self'; frame-ancestors " + parent + ", img-src data:; frame-ancestors " + parent,
			}) {
			t.Fatalf("%d %+v", w.Code, w.Header())
		}
	}
	if calls.Load() != 2 {
		t.Fatal("unexpected retry")
	}
}

func TestForwardDraftAndRange(t *testing.T) {
	s := start(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=1-2" || r.Header.Get("If-Range") != "tag" || r.Header.Get("X-Draft-Client") != "draft" ||
			r.Header.Get("X-Draft-Seq") != "1" || r.Header.Get("Last-Event-ID") != "event" {
			t.Error("UI headers lost")
		}
		w.Header().Set("Content-Security-Policy", "img-src data:; default-src  'self'")
		w.Header().Set("Content-Range", "bytes 1-2/3")
		w.WriteHeader(206)
		io.WriteString(w, "ab")
	})
	req := request("GET", "http://"+s.host+"/file", "same-origin", "", enter(t, s))
	req.Header.Set("Range", "bytes=1-2")
	req.Header.Set("If-Range", "tag")
	req.Header.Set("X-Draft-Client", "draft")
	req.Header.Set("X-Draft-Seq", "1")
	req.Header.Set("Last-Event-ID", "event")
	w := serve(s, req)
	if w.Code != 206 || w.Header().Get("Content-Range") != "bytes 1-2/3" || w.Body.String() != "ab" ||
		!slices.Equal(w.Header().Values("Content-Security-Policy"), []string{"img-src data:; default-src  'self'", "frame-ancestors " + parent}) {
		t.Fatal("missing range or parent policy")
	}
}

func TestRedirects(t *testing.T) {
	var calls atomic.Int32
	s := start(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		for _, v := range r.URL.Query()["to"] {
			w.Header().Add("Location", v)
		}
		http.SetCookie(w, &http.Cookie{Name: "redirect", Value: "private", Path: "/"})
		w.WriteHeader(307)
	})
	c := enter(t, s)
	self := "http://" + s.host
	remote := s.remote.String()
	cases := []struct{ location, want string }{
		{remote + "/a%2Fb?x=1#part", "/a%2Fb?x=1#part"},
		{"../new?ok", "/new?ok"},
		{"//" + s.remote.Host + "/new", "/new"},
		{"/new", "/new"},
		{"?new", "/old/path?new"},
		{"//127.0.0.1:1/other", ""},
		{self + "/new", ""},
		{"https://" + s.remote.Host + "/new", ""},
		{"http://x@" + s.remote.Host + "/", ""},
		{"javascript:alert(1)", ""},
		{"http:bad", ""},
		{"/bad%", ""},
		{remote + "//127.0.0.1:1/x", ""},
		{"///127.0.0.1:1/x", ""},
		// ResolveReference 把这一条化成单斜杠开头的本源路径。
		{"/a/..//127.0.0.1:1/x", "/127.0.0.1:1/x"},
		{`/\127.0.0.1:1`, ""},
	}
	for _, tc := range cases {
		req := request("GET", self+"/old/path?to="+url.QueryEscape(tc.location), "same-origin", "", c)
		w := serve(s, req)
		want := 307
		if tc.want == "" {
			want = 502
		}
		if w.Code != want || w.Header().Get("Location") != tc.want || len(w.Header().Values("Set-Cookie")) != 0 {
			t.Errorf("%q: got %d %q", tc.location, w.Code, w.Header().Get("Location"))
		}
	}
	if w := serve(s, request("GET", self+"/?to=/a&to=/b", "same-origin", "", c)); w.Code != 502 {
		t.Fatal("ambiguous location")
	}
	if int(calls.Load()) != len(cases)+1 {
		t.Fatal("redirect followed")
	}
	base, _ := url.Parse("https://example.test")
	if got, ok := localLocation(base, "https://EXAMPLE.test:443/new"); !ok || got != "/new" {
		t.Error("default port not recognized")
	}
}
