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

	"golang.org/x/crypto/ssh"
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

// 模拟通道错过了 SSH 读循环退出时的清理。关闭连接不会再唤醒这次 OpenChannel。
type blockedOpenConn struct {
	ssh.Conn
	started, release chan struct{}
	late             *lateChannel
}

func (c *blockedOpenConn) OpenChannel(string, []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	close(c.started)
	<-c.release
	reqs := make(chan *ssh.Request)
	close(reqs)
	return c.late, reqs, nil
}

func (*blockedOpenConn) Close() error { return nil }

type lateChannel struct {
	ssh.Channel
	once   sync.Once
	closed chan struct{}
}

func (ch *lateChannel) Close() error {
	ch.once.Do(func() { close(ch.closed) })
	return nil
}

func TestInterruptChannelOpen(t *testing.T) {
	u := LocalURL{Scheme: "http", Port: 27333, Token: testToken}
	for _, op := range []string{"read", "dial", "check"} {
		for _, action := range []string{"close", "disconnect", "cancel"} {
			t.Run(op+"/"+action, func(t *testing.T) {
				conn := &blockedOpenConn{
					started: make(chan struct{}), release: make(chan struct{}),
					late: &lateChannel{closed: make(chan struct{})},
				}
				release := sync.OnceFunc(func() { close(conn.release) })
				defer release()
				c := &Client{ssh: &ssh.Client{Conn: conn}, filter: newDetailFilter(Secret{}), done: make(chan struct{})}
				defer c.Close()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				result := make(chan error, 1)
				go func() {
					var err error
					switch op {
					case "read":
						_, err = c.ReadLocalURL(ctx)
					case "dial":
						_, err = c.DialLocal(ctx, u.Port)
					case "check":
						err = c.Check(ctx, u)
					}
					result <- err
				}()
				await(t, conn.started)
				switch action {
				case "close":
					c.Close()
				case "disconnect":
					// 模拟底层已经读到 EOF，但 ssh.Wait 还没返回。
					local, peer := net.Pipe()
					defer local.Close()
					peer.Close()
					transport := &clientTransport{Conn: local, disconnected: c.disconnected}
					if _, err := transport.Read(make([]byte, 1)); err != io.EOF {
						t.Fatal("未读到对端断线")
					}
				case "cancel":
					cancel()
				}
				select {
				case err := <-result:
					if action != "cancel" {
						wantError[*SSHUnreachableError](t, err)
					} else if !errors.Is(err, context.Canceled) {
						t.Fatal("开通道时取消请求应保留取消原因")
					}
				case <-time.After(2 * time.Second):
					t.Fatal("仍在等 SSH 开通道")
				}
				// 调用方已收到错误。即使这时才开好通道，也必须收回。
				release()
				await(t, conn.late.closed)
			})
		}
	}
}
