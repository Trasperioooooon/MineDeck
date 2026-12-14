package web

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
)

type localPortCtxKey struct{}
type reqAuthCtxKey struct{}

// WithLocalPort 标记请求来自 trustedProxies 含回环时单独开放的本机管理端口。
func WithLocalPort(ctx context.Context) context.Context {
	return context.WithValue(ctx, localPortCtxKey{}, true)
}

// IsLocalPort 判断连接是否来自独立的仅本机回环端口。
func IsLocalPort(r *http.Request) bool {
	v, _ := r.Context().Value(localPortCtxKey{}).(bool)
	return v
}

type reqAuthInfo struct {
	ClientIP         netip.Addr
	PeerAddr         netip.Addr
	Proxied          bool
	FromTrustedProxy bool
	OnProxyMain      bool
	DirectLocal      bool
	IsHTTPS          bool
	Mode             string
	TokenAuth        bool
	LocalMedia       bool
	Session          *SessionRecord
	ForwardedHost    string
}

func withReqAuthInfo(ctx context.Context, info reqAuthInfo) context.Context {
	return context.WithValue(ctx, reqAuthCtxKey{}, info)
}

func authInfoOf(r *http.Request) (reqAuthInfo, bool) {
	v, ok := r.Context().Value(reqAuthCtxKey{}).(reqAuthInfo)
	return v, ok
}

var forwardingHeaders = []string{
	"X-Forwarded-For",
	"X-Forwarded-Proto",
	"X-Forwarded-Host",
	"Forwarded",
	"X-Real-IP",
	"Via",
	"CF-Connecting-IP",
}

// HasForwardingHeaders 报告请求是否携带任意反向代理转发头（一经发现则不得授 Local 权限）。
func HasForwardingHeaders(r *http.Request) bool {
	for _, h := range forwardingHeaders {
		if len(r.Header.Values(h)) > 0 {
			return true
		}
	}
	return false
}

// ParseTrustedProxies 解析 trustedProxies（单 IP 或 CIDR，归一化 IPv4-mapped IPv6）；
// 显式拒绝前缀长度为 0 的全网段（0.0.0.0/0、::/0）与无效项。
func ParseTrustedProxies(list []string) []netip.Prefix {
	if prefixes, err := app.ParseAndValidateTrustedProxies(list); err == nil {
		return prefixes
	}
	var out []netip.Prefix
	for _, raw := range list {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if prefixes, err := app.ParseAndValidateTrustedProxies([]string{s}); err == nil {
			out = append(out, prefixes...)
		}
	}
	return out
}

// ValidateTrustedProxies 校验受信任反代配置，拒绝 0.0.0.0/0、::/0 及格式错误项。
func ValidateTrustedProxies(list []string) error {
	_, err := app.ParseAndValidateTrustedProxies(list)
	return err
}

// HasLoopbackProxy 报告 trustedProxies 中是否包含任何回环地址（如 127.0.0.1 或 ::1）。
func HasLoopbackProxy(list []string) bool {
	for _, p := range ParseTrustedProxies(list) {
		if p.Addr().IsLoopback() || p.Contains(netip.MustParseAddr("127.0.0.1")) || p.Contains(netip.IPv6Loopback()) {
			return true
		}
	}
	return false
}

// AllLoopbackProxies 报告 trustedProxies 是否非空且全部为回环地址/回环网段（如 127.0.0.1、::1、127.0.0.0/8）。
func AllLoopbackProxies(list []string) bool {
	prefixes := ParseTrustedProxies(list)
	if len(prefixes) == 0 {
		return false
	}
	for _, p := range prefixes {
		a := p.Addr().Unmap()
		if !a.IsLoopback() {
			return false
		}
		if a.Is4() && p.Bits() < 8 {
			return false
		}
		if a.Is6() && p.Bits() != 128 {
			return false
		}
	}
	return true
}

func matchesPrefixes(addr netip.Addr, list []netip.Prefix) bool {
	if !addr.IsValid() {
		return false
	}
	a := addr.Unmap()
	for _, p := range list {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func parseRemoteIP(remote string) (netip.Addr, bool) {
	host := strings.TrimSpace(remote)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	// 去除 IPv6 link-local zone
	if i := strings.IndexByte(host, '%'); i >= 0 {
		host = host[:i]
	}
	a, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return a.Unmap(), true
}

func resolveForwardedProto(r *http.Request) (string, bool) {
	vals := r.Header.Values("X-Forwarded-Proto")
	if len(vals) == 0 {
		return "", true
	}
	var last string
	for _, headerVal := range vals {
		parts := strings.Split(headerVal, ",")
		for _, raw := range parts {
			seg := strings.ToLower(strings.TrimSpace(raw))
			if seg != "http" && seg != "https" {
				return "", false
			}
			last = seg
		}
	}
	return last, true
}

// ResolveClientIP 按 3.3 节规则解析请求对端、转发头、是否经代理及协议。
func ResolveClientIP(r *http.Request, cfg app.Config, effectiveMode string, onLocalPort, onLocalSock bool) (info reqAuthInfo, status int, err error) {
	info.Mode = effectiveMode
	hasFwd := HasForwardingHeaders(r)
	trusted := ParseTrustedProxies(cfg.TrustedProxies)
	loopbackTrusted := HasLoopbackProxy(cfg.TrustedProxies)

	if onLocalSock {
		info.PeerAddr = netip.MustParseAddr("127.0.0.1")
		info.ClientIP = info.PeerAddr
		info.IsHTTPS = r.TLS != nil
		if hasFwd {
			info.Proxied = true
			return info, 0, nil
		}
		info.DirectLocal = true
		return info, 0, nil
	}

	peer, ok := parseRemoteIP(r.RemoteAddr)
	if !ok {
		return info, http.StatusBadRequest, errors.New("无法解析连接来源地址")
	}
	info.PeerAddr = peer
	peerTrusted := matchesPrefixes(peer, trusted)

	if loopbackTrusted && !onLocalPort {
		info.OnProxyMain = true
	}

	// 若在代理主端口收到了来自受信任代理的连接，或任一来源匹配 trustedProxies（且不在专属 localPort）
	if peerTrusted && !onLocalPort {
		info.Proxied = true
		info.FromTrustedProxy = true
		xffVals := r.Header.Values("X-Forwarded-For")
		if len(xffVals) > 0 {
			var hops []netip.Addr
			for _, headerVal := range xffVals {
				parts := strings.Split(headerVal, ",")
				for _, rawHop := range parts {
					seg := strings.TrimSpace(rawHop)
					if seg == "" {
						return info, http.StatusBadRequest, errors.New("X-Forwarded-For 包含空字段")
					}
					a, err := netip.ParseAddr(strings.Trim(seg, "[]"))
					if err != nil {
						return info, http.StatusBadRequest, errors.New("X-Forwarded-For 格式无效")
					}
					hops = append(hops, a.Unmap())
				}
			}
			var found netip.Addr
			for i := len(hops) - 1; i >= 0; i-- {
				if !matchesPrefixes(hops[i], trusted) {
					found = hops[i]
					break
				}
			}
			if !found.IsValid() {
				// 全部跳数均属可信代理，严禁回退读 X-Real-IP
				return info, http.StatusBadRequest, errors.New("X-Forwarded-For 缺少外部客户端地址")
			}
			info.ClientIP = found
		} else {
			xriVals := r.Header.Values("X-Real-IP")
			if len(xriVals) != 1 {
				return info, http.StatusBadRequest, errors.New("受信任反向代理未传递有效的客户端地址")
			}
			a, err := netip.ParseAddr(strings.Trim(strings.TrimSpace(xriVals[0]), "[]"))
			if err != nil {
				return info, http.StatusBadRequest, errors.New("X-Real-IP 格式无效")
			}
			info.ClientIP = a.Unmap()
		}

		xfp, xfpOK := resolveForwardedProto(r)
		if !xfpOK {
			return info, http.StatusBadRequest, errors.New("X-Forwarded-Proto 格式无效")
		}
		if effectiveMode == app.ListenModePublic && xfp != "https" {
			return info, http.StatusForbidden, errors.New("公网反向代理模式必须经 HTTPS 转发（X-Forwarded-Proto: https）")
		}
		info.IsHTTPS = r.TLS != nil || xfp == "https"
		if xfh := r.Header.Values("X-Forwarded-Host"); len(xfh) > 0 {
			if len(xfh) > 1 || strings.Contains(xfh[0], ",") {
				return info, http.StatusBadRequest, errors.New("X-Forwarded-Host 格式无效")
			}
			info.ForwardedHost = strings.TrimSpace(xfh[0])
		}
		return info, 0, nil
	}

	// 非可信代理直连（或在 localPort 上）
	if app.IsLinuxHeadless() && hasFwd && !onLocalPort {
		return info, http.StatusForbidden, errors.New("检测到反向代理转发请求头，但代理来源未登记；如需通过反向代理访问，请在服务器上执行 minedeck config --trusted-proxies 登记受信任反向代理地址")
	}
	info.ClientIP = peer
	info.IsHTTPS = r.TLS != nil
	if hasFwd || info.OnProxyMain {
		info.Proxied = true
	} else if peer.IsLoopback() {
		info.DirectLocal = true
	}
	return info, 0, nil
}

var (
	prefixNAT64  = netip.MustParsePrefix("64:ff9b::/96")
	prefixNAT64L = netip.MustParsePrefix("64:ff9b:1::/48")
	prefix6to4   = netip.MustParsePrefix("2002::/16")
	prefixTeredo = netip.MustParsePrefix("2001::/32")
	prefixCGNAT  = netip.MustParsePrefix("100.64.0.0/10")
)

// IsAllowedLANClient 判断客户端 IP 在 lan 模式下（无论 HTTP 还是 HTTPS）是否允许接入。
// 拒绝公网 IP 及 NAT64/6to4/Teredo，仅允许回环、RFC1918、CGNAT(100.64.0.0/10)、ULA(fc00::/7) 与链路本地。
func IsAllowedLANClient(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	a := addr.Unmap()
	if prefixNAT64.Contains(a) || prefixNAT64L.Contains(a) || prefix6to4.Contains(a) || prefixTeredo.Contains(a) {
		return false
	}
	if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() {
		return true
	}
	if a.Is4() && prefixCGNAT.Contains(a) {
		return true
	}
	return false
}

var (
	ifAddrsMu        sync.Mutex
	ifAddrsAt        time.Time
	ifAddrsList      []netip.Addr
	interfaceAddrsFn = net.InterfaceAddrs
)

func resetLocalInterfaceIPsCacheForTest() {
	ifAddrsMu.Lock()
	ifAddrsList = nil
	ifAddrsAt = time.Time{}
	ifAddrsMu.Unlock()
	resetLANHostDNSCache()
}

func allLocalInterfaceIPs() []netip.Addr {
	ifAddrsMu.Lock()
	defer ifAddrsMu.Unlock()
	if time.Since(ifAddrsAt) < 15*time.Second && ifAddrsList != nil {
		return ifAddrsList
	}
	var ips []netip.Addr
	if addrs, err := interfaceAddrsFn(); err == nil {
		for _, a := range addrs {
			var rawIP net.IP
			switch v := a.(type) {
			case *net.IPNet:
				rawIP = v.IP
			case *net.IPAddr:
				rawIP = v.IP
			}
			if ip, ok := netip.AddrFromSlice(rawIP); ok {
				u := ip.Unmap().WithZone("")
				if u.IsValid() && !u.IsUnspecified() && !u.IsLoopback() && !u.IsMulticast() {
					ips = append(ips, u)
				}
			}
		}
	}
	ifAddrsList = ips
	ifAddrsAt = time.Now()
	return ips
}

func localInterfaceIPs() []netip.Addr {
	all := allLocalInterfaceIPs()
	var ips []netip.Addr
	for _, u := range all {
		if IsAllowedLANClient(u) {
			ips = append(ips, u)
		}
	}
	return ips
}

func isLoopbackHostOnly(rawHost string) bool {
	h, _, err := splitHostPort(strings.TrimSpace(rawHost))
	if err != nil {
		return false
	}
	h = strings.ToLower(strings.Trim(h, "[]"))
	if h == "localhost" || h == "::1" || h == "127.0.0.1" {
		return true
	}
	if a, err := netip.ParseAddr(h); err == nil {
		return a.Unmap().IsLoopback()
	}
	return false
}

func normalizeHostPort(rawHost string, isHTTPS bool) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(rawHost))
	if s == "" || strings.ContainsAny(s, "/\\ \t\r\n") {
		return "", false
	}
	h, p, err := net.SplitHostPort(s)
	if err != nil {
		// 可能无端口（或裸 IPv6）
		h = strings.Trim(s, "[]")
		p = ""
		if strings.Count(h, ":") == 1 {
			return "", false
		}
	} else {
		h = strings.Trim(h, "[]")
	}
	if h == "" {
		return "", false
	}
	if a, err := netip.ParseAddr(h); err == nil {
		a = a.Unmap()
		if a.Is6() {
			h = "[" + a.String() + "]"
		} else {
			h = a.String()
		}
	}
	if p == "" {
		if isHTTPS {
			p = "443"
		} else {
			p = "80"
		}
	}
	return h + ":" + p, true
}

func hostMatchesAllowedList(rawHost string, isHTTPS bool, allowed []string) bool {
	normReq, ok := normalizeHostPort(rawHost, isHTTPS)
	if !ok {
		return false
	}
	for _, entry := range allowed {
		e := strings.TrimSpace(entry)
		if e == "" {
			continue
		}
		// 若配置项未写端口，既按当前协议默认端口比对，也允许省略端口仅比 host 部分？
		// 按 3.3 节 4 项：若写的是域名（不带端口）代表默认 80/443；若写了 :8443 则必须精确匹配 :8443
		if normAllow, ok := normalizeHostPort(e, isHTTPS); ok && normAllow == normReq {
			return true
		}
	}
	return false
}

const (
	lanHostLookupTimeout = 300 * time.Millisecond
	lanHostDNSCacheTTL   = time.Minute
	lanHostDNSCacheMax   = 512
)

type lanHostDNSEntry struct {
	addrs     []netip.Addr
	failed    bool
	expiresAt time.Time
}

var (
	lanHostDNSMu    sync.Mutex
	lanHostDNSCache = make(map[string]lanHostDNSEntry)
)

func resetLANHostDNSCache() {
	lanHostDNSMu.Lock()
	lanHostDNSCache = make(map[string]lanHostDNSEntry)
	lanHostDNSMu.Unlock()
}

var lookupLANHostIPs = func(ctx context.Context, host string) ([]netip.Addr, error) {
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	out := make([]netip.Addr, 0, len(ips))
	for _, ip := range ips {
		if a, ok := netip.AddrFromSlice(ip.IP); ok {
			out = append(out, a.Unmap().WithZone(""))
		}
	}
	return out, nil
}

func lookupLANHostIPsCached(ctx context.Context, host string) ([]netip.Addr, error) {
	key := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	now := time.Now()
	lanHostDNSMu.Lock()
	if ent, ok := lanHostDNSCache[key]; ok && now.Before(ent.expiresAt) {
		addrsCopy := append([]netip.Addr(nil), ent.addrs...)
		failed := ent.failed
		lanHostDNSMu.Unlock()
		if failed {
			return nil, errors.New("dns lookup failed (cached)")
		}
		return addrsCopy, nil
	}
	lanHostDNSMu.Unlock()

	addrs, err := lookupLANHostIPs(ctx, host)
	lanHostDNSMu.Lock()
	if len(lanHostDNSCache) >= lanHostDNSCacheMax {
		for k, v := range lanHostDNSCache {
			if !now.Before(v.expiresAt) {
				delete(lanHostDNSCache, k)
			}
		}
		if len(lanHostDNSCache) >= lanHostDNSCacheMax {
			var oldestK string
			var oldestT time.Time
			for k, v := range lanHostDNSCache {
				if oldestK == "" || v.expiresAt.Before(oldestT) {
					oldestK = k
					oldestT = v.expiresAt
				}
			}
			if oldestK != "" {
				delete(lanHostDNSCache, oldestK)
			}
		}
	}
	lanHostDNSCache[key] = lanHostDNSEntry{
		addrs:     append([]netip.Addr(nil), addrs...),
		failed:    err != nil,
		expiresAt: time.Now().Add(lanHostDNSCacheTTL),
	}
	lanHostDNSMu.Unlock()
	return addrs, err
}

func isValidHostLabel(label string) bool {
	if len(label) == 0 || len(label) > 63 {
		return false
	}
	if label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for i := 0; i < len(label); i++ {
		c := label[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func isDigitsOnlyHost(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

func isValidSingleLabelHostname(host string) bool {
	if strings.Contains(host, ".") || isDigitsOnlyHost(host) || strings.HasPrefix(host, "0x") {
		return false
	}
	return isValidHostLabel(host)
}

func isValidDottedHostname(host string) bool {
	h := strings.TrimSuffix(host, ".")
	if h == "" || len(h) > 253 || !strings.Contains(h, ".") {
		return false
	}
	for _, part := range strings.Split(h, ".") {
		if !isValidHostLabel(part) {
			return false
		}
	}
	return true
}

func allResolvedOnLocalLAN(addrs []netip.Addr) bool {
	if len(addrs) == 0 {
		return false
	}
	localSet := make(map[netip.Addr]struct{})
	hasAllowedLAN := false
	for _, nic := range allLocalInterfaceIPs() {
		u := nic.Unmap().WithZone("")
		localSet[u] = struct{}{}
		if IsAllowedLANClient(u) {
			hasAllowedLAN = true
		}
	}
	if len(localSet) == 0 {
		return false
	}
	seenAllowedLAN := false
	for _, a := range addrs {
		u := a.Unmap().WithZone("")
		if _, ok := localSet[u]; !ok {
			return false
		}
		if IsAllowedLANClient(u) {
			seenAllowedLAN = true
		}
	}
	if app.IsLinuxHeadless() && (!hasAllowedLAN || !seenAllowedLAN) {
		return false
	}
	return true
}

func isAllowedHostValue(rawHost string, cfg app.Config, mode string, directLocal, isHTTPS bool) bool {
	if strings.TrimSpace(rawHost) == "" {
		return false
	}
	if isLoopbackHostOnly(rawHost) {
		if directLocal || mode == app.ListenModeLAN {
			return true
		}
		if mode == app.ListenModePublic {
			return hostMatchesAllowedList(rawHost, isHTTPS, cfg.AllowedHosts)
		}
		return false
	}
	switch mode {
	case app.ListenModeLocal:
		if len(cfg.AllowedHosts) > 0 && hostMatchesAllowedList(rawHost, isHTTPS, cfg.AllowedHosts) {
			return true
		}
		return false
	case app.ListenModeLAN:
		h, _, err := splitHostPort(strings.TrimSpace(rawHost))
		if err != nil {
			return false
		}
		hLow := strings.ToLower(strings.Trim(h, "[]"))
		if strings.HasSuffix(hLow, ".local") && len(hLow) > len(".local") && !strings.ContainsAny(hLow, "/\\ ") {
			return true
		}
		if a, err := netip.ParseAddr(hLow); err == nil {
			a = a.Unmap()
			if !app.IsLinuxHeadless() {
				return !a.IsUnspecified()
			}
			if IsAllowedLANClient(a) {
				return true
			}
			for _, nic := range localInterfaceIPs() {
				if nic == a && IsAllowedLANClient(nic) {
					return true
				}
			}
			return hostMatchesAllowedList(rawHost, isHTTPS, cfg.AllowedHosts)
		}
		if isValidSingleLabelHostname(hLow) {
			return true
		}
		if isValidDottedHostname(hLow) {
			ctx, cancel := context.WithTimeout(context.Background(), lanHostLookupTimeout)
			addrs, lerr := lookupLANHostIPsCached(ctx, strings.TrimSuffix(hLow, "."))
			cancel()
			if lerr == nil && allResolvedOnLocalLAN(addrs) {
				return true
			}
		}
		return hostMatchesAllowedList(rawHost, isHTTPS, cfg.AllowedHosts)
	case app.ListenModePublic:
		return hostMatchesAllowedList(rawHost, isHTTPS, cfg.AllowedHosts)
	default:
		return false
	}
}

// EffectiveHostForOrigin 返回用于校验 Origin / Referer 的外部权威 Host。
func EffectiveHostForOrigin(r *http.Request, info reqAuthInfo) string {
	if info.Proxied && info.ForwardedHost != "" {
		return info.ForwardedHost
	}
	return r.Host
}

// CheckSameOriginNonIdempotent 对非幂等请求校验 Sec-Fetch-Site 与 Origin/Referer 全等同源。
func CheckSameOriginNonIdempotent(r *http.Request, info reqAuthInfo) error {
	sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	if sfs != "" && sfs != "same-origin" && sfs != "none" {
		return errors.New("拒绝跨站或跨子域写请求")
	}
	wantScheme := "http"
	if info.IsHTTPS {
		wantScheme = "https"
	}
	wantHost, ok := normalizeHostPort(EffectiveHostForOrigin(r, info), info.IsHTTPS)
	if !ok {
		return errors.New("Host 请求头格式无效")
	}

	if orig := strings.TrimSpace(r.Header.Get("Origin")); orig != "" {
		u, err := url.Parse(orig)
		if err != nil || !strings.EqualFold(u.Scheme, wantScheme) || u.Host == "" {
			return errors.New("Origin 与服务协议或域名不匹配")
		}
		gotHost, ok := normalizeHostPort(u.Host, info.IsHTTPS)
		if !ok || gotHost != wantHost {
			return errors.New("Origin 与当前访问端口或主机名不一致")
		}
		return nil
	}
	if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
		u, err := url.Parse(ref)
		if err != nil || !strings.EqualFold(u.Scheme, wantScheme) || u.Host == "" {
			return errors.New("Referer 与服务协议或域名不匹配")
		}
		gotHost, ok := normalizeHostPort(u.Host, info.IsHTTPS)
		if !ok || gotHost != wantHost {
			return errors.New("Referer 与当前访问端口或主机名不一致")
		}
	}
	return nil
}

// CertReloader 支持按文件 mtime 自动无停服热重载的 TLS 1.2+ 证书提供器。
type CertReloader struct {
	certFile string
	keyFile  string

	mu          sync.RWMutex
	cert        *tls.Certificate
	certMtime   time.Time
	keyMtime    time.Time
	lastChecked time.Time
	pollEvery   time.Duration
}

// NewCertReloader 加载初始证书与私钥并返回支持热重载的 CertReloader。
func NewCertReloader(certFile, keyFile string) (*CertReloader, error) {
	cr := &CertReloader{
		certFile:  certFile,
		keyFile:   keyFile,
		pollEvery: time.Minute,
	}
	if err := cr.reloadLocked(true); err != nil {
		return nil, err
	}
	return cr, nil
}

// SetPollInterval 仅供测试缩短 mtime 探测节流间隔。
func (cr *CertReloader) SetPollInterval(d time.Duration) {
	cr.mu.Lock()
	defer cr.mu.Unlock()
	cr.pollEvery = d
}

// ReloadNow 立即重新读取证书与私钥文件（供运行期 tls-regen 热切换使用）。
func (cr *CertReloader) ReloadNow() error {
	cr.mu.Lock()
	defer cr.mu.Unlock()
	return cr.reloadLocked(true)
}

// Paths 返回当前 CertReloader 绑定的证书与私钥路径。
func (cr *CertReloader) Paths() (string, string) {
	cr.mu.RLock()
	defer cr.mu.RUnlock()
	return cr.certFile, cr.keyFile
}

var (
	activeCertMu       sync.RWMutex
	activeCertReloader *CertReloader
)

// SetActiveCertReloader 登记主服务当前使用的热重载证书提供器，便于 /_local/tls-regen 后立即生效。
func SetActiveCertReloader(cr *CertReloader) {
	activeCertMu.Lock()
	activeCertReloader = cr
	activeCertMu.Unlock()
}

func reloadActiveCertIfMatching(certPath, keyPath string) bool {
	activeCertMu.RLock()
	cr := activeCertReloader
	activeCertMu.RUnlock()
	if cr == nil {
		return false
	}
	c, k := cr.Paths()
	if c != certPath || k != keyPath {
		return false
	}
	return cr.ReloadNow() == nil
}

// TLSConfig 返回 TLS 1.2+ 并挂载热重载 GetCertificate 的服务端配置。
func (cr *CertReloader) TLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			return cr.getCertificate()
		},
	}
}

func (cr *CertReloader) getCertificate() (*tls.Certificate, error) {
	cr.mu.RLock()
	cert := cr.cert
	due := time.Since(cr.lastChecked) >= cr.pollEvery
	cr.mu.RUnlock()
	if !due && cert != nil {
		return cert, nil
	}

	cr.mu.Lock()
	defer cr.mu.Unlock()
	if time.Since(cr.lastChecked) >= cr.pollEvery || cr.cert == nil {
		_ = cr.reloadLocked(false) // 热重载失败保留内存旧证书继续服务，避免续签瞬时写半截掉线
	}
	if cr.cert == nil {
		return nil, errors.New("没有可用的 HTTPS 证书")
	}
	return cr.cert, nil
}

func (cr *CertReloader) reloadLocked(initial bool) error {
	now := time.Now()
	cr.lastChecked = now
	cSt, err := os.Stat(cr.certFile)
	if err != nil {
		return fmt.Errorf("读取证书失败: %w", err)
	}
	kSt, err := os.Stat(cr.keyFile)
	if err != nil {
		return fmt.Errorf("读取私钥失败: %w", err)
	}
	if !initial && cr.cert != nil && cSt.ModTime().Equal(cr.certMtime) && kSt.ModTime().Equal(cr.keyMtime) {
		return nil
	}
	pair, err := tls.LoadX509KeyPair(cr.certFile, cr.keyFile)
	if err != nil {
		return fmt.Errorf("解析证书或私钥失败: %w", err)
	}
	cr.cert = &pair
	cr.certMtime = cSt.ModTime()
	cr.keyMtime = kSt.ModTime()
	return nil
}
