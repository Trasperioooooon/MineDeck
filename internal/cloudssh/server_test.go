package cloudssh

import (
	"context"
	"errors"
	"minedeck/internal/cloudssh/sshtest"
	"testing"
	"time"
)

const (
	testPassword = sshtest.TestPassword
	rootCommand  = sshtest.RootCommand
	sudoCommand  = sshtest.SudoCommand
)

type serverOptions = sshtest.Options
type execResult = sshtest.ExecResult
type testServer struct{ *sshtest.Server }

var (
	makeKey     = sshtest.MakeKey
	keyFile     = sshtest.KeyFile
	fingerprint = sshtest.Fingerprint
	fixtureFile = sshtest.FixtureFile
)

func newServer(t *testing.T, o serverOptions) *testServer {
	t.Helper()
	return &testServer{sshtest.New(t, o)}
}
func (s *testServer) config() Config {
	return Config{Host: "127.0.0.1", Port: s.Port(), User: "root", Auth: "password", HostKey: s.HostKey()}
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
