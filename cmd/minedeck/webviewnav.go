package main

import (
	"net/url"
	"strconv"
	"strings"
)

type navAction int

const (
	navAllow navAction = iota
	navOpenExternal
	navCancel
)

// classifyMainFrameNavigation 裁决主窗口顶层导航（A89）。
//
// 同源（协议、主机、端口都和 MineDeck 的本机界面一样）只在放行和取消里选：带 userinfo 的取消，别的放行，
// 绝不交给默认浏览器。同源只看 scheme://authority，路径、查询、# 后面写成什么样都不影响：WebView2 交来的地址
// 协议、主机、端口和路径分隔符是规范化过的，查询和 # 后面却原样留着反斜杠、零散的 %，整串 url.Parse 会拒收，不能拿整串解析的结果判同源。
// 连 scheme://authority 都取不出来的取消。不同源的：合法 http/https 交给默认浏览器，别的取消。
func classifyMainFrameNavigation(raw, baseURL string) navAction {
	origin, ok := navOrigin(raw)
	if !ok {
		return navCancel
	}
	if base, err := url.Parse(baseURL); err == nil && sameHTTPOrigin(origin, base) {
		if origin.User != nil {
			return navCancel
		}
		return navAllow
	}
	if _, err := checkExternalURL(raw); err == nil {
		return navOpenExternal
	}
	return navCancel
}

// navOrigin 只切出 raw 开头的「协议://authority」来解析，取不出来时 ok 为 false。
// 协议是第一个「:」前面那段，后面必须紧跟「//」（blob:http://… 这种不算）；authority 到「/」「?」「#」「\」为止，
// 「\」也算是因为浏览器对 http/https 把它当「/」。主机名里带「:」的只认方括号里的 IPv6，别的（端口写了两段之类）算取不出来。
func navOrigin(raw string) (origin *url.URL, ok bool) {
	colon := strings.IndexByte(raw, ':')
	if colon <= 0 || !strings.HasPrefix(raw[colon+1:], "//") {
		return nil, false
	}
	authority := raw[colon+3:]
	if end := strings.IndexAny(authority, `/?#\`); end >= 0 {
		authority = authority[:end]
	}
	u, err := url.Parse(raw[:colon+3] + authority)
	if err != nil || u.Scheme == "" || u.Hostname() == "" {
		return nil, false
	}
	if strings.Contains(u.Hostname(), ":") && !strings.HasPrefix(u.Host, "[") {
		return nil, false
	}
	return u, true
}

// sameHTTPOrigin 判断 u 和 base 是不是同一个 http/https 源：协议、主机名（不分大小写）、端口（没写的按协议默认）都一样。
func sameHTTPOrigin(u, base *url.URL) bool {
	if base.Hostname() == "" || (!strings.EqualFold(base.Scheme, "http") && !strings.EqualFold(base.Scheme, "https")) {
		return false
	}
	return strings.EqualFold(u.Scheme, base.Scheme) &&
		strings.EqualFold(u.Hostname(), base.Hostname()) &&
		effectiveURLPort(u) == effectiveURLPort(base)
}

// effectiveURLPort 返回地址实际用的端口：没写的按协议默认（https 443，别的 80），写了的按数值比（027333 和 27333 是同一个）。
func effectiveURLPort(u *url.URL) string {
	p := u.Port()
	if p == "" {
		if strings.EqualFold(u.Scheme, "https") {
			return "443"
		}
		return "80"
	}
	if n, err := strconv.Atoi(p); err == nil {
		return strconv.Itoa(n)
	}
	return p
}
