package mobile

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"minedeck/internal/cloudrelay"
	"minedeck/internal/cloudssh/sshtest"
)

func TestManagementOrigins(t *testing.T) {
	for _, tc := range []struct {
		mode, raw string
		confirmed bool
		code      string
	}{
		{"lan", "http://10.2.3.4:27333", false, "plainHTTP"},
		{"lan", "http://10.2.3.4:27333", true, ""},
		{"lan", "http://[fd00::2]", true, ""},
		{"lan", "http://panel.example", true, "insecure"},
		{"lan", "http://127.0.0.1", true, "insecure"},
		{"lan", "http://203.0.113.10", true, "insecure"},
		{"https", "http://10.2.3.4:27333", true, "insecure"},
		{"https", "https://panel.example", false, ""},
		{"https", "https://panel.example/next/", false, "badAddress"},
		{"https", "https://x@panel.example", false, "badAddress"},
		{"lan", "http://10.2.3.4?token=demo", true, "badAddress"},
		{"lan", "http://10.2.3.4/#token=demo", true, "badAddress"},
	} {
		_, r := origin(connection{Kind: tc.mode, Address: tc.raw, Cleartext: tc.confirmed})
		if r.Code != tc.code {
			t.Errorf("mode %s, origin %s: got %s, want %s", tc.mode, tc.raw, r.Code, tc.code)
		}
	}
	p := connection{Kind: "lan", Address: "http://10.2.3.4", Cleartext: true, Session: []byte("unused")}
	if _, r := origin(p); r.OK {
		t.Error("HTTP accepted a session without opt-in")
	}
	p.Keep = true
	if _, r := origin(p); !r.OK {
		t.Errorf("private HTTP session refused: %s", r.Code)
	}
	p.Cleartext = false
	if _, r := origin(p); r.Code != "plainHTTP" {
		t.Errorf("missing cleartext flag: %s", r.Code)
	}
	p.Cleartext = true
	for _, address := range []string{"http://panel.example", "http://203.0.113.10", "http://127.0.0.1"} {
		p.Address = address
		if _, r := origin(p); r.Code != "insecure" {
			t.Errorf("session accepted for %s", address)
		}
	}
}

func TestDirectSessionProbe(t *testing.T) {
	var probes, logins, checks atomic.Int32
	var unsupported atomic.Bool
	token := rand.Text()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/probe":
			probes.Add(1)
			if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.ContentLength != 0 {
				t.Error("probe included credentials")
			}
			if unsupported.Load() {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			fmt.Fprint(w, `{"ok":true,"data":{"needLogin":true,"https":false}}`)
		case "/api/login":
			logins.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "amh_session", Value: token, Path: "/", HttpOnly: true})
		case "/api/auth/me":
			if c, err := r.Cookie("amh_session"); err != nil || c.Value != token || probes.Load() <= checks.Load() {
				t.Error("expected the session only after probe")
			}
			checks.Add(1)
			fmt.Fprint(w, `{"ok":true,"data":{"authMode":"session","csrfToken":"sample"}}`)
		default:
			t.Error("unexpected request")
		}
	}))
	t.Cleanup(srv.Close)
	// 回环地址仅供本机测试探测和会话顺序，入口的地址限制由 TestManagementOrigins 验证。
	target := cloudrelay.Target{BaseURL: srv.URL}
	for _, keep := range []bool{false, true} {
		p := connection{Kind: "lan", Address: srv.URL, Password: rand.Text(), Cleartext: true, Keep: keep}
		c, r := openDirect(t.Context(), target, p)
		if !r.OK {
			t.Fatal(r.Code)
		}
		c.close()
		saved := r.Data.(map[string]any)["session"].([]byte)
		if (len(saved) > 0) != keep {
			t.Fatalf("unexpected session export for keep=%t", keep)
		}
		if !keep {
			continue
		}
		p.Password, p.Session = "", saved
		c, r = openDirect(t.Context(), target, p)
		if !r.OK {
			t.Fatal(r.Code)
		}
		c.close()
		unsupported.Store(true)
		_, r = openDirect(t.Context(), target, p)
		if r.Code != "notMineDeck" || probes.Load() != 4 || checks.Load() != 3 || logins.Load() != 2 {
			t.Fatal("unexpected requests after probe failure")
		}
	}
}

func TestTemporaryGatewayFailure(t *testing.T) {
	for _, status := range []int{502, 503, 504} {
		if got := failure(&cloudrelay.StatusError{Status: status}); got.Code != "unreachable" {
			t.Errorf("HTTP %d: %s", status, got.Code)
		}
		if got := statusError(&http.Response{StatusCode: status}); got.Code != "unreachable" {
			t.Errorf("API HTTP %d: %s", status, got.Code)
		}
	}
}

func TestDirectLoginHidesResponseDetails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/probe":
			fmt.Fprint(w, `{"ok":true,"data":{"needLogin":true,"https":false}}`)
		case "/api/login":
			http.SetCookie(w, &http.Cookie{Name: "amh_session", Value: rand.Text(), Path: "/", HttpOnly: true})
		case "/api/auth/me":
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"ok":false,"error":"unexpected detail"}`)
		}
	}))
	t.Cleanup(srv.Close)
	p := connection{Kind: "lan", Address: srv.URL, Cleartext: true, Password: rand.Text()}
	_, r := openDirect(t.Context(), cloudrelay.Target{BaseURL: srv.URL}, p)
	if r.Code != "failed" || r.Detail != "" {
		t.Error("login exposed raw response details")
	}
}

func TestFixedOperations(t *testing.T) {
	c := &client{}
	for _, name := range []string{"", ".", "..", "world/stop", `world\stop`, "a\nb"} {
		if r := c.call(t.Context(), request{Op: "start", Server: name}); r.OK || r.Code != "invalid" {
			t.Errorf("invalid name accepted")
		}
	}
	for _, op := range []string{"kill", "delete", "restore", "arbitrary", "create"} {
		if r := c.call(t.Context(), request{Op: op, Server: "demo"}); r.OK || r.Code != "invalid" {
			t.Errorf("unexpected operation %s", op)
		}
	}
	for _, cmd := range []string{"", " \t", "list\nstop", "list\rstop", "list\x00"} {
		if r := c.call(t.Context(), request{Op: "command", Server: "demo", Value: cmd}); r.OK || r.Code != "invalid" {
			t.Error("expected one nonempty line")
		}
	}
}

func TestHTTPSBeforeLoginAndRateLimit(t *testing.T) {
	var logins atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/auth/probe" {
			fmt.Fprint(w, `{"ok":true,"data":{"needLogin":true,"https":true}}`)
			return
		}
		logins.Add(1)
		w.Header().Set("Retry-After", "18")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)
	params := connection{Kind: "https", Address: srv.URL, Password: rand.Text()}
	_, r := connect(t.Context(), params)
	if r.Code != "trustCert" || r.Fingerprint == "" || logins.Load() != 0 {
		t.Fatal("expected verification before login")
	}
	params.Pin = r.Fingerprint
	_, r = connect(t.Context(), params)
	if r.Code != "rateLimit" || r.RetryAfter != 18 || logins.Load() != 1 {
		t.Fatalf("rate limit: %s, calls: %d", r.Code, logins.Load())
	}
	// 证书续期后指纹会变。密码不能发出去，同时要带回新指纹供用户重新核对。
	actual := params.Pin
	params.Pin = strings.Repeat("a", 64)
	_, r = connect(t.Context(), params)
	if r.Code != "pinChanged" || r.Fingerprint != actual || logins.Load() != 1 {
		t.Fatalf("changed certificate: %+v, calls: %d", r, logins.Load())
	}
}

func TestSSHPrivateKeyFromPicker(t *testing.T) {
	key, signer := sshtest.MakeKey(t, ssh.KeyAlgoED25519)
	phrase := rand.Text()
	data, err := os.ReadFile(sshtest.KeyFile(t, key, phrase))
	if err != nil {
		t.Fatal(err)
	}
	defer clear(data)
	local := rand.Text()
	token := strings.Repeat("c", 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Token") != token || r.Header.Get("Cookie") != "" {
			t.Error("unexpected tunnel authentication")
		}
		if r.URL.Path == "/api/auth/me" {
			fmt.Fprint(w, `{"ok":true,"data":{"local":true}}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/console") {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: lineMsg\ndata: {\"index\":0}\n\ndata: \"ready\"\n\n") // 带名称的事件要跳过，也不影响后面的行
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
			return
		}
		fmt.Fprint(w, `{"ok":true,"data":[]}`)
	}))
	t.Cleanup(srv.Close)
	peer := sshtest.New(t, sshtest.Options{Key: signer.PublicKey(), Target: srv.Listener.Addr().String(), RejectSession: true})
	p := connection{Kind: "ssh", Address: "127.0.0.1", Port: peer.Port(), User: "ops", KeyData: data, Passphrase: local}
	_, r := connect(t.Context(), p)
	if r.Code != "passphrase" {
		t.Fatalf("passphrase: %s", r.Code)
	}
	p.Passphrase = phrase
	_, r = connect(t.Context(), p)
	if r.Code != "trustHost" || peer.Keys.Load() != 0 {
		t.Fatalf("host check: %s", r.Code)
	}
	p.Pin = r.Fingerprint
	_, r = connect(t.Context(), p)
	if r.Code != "needURL" {
		t.Fatalf("manual URL fallback: %s", r.Code)
	}
	p.LocalURL = fmt.Sprintf("http://127.0.0.1:%d/next/#token=%s", srv.Listener.Addr().(*net.TCPAddr).Port, token)
	c, r := connect(t.Context(), p)
	if !r.OK {
		t.Fatalf("key: %s", r.Code)
	}
	t.Cleanup(c.close)
	if r = c.call(t.Context(), request{Op: "instances"}); !r.OK {
		t.Fatal(r.Code)
	}
	// 连接断开后手机需要重建通道，不能一直报告网络不可达。
	// 正在接收的日志流和之后的新请求都一样。
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream := &console{ctx: ctx, cancel: cancel, lines: make(chan string, 1)}
	ended := make(chan reply, 1)
	go func() { ended <- stream.receive(c, "demo") }()
	select {
	case line := <-stream.lines:
		if line != "ready" {
			t.Fatalf("console line: %q", line)
		}
	case r = <-ended:
		t.Fatalf("console ended early: %s", r.Code)
	}
	peer.Disconnect()
	select {
	case r = <-ended:
		if r.Code != "expired" {
			t.Fatalf("console after lost SSH connection: %s", r.Code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("console did not end")
	}
	if r = c.call(t.Context(), request{Op: "instances"}); r.Code != "expired" {
		t.Fatalf("lost SSH connection: %s", r.Code)
	}
	_, replacement := sshtest.MakeKey(t, ssh.KeyAlgoED25519)
	peer.NextHost.Store(&replacement)
	before := peer.Keys.Load()
	_, r = connect(t.Context(), p)
	if r.Code != "pinChanged" || r.Fingerprint != sshtest.Fingerprint(replacement) || peer.Keys.Load() != before {
		t.Fatalf("host key changed: %+v", r)
	}
}

func TestCloseCancelsConnectingHost(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	peer := sshtest.New(t, sshtest.Options{Password: sshtest.TestPassword, AuthStarted: entered, AuthRelease: release})
	defer close(release)
	b := new(Bridge)
	id := b.dispatch(request{Op: "new"}).Data.(int64)
	done := make(chan reply, 1)
	go func() {
		done <- b.dispatch(request{ID: id, Op: "open", Connection: connection{
			Kind: "ssh", Address: "127.0.0.1", Port: peer.Port(), User: "ops", Password: sshtest.TestPassword, Pin: peer.HostKey()}})
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("no connection")
	}
	if !b.dispatch(request{ID: id, Op: "close"}).OK {
		t.Fatal("could not close host")
	}
	select {
	case got := <-done:
		if got.Code != "closed" {
			t.Fatalf("open after close: %s", got.Code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("open did not cancel")
	}
	if b.dispatch(request{ID: id, Op: "instances"}).Code != "closed" {
		t.Error("closed handle reused")
	}
}

func TestConsoleBatchCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	h := &host{ctx: ctx, cancel: cancel, streams: make(map[int64]*console)}
	stream := &console{ctx: ctx, cancel: cancel, lines: make(chan string, 3)}
	h.streams[1] = stream
	stream.lines <- "joined"
	stream.lines <- "joined"
	got := h.read(1)
	raw, _ := json.Marshal(got.Data)
	if string(raw) != `["joined","joined"]` {
		t.Error("identical consecutive lines must be kept")
	}
	finished := make(chan reply, 1)
	go func() { finished <- h.read(1) }()
	h.unwatch(1)
	select {
	case r := <-finished:
		if r.Code != "closed" {
			t.Error("read after cancel")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("read did not return")
	}
}
