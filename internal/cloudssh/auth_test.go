package cloudssh

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestHostKeyBeforeAuth(t *testing.T) {
	s := newServer(t, serverOptions{Password: testPassword})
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
	cfg.KnownHosts = fixtureFile(t, []byte(knownhosts.Line([]string{s.Listener.Addr().String()}, s.Hosts[0].PublicKey())))
	changed := wantError[*HostKeyChangedError](t, rejectDial(t, cfg, sec))
	if changed.SavedHostKey != cfg.HostKey || changed.SeenHostKey != expected {
		t.Fatal("changed host fields")
	}
	if s.Auths.Load() != 0 || s.Passwords.Load() != 0 {
		t.Fatal("authentication before host key confirmation")
	}
	cfg.HostKey = unknown.SeenHostKey
	if connect(t, cfg, sec).HostKey() != expected || s.Passwords.Load() != 1 {
		t.Fatal("pin was not used")
	}
}

func TestHostAlgorithms(t *testing.T) {
	_, rsaKey := makeKey(t, ssh.KeyAlgoRSA)
	_, ec := makeKey(t, ssh.KeyAlgoECDSA256)
	_, ed := makeKey(t, ssh.KeyAlgoED25519)
	s := newServer(t, serverOptions{Password: testPassword, Hosts: []ssh.Signer{rsaKey, ec, ed}})
	cfg := s.config()
	sec := Secret{Password: testPassword}
	cfg.HostKey = ""
	if wantError[*HostKeyUnknownError](t, rejectDial(t, cfg, sec)).SeenHostKey != fingerprint(ed) {
		t.Fatal("ED25519 should be preferred")
	}
	for _, k := range s.Hosts {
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
	s2 := newServer(t, serverOptions{Password: testPassword, Hosts: []ssh.Signer{rsaKey, ec}})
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
		host := newServer(t, serverOptions{Password: testPassword, Hosts: []ssh.Signer{signer}})
		if algo == ssh.KeyAlgoRSASHA256 {
			host.connect(t)
		} else {
			wantError[*SSHUnreachableError](t, rejectDial(t, host.config(), sec))
			if host.Auths.Load() != 0 {
				t.Fatal("used legacy RSA signature")
			}
		}
	}
}

func TestKnownHosts(t *testing.T) {
	s := newServer(t, serverOptions{Password: testPassword})
	sec := Secret{Password: testPassword}
	addr := s.Listener.Addr().String()
	actual := s.Hosts[0].PublicKey()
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
			before := s.Auths.Load()
			if tc.accept {
				if connect(t, cfg, sec).HostKey() != saved {
					t.Fatal("missing host key")
				}
			} else {
				e := wantError[*HostKeyUnknownError](t, rejectDial(t, cfg, sec))
				if e.SeenHostKey != saved || s.Auths.Load() != before {
					t.Fatal("unexpected trust or authentication")
				}
			}
		})
	}
	path := fixtureFile(t, []byte(knownhosts.Line([]string{"example.invalid:22"}, actual)))
	if !knownKeys(path, "example.invalid:22")[fingerprint(s.Hosts[0])] {
		t.Fatal("default port not normalized")
	}
}

func TestKeyAuth(t *testing.T) {
	for _, kind := range []string{ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoRSA} {
		t.Run(kind, func(t *testing.T) {
			raw, signer := makeKey(t, kind)
			s := newServer(t, serverOptions{Key: signer.PublicKey(), Password: testPassword})
			cfg := s.config()
			cfg.Auth = "key"
			cfg.KeyPath = keyFile(t, raw, "")
			connect(t, cfg, Secret{})
			if kind == ssh.KeyAlgoED25519 {
				sec := Secret{Passphrase: "fixture-phrase"}
				cfg.KeyPath = keyFile(t, raw, sec.Passphrase)
				connect(t, cfg, sec)
			}
			before := s.Keys.Load()
			wrong, _ := makeKey(t, kind)
			cfg.KeyPath = keyFile(t, wrong, "")
			e := wantError[*SSHAuthFailedError](t, rejectDial(t, cfg, Secret{Password: testPassword}))
			if e.Detail == "" || s.Keys.Load() != before+1 || s.Passwords.Load() != 0 {
				t.Fatal("incorrect key retry or fallback")
			}
		})
	}
}

func TestLocalAuthErrorsDoNotDial(t *testing.T) {
	s := newServer(t, serverOptions{Password: testPassword})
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
	if s.Accepts.Load() != 0 || s.Auths.Load() != 0 {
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
			o := serverOptions{Questions: make([]string, len(tc.echo)), Echo: tc.echo, SecondRound: tc.second}
			if tc.password {
				o.Password = testPassword
			}
			if tc.keyboard {
				o.Keyboard = testPassword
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
			if s.Passwords.Load() != tc.passAttempts || s.Interactive.Load() != tc.interactiveAttempts || s.Answers.Load() != tc.answers {
				t.Fatalf("attempts password=%d interactive=%d answers=%d", s.Passwords.Load(), s.Interactive.Load(), s.Answers.Load())
			}
		})
	}
}

func TestPEMKeys(t *testing.T) {
	rsaKey, rsaSigner := makeKey(t, ssh.KeyAlgoRSA)
	ecKey, ecSigner := makeKey(t, ssh.KeyAlgoECDSA256)
	der, err := x509.MarshalECPrivateKey(ecKey.(*ecdsa.PrivateKey))
	if err != nil {
		t.Fatal("EC encoding failed")
	}
	p8, err := x509.MarshalPKCS8PrivateKey(ecKey)
	if err != nil {
		t.Fatal("PKCS#8 encoding failed")
	}
	for _, tc := range []struct {
		kind string
		data []byte
		want ssh.Signer
	}{
		{"RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(rsaKey.(*rsa.PrivateKey)), rsaSigner},
		{"EC PRIVATE KEY", der, ecSigner},
		{"PRIVATE KEY", p8, ecSigner},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			raw := pem.EncodeToMemory(&pem.Block{Type: tc.kind, Bytes: tc.data})
			signer, err := loadSigner(fixtureFile(t, raw), "")
			if err != nil || fingerprint(signer) != fingerprint(tc.want) {
				t.Fatal("PEM signer mismatch")
			}
			_, err = loadSigner(fixtureFile(t, append(raw, raw...)), "")
			wantError[*KeyError](t, err)
			if tc.kind == "PRIVATE KEY" {
				return
			}
			const pass = "test-legacy"
			block, err := x509.EncryptPEMBlock(rand.Reader, tc.kind, tc.data, []byte(pass), x509.PEMCipherAES256)
			if err != nil {
				t.Fatal("PEM encryption failed")
			}
			path := fixtureFile(t, pem.EncodeToMemory(block))
			_, err = loadSigner(path, "")
			wantError[*NeedKeyPassphraseError](t, err)
			_, err = loadSigner(path, "wrong")
			wantError[*BadKeyPassphraseError](t, err)
			// 大约每两百多个错口令里有一个，解开以后末尾碰巧像样，x509 认不出来（以前这时报的是「无法解析私钥」）
			lucky := ""
			for i := 0; i < 20000 && lucky == ""; i++ {
				if p := fmt.Sprintf("wrong-%d", i); func() bool { _, err := x509.DecryptPEMBlock(block, []byte(p)); return err == nil }() {
					lucky = p
				}
			}
			if lucky == "" {
				t.Fatal("no undetected wrong passphrase found")
			}
			_, err = loadSigner(path, lucky)
			wantError[*BadKeyPassphraseError](t, err)
			signer, err = loadSigner(path, pass)
			if err != nil || fingerprint(signer) != fingerprint(tc.want) {
				t.Fatal("encrypted PEM signer mismatch")
			}
		})
	}
	// The unsupported PKCS#8 variant is identified by its PEM label before parsing DER.
	raw := pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: p8})
	_, err = loadSigner(fixtureFile(t, raw), "")
	if !strings.Contains(wantError[*KeyError](t, err).Detail, "ssh-keygen -p -f <文件>") {
		t.Fatal("missing conversion advice")
	}
}
