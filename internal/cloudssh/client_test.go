package cloudssh

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"
)

func TestCancelHandshake(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cfg := Config{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Auth: "password", User: "root"}
	result := make(chan error, 1)
	go func() {
		c, err := Dial(ctx, cfg, Secret{Password: testPassword})
		if c != nil {
			c.Close()
		}
		result <- err
	}()
	ln.(*net.TCPListener).SetDeadline(time.Now().Add(3 * time.Second))
	raw, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetDeadline(time.Now().Add(3 * time.Second))
	reader := bufio.NewReader(raw)
	if _, err = reader.ReadString('\n'); err != nil {
		t.Fatal("client did not start handshake")
	}
	cancel()
	select {
	case err := <-result:
		wantError[*SSHUnreachableError](t, err)
		if !errors.Is(err, context.Canceled) {
			t.Fatal("lost cancellation")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("handshake did not stop")
	}
	if _, err = reader.ReadByte(); !errors.Is(err, io.EOF) {
		t.Fatal("underlying connection not closed")
	}
}

func TestDisconnectAndClose(t *testing.T) {
	s := newServer(t, serverOptions{Password: testPassword})
	c := s.connect(t)
	s.Disconnect()
	await(t, c.Done())
	if c.Close() != nil || c.Close() != nil {
		t.Fatal("close after disconnect")
	}
	c = s.connect(t)
	if c.Close() != nil || c.Close() != nil {
		t.Fatal("repeated close")
	}
	await(t, c.Done())
}

func TestCancelDuringAuth(t *testing.T) {
	started, release := make(chan struct{}, 1), make(chan struct{})
	s := newServer(t, serverOptions{Password: testPassword, AuthStarted: started, AuthRelease: release})
	defer close(release)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		c, err := Dial(ctx, s.config(), Secret{Password: testPassword})
		if c != nil {
			c.Close()
		}
		result <- err
	}()
	await(t, started)
	cancel()
	select {
	case err := <-result:
		wantError[*SSHUnreachableError](t, err)
		if !errors.Is(err, context.Canceled) {
			t.Fatal("wrong authentication cancellation")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("authentication did not stop")
	}
}

func TestKeepalive(t *testing.T) {
	for _, ignore := range []bool{false, true} {
		s := newServer(t, serverOptions{Password: testPassword, IgnoreKeepalive: ignore})
		c, err := dial(t.Context(), s.config(), Secret{Password: testPassword}, 20*time.Millisecond, 500*time.Millisecond)
		if err != nil {
			t.Fatalf("Dial failed: %T", err)
		}
		t.Cleanup(func() { c.Close() })
		if ignore {
			await(t, c.Done())
			if s.Pings.Load() != 1 {
				t.Fatal("expected one unanswered keepalive")
			}
			continue
		}
		deadline := time.Now().Add(3 * time.Second)
		for s.Pings.Load() < 3 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if s.Pings.Load() < 3 {
			t.Fatal("missing periodic requests")
		}
		select {
		case <-c.Done():
			t.Fatal("negative reply still indicates liveness")
		default:
		}
		c.Close()
	}
}

func TestConcurrentUseAndClose(t *testing.T) {
	u, target := testMineDeck(t, false, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"ok":true,"data":{"local":true}}`)
	})
	s := newServer(t, serverOptions{Password: testPassword, Target: target, Commands: map[string]execResult{rootCommand: {Stdout: localLine()}}})
	c := s.connect(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for _, closing := range []bool{false, true} {
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range 24 {
			wg.Go(func() {
				<-start
				var err error
				switch i % 4 {
				case 0:
					_, err = c.ReadLocalURL(ctx)
				case 1:
					err = c.Check(ctx, u)
				case 2:
					var conn net.Conn
					conn, err = c.DialLocal(ctx, u.Port)
					if conn != nil {
						conn.Close()
					}
				case 3:
					if closing {
						c.Close()
					}
					if c.HostKey() != s.config().HostKey {
						t.Error("host key changed")
					}
				}
				if !closing && err != nil {
					t.Errorf("concurrent operation failed: %T", err)
				}
			})
		}
		close(start)
		wg.Wait()
	}
	await(t, c.Done())
	if ctx.Err() != nil {
		t.Fatal("concurrent operations stalled")
	}
}
