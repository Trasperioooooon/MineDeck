package cloudrelay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var (
	ErrUnsupportedProbe = errors.New("远端不支持 MineDeck 登录探测，可能版本过旧")
	ErrBadPassword      = errors.New("访问密码错误")
)

// BadPasswordError 和 RateLimitedError 保留 Retry-After 原值，按调用方的时钟换算。
type BadPasswordError struct{ RetryAfter string }

func (*BadPasswordError) Error() string { return ErrBadPassword.Error() }
func (*BadPasswordError) Unwrap() error { return ErrBadPassword }

type RateLimitedError struct{ RetryAfter string }

// StatusError 供客户端区分管理入口不匹配、登录未开放与网络故障。
type StatusError struct {
	Status    int
	operation string
}

func (e *StatusError) Error() string { return fmt.Sprintf("%s，HTTP %d", e.operation, e.Status) }

func (*RateLimitedError) Error() string { return "云服务器限制了登录频率" }

// ParseRetryAfter 区分缺失或无效的值和有效但已经到期的等待时间。
func ParseRetryAfter(raw string, now time.Time) (int64, bool) {
	raw = strings.TrimSpace(raw)
	if n, err := strconv.ParseUint(raw, 10, 31); err == nil {
		return int64(n), true
	}
	if until, err := http.ParseTime(raw); err == nil {
		return max(0, until.Unix()-now.Unix()), true
	}
	return 0, false
}

// ProbeResult 对应 /api/auth/probe 的 data。Windows 版不带 headless。
type ProbeResult struct {
	NeedLogin bool `json:"needLogin"`
	HTTPS     bool `json:"https"`
	Headless  bool `json:"headless"`
}

const (
	authTimeout    = 20 * time.Second
	probeBodyLimit = 64 << 10
)

// 旧版网关会在路由匹配前拦下探针。带认证挑战的 401 可能来自前置代理。
func legacyProbeError(res *http.Response) bool {
	if len(res.Header.Values("WWW-Authenticate")) != 0 {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, probeBodyLimit+1))
	var reply map[string]any
	if err != nil || len(data) > probeBodyLimit || json.Unmarshal(data, &reply) != nil {
		return false
	}
	_, hasError := reply["error"].(string)
	return reply["ok"] == false && hasError
}

// Probe 检查免登录探针。首次 HTTPS 握手只取指纹，确认前连 HTTP 请求头也不发。
func Probe(ctx context.Context, t Target) (ProbeResult, error) {
	if _, err := t.validate(true); err != nil {
		return ProbeResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, authTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.BaseURL+"/api/auth/probe", nil)
	if err != nil {
		return ProbeResult{}, err
	}
	t.setOrigin(req)
	tr := t.transport()
	defer tr.CloseIdleConnections()
	res, err := tr.RoundTrip(req)
	if err != nil {
		return ProbeResult{}, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return ProbeResult{}, ErrUnsupportedProbe
	case http.StatusOK:
	case http.StatusUnauthorized:
		if legacyProbeError(res) {
			return ProbeResult{}, ErrUnsupportedProbe
		}
		fallthrough
	default:
		return ProbeResult{}, &StatusError{Status: res.StatusCode, operation: "登录探测失败"}
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, probeBodyLimit+1))
	if err != nil {
		return ProbeResult{}, err
	}
	var reply struct {
		OK   bool `json:"ok"`
		Data struct {
			NeedLogin *bool `json:"needLogin"`
			HTTPS     bool  `json:"https"`
			Headless  bool  `json:"headless"`
		} `json:"data"`
	}
	if len(data) > probeBodyLimit || json.Unmarshal(data, &reply) != nil || !reply.OK || reply.Data.NeedLogin == nil {
		return ProbeResult{}, ErrUnsupportedProbe
	}
	return ProbeResult{NeedLogin: *reply.Data.NeedLogin, HTTPS: reply.Data.HTTPS, Headless: reply.Data.Headless}, nil
}

// Login 只发一次登录请求，调用者应先 Probe 并确认目标和指纹。
func Login(ctx context.Context, t Target, password string) (*Session, error) {
	if _, err := t.validate(false); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, authTimeout)
	defer cancel()
	data, err := json.Marshal(map[string]string{"password": password})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.BaseURL+"/api/login", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	t.setOrigin(req)
	req.Header.Set("Content-Type", "application/json")
	tr := t.transport()
	defer tr.CloseIdleConnections()
	res, err := tr.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized:
		return nil, &BadPasswordError{RetryAfter: res.Header.Get("Retry-After")}
	case http.StatusTooManyRequests:
		return nil, &RateLimitedError{RetryAfter: res.Header.Get("Retry-After")}
	case http.StatusOK:
	default:
		return nil, &StatusError{Status: res.StatusCode, operation: "云服务器登录失败"}
	}
	s := &Session{target: t}
	s.updateCookies(req.URL, res.Cookies(), time.Now())
	if !s.hasSession() {
		return nil, errors.New("云服务器没有发回有效的会话 Cookie")
	}
	return s, nil
}
