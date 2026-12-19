package cloudssh

import (
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestHostKeyBeforeAuth(t *testing.T) {
	s := newServer(t, serverOptions{password: testPassword})
	cfg := s.config()
	sec := Secret{Password: testPassword}
	expected := cfg.HostKey
	cfg.HostKey = ""
	unknown := wantError[*HostKeyUnknownError](t, rejectDial(t, cfg, sec))
	if unknown.SeenHostKey != expected || !strings.HasPrefix(expected, "ssh-ed25519 SHA256:") || strings.Contains(expected, "=") {
		t.Fatal("unexpected host fingerprint")
	}
	_, other := makeKey(t, ssh.KeyAlgoED25519)
	cfg.HostKey = fingerprint(other)
	cfg.KnownHosts = fixtureFile(t, []byte(knownhosts.Line([]string{s.listener.Addr().String()}, s.hosts[0].PublicKey())))
	changed := wantError[*HostKeyChangedError](t, rejectDial(t, cfg, sec))
	if changed.SavedHostKey != cfg.HostKey || changed.SeenHostKey != expected {
		t.Fatal("changed host fields")
	}
	if s.auths.Load() != 0 || s.passwords.Load() != 0 {
		t.Fatal("authentication before host key confirmation")
	}
	cfg.HostKey = unknown.SeenHostKey
	if connect(t, cfg, sec).HostKey() != expected || s.passwords.Load() != 1 {
		t.Fatal("pin was not used")
	}
}

func TestHostAlgorithms(t *testing.T) {
	_, rsaKey := makeKey(t, ssh.KeyAlgoRSA)
	_, ec := makeKey(t, ssh.KeyAlgoECDSA256)
	_, ed := makeKey(t, ssh.KeyAlgoED25519)
	s := newServer(t, serverOptions{password: testPassword, hosts: []ssh.Signer{rsaKey, ec, ed}})
	cfg := s.config()
	sec := Secret{Password: testPassword}
	cfg.HostKey = ""
	if wantError[*HostKeyUnknownError](t, rejectDial(t, cfg, sec)).SeenHostKey != fingerprint(ed) {
		t.Fatal("ED25519 should be preferred")
	}
	for _, k := range s.hosts {
		cfg.HostKey = fingerprint(k)
		c := connect(t, cfg, sec)
		if c.HostKey() != cfg.HostKey {
			t.Fatal("negotiated a different host key")
		}
		if k == rsaKey {
			algo := c.ssh.Conn.(ssh.AlgorithmsConnMetadata).Algorithms().HostKey
			if algo != ssh.KeyAlgoRSASHA512 {
				t.Fatal("expected RSA SHA-512")
			}
		}
	}
	s2 := newServer(t, serverOptions{password: testPassword, hosts: []ssh.Signer{rsaKey, ec}})
	cfg = s2.config()
	cfg.HostKey = ""
	if wantError[*HostKeyUnknownError](t, rejectDial(t, cfg, sec)).SeenHostKey != fingerprint(ec) {
		t.Fatal("ECDSA should precede RSA")
	}
	for _, algo := range []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA} {
		signer, err := ssh.NewSignerWithAlgorithms(rsaKey.(ssh.AlgorithmSigner), []string{algo})
		if err != nil {
			t.Fatal("cannot configure RSA test host")
		}
		host := newServer(t, serverOptions{password: testPassword, hosts: []ssh.Signer{signer}})
		if algo == ssh.KeyAlgoRSASHA256 {
			host.connect(t)
		} else {
			wantError[*SSHUnreachableError](t, rejectDial(t, host.config(), sec))
			if host.auths.Load() != 0 {
				t.Fatal("used legacy RSA signature")
			}
		}
	}
}

func TestKnownHosts(t *testing.T) {
	s := newServer(t, serverOptions{password: testPassword})
	sec := Secret{Password: testPassword}
	addr := s.listener.Addr().String()
	actual := s.hosts[0].PublicKey()
	_, other := makeKey(t, ssh.KeyAlgoED25519)
	line := knownhosts.Line([]string{addr}, actual)
	hashed := knownhosts.HashHostname(knownhosts.Normalize(addr)) + " " + string(ssh.MarshalAuthorizedKey(actual))
	for _, tc := range []struct {
		name, data     string
		accept, pinned bool
	}{
		{"exact", line + " comment with multiple words", true, false},
		{"hashed", hashed, true, false},
		{"alias", knownhosts.Line([]string{"alias", addr}, actual), true, false},
		{"mismatch", knownhosts.Line([]string{addr}, other.PublicKey()), false, false},
		{"wrong-port", knownhosts.Line([]string{"127.0.0.1:22"}, actual), false, false},
		{"wrong-host", knownhosts.Line([]string{net.JoinHostPort("example.invalid", strconv.Itoa(s.config().Port))}, actual), false, false},
		{"wildcard", strings.Replace(line, "127.0.0.1", "*", 1), false, false},
		{"authority", "@cert-authority " + line, false, false},
		{"empty-marker", "@ " + line, false, false},
		{"invalid-space", strings.Replace(line, " ", "\u00a0", 1), false, false},
		{"revoked", line + "\n@revoked " + line, false, false},
		{"revoked-first", "@revoked " + line + "\n" + line, false, false},
		{"bad-file", line + "\ninvalid", false, false},
		{"missing", "", false, false},
		{"pinned-ignores-revocation", "@revoked " + line, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := s.config()
			saved := cfg.HostKey
			if !tc.pinned {
				cfg.HostKey = ""
			}
			cfg.KnownHosts = fixtureFile(t, []byte(tc.data))
			if tc.data == "" {
				cfg.KnownHosts = filepath.Join(t.TempDir(), "missing")
			}
			before := s.auths.Load()
			if tc.accept {
				if connect(t, cfg, sec).HostKey() != saved {
					t.Fatal("missing host key")
				}
			} else {
				e := wantError[*HostKeyUnknownError](t, rejectDial(t, cfg, sec))
				if e.SeenHostKey != saved || s.auths.Load() != before {
					t.Fatal("unexpected trust or authentication")
				}
			}
		})
	}
	path := fixtureFile(t, []byte(knownhosts.Line([]string{"example.invalid:22"}, actual)))
	if !knownKeys(path, "example.invalid:22")[fingerprint(s.hosts[0])] {
		t.Fatal("default port not normalized")
	}
}

func TestKeyAuth(t *testing.T) {
	for _, kind := range []string{ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoRSA} {
		t.Run(kind, func(t *testing.T) {
			raw, signer := makeKey(t, kind)
			s := newServer(t, serverOptions{key: signer.PublicKey(), password: testPassword})
			cfg := s.config()
			cfg.Auth = "key"
			cfg.KeyPath = keyFile(t, raw, "")
			connect(t, cfg, Secret{})
			if kind == ssh.KeyAlgoED25519 {
				sec := Secret{Passphrase: "fixture-phrase"}
				cfg.KeyPath = keyFile(t, raw, sec.Passphrase)
				connect(t, cfg, sec)
			}
			before := s.keys.Load()
			wrong, _ := makeKey(t, kind)
			cfg.KeyPath = keyFile(t, wrong, "")
			e := wantError[*SSHAuthFailedError](t, rejectDial(t, cfg, Secret{Password: testPassword}))
			if e.Detail == "" || s.keys.Load() != before+1 || s.passwords.Load() != 0 {
				t.Fatal("incorrect key retry or fallback")
			}
		})
	}
}

func TestLocalAuthErrorsDoNotDial(t *testing.T) {
	s := newServer(t, serverOptions{password: testPassword})
	cfg := s.config()
	wantError[*NeedSSHPasswordError](t, rejectDial(t, cfg, Secret{}))
	raw, _ := makeKey(t, ssh.KeyAlgoED25519)
	cfg.Auth = "key"
	cfg.KeyPath = keyFile(t, raw, "fixture-phrase")
	wantError[*NeedKeyPassphraseError](t, rejectDial(t, cfg, Secret{}))
	wantError[*BadKeyPassphraseError](t, rejectDial(t, cfg, Secret{Passphrase: "incorrect"}))
	for _, tc := range []struct {
		name, path string
		ppk        bool
	}{
		{"ppk", fixtureFile(t, []byte("PuTTY-User-Key-File-3: ssh-ed25519")), true},
		{"missing", filepath.Join(t.TempDir(), "missing"), false},
		{"directory", t.TempDir(), false},
		{"invalid", fixtureFile(t, []byte("unrecognized")), false},
		{"large", fixtureFile(t, make([]byte, 65537)), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg.KeyPath = tc.path
			e := wantError[*KeyError](t, rejectDial(t, cfg, Secret{}))
			if e.PPK != tc.ppk || e.Detail == "" || (tc.ppk && !strings.Contains(e.Detail, "PuTTYgen")) {
				t.Fatal("bad key detail")
			}
		})
	}
	if s.accepts.Load() != 0 || s.auths.Load() != 0 {
		t.Fatal("local error reached the network")
	}
}

func TestPasswordAuth(t *testing.T) {
	for _, tc := range []struct {
		name                                       string
		password, keyboard, success, second        bool
		echo                                       []bool
		passAttempts, interactiveAttempts, answers int32
	}{
		{"password", true, true, true, false, []bool{false}, 1, 0, 0},
		{"wrong-once", true, true, false, false, []bool{false}, 1, 0, 0},
		{"interactive", false, true, true, false, []bool{false}, 0, 1, 1},
		{"interactive-wrong", false, true, false, false, []bool{false}, 0, 1, 1},
		{"multiple", false, true, false, false, []bool{false, false}, 0, 1, 0},
		{"echo", false, true, false, false, []bool{true}, 0, 1, 0},
		{"second-round", false, true, false, true, []bool{false}, 0, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := serverOptions{questions: make([]string, len(tc.echo)), echo: tc.echo, secondRound: tc.second}
			if tc.password {
				o.password = testPassword
			}
			if tc.keyboard {
				o.keyboard = testPassword
			}
			s := newServer(t, o)
			if tc.success {
				s.connect(t)
			} else {
				sec := Secret{Password: testPassword}
				if tc.name == "wrong-once" || tc.name == "interactive-wrong" {
					sec.Password = "incorrect"
				}
				e := wantError[*SSHAuthFailedError](t, rejectDial(t, s.config(), sec))
				if e.Detail == "" || strings.Contains(e.Detail, sec.Password) {
					t.Fatal("bad auth detail")
				}
			}
			if s.passwords.Load() != tc.passAttempts || s.interactive.Load() != tc.interactiveAttempts || s.answers.Load() != tc.answers {
				t.Fatalf("attempts password=%d interactive=%d answers=%d", s.passwords.Load(), s.interactive.Load(), s.answers.Load())
			}
		})
	}
}
