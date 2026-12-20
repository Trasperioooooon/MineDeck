// Package sshtest provides a loopback SSH server for tests only.
package sshtest

import (
	"bytes"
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
	TestPassword = "fixture-pass"
	RootCommand  = "/usr/local/bin/minedeck url"
	SudoCommand  = "sudo -n -u minedeck /usr/local/bin/minedeck url"
)

type ExecResult struct {
	Stdout, Stderr string
	Code           uint32
	Hang           bool
	Drop           bool // 接受 exec 后直接断开整条 SSH 连接（模拟读令牌时断网）
}

type Options struct {
	Exec            func() ExecResult
	Hosts           []ssh.Signer
	Password        string
	AuthStarted     chan<- struct{}
	AuthRelease     <-chan struct{}
	Key             ssh.PublicKey
	Keyboard        string
	Questions       []string
	Echo            []bool
	SecondRound     bool
	InfoBefore      int  // 密码提问之前先发几次不带问题的信息请求（OpenSSH 配 PAM 时会有）
	InfoAfter       int  // 密码答对以后再发几次不带问题的信息请求
	RejectSession   bool // 拒绝开会话通道（连接还在，只是不让执行命令）
	Commands        map[string]ExecResult
	Target          string
	Reject          ssh.RejectionReason
	RejectText      string
	IgnoreKeepalive bool
}

type Server struct {
	Options
	t            *testing.T
	Listener     net.Listener
	cfg          *ssh.ServerConfig
	active       sync.Map
	DenyPassword atomic.Bool
	NextHost     atomic.Pointer[ssh.Signer]
	wg           sync.WaitGroup

	Accepts, Auths, Passwords, Keys, Interactive, Answers atomic.Int32
	Execs, Forwards, Pings                                atomic.Int32
	Started, SessionClosed                                chan struct{}
}

func MakeKey(t *testing.T, kind string) (crypto.PrivateKey, ssh.Signer) {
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

func Fingerprint(k ssh.Signer) string {
	return k.PublicKey().Type() + " " + ssh.FingerprintSHA256(k.PublicKey())
}

func FixtureFile(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal("cannot write test fixture")
	}
	return path
}

func KeyFile(t *testing.T, key crypto.PrivateKey, pass string) string {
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
	return FixtureFile(t, pem.EncodeToMemory(block))
}

func New(t *testing.T, o Options) *Server {
	t.Helper()
	if len(o.Hosts) == 0 {
		_, host := MakeKey(t, ssh.KeyAlgoED25519)
		o.Hosts = []ssh.Signer{host}
	}
	s := &Server{Options: o, t: t, cfg: &ssh.ServerConfig{}, Started: make(chan struct{}, 1), SessionClosed: make(chan struct{}, 1)}
	denied := errors.New("denied")
	s.cfg.AuthLogCallback = func(ssh.ConnMetadata, string, error) { s.Auths.Add(1) }
	if o.Password != "" {
		s.cfg.PasswordCallback = func(_ ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			s.Passwords.Add(1)
			if o.AuthStarted != nil {
				o.AuthStarted <- struct{}{}
				<-o.AuthRelease
			}
			if s.DenyPassword.Load() || string(p) != o.Password {
				return nil, denied
			}
			return nil, nil
		}
	}
	if o.Key != nil {
		s.cfg.PublicKeyCallback = func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			s.Keys.Add(1)
			if !bytes.Equal(k.Marshal(), o.Key.Marshal()) {
				return nil, denied
			}
			return nil, nil
		}
	}
	if o.Keyboard != "" {
		s.cfg.KeyboardInteractiveCallback = func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			s.Interactive.Add(1)
			info := func(n int) error {
				for range n {
					answers, err := ask("", "信息", nil, nil)
					if err != nil || len(answers) != 0 {
						return denied
					}
				}
				return nil
			}
			if info(o.InfoBefore) != nil {
				return nil, denied
			}
			for round := 0; round == 0 || (round == 1 && o.SecondRound); round++ {
				answers, err := ask("", "", o.Questions, o.Echo)
				if err != nil {
					return nil, denied
				}
				s.Answers.Add(int32(len(answers)))
				if len(answers) != 1 || answers[0] != o.Keyboard {
					return nil, denied
				}
			}
			if info(o.InfoAfter) != nil {
				return nil, denied
			}
			return nil, nil
		}
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.Listener = ln
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			s.Accepts.Add(1)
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
		for _, raw := range s.connections() {
			raw.Close()
		}
		s.wg.Wait()
	})
	return s
}

// 先列完再断开。边遍历边关会触发客户端重拨，sync.Map.Range 可能又碰到刚接进来的新连接。
func (s *Server) connections() []*net.TCPConn {
	var conns []*net.TCPConn
	s.active.Range(func(key, _ any) bool {
		conns = append(conns, key.(*net.TCPConn))
		return true
	})
	return conns
}

func (s *Server) Disconnect() {
	for _, raw := range s.connections() {
		// 核对令牌的转发通道可能还在收尾。先发 EOF，让客户端察觉断线，
		// 等对端退出后由 serve 的调用方关掉整条连接，避免带着未读数据直接关闭。
		if err := raw.CloseWrite(); err != nil {
			raw.Close()
		}
	}
}

func (s *Server) Port() int       { return s.Listener.Addr().(*net.TCPAddr).Port }
func (s *Server) HostKey() string { return Fingerprint(s.Hosts[0]) }

func (s *Server) serve(raw net.Conn) {
	cfg := *s.cfg
	hosts := s.Hosts
	if next := s.NextHost.Load(); next != nil {
		hosts = []ssh.Signer{*next}
	}
	for _, host := range hosts {
		cfg.AddHostKey(host)
	}
	conn, chans, requests, err := ssh.NewServerConn(raw, &cfg)
	if err != nil {
		return
	}
	defer conn.Close()
	s.wg.Go(func() {
		for r := range requests {
			if r.Type != "keepalive@openssh.com" || !r.WantReply || len(r.Payload) != 0 {
				s.t.Error("unexpected global request")
			}
			s.Pings.Add(1)
			if !s.IgnoreKeepalive {
				r.Reply(false, nil)
			}
		}
	})
	for ch := range chans {
		s.wg.Go(func() {
			switch ch.ChannelType() {
			case "session":
				if s.RejectSession {
					ch.Reject(ssh.Prohibited, "sessions disabled")
					return
				}
				s.exec(ch, conn)
			case "direct-tcpip":
				s.forward(ch)
			default:
				s.t.Error("unexpected channel")
				ch.Reject(ssh.UnknownChannelType, "unsupported")
			}
		})
	}
}

func (s *Server) exec(in ssh.NewChannel, conn *ssh.ServerConn) {
	user := conn.User()
	ch, requests, err := in.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	for r := range requests {
		var p struct{ Command string }
		want := SudoCommand
		if user == "root" {
			want = RootCommand
		}
		if r.Type != "exec" || !r.WantReply || ssh.Unmarshal(r.Payload, &p) != nil || p.Command != want {
			s.t.Error("unexpected session request or command")
			r.Reply(false, nil)
			return
		}
		out, ok := s.Commands[p.Command]
		if s.Exec != nil {
			out, ok = s.Exec(), true
		}
		if !ok {
			s.t.Error("missing exec fixture")
			r.Reply(false, nil)
			return
		}
		s.Execs.Add(1)
		r.Reply(true, nil)
		if out.Drop {
			conn.Close()
			return
		}
		io.WriteString(ch.Stderr(), out.Stderr)
		io.WriteString(ch, out.Stdout)
		if out.Hang {
			s.Started <- struct{}{}
			ssh.DiscardRequests(requests)
			s.SessionClosed <- struct{}{}
			return
		}
		ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{out.Code}))
		return
	}
}

func (s *Server) forward(in ssh.NewChannel) {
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
	s.Forwards.Add(1)
	if s.Reject != 0 {
		in.Reject(s.Reject, s.RejectText)
		return
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(int(p.Port)))
	if addr != s.Target {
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
