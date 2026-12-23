// Package cloudssh 通过已核对主机密钥的 SSH 连接访问服务器回环上的 MineDeck。
package cloudssh

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

type Config struct {
	Host, User string
	Port       int
	Auth       string // "key" 或 "password"
	KeyPath    string
	HostKey    string // "<类型> SHA256:<无填充的 base64>"
	KnownHosts string // 显式指定路径；空值不读取
}

type Client struct {
	ssh       *ssh.Client
	hostKey   string
	filter    *detailFilter
	root      bool
	done      chan struct{}
	doneOnce  sync.Once
	closeOnce sync.Once
	closeErr  error
}

// 对端断线时，等 ssh.Wait 返回再停止开通道已经晚了。先通知调用方并打断并发写入，
// 再把读错误交给 SSH 库，让它清理已登记的通道。
type clientTransport struct {
	net.Conn
	disconnected func()
}

func (t *clientTransport) Read(p []byte) (int, error) {
	n, err := t.Conn.Read(p)
	if err != nil {
		t.disconnected()
		t.Conn.Close()
	}
	return n, err
}

func Dial(ctx context.Context, cfg Config, sec Secret) (*Client, error) {
	return dial(ctx, cfg, sec, 20*time.Second, 10*time.Second)
}

func dial(ctx context.Context, cfg Config, sec Secret, interval, timeout time.Duration) (*Client, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, sshError(ctx, err)
	}
	auth, err := prepareAuth(cfg, sec)
	if err != nil {
		return nil, err
	}
	// x/crypto 的传输层为重协商保留配置，回调不能一直持有凭据。
	defer func() { *auth = authAttempt{} }()
	if cfg.Host == "" || cfg.Port < 1 || cfg.Port > 65535 {
		return nil, &SSHUnreachableError{Detail: "SSH 地址或端口无效"}
	}
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	verifier := &hostVerifier{saved: cfg.HostKey}
	if cfg.HostKey == "" {
		verifier.known = knownKeys(cfg.KnownHosts, addr)
	}
	config := &ssh.ClientConfig{
		User:              cfg.User,
		HostKeyAlgorithms: hostAlgorithms(cfg.HostKey),
		HostKeyCallback:   verifier.check,
		AuthCallback:      auth.next,
	}
	if len(config.HostKeyAlgorithms) == 0 {
		return nil, &SSHUnreachableError{Detail: "不支持已记录的主机密钥类型"}
	}

	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, sshError(ctx, err, sec.Password, sec.Passphrase)
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	c := &Client{done: make(chan struct{})}
	transport := &clientTransport{Conn: raw, disconnected: c.disconnected}
	conn, chans, reqs, err := ssh.NewClientConn(transport, addr, config)
	if !stop() || ctx.Err() != nil {
		raw.Close()
		return nil, sshError(ctx, ctx.Err())
	}
	if err != nil {
		// NewClientConn 已关闭底层连接。不要传出含远端原文的包装错误。
		var unknown *HostKeyUnknownError
		var changed *HostKeyChangedError
		var failed *SSHAuthFailedError
		switch {
		case errors.As(err, &unknown):
			return nil, unknown
		case errors.As(err, &changed):
			return nil, changed
		case errors.As(err, &failed):
			return nil, failed
		// x/crypto v0.54 没有导出客户端认证耗尽和服务端 disconnect 的错误类型。
		case auth.tried && strings.HasPrefix(err.Error(), "ssh: handshake failed: ssh: unable to authenticate,"):
			return nil, &SSHAuthFailedError{Detail: cleanDetail(err.Error(), sec.Password, sec.Passphrase)}
		case auth.tried && strings.HasPrefix(err.Error(), "ssh: handshake failed: ssh: disconnect, reason 14:"):
			return nil, &SSHAuthFailedError{Detail: "服务器拒绝了 SSH 认证"}
		case auth.tried && strings.HasPrefix(err.Error(), "ssh: handshake failed: ssh: disconnect,"):
			// 库会转义并裁掉 disconnect 中的非 ASCII 字符，不能可靠地对照原凭据。
			return nil, &SSHUnreachableError{Detail: "认证期间服务器断开了 SSH 连接"}
		}
		return nil, sshError(ctx, err, sec.Password, sec.Passphrase)
	}
	c.ssh = ssh.NewClient(conn, chans, reqs)
	c.hostKey = verifier.saved
	c.root = cfg.User == "root"
	c.filter = newDetailFilter(sec)
	go func() {
		c.ssh.Wait()
		c.Close()
	}()
	go c.keepAlive(interval, timeout)
	return c, nil
}

func sshError(ctx context.Context, err error, secrets ...string) error {
	if cause := ctx.Err(); cause != nil {
		return &SSHUnreachableError{Detail: cause.Error(), cause: cause}
	}
	return &SSHUnreachableError{Detail: cleanDetail(err.Error(), secrets...)}
}

func (c *Client) HostKey() string       { return c.hostKey }
func (c *Client) Done() <-chan struct{} { return c.done }

func (c *Client) disconnected() {
	c.doneOnce.Do(func() { close(c.done) })
}

// 放在实际开通道的协程里检查，避免排队期间客户端已关闭还去开新通道。
func (c *Client) canOpen(ctx context.Context) bool {
	select {
	case <-c.done:
		return false
	case <-ctx.Done():
		return false
	default:
		return true
	}
}

func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		// 先停止开通道，再关 TCP。x/crypto/ssh 的读循环只清理一次通道，
		// 与退出并发的 OpenChannel 可能错过清理，一直等不到回复。
		c.disconnected()
		if err := c.ssh.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			c.closeErr = &SSHUnreachableError{Detail: c.filter.clean(err.Error())}
		}
	})
	return c.closeErr
}

func (c *Client) keepAlive(interval, timeout time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
			// 超时直接关 TCP，唤醒正在读写的 SendRequest。OpenSSH 回复
			// SSH_MSG_REQUEST_FAILURE 也证明连接还活着。
			timer := time.AfterFunc(timeout, func() { c.Close() })
			_, _, err := c.ssh.SendRequest("keepalive@openssh.com", true, nil)
			if !timer.Stop() || err != nil {
				c.Close()
				return
			}
		}
	}
}
