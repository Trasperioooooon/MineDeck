package cloudrelay

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Options 指定嵌入中转口的父页面和会话失效通知。
type Options struct {
	ParentOrigin   string // 本机界面的 scheme://host[:port]
	OnUnauthorized func() // 每次登录的会话最多通知一次，在 HTTP 处理线程调用
	// DisplayHost 本机保存的这台云服务器的主机名（网址连法取访问地址的主机名，SSH 连法取 SSH 主机）。
	// 一次性入口跳进远端界面时带上（/?embed=cloud&addr=…），远端只拿它在联机页显示公网地址，不参与任何鉴权。
	DisplayHost string
}

// Relay 只在 127.0.0.1 的随机端口监听，使用完毕要 Close。
type Relay struct {
	*apiTransport
	opts   Options
	server *http.Server
	port   int
	host   string
	cookie http.Cookie

	ctx       context.Context
	cancel    context.CancelFunc
	done      chan struct{}
	closeOnce sync.Once
	closeErr  error
	mu        sync.Mutex
	entries   map[string]struct{}
}

// Start 不执行登录。会话只能用于登录时指定的那台服务器。
func Start(t Target, s *Session, opts Options) (*Relay, error) {
	client, err := sessionTransport(t, s)
	if err != nil {
		return nil, err
	}
	return listen(client, opts)
}

func sessionTransport(t Target, s *Session) (*apiTransport, error) {
	u, err := t.validate(false)
	if err != nil {
		return nil, err
	}
	if s == nil || s.target != t {
		return nil, errors.New("云服务器会话与目标不匹配")
	}
	if !s.hasSession() {
		return nil, ErrNoSession
	}
	return &apiTransport{remote: u, session: s, transport: t.transport()}, nil
}

// StartTunnel 只通过已核对主机密钥的 SSH 通道访问远端回环。调用者负责关闭 SSH 连接。
func StartTunnel(scheme string, port int, token string, dialLocal func(context.Context, int) (net.Conn, error), opts Options) (*Relay, error) {
	client, err := tunnelTransport(scheme, port, token, dialLocal)
	if err != nil {
		return nil, err
	}
	return listen(client, opts)
}

func tunnelTransport(scheme string, port int, token string, dialLocal func(context.Context, int) (net.Conn, error)) (*apiTransport, error) {
	if (scheme != "http" && scheme != "https") || port < 1 || port > 65535 || token == "" || dialLocal == nil {
		return nil, errors.New("无效的 SSH 通道参数")
	}
	u := &url.URL{Scheme: scheme, Host: fmt.Sprintf("127.0.0.1:%d", port)}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			return dialLocal(ctx, port)
		},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		DisableCompression:    true,
		// 只信任已认证的 SSH 对端，不要求其回环端口有可信证书。
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true},
	}
	return &apiTransport{remote: u, token: token, transport: tr}, nil
}

func listen(remote *apiTransport, opts Options) (*Relay, error) {
	if _, err := parseOrigin(opts.ParentOrigin); err != nil {
		return nil, fmt.Errorf("本机界面来源无效：%w", err)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ctx, cancel := context.WithCancel(context.Background())
	r := &Relay{
		apiTransport: remote, opts: opts,
		port: port, host: ln.Addr().String(),
		cookie: http.Cookie{
			Name: fmt.Sprintf("md_relay_%d", port), Value: rand.Text(),
			Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		},
		ctx: ctx, cancel: cancel, done: make(chan struct{}), entries: make(map[string]struct{}),
	}
	r.server = &http.Server{
		Handler:                      http.HandlerFunc(r.serve),
		BaseContext:                  func(net.Listener) context.Context { return ctx },
		DisableGeneralOptionsHandler: true,
		ReadHeaderTimeout:            10 * time.Second,
		IdleTimeout:                  60 * time.Second,
	}
	go func() {
		defer close(r.done)
		defer cancel()
		r.server.Serve(ln)
	}()
	return r, nil
}

// Port 返回本机监听端口。
func (r *Relay) Port() int { return r.port }

// Done 在本机监听器退出时关闭，复用 SSH 连接时也能单独结束旧中转口的监听。
func (r *Relay) Done() <-chan struct{} { return r.done }

const entryPrefix = "/__entry/"

// NewEntry 为每次打开框生成独立的一次性地址。地址本身是凭据，不要记日志。
func (r *Relay) NewEntry() (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil {
		return "", net.ErrClosed
	}
	path := entryPrefix + rand.Text()
	r.entries[path] = struct{}{}
	return "http://" + r.host + path, nil
}

func (r *Relay) consume(path string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.entries[path]
	delete(r.entries, path)
	return ok && r.ctx.Err() == nil
}

// Close 同时取消上游和下游请求，包括还在等首条消息的事件流。允许重复调用。
func (r *Relay) Close() error {
	r.closeOnce.Do(func() {
		r.cancel()
		r.closeErr = r.server.Close()
		<-r.done // 紧接 Start 调用时，等 Serve 也关闭监听器。
		r.transport.CloseIdleConnections()
		r.mu.Lock()
		clear(r.entries)
		r.mu.Unlock()
	})
	return r.closeErr
}

func (r *Relay) serve(w http.ResponseWriter, req *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "frame-ancestors "+r.opts.ParentOrigin)
	deny := func() { http.Error(w, "forbidden", http.StatusForbidden) }
	// net/http 在解析时已拒绝重复 Host。只接收 origin-form，避免绝对地址覆盖 Host。
	if r.ctx.Err() != nil || req.Host != r.host || !strings.HasPrefix(req.RequestURI, "/") ||
		req.Method == http.MethodTrace || req.Method == http.MethodConnect {
		deny()
		return
	}
	entry := strings.HasPrefix(req.URL.Path, entryPrefix)
	site := req.Header.Values("Sec-Fetch-Site")
	if len(site) != 1 || !(site[0] == "same-origin" || site[0] == "none" || entry && site[0] == "same-site") {
		deny()
		return
	}
	origins := req.Header.Values("Origin")
	write := req.Method != http.MethodGet && req.Method != http.MethodHead
	if len(origins) > 1 || write && (len(origins) != 1 || origins[0] != "http://"+r.host) ||
		len(req.Header.Values("Cookie")) > 1 {
		deny()
		return
	}
	cookies := req.CookiesNamed(r.cookie.Name)
	if len(cookies) > 1 {
		deny()
		return
	}
	if entry {
		if req.Method != http.MethodGet || !r.consume(req.RequestURI) {
			deny()
			return
		}
		http.SetCookie(w, &r.cookie)
		// 先让浏览器提交中转口自己的文档，避免 302 沿用父页的 same-site。
		h.Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, entryPage(r.opts.DisplayHost))
		return
	}
	if len(cookies) != 1 || subtle.ConstantTimeCompare([]byte(cookies[0].Value), []byte(r.cookie.Value)) != 1 {
		deny()
		return
	}
	r.forward(w, req)
}

// entryPage 一次性入口回的那一页：跳到远端界面的嵌入模式，有主机名时带上 addr。
// 主机名先过 displayHost 只留主机名字符，再 QueryEscape，最后按 JSON 字符串写进脚本（< > & 也会转义），拼不出别的脚本或标签。
func entryPage(host string) string {
	target := "/?embed=cloud"
	if host = displayHost(host); host != "" {
		target += "&addr=" + url.QueryEscape(host)
	}
	js, _ := json.Marshal(target)
	return `<!doctype html><script>location.replace(` + string(js) + `)</script>`
}

// displayHost 只收域名、IPv4、IPv6 用得到的字符（IPv6 去掉方括号），最长 253；别的一律当没有。
func displayHost(host string) string {
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "" || len(host) > 253 {
		return ""
	}
	for _, ch := range host {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '.' || ch == '-' || ch == ':') {
			return ""
		}
	}
	return host
}
