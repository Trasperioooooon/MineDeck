package cloudrelay

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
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
	OnUnauthorized func() // 同一 Session 最多调用一次，在 HTTP 处理线程调用
}

// Relay 只在 127.0.0.1 的随机端口监听，使用完毕要 Close。
type Relay struct {
	session   *Session
	remote    *url.URL
	opts      Options
	transport *http.Transport
	server    *http.Server
	port      int
	host      string
	cookie    http.Cookie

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
	u, err := t.validate(false)
	if err != nil {
		return nil, err
	}
	if s == nil || s.target != t {
		return nil, errors.New("云服务器会话与目标不匹配")
	}
	if !s.hasSession(u) {
		return nil, ErrNoSession
	}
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
		session: s, remote: u, opts: opts, transport: t.transport(),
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
		io.WriteString(w, `<!doctype html><script>location.replace("/?embed=cloud")</script>`)
		return
	}
	if len(cookies) != 1 || subtle.ConstantTimeCompare([]byte(cookies[0].Value), []byte(r.cookie.Value)) != 1 {
		deny()
		return
	}
	r.forward(w, req)
}
