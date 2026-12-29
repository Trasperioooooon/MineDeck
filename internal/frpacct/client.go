package frpacct

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"minedeck/internal/dl"
	"minedeck/internal/msg"
)

// 两家平台的接口地址（官方文档，见接口笔记）。只用 https。
const (
	openfrpAPI    = "https://api.openfrp.net/frp/api/"
	openfrpAccess = "https://access.openfrp.net/argoAccess/"
	natfrpAPI     = "https://api.natfrp.com/v4"
)

// 官方域名：发请求、交给浏览器打开的地址，主机名要么就是它，要么以「.它」结尾。
var (
	apiDomains = map[string][]string{OpenFrp: {"openfrp.net"}, NatFrp: {"natfrp.com"}}
	// 授权页、签到、购买这些给浏览器的地址：OpenFrp 的账户中心在 naids.com（官方文档里统一登录用的 account.naids.com）
	pageDomains = map[string][]string{OpenFrp: {"openfrp.net", "naids.com"}, NatFrp: {"natfrp.com"}}
)

// officialURL raw 是不是这几个域名之一下面的 https 地址，是就返回用解析结果重新拼出来的那个（主机名转成小写、
// 去掉写明的 443 端口）：调用方往后只用返回值，不再用 raw。一律不认：不是 https、带账号密码段（https://官方域名@别处/）、
// 端口不是 443（写了冒号却没有端口号的也算）、主机名不是纯 ASCII 的域名写法（见 asciiHostname：方括号、IP、%、
// 非 ASCII 字符、空段都不行）、主机名只是「看着像」（openfrp.net.evil.example、evilopenfrp.net）。
func officialURL(raw string, domains []string) (*url.URL, error) {
	bad := func(why string) error { return fmt.Errorf("不是官方网址（%s）", why) }
	if len(raw) > 2048 {
		return nil, bad("太长")
	}
	// 正常的官方地址里不会有这些：查询串、片段里的也拒（授权地址最后交给系统去打开）
	if strings.ContainsFunc(raw, func(r rune) bool { return r <= 0x20 || r == 0x7f || strings.ContainsRune("\"'\\<>", r) }) {
		return nil, bad("带了不该有的字符")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, bad("格式不对")
	}
	switch {
	case u.Scheme != "https":
		return nil, bad("不是 https")
	case u.User != nil:
		return nil, bad("带账号")
	case u.Opaque != "":
		return nil, bad("格式不对")
	}
	// 不用 u.Hostname()、u.Port()：它们认方括号里的 IPv6（连同 %zone），也分不出「写了冒号没写端口」
	host, port, hasPort := strings.Cut(u.Host, ":")
	if hasPort && port != "443" {
		return nil, bad("端口不对")
	}
	if !asciiHostname(host) || net.ParseIP(host) != nil {
		return nil, bad("主机名不对")
	}
	host = asciiLower(host) // 先确认是 ASCII 再转小写：不做 Unicode 的大小写转换（U+0130 转小写会变成 i）
	for _, d := range domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			out := *u
			out.Host = host
			return &out, nil
		}
	}
	return nil, bad("域名不对")
}

// asciiHostname 纯 ASCII 的域名写法：只有字母、数字、连字符和点，总长 1 到 253；按点分开的每一段 1 到 63 个字符，
// 不以连字符开头或结尾，没有空段（所以也不认结尾的点）。
func asciiHostname(h string) bool {
	if len(h) == 0 || len(h) > 253 {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// asciiLower 只转 A–Z。
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// maxResponse 平台的响应最多读多少字节（节点、隧道列表远到不了）。
const maxResponse = 4 << 20

// defaultTransport 没给 Options.HTTP 时用的连接设置（测试里换成拨不出去的）。
var defaultTransport http.RoundTripper = &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	TLSHandshakeTimeout:   15 * time.Second,
	ResponseHeaderTimeout: requestTimeout,
	MaxIdleConnsPerHost:   4,
	ForceAttemptHTTP2:     true,
}

// newClient 发往平台的客户端：不跟任何跳转（3xx 当作平台没有正常响应）。凭据在请求头里，跟着跳转走就可能带到别处。
func newClient(c *http.Client) *http.Client {
	out := &http.Client{Transport: defaultTransport}
	if c != nil {
		cp := *c
		out = &cp
	}
	out.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return out
}

// reply 平台的一次响应。
type reply struct {
	status int
	header http.Header
	body   []byte
}

// send 发一个请求。地址先过官方域名那一道；body 不为 nil 时编成 JSON。连不上、读不完返回 unreachable。
// 凭据只放在 hdr 里，不进地址（Go 的网络错误会把整个地址写进原文）。User-Agent 用仓库共用的 dl.UA
// （OpenFrp 的使用条款要求带上应用程序的 User-Agent；internal/tunnel 访问 OpenFrp 时也用它）。
//
// 「结果不明」只算请求确实发出去了的：用 httptrace 看请求头有没有写出去。域名解析失败、连接没建起来、TLS 握手没完成、
// 代理连不上，都还没写出请求，照普通的「连不上」报；写出去以后没等到回音（等响应头超时、读到一半断了、连接被重置）才算。
func (s *Service) send(ctx context.Context, p, method, raw string, hdr http.Header, body any) (*reply, error) {
	target, err := officialURL(raw, apiDomains[p])
	if err != nil {
		return nil, messageError(500, msg.Sprintf("network.service.blocked", msg.Args{"reason": msg.Cause(err)}, "MineDeck 不往这个地址发请求：%s", err.Error()), nil)
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, messageError(500, msg.New("network.service.encode", nil, "请求编不成 JSON"), err)
		}
		rd = bytes.NewReader(b)
	}
	ctx, cancel := withTimeout(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, target.String(), rd) // 用检查过、重新拼出来的那个
	if err != nil {
		return nil, messageError(500, msg.New("network.service.request", nil, "请求建不起来"), withoutURL(err))
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	req.Header.Set("User-Agent", dl.UA)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	var sent atomic.Bool
	req = req.WithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteHeaders: func() { sent.Store(true) }}))
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, unreachable(p, err, sent.Load())
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, unreachable(p, err, true)
	}
	if len(b) > maxResponse {
		return nil, platformBroken(p, resp.StatusCode)
	}
	return &reply{status: resp.StatusCode, header: resp.Header, body: b}, nil
}

// isCanceled 调用方取消了（界面关掉、程序退出）。
func isCanceled(err error) bool { return errors.Is(err, context.Canceled) }
