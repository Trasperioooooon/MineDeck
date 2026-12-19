package cloudssh

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/ssh"
)

var testToken = strings.Repeat("a1", 32)

func localLine() string { return "http://127.0.0.1:27333/next/#token=" + testToken }

func TestParseLocalURL(t *testing.T) {
	for _, tc := range []struct {
		name, line, scheme string
		port, length       int
	}{
		{"http", localLine(), "http", 27333, 64},
		{"https", " \thttps://127.0.0.1:65535/next/#token=" + testToken[:32] + "\r\n", "https", 65535, 32},
		{"min", "http://127.0.0.1:1/next/#token=" + testToken, "http", 1, 64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseLocalURL(tc.line)
			if err != nil || got.Scheme != tc.scheme || got.Port != tc.port || got.Token != testToken[:tc.length] {
				t.Fatal("unexpected parse result")
			}
		})
	}
	for _, tc := range []struct{ name, from, to string }{
		{"empty", localLine(), ""},
		{"other-scheme", "http", "ftp"},
		{"uppercase-scheme", "http", "HTTP"},
		{"other-host", "127.0.0.1", "127.0.0.2"},
		{"hostname", "127.0.0.1", "localhost"},
		{"ipv6", "127.0.0.1", "[::1]"},
		{"userinfo", "127.0.0.1", "me@127.0.0.1"},
		{"zero", "27333", "0"},
		{"leading-zero", "27333", "02733"},
		{"sign", "27333", "+1"},
		{"overflow", "27333", "65536"},
		{"huge", "27333", "10000000000000000000000000"},
		{"port-missing", ":27333", ""},
		{"query", "/next/", "/next/?x=1"},
		{"other-path", "/next/", "/"},
		{"multiple-lines", "http", "header\nhttp"},
		{"suffix", testToken, testToken + "\nwarning"},
		{"uppercase", testToken, strings.ToUpper(testToken)},
		{"short", testToken, testToken[:31]},
		{"middle", testToken, testToken[:33]},
		{"truncated", testToken, testToken[:63]},
		{"long", testToken, testToken + "0"},
		{"nonhex", testToken, "z" + testToken[1:]},
		{"escape", testToken, "%61" + testToken[1:]},
		{"null", testToken, testToken + "\x00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := strings.Replace(localLine(), tc.from, tc.to, 1)
			got, err := ParseLocalURL(line)
			e := wantError[*NeedTokenError](t, err)
			if got != (LocalURL{}) || !strings.Contains(e.Error(), "minedeck url") || strings.Contains(e.Error()+e.Detail, testToken[:16]) {
				t.Fatal("unsafe invalid-line error")
			}
		})
	}
}

func TestFormatting(t *testing.T) {
	u, err := ParseLocalURL(localLine())
	if err != nil {
		t.Fatal("invalid test input")
	}
	sec := Secret{Password: testPassword, Passphrase: "fixture-phrase"}
	for _, v := range []any{u, &u, sec, &sec} {
		for _, format := range []string{"%s", "%v", "%+v", "%#v", "%q"} {
			text := fmt.Sprintf(format, v)
			if strings.Contains(text, u.Token) || strings.Contains(text, sec.Password) || strings.Contains(text, sec.Passphrase) {
				t.Fatal("formatted secret disclosed")
			}
		}
	}
}

func TestCleanDetail(t *testing.T) {
	if cleanDetail(" \t sudo:\x00 \r\n需要密码\u202e\u0080  ") != "sudo: 需要密码" {
		t.Fatal("control or whitespace handling")
	}
	if text := cleanDetail(strings.Repeat("错", 301)); utf8.RuneCountInString(text) != 300 || !utf8.ValidString(text) {
		t.Fatal("rune limit")
	}
	for _, s := range []string{
		"error: " + localLine(), testToken, testToken[:32], "token=" + testToken[:16],
		"PASSWORD: " + testPassword, "prefix " + testPassword + " end", "fixture-\x00pass",
		"err\nfixture-phrase", strings.Repeat("错", 291) + localLine(),
	} {
		got := cleanDetail(s, testPassword, "fixture-phrase")
		if strings.Contains(got, testPassword) || strings.Contains(got, "fixture-phrase") || strings.Contains(got, testToken[:16]) ||
			strings.Contains(got, "127.0.0.1") || strings.IndexFunc(got, unicode.IsControl) >= 0 || utf8.RuneCountInString(got) > 300 {
			t.Fatal("unsafe detail")
		}
	}
}

func TestCredentialEchoAfterAuth(t *testing.T) {
	sec := Secret{Password: testPassword, Passphrase: "fixture-phrase"}
	s := newServer(t, serverOptions{
		Password:   sec.Password,
		Commands:   map[string]execResult{rootCommand: {Stderr: "echo " + sec.Password + "\r\n", Code: 1}},
		Reject:     ssh.Prohibited,
		RejectText: "echo " + sec.Passphrase,
	})
	c := connect(t, s.config(), sec)
	_, err := c.ReadLocalURL(t.Context())
	command := wantError[*NeedTokenError](t, err)
	_, err = c.DialLocal(t.Context(), 27333)
	tunnel := wantError[*ForwardingDisabledError](t, err)
	for _, detail := range []string{command.Detail, tunnel.Detail} {
		if detail != "[已隐藏]" {
			t.Fatal("credential echo disclosed")
		}
	}
}

func TestOutputBoundClosesSession(t *testing.T) {
	s := newServer(t, serverOptions{Password: testPassword, Commands: map[string]execResult{
		rootCommand: {Stdout: localLine() + strings.Repeat(" ", 4096), Stderr: strings.Repeat("x", 4097), Hang: true},
	}})
	c := s.connect(t)
	finished := make(chan struct{})
	var err error
	go func() {
		_, err = c.ReadLocalURL(t.Context())
		close(finished)
	}()
	await(t, finished)
	wantError[*NeedTokenError](t, err)
	await(t, s.SessionClosed)
}

func TestReadLocalURL(t *testing.T) {
	for _, tc := range []struct {
		name, user string
		result     execResult
		ok         bool
	}{
		{"root", "root", execResult{Stdout: localLine() + "\r\n"}, true},
		{"exact-limit", "root", execResult{Stdout: localLine() + strings.Repeat(" ", 4096-len(localLine()))}, true},
		{"sudo", "admin", execResult{Stdout: localLine()}, true},
		{"literal-user", "root; ignored", execResult{Stdout: localLine()}, true},
		{"sudo-denied", "admin", execResult{Stdout: localLine(), Stderr: "sudo:\n a password is required\x00\n", Code: 1}, false},
		{"extra-line", "root", execResult{Stdout: localLine() + "\ntrailing"}, false},
		{"wrong-host", "root", execResult{Stdout: strings.Replace(localLine(), "127.0.0.1", "localhost", 1)}, false},
		{"bad-length", "root", execResult{Stdout: localLine() + "a"}, false},
		{"stderr-redaction", "admin", execResult{Stderr: localLine() + "\n" + testToken, Code: 1}, false},
		{"stdout-limit", "root", execResult{Stdout: localLine() + strings.Repeat(" ", 4096)}, false},
		{"stderr-limit", "admin", execResult{Stdout: localLine(), Stderr: strings.Repeat("x", 4097)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := sudoCommand
			if tc.user == "root" {
				cmd = rootCommand
			}
			s := newServer(t, serverOptions{Password: testPassword, Commands: map[string]execResult{cmd: tc.result}})
			cfg := s.config()
			cfg.User = tc.user
			c := connect(t, cfg, Secret{Password: testPassword})
			u, err := c.ReadLocalURL(t.Context())
			if s.Execs.Load() != 1 {
				t.Fatal("wrong exec count")
			}
			if tc.ok {
				if err != nil || u.Port != 27333 || u.Token != testToken || u.Scheme != "http" {
					t.Fatal("unexpected command result")
				}
				return
			}
			e := wantError[*NeedTokenError](t, err)
			if e.Detail == "" || strings.Contains(e.Detail, testToken) || strings.Contains(e.Detail, "127.0.0.1") {
				t.Fatal("unsafe detail")
			}
			if tc.name == "sudo-denied" && e.Detail != "sudo: a password is required" {
				t.Fatal("lost sudo diagnostic")
			}
		})
	}
}

func TestCancelSession(t *testing.T) {
	s := newServer(t, serverOptions{Password: testPassword, Commands: map[string]execResult{rootCommand: {Hang: true}}})
	c := s.connect(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := c.ReadLocalURL(ctx); result <- err }()
	await(t, s.Started)
	cancel()
	err := <-result
	wantError[*NeedTokenError](t, err)
	if !errors.Is(err, context.Canceled) {
		t.Fatal("lost cancellation")
	}
	await(t, s.SessionClosed)
	select {
	case <-c.Done():
		t.Fatal("cancelled the shared connection")
	default:
	}
}

func TestSessionDeadline(t *testing.T) {
	s := newServer(t, serverOptions{Password: testPassword, Commands: map[string]execResult{rootCommand: {Hang: true}}})
	c := s.connect(t)
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	_, err := c.ReadLocalURL(ctx)
	wantError[*NeedTokenError](t, err)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("lost session deadline")
	}
	await(t, s.SessionClosed)
}
