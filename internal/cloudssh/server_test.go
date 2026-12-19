package cloudssh

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	testPassword = "fixture-pass"
	rootCommand  = "/usr/local/bin/minedeck url"
	sudoCommand  = "sudo -n -u minedeck /usr/local/bin/minedeck url"
)

type execResult struct {
	stdout, stderr string
	code           uint32
	hang           bool
}

type serverOptions struct {
	hosts           []ssh.Signer
	password        string
	authStarted     chan<- struct{}
	authRelease     <-chan struct{}
	key             ssh.PublicKey
	keyboard        string
	questions       []string
	echo            []bool
	secondRound     bool
	commands        map[string]execResult
	target          string
	reject          ssh.RejectionReason
	rejectText      string
	ignoreKeepalive bool
}

type testServer struct {
	serverOptions
	t        *testing.T
	listener net.Listener
	cfg      *ssh.ServerConfig
	active   sync.Map
	wg       sync.WaitGroup

	accepts, auths, passwords, keys, interactive, answers atomic.Int32
	execs, forwards, pings                                atomic.Int32
	started, sessionClosed                                chan struct{}
}

func makeKey(t *testing.T, kind string) (crypto.PrivateKey, ssh.Signer) {
	t.Helper()
	var key crypto.PrivateKey
	var err error
	switch kind {
	case ssh.KeyAlgoED25519:
		_, key, err = ed25519.GenerateKey(rand.Reader)
	case ssh.KeyAlgoECDSA256:
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case ssh.KeyAlgoRSA:
		key, err = rsa.GenerateKey(rand.Reader, 2048)
	default:
		t.Fatal("unexpected test key type")
	}
	if err != nil {
		t.Fatal("key generation failed")
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal("signer creation failed")
	}
	return key, signer
}

func fingerprint(k ssh.Signer) string {
	return k.PublicKey().Type() + " " + ssh.FingerprintSHA256(k.PublicKey())
}

func fixtureFile(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal("cannot write test fixture")
	}
	return path
}

func keyFile(t *testing.T, key crypto.PrivateKey, pass string) string {
	t.Helper()
	var block *pem.Block
	var err error
	if pass == "" {
		block, err = ssh.MarshalPrivateKey(key, "")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(key, "", []byte(pass))
	}
	if err != nil {
		t.Fatal("private key encoding failed")
	}
	return fixtureFile(t, pem.EncodeToMemory(block))
}

func newServer(t *testing.T, o serverOptions) *testServer {
	t.Helper()
	if len(o.hosts) == 0 {
		_, host := makeKey(t, ssh.KeyAlgoED25519)
		o.hosts = []ssh.Signer{host}
	}
	s := &testServer{serverOptions: o, t: t, cfg: &ssh.ServerConfig{}, started: make(chan struct{}, 1), sessionClosed: make(chan struct{}, 1)}
	for _, host := range o.hosts {
		s.cfg.AddHostKey(host)
	}
	denied := errors.New("denied")
	s.cfg.AuthLogCallback = func(ssh.ConnMetadata, string, error) { s.auths.Add(1) }
	if o.password != "" {
		s.cfg.PasswordCallback = func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			s.passwords.Add(1)
			if o.authStarted != nil {
				o.authStarted <- struct{}{}
				<-o.authRelease
			}
			if string(p) != o.password {
				return nil, denied
			}
			return nil, nil
		}
	}
	if o.key != nil {
		s.cfg.PublicKeyCallback = func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			s.keys.Add(1)
			if !bytes.Equal(k.Marshal(), o.key.Marshal()) {
				return nil, denied
			}
			return nil, nil
		}
	}
	if o.keyboard != "" {
		s.cfg.KeyboardInteractiveCallback = func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			s.interactive.Add(1)
			for round := 0; round == 0 || (round == 1 && o.secondRound); round++ {
				answers, err := ask("", "", o.questions, o.echo)
				if err != nil {
					return nil, denied
				}
				s.answers.Add(int32(len(answers)))
				if len(answers) != 1 || answers[0] != o.keyboard {
					return nil, denied
				}
			}
			return nil, nil
		}
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.listener = ln
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			s.accepts.Add(1)
			s.active.Store(raw, true)
			s.wg.Go(func() {
				defer s.active.Delete(raw)
				defer raw.Close()
				s.serve(raw)
			})
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		<-stopped
		s.disconnect()
		s.wg.Wait()
	})
	return s
}

func (s *testServer) disconnect() {
	s.active.Range(func(key, value any) bool {
		key.(net.Conn).Close()
		return true
	})
}

func (s *testServer) config() Config {
	return Config{Host: "127.0.0.1", Port: s.listener.Addr().(*net.TCPAddr).Port, User: "root", Auth: "password", HostKey: fingerprint(s.hosts[0])}
}

func (s *testServer) serve(raw net.Conn) {
	conn, chans, requests, err := ssh.NewServerConn(raw, s.cfg)
	if err != nil {
		return
	}
	defer conn.Close()
	s.wg.Go(func() {
		for r := range requests {
			if r.Type != "keepalive@openssh.com" || !r.WantReply || len(r.Payload) != 0 {
				s.t.Error("unexpected global request")
			}
			s.pings.Add(1)
			if !s.ignoreKeepalive {
				r.Reply(false, nil)
			}
		}
	})
	for ch := range chans {
		s.wg.Go(func() {
			switch ch.ChannelType() {
			case "session":
				s.exec(ch, conn.User())
			case "direct-tcpip":
				s.forward(ch)
			default:
				s.t.Error("unexpected channel")
				ch.Reject(ssh.UnknownChannelType, "unsupported")
			}
		})
	}
}

func (s *testServer) exec(in ssh.NewChannel, user string) {
	ch, requests, err := in.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	for r := range requests {
		var p struct{ Command string }
		want := sudoCommand
		if user == "root" {
			want = rootCommand
		}
		if r.Type != "exec" || !r.WantReply || ssh.Unmarshal(r.Payload, &p) != nil || p.Command != want {
			s.t.Error("unexpected session request or command")
			r.Reply(false, nil)
			return
		}
		out, ok := s.commands[p.Command]
		if !ok {
			s.t.Error("missing exec fixture")
			r.Reply(false, nil)
			return
		}
		s.execs.Add(1)
		r.Reply(true, nil)
		io.WriteString(ch.Stderr(), out.stderr)
		io.WriteString(ch, out.stdout)
		if out.hang {
			s.started <- struct{}{}
			ssh.DiscardRequests(requests)
			s.sessionClosed <- struct{}{}
			return
		}
		ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{out.code}))
		return
	}
}

func (s *testServer) forward(in ssh.NewChannel) {
	var p struct {
		Host       string
		Port       uint32
		Origin     string
		OriginPort uint32
	}
	if ssh.Unmarshal(in.ExtraData(), &p) != nil || p.Host != "127.0.0.1" || p.Port < 1 || p.Port > 65535 {
		s.t.Error("unexpected tunnel destination")
		in.Reject(ssh.Prohibited, "denied")
		return
	}
	s.forwards.Add(1)
	if s.reject != 0 {
		in.Reject(s.reject, s.rejectText)
		return
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(int(p.Port)))
	if addr != s.target {
		s.t.Error("destination does not match HTTP fixture")
		in.Reject(ssh.Prohibited, "denied")
		return
	}
	backend, err := net.DialTimeout("tcp4", addr, time.Second)
	if err != nil {
		in.Reject(ssh.ConnectionFailed, "unavailable")
		return
	}
	defer backend.Close()
	ch, reqs, err := in.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	s.wg.Go(func() { ssh.DiscardRequests(reqs) })
	s.wg.Go(func() {
		io.Copy(backend, ch)
		backend.Close()
	})
	io.Copy(ch, backend)
}

func connect(t *testing.T, cfg Config, sec Secret) *Client {
	t.Helper()
	c, err := Dial(t.Context(), cfg, sec)
	if err != nil {
		t.Fatalf("Dial failed: %T", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func (s *testServer) connect(t *testing.T) *Client {
	t.Helper()
	return connect(t, s.config(), Secret{Password: testPassword})
}

func wantError[T error](t *testing.T, err error) T {
	t.Helper()
	var target T
	if !errors.As(err, &target) {
		t.Fatalf("expected %T, got %T", target, err)
	}
	return target
}

func await(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for event")
	}
}

func rejectDial(t *testing.T, cfg Config, sec Secret) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	c, err := Dial(ctx, cfg, sec)
	if c != nil {
		c.Close()
		t.Fatal("unexpected SSH connection")
	}
	return err
}
