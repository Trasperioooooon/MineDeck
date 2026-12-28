// Package mobile 为 Flutter 客户端管理独立的开服机会话。所有操作仍经过
// 目标 MineDeck 的 HTTP 接口和权限目录。手机上不启动 Web 服务或游戏进程。
package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"minedeck/internal/cloudrelay"
	"minedeck/internal/cloudssh"
)

// Bridge 的零值可以直接使用。句柄在进程内单调递增，删除后不复用，
// 旧页面迟到的命令不能落到重连后的另一台服务器。
type Bridge struct {
	mu    sync.Mutex
	next  int64
	hosts map[int64]*host
}

type host struct {
	mu      sync.Mutex
	ctx     context.Context
	cancel  context.CancelFunc
	opening bool
	client  *client
	next    int64
	streams map[int64]*console
}

type client struct {
	api  *cloudrelay.API
	ssh  *cloudssh.Client
	csrf string
}

// lost 报告 SSH 通道是否已断开。手机端根据保存登录的选择重建通道或提示重新登录。
func (c *client) lost() bool {
	if c.ssh == nil {
		return false
	}
	select {
	case <-c.ssh.Done():
		return true
	default:
		return false
	}
}

// broken 把请求途中的错误换成返回给界面的代码。主动取消和超时保持原义。
func (c *client) broken(ctx context.Context, err error) reply {
	if ctx.Err() == nil && c.lost() {
		return fail("expired")
	}
	return failure(err)
}

func (c *client) close() {
	if c == nil {
		return
	}
	if c.api != nil {
		c.api.CloseIdleConnections()
	}
	if c.ssh != nil {
		c.ssh.Close()
	}
}

type request struct {
	ID         int64      `json:"id"`
	Op         string     `json:"op"`
	Server     string     `json:"server"`
	Value      string     `json:"value"`
	Stream     int64      `json:"stream"`
	Connection connection `json:"connection"`
}

type reply struct {
	OK          bool   `json:"ok"`
	Data        any    `json:"data,omitempty"`
	Code        string `json:"code,omitempty"`
	Detail      string `json:"detail,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	RetryAfter  int64  `json:"retryAfter,omitempty"`
}

func ok(data any) reply      { return reply{OK: true, Data: data} }
func fail(code string) reply { return reply{Code: code} }

// Call 只接受下列固定操作，不能指定任意 URL、请求头或 SSH 命令。
// 失败响应不包含用户提交的请求、库的原始错误或凭据。
func (b *Bridge) Call(input string) string {
	var r request
	if len(input) > 512<<10 || json.Unmarshal([]byte(input), &r) != nil {
		return `{"ok":false,"code":"invalid"}`
	}
	defer clear(r.Connection.KeyData)
	body, err := json.Marshal(b.dispatch(r))
	if err != nil {
		return `{"ok":false,"code":"invalid"}`
	}
	return string(body)
}

func (b *Bridge) dispatch(r request) reply {
	b.mu.Lock()
	if r.Op == "new" {
		if b.hosts == nil {
			b.hosts = make(map[int64]*host)
		}
		ctx, cancel := context.WithCancel(context.Background())
		b.next++
		id := b.next
		b.hosts[id] = &host{ctx: ctx, cancel: cancel, streams: make(map[int64]*console)}
		b.mu.Unlock()
		return ok(id)
	}
	h := b.hosts[r.ID]
	if r.Op == "close" {
		delete(b.hosts, r.ID)
	}
	b.mu.Unlock()
	if h == nil {
		return fail("closed")
	}

	h.mu.Lock()
	c := h.client
	switch r.Op {
	case "close":
		h.cancel()
		h.mu.Unlock()
		c.close()
		return ok(nil)
	case "open":
		if h.opening || c != nil || h.ctx.Err() != nil {
			h.mu.Unlock()
			return fail("closed")
		}
		h.opening = true
		h.mu.Unlock()
		opened, result := connect(h.ctx, r.Connection)
		h.mu.Lock()
		h.opening = false
		if h.ctx.Err() != nil {
			h.mu.Unlock()
			opened.close()
			return fail("closed")
		}
		h.client = opened
		h.mu.Unlock()
		return result
	}
	h.mu.Unlock()
	if c == nil || h.ctx.Err() != nil {
		return fail("closed")
	}
	switch r.Op {
	case "watch":
		return h.watch(c, r.Server)
	case "read":
		return h.read(r.Stream)
	case "unwatch":
		return h.unwatch(r.Stream)
	default:
		return c.call(h.ctx, r)
	}
}

func failure(err error) reply {
	var cert *cloudrelay.UnknownCertError
	var changed *cloudrelay.CertChangedError
	var key *cloudssh.HostKeyUnknownError
	var replaced *cloudssh.HostKeyChangedError
	var password *cloudrelay.BadPasswordError
	var limited *cloudrelay.RateLimitedError
	var status *cloudrelay.StatusError
	var sshAuth *cloudssh.SSHAuthFailedError
	var keyError *cloudssh.KeyError
	var locked *cloudssh.NeedKeyPassphraseError
	var wrong *cloudssh.BadKeyPassphraseError
	var token *cloudssh.NeedTokenError
	var rejected *cloudssh.TokenRejectedError
	var denied *cloudssh.ForwardingDisabledError
	switch {
	case errors.Is(err, context.Canceled):
		return fail("closed")
	case errors.Is(err, context.DeadlineExceeded):
		return fail("timeout")
	case errors.As(err, &cert):
		return reply{Code: "trustCert", Fingerprint: cert.Fingerprint}
	case errors.As(err, &changed):
		// 证书续期、重装系统都会换指纹。带回新指纹，由用户重新核对后决定是否信任。
		return reply{Code: "pinChanged", Fingerprint: changed.Actual}
	case errors.As(err, &replaced):
		return reply{Code: "pinChanged", Fingerprint: replaced.SeenHostKey}
	case errors.As(err, &key):
		return reply{Code: "trustHost", Fingerprint: key.SeenHostKey}
	case errors.As(err, &password):
		return retry("badPassword", password.RetryAfter)
	case errors.As(err, &limited):
		return retry("rateLimit", limited.RetryAfter)
	case errors.As(err, &status):
		if status.Status >= 300 && status.Status < 400 {
			return fail("redirect")
		}
		if status.Status == http.StatusForbidden {
			return fail("loginDisabled")
		}
		if temporaryGateway(status.Status) {
			return fail("unreachable")
		}
		return fail("notMineDeck")
	case errors.Is(err, cloudrelay.ErrNoSession):
		return fail("expired")
	case errors.Is(err, cloudrelay.ErrUnsupportedProbe):
		return fail("notMineDeck")
	case errors.As(err, &sshAuth):
		return fail("sshAuth")
	case errors.As(err, &keyError):
		return fail("badKey")
	case errors.As(err, &locked), errors.As(err, &wrong):
		return fail("passphrase")
	case errors.As(err, &denied):
		return fail("noForward")
	case errors.As(err, &token), errors.As(err, &rejected):
		return fail("needURL")
	}
	return fail("unreachable")
}

func retry(code, header string) reply {
	seconds, _ := cloudrelay.ParseRetryAfter(header, time.Now())
	return reply{Code: code, RetryAfter: seconds}
}

func temporaryGateway(status int) bool {
	return status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
}

func statusError(res *http.Response) reply {
	if temporaryGateway(res.StatusCode) {
		return fail("unreachable")
	}
	switch res.StatusCode {
	case http.StatusUnauthorized:
		return fail("expired")
	case http.StatusForbidden:
		return fail("forbidden")
	case http.StatusTooManyRequests:
		return retry("rateLimit", res.Header.Get("Retry-After"))
	}
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return fail("redirect")
	}
	return fail("failed")
}
