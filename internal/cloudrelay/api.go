package cloudrelay

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// apiTransport 是桌面中转口和原生客户端共用的请求层。地址和认证方式在创建时固定。
type apiTransport struct {
	session      *Session
	token        string
	unauthorized sync.Once
	remote       *url.URL
	transport    *http.Transport
}

func (r *apiTransport) roundTrip(req *http.Request, unauthorized func()) (*http.Response, error) {
	var generation uint64
	if r.session != nil {
		r.session.target.setOrigin(req)
		generation = r.session.addCookies(req, unauthorized)
	} else {
		req.Host = r.remote.Host
		req.Header.Set("Origin", r.remote.String())
		req.Header.Set("Referer", r.remote.String())
		req.Header.Set("X-Token", r.token)
	}

	// 不跟随跳转。日志流可能很久才结束，收齐响应头就处理会话变化。
	res, err := r.transportFor(req).RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if r.session != nil {
		r.session.receive(generation, req.URL, res, unauthorized)
	} else if res.StatusCode == http.StatusUnauthorized && unauthorized != nil {
		r.unauthorized.Do(unauthorized)
	}
	return res, nil
}

func (r *apiTransport) transportFor(req *http.Request) *http.Transport {
	tr := r.transport
	// 应用更新最多等 40 秒停服。预下载状态失效时，兼容流程还会在线检查、
	// 下载（最长 10 分钟）并解压。仅此请求延长等待，原生客户端的时限仍由调用方管理。
	const updateWait = 15 * time.Minute
	if req.Method == http.MethodPost && req.URL.Path == "/api/update/apply" && tr.ResponseHeaderTimeout > 0 && tr.ResponseHeaderTimeout < updateWait {
		tr = tr.Clone()
		tr.ResponseHeaderTimeout = updateWait
		tr.DisableKeepAlives = true
	}
	return tr
}

// API 只向建立连接时选择的服务器发请求，不监听本地端口。
type API struct{ *apiTransport }

// OpenAPI 建立固定来源的原生客户端，复用已有的密码会话。
func OpenAPI(t Target, s *Session) (*API, error) {
	return nativeAPI(sessionTransport(t, s))
}

// OpenTunnelAPI 只经调用方已核验的 SSH 通道访问远端本机地址。
func OpenTunnelAPI(scheme string, port int, token string, dialLocal func(context.Context, int) (net.Conn, error)) (*API, error) {
	return nativeAPI(tunnelTransport(scheme, port, token, dialLocal))
}

func nativeAPI(tr *apiTransport, err error) (*API, error) {
	if err != nil {
		return nil, err
	}
	// 重启和备份可能超过浏览器中转口的 30 秒等待时间。手机端为不同
	// 操作单独设置 context 截止时间，日志流另有心跳超时。
	tr.transport.ResponseHeaderTimeout = 0
	return &API{tr}, nil
}

// Request 接收未编码的绝对路径。调用方关闭响应体，取消 ctx 可终止正在读取的事件流。
func (c *API) Request(ctx context.Context, method, path string, data []byte, csrf string) (*http.Response, error) {
	if !strings.HasPrefix(path, "/api/") || (method != http.MethodGet && method != http.MethodPost) {
		return nil, errors.New("无效的 API 请求")
	}
	u := *c.remote
	u.Path = path
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MineDeck Mobile")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		if c.session != nil {
			if csrf == "" {
				return nil, errors.New("缺少会话校验信息")
			}
			req.Header.Set("X-CSRF-Token", csrf)
		}
	}
	return c.roundTrip(req, nil)
}

// CloseIdleConnections 释放空闲连接。调用方另行取消在途请求。
func (c *API) CloseIdleConnections() { c.transport.CloseIdleConnections() }
