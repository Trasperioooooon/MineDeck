package app

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

var (
	allowLocalAIURLOverride atomic.Int32 // 0=unset, 1=false, 2=true
	allowLocalAIURLHook     atomic.Pointer[func() bool]
	localAdminPort          atomic.Int32
)

var strictNonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // "This" network
	netip.MustParsePrefix("100.64.0.0/10"),   // CGNAT & cloud metadata (e.g. 100.100.100.200)
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // TEST-NET-1
	netip.MustParsePrefix("198.18.0.0/15"),   // Benchmarking / fake-ip (blocked for strict AI/Webhook)
	netip.MustParsePrefix("198.51.100.0/24"), // TEST-NET-2
	netip.MustParsePrefix("203.0.113.0/24"),  // TEST-NET-3
	netip.MustParsePrefix("240.0.0.0/4"),     // Reserved for future use
	netip.MustParsePrefix("100::/64"),        // Discard-Only IPv6
	netip.MustParsePrefix("2001::/32"),       // Teredo
	netip.MustParsePrefix("2001:db8::/32"),   // Documentation IPv6
	netip.MustParsePrefix("2002::/16"),       // 6to4 IPv6 transition
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64 well-known prefix
	netip.MustParsePrefix("64:ff9b:1::/48"),  // NAT64 local-use prefix
	netip.MustParsePrefix("fec0::/10"),       // Deprecated IPv6 site-local
	netip.MustParsePrefix("::/96"),           // Deprecated IPv4-compatible IPv6
}

// IsPublicStrictAddr reports whether addr is a globally routable public IP address
// suitable for strict Linux outbound AI and Webhook connections. Unlike dl.AddrIsPublic,
// it unconditionally blocks 198.18.0.0/15 as well as NAT64/6to4/Teredo IPv6 transition
// ranges, loopback, unspecified, RFC1918/RFC4193 private, CGNAT, and link-local/metadata IPs.
func IsPublicStrictAddr(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	if !addr.IsValid() || addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsInterfaceLocalMulticast() || addr.IsUnspecified() {
		return false
	}
	for _, p := range strictNonPublicPrefixes {
		if p.Contains(addr) {
			return false
		}
	}
	return addr.IsGlobalUnicast()
}

// IsDisallowedRemoteTargetHost checks obvious local/private hostnames and IP literals
// before issuing strict outbound AI/Webhook requests or following redirects.
func IsDisallowedRemoteTargetHost(host string) bool {
	h := strings.TrimSpace(host)
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	if i := strings.IndexByte(h, '%'); i >= 0 {
		h = h[:i]
	}
	h = strings.TrimSuffix(strings.ToLower(h), ".")
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") ||
		h == "metadata.google.internal" || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") {
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		return !IsPublicStrictAddr(addr)
	}
	return false
}

// ControlPublicStrict is a net.Dialer Control hook rejecting all non-public IP addresses
// after DNS resolution and before TCP connect.
func ControlPublicStrict(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}
	if i := strings.IndexByte(host, '%'); i >= 0 {
		host = host[:i]
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("已拦截地址不明的连接: %s", address)
	}
	if !IsPublicStrictAddr(addr) {
		return fmt.Errorf("已拒绝连接非公网地址 %s", address)
	}
	return nil
}

// NewPublicStrictTransport constructs an HTTP transport that ignores HTTP_PROXY/HTTPS_PROXY
// and enforces ControlPublicStrict on every connection and redirect hop.
func NewPublicStrictTransport(responseHeaderTimeout time.Duration) *http.Transport {
	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   ControlPublicStrict,
	}
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: responseHeaderTimeout,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
	}
}

// CheckPublicRedirect validates redirect targets before dialing for strict outbound clients.
func CheckPublicRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("重定向超过 10 次，已中断")
	}
	if req.URL == nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") || req.URL.Hostname() == "" {
		return fmt.Errorf("重定向到不支持的地址")
	}
	if req.URL.User != nil {
		return fmt.Errorf("重定向地址不能携带账号密码")
	}
	if IsDisallowedRemoteTargetHost(req.URL.Hostname()) {
		return fmt.Errorf("已拦截重定向到非公网或本机主机")
	}
	return nil
}

// AllowLocalAIURL reports whether Linux outbound AI and Webhook HTTP clients may
// connect to loopback/private network addresses (such as local Ollama).
// It defaults to false and may be enabled via SetAllowLocalAIURL, a config hook
// registered by app/web wiring, or MINEDECK_ALLOW_LOCAL_AI_URL.
func AllowLocalAIURL() bool {
	switch allowLocalAIURLOverride.Load() {
	case 1:
		return false
	case 2:
		return true
	}
	if fn := allowLocalAIURLHook.Load(); fn != nil && *fn != nil {
		return (*fn)()
	}
	v := strings.TrimSpace(os.Getenv("MINEDECK_ALLOW_LOCAL_AI_URL"))
	return v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
}

// SetAllowLocalAIURL explicitly overrides AllowLocalAIURL until ResetAllowLocalAIURL is called.
func SetAllowLocalAIURL(allow bool) {
	if allow {
		allowLocalAIURLOverride.Store(2)
	} else {
		allowLocalAIURLOverride.Store(1)
	}
}

// ResetAllowLocalAIURL clears any explicit override set by SetAllowLocalAIURL.
func ResetAllowLocalAIURL() {
	allowLocalAIURLOverride.Store(0)
}

// SetAllowLocalAIURLHook registers a callback used to read Config.AllowLocalAIURL
// when no explicit override has been set.
func SetAllowLocalAIURLHook(fn func() bool) {
	if fn == nil {
		allowLocalAIURLHook.Store(nil)
		return
	}
	allowLocalAIURLHook.Store(&fn)
}

// LocalAdminPort returns MineDeck's dedicated local-only loopback control port (0 if unset).
func LocalAdminPort() int {
	return int(localAdminPort.Load())
}

// SetLocalAdminPort records MineDeck's local-only loopback control port so tunnel
// port guards refuse targeting it from non-local callers.
func SetLocalAdminPort(port int) {
	if port < 0 || port > 65535 {
		port = 0
	}
	localAdminPort.Store(int32(port))
}
