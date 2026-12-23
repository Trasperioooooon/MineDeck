package cloudssh

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"golang.org/x/crypto/ssh"
)

func localAddress(port int) string {
	return "127.0.0.1:" + strconv.Itoa(port)
}

// DialLocal 只在 SSH 对端拨 IPv4 回环。ctx 只约束通道的建立。
func (c *Client) DialLocal(ctx context.Context, port int) (net.Conn, error) {
	if port < 1 || port > 65535 {
		return nil, &MineDeckUnavailableError{Detail: "无效的 MineDeck 端口"}
	}
	conn, err := c.dialChannel(ctx, localAddress(port))
	if err == nil {
		return conn, nil
	}
	var open *ssh.OpenChannelError
	if errors.As(err, &open) {
		detail := c.filter.clean(open.Error())
		switch open.Reason {
		case ssh.Prohibited:
			return nil, &ForwardingDisabledError{Detail: detail}
		case ssh.ConnectionFailed:
			return nil, &MineDeckUnavailableError{Detail: detail}
		default:
			return nil, &SSHUnreachableError{Detail: detail}
		}
	}
	if ctx.Err() != nil {
		return nil, sshError(ctx, err)
	}
	if errors.Is(err, net.ErrClosed) {
		return nil, &SSHUnreachableError{Detail: "打开转发通道时 SSH 连接断开了"}
	}
	return nil, &SSHUnreachableError{Detail: c.filter.clean(err.Error())}
}

// ssh.Client.DialContext 只等拨号结果或 ctx 到期。这里还要在客户端关闭时立即返回。
func (c *Client) dialChannel(ctx context.Context, addr string) (net.Conn, error) {
	type result struct {
		conn net.Conn
		err  error
	}
	ready := make(chan result)
	go func() {
		if !c.canOpen(ctx) {
			return
		}
		conn, err := c.ssh.Dial("tcp", addr)
		if c.canOpen(ctx) {
			select {
			case ready <- result{conn, err}:
				return
			case <-ctx.Done():
			case <-c.done:
			}
		}
		// 调用方没有接手，迟到的通道由拨号协程关闭。
		if conn != nil {
			conn.Close()
		}
	}()
	select {
	case r := <-ready:
		return r.conn, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, net.ErrClosed
	}
}

const checkBodyLimit = 64 << 10

var tokenValue = regexp.MustCompile(`^` + tokenPattern + `$`)

// Check 用独立的单次请求核对本机身份。没有代理、Cookie jar、重定向或连接复用。
func (c *Client) Check(ctx context.Context, u LocalURL) error {
	if (u.Scheme != "http" && u.Scheme != "https") || u.Port < 1 || u.Port > 65535 || !tokenValue.MatchString(u.Token) {
		return &NeedTokenError{Detail: "无效的 MineDeck 本机地址"}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.Scheme+"://"+localAddress(u.Port)+"/api/auth/me", nil)
	if err != nil {
		return &NeedTokenError{Detail: "无效的 MineDeck 本机地址"}
	}
	req.Header.Set("X-Token", u.Token)
	transport := &http.Transport{
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			// Transport 会让池化拨号脱离请求的取消信号，显式使用本次检查的 ctx。
			return c.DialLocal(ctx, u.Port)
		},
		DisableKeepAlives:      true,
		DisableCompression:     true,
		MaxResponseHeaderBytes: 32 << 10,
		TLSClientConfig: &tls.Config{
			// SSH 已核对服务器身份，通道目标固定为该服务器的回环自签端口。
			InsecureSkipVerify: true,
			MinVersion:         tls.VersionTLS12,
		},
		TLSHandshakeTimeout: 10 * time.Second,
	}
	defer transport.CloseIdleConnections()
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return c.checkError(ctx, err)
	}
	defer resp.Body.Close()
	status := "HTTP " + strconv.Itoa(resp.StatusCode)
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return &TokenRejectedError{}
	case http.StatusOK:
		data, err := io.ReadAll(io.LimitReader(resp.Body, checkBodyLimit+1))
		if err != nil {
			return c.checkError(ctx, err)
		}
		// MineDeck 的接口统一回 {"ok":true,"data":{...}}（internal/web 的 writeJSON），本机身份在 data.local。
		// data 按原始键名取，键名大小写不同、类型不是布尔都不算（12-19 Carbon 复审：原来查顶层 local，连真服务器必败）
		var reply struct {
			OK   bool                       `json:"ok"`
			Data map[string]json.RawMessage `json:"data"`
		}
		if len(data) <= checkBodyLimit && json.Unmarshal(data, &reply) == nil && reply.OK && string(reply.Data["local"]) == "true" {
			return nil
		}
		return &MineDeckUnavailableError{Detail: status + "，未确认 MineDeck 本机身份", WrongResponse: true}
	default:
		return &MineDeckUnavailableError{Detail: status, WrongResponse: true}
	}
}

// 请求和读取响应体都可能被 SSH 断线打断。只公布本机文案，HTTP 解析错误可能含对端回显。
func (c *Client) checkError(ctx context.Context, err error) error {
	var blocked *ForwardingDisabledError
	var unavailable *MineDeckUnavailableError
	var unreachable *SSHUnreachableError
	var record tls.RecordHeaderError
	switch {
	case ctx.Err() != nil:
		return &MineDeckUnavailableError{Detail: ctx.Err().Error(), cause: ctx.Err()}
	case errors.As(err, &blocked):
		return blocked
	case errors.As(err, &unavailable):
		return unavailable
	case errors.As(err, &unreachable):
		return unreachable
	case errors.As(err, &record):
		// HTTPS 请求收到了明文 HTTP 等非 TLS 数据。握手超时或对端直接断开不算。
		return &MineDeckUnavailableError{Detail: "服务器响应与 HTTPS 协议不符", WrongResponse: true}
	case c.transportLost(ctx, err):
		return &SSHUnreachableError{Detail: "核对 MineDeck 本机身份时 SSH 连接断开了"}
	default:
		return &MineDeckUnavailableError{Detail: "无法通过 SSH 通道访问 MineDeck", cause: ctx.Err()}
	}
}
