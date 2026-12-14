package app

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

var (
	allowLocalAIURLOverride      atomic.Int32 // 0=unset, 1=false, 2=true
	allowLocalAIURLHook          atomic.Pointer[func() bool]
	allowLocalWebhookURLOverride atomic.Int32 // 0=unset, 1=false, 2=true
	allowLocalWebhookURLHook     atomic.Pointer[func() bool]
	localAdminPort               atomic.Int32
	localTokenProvider           atomic.Pointer[func() string]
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

// IsPublicOrLoopbackStrictAddr reports whether addr is either a globally routable public IP
// or a loopback IP (127.0.0.0/8, ::1, or IPv4-mapped loopback). Cloud metadata, RFC1918/RFC4193
// private networks, CGNAT, 0.0.0.0/8, 198.18.0.0/15, link-local, and transition ranges remain blocked.
func IsPublicOrLoopbackStrictAddr(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	if !addr.IsValid() {
		return false
	}
	if addr.IsLoopback() {
		return true
	}
	return IsPublicStrictAddr(addr)
}

func normalizeTargetHost(host string) string {
	h := strings.TrimSpace(host)
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	if i := strings.IndexByte(h, '%'); i >= 0 {
		h = h[:i]
	}
	return strings.TrimSuffix(strings.ToLower(h), ".")
}

// IsDisallowedRemoteTargetHost checks obvious local/private hostnames and IP literals
// before issuing strict outbound AI/Webhook requests or following redirects.
func IsDisallowedRemoteTargetHost(host string) bool {
	h := normalizeTargetHost(host)
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") ||
		h == "metadata.google.internal" || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") {
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		return !IsPublicStrictAddr(addr)
	}
	return false
}

// IsDisallowedRemoteTargetHostAllowLoopback checks hostnames and IP literals when Linux
// AI loopback access (--allow-local-ai-url=true) is enabled: localhost and loopback IPs
// are permitted, while cloud metadata, private/CGNAT/reserved ranges remain blocked.
func IsDisallowedRemoteTargetHostAllowLoopback(host string) bool {
	h := normalizeTargetHost(host)
	if h == "" {
		return true
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return false
	}
	if h == "metadata.google.internal" || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") {
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		return !IsPublicOrLoopbackStrictAddr(addr)
	}
	return false
}

func controlDialAddr(address string, allow func(netip.Addr) bool) error {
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
	if !allow(addr) {
		return fmt.Errorf("已拒绝连接非公网地址 %s", address)
	}
	return nil
}

// ControlPublicStrict is a net.Dialer Control hook rejecting all non-public IP addresses
// after DNS resolution and before TCP connect.
func ControlPublicStrict(_, address string, _ syscall.RawConn) error {
	return controlDialAddr(address, IsPublicStrictAddr)
}

// ControlPublicOrLoopbackStrict is a net.Dialer Control hook allowing only strict public IPs
// or loopback addresses (127.0.0.0/8, ::1) after DNS resolution and before TCP connect.
func ControlPublicOrLoopbackStrict(_, address string, _ syscall.RawConn) error {
	return controlDialAddr(address, IsPublicOrLoopbackStrictAddr)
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

// NewPublicOrLoopbackStrictTransport constructs an HTTP transport for Linux AI when
// AllowLocalAIURL is enabled: ignores HTTP_PROXY/HTTPS_PROXY and enforces
// ControlPublicOrLoopbackStrict (allowing loopback while blocking metadata and private ranges).
func NewPublicOrLoopbackStrictTransport(responseHeaderTimeout time.Duration) *http.Transport {
	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   ControlPublicOrLoopbackStrict,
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

func checkRedirectWithHostPolicy(req *http.Request, via []*http.Request, disallowed func(string) bool) error {
	if len(via) >= 10 {
		return fmt.Errorf("重定向超过 10 次，已中断")
	}
	if req.URL == nil || (req.URL.Scheme != "http" && req.URL.Scheme != "https") || req.URL.Hostname() == "" {
		return fmt.Errorf("重定向到不支持的地址")
	}
	if req.URL.User != nil {
		return fmt.Errorf("重定向地址不能携带账号密码")
	}
	if disallowed(req.URL.Hostname()) {
		return fmt.Errorf("已拦截重定向到非公网或受限主机")
	}
	return nil
}

// CheckPublicRedirect validates redirect targets before dialing for strict outbound clients.
func CheckPublicRedirect(req *http.Request, via []*http.Request) error {
	return checkRedirectWithHostPolicy(req, via, IsDisallowedRemoteTargetHost)
}

// CheckPublicOrLoopbackRedirect validates redirect targets for Linux AI when loopback is permitted,
// blocking cloud metadata, private networks, and reserved hosts.
func CheckPublicOrLoopbackRedirect(req *http.Request, via []*http.Request) error {
	return checkRedirectWithHostPolicy(req, via, IsDisallowedRemoteTargetHostAllowLoopback)
}

var (
	cloudMetadataPrefixes = []netip.Prefix{
		netip.MustParsePrefix("169.254.0.0/16"),   // IPv4 link-local / AWS, GCP, Azure, Tencent IMDS
		netip.MustParsePrefix("100.100.100.0/24"), // Alibaba Cloud metadata (100.100.100.200)
		netip.MustParsePrefix("fd00:ec2::/32"),    // AWS IPv6 IMDS (fd00:ec2::254)
		netip.MustParsePrefix("fe80::/10"),        // IPv6 link-local
	}
	cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")
)

func isCloudMetadataOrLinkLocalAddr(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	if !addr.IsValid() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() {
		return true
	}
	for _, p := range cloudMetadataPrefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// IsAllowedWebhookLocalOrPrivateAddr reports whether addr is permitted for Linux webhook
// outbound delivery when AllowLocalWebhookURL is enabled: permits loopback, private LAN
// networks (RFC1918/RFC4193/Tailscale CGNAT), and public strict IPs, while strictly blocking
// cloud metadata (169.254.169.254, 100.100.100.200, fd00:ec2::254) and link-local ranges.
func IsAllowedWebhookLocalOrPrivateAddr(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	if !addr.IsValid() || addr.IsUnspecified() || addr.IsMulticast() || addr.IsInterfaceLocalMulticast() {
		return false
	}
	if isCloudMetadataOrLinkLocalAddr(addr) {
		return false
	}
	if addr.IsLoopback() || addr.IsPrivate() {
		return true
	}
	if cgnatPrefix.Contains(addr) {
		return true
	}
	return IsPublicStrictAddr(addr)
}

// IsDisallowedWebhookTargetHostAllowLocal checks obvious blocked hosts/IP literals before dialing
// when AllowLocalWebhookURL is true; permits localhost and RFC1918/loopback IPs while blocking
// known cloud metadata hosts/IPs and link-local addresses.
func IsDisallowedWebhookTargetHostAllowLocal(host string) bool {
	h := normalizeTargetHost(host)
	if h == "" || h == "metadata.google.internal" || h == "metadata.goog" ||
		h == "metadata.tencentyun.com" || h == "instance-data" {
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		return !IsAllowedWebhookLocalOrPrivateAddr(addr)
	}
	return false
}

// ControlWebhookAllowLocal is a net.Dialer Control hook enforcing IsAllowedWebhookLocalOrPrivateAddr
// after DNS resolution and before TCP connect.
func ControlWebhookAllowLocal(_, address string, _ syscall.RawConn) error {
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
	if !IsAllowedWebhookLocalOrPrivateAddr(addr) {
		return fmt.Errorf("已拒绝连接受限地址（云元数据或链路本地）%s", address)
	}
	return nil
}

// NewWebhookAllowLocalTransport constructs an HTTP transport for Linux Webhook when
// AllowLocalWebhookURL is enabled: ignores HTTP_PROXY/HTTPS_PROXY, allows loopback and private LAN
// targets, and dead-blocks cloud metadata and link-local addresses at dial time.
func NewWebhookAllowLocalTransport(responseHeaderTimeout time.Duration) *http.Transport {
	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   ControlWebhookAllowLocal,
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

// CheckWebhookAllowLocalRedirect validates redirect targets for Linux Webhook when AllowLocalWebhookURL is true.
func CheckWebhookAllowLocalRedirect(req *http.Request, via []*http.Request) error {
	return checkRedirectWithHostPolicy(req, via, IsDisallowedWebhookTargetHostAllowLocal)
}

// ParseAndValidateTrustedProxies 解析并校验受信任反代列表（单 IP 或 CIDR，归一化 IPv4-mapped IPv6），
// 拒绝 0.0.0.0/0、::/0（含等效 /0 前缀）以及非法 IP/CIDR 字符串。
func ParseAndValidateTrustedProxies(list []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(list))
	for _, raw := range list {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			a := p.Addr().Unmap()
			bits := p.Bits()
			if p.Addr().Is4In6() {
				if bits <= 96 {
					bits = 0
				} else {
					bits -= 96
				}
			}
			if bits == 0 {
				return nil, fmt.Errorf("受信任反向代理（trustedProxies）不能填写全网段 %q：这等于把所有来源都当成可信反向代理，任何人都能伪造转发头里的来源地址，使「仅本机」和登录限流失守，请只填写反向代理服务器本身的地址或网段", s)
			}
			norm := netip.PrefixFrom(a, bits)
			if !norm.IsValid() {
				return nil, fmt.Errorf("受信任反向代理（trustedProxies）条目 %q 格式无效：请填写 IP 地址或 CIDR 网段", s)
			}
			out = append(out, norm)
			continue
		}
		if a, err := netip.ParseAddr(s); err == nil {
			a = a.Unmap()
			bits := 128
			if a.Is4() {
				bits = 32
			}
			norm := netip.PrefixFrom(a, bits)
			if !norm.IsValid() {
				return nil, fmt.Errorf("受信任反向代理（trustedProxies）条目 %q 格式无效：请填写 IP 地址或 CIDR 网段", s)
			}
			out = append(out, norm)
			continue
		}
		return nil, fmt.Errorf("受信任反向代理（trustedProxies）条目 %q 格式无效：请填写 IP 地址或 CIDR 网段", s)
	}
	return out, nil
}

// AllowLocalAIURL reports whether Linux outbound AI HTTP clients may additionally
// connect to loopback addresses (127.0.0.0/8, ::1, localhost) and enable the local
// Ollama preset. It never relaxes internal/webhook SSRF checks, nor does it permit
// cloud metadata or RFC1918/CGNAT private networks.
// It defaults to false and may be enabled via SetAllowLocalAIURL, a custom hook
// registered with SetAllowLocalAIURLHook, Config.AllowLocalAIURL, or MINEDECK_ALLOW_LOCAL_AI_URL.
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
	if GetConfig().AllowLocalAIURL {
		return true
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

// AllowLocalWebhookURL reports whether Linux outbound webhook HTTP clients may additionally
// connect to loopback and private LAN targets (while still blocking cloud metadata and link-local).
func AllowLocalWebhookURL() bool {
	switch allowLocalWebhookURLOverride.Load() {
	case 1:
		return false
	case 2:
		return true
	}
	if fn := allowLocalWebhookURLHook.Load(); fn != nil && *fn != nil {
		return (*fn)()
	}
	if GetConfig().AllowLocalWebhookURL {
		return true
	}
	v := strings.TrimSpace(os.Getenv("MINEDECK_ALLOW_LOCAL_WEBHOOK_URL"))
	return v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
}

// SetAllowLocalWebhookURL explicitly overrides AllowLocalWebhookURL until ResetAllowLocalWebhookURL is called.
func SetAllowLocalWebhookURL(allow bool) {
	if allow {
		allowLocalWebhookURLOverride.Store(2)
	} else {
		allowLocalWebhookURLOverride.Store(1)
	}
}

// ResetAllowLocalWebhookURL clears any explicit override set by SetAllowLocalWebhookURL.
func ResetAllowLocalWebhookURL() {
	allowLocalWebhookURLOverride.Store(0)
}

// SetAllowLocalWebhookURLHook registers a callback used to read Config.AllowLocalWebhookURL
// when no explicit override has been set.
func SetAllowLocalWebhookURLHook(fn func() bool) {
	if fn == nil {
		allowLocalWebhookURLHook.Store(nil)
		return
	}
	allowLocalWebhookURLHook.Store(&fn)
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

// SetLocalTokenProvider registers a dynamic reader for the current local access token
// so redactors stay updated after runtime token-reset without introducing import cycles.
func SetLocalTokenProvider(fn func() string) {
	if fn == nil {
		localTokenProvider.Store(nil)
		return
	}
	localTokenProvider.Store(&fn)
}

// CurrentLocalTokenFromProvider returns the active local access token from the registered
// provider, or "" when no provider is registered.
func CurrentLocalTokenFromProvider() string {
	if fn := localTokenProvider.Load(); fn != nil && *fn != nil {
		return (*fn)()
	}
	return ""
}

// linuxHeadlessOverride：0=未覆盖（使用 runtime.GOOS == "linux"），1=强制 false，2=强制 true。
var linuxHeadlessOverride atomic.Int32

// IsLinuxHeadless 返回当前是否处于 Linux 无界面版（生产下即 runtime.GOOS == "linux"）。
func IsLinuxHeadless() bool {
	switch linuxHeadlessOverride.Load() {
	case 1:
		return false
	case 2:
		return true
	default:
		return runtime.GOOS == "linux"
	}
}

// SelfSignedCertFilename 与 SelfSignedKeyFilename 是 MineDeck 内置自签证书的固定文件名。
const (
	SelfSignedCertFilename = "tls-selfsigned.crt"
	SelfSignedKeyFilename  = "tls-selfsigned.key"
)

// IsSelfSignedTLS 判断当前配置是否启用了 MineDeck 内置生成的自签 TLS 证书。
func IsSelfSignedTLS(cfg Config) bool {
	if !cfg.HasTLS() {
		return false
	}
	cert := filepath.Clean(strings.TrimSpace(cfg.TLSCertFile))
	key := filepath.Clean(strings.TrimSpace(cfg.TLSKeyFile))
	if strings.TrimSpace(Base) != "" {
		return cert == filepath.Clean(filepath.Join(DataDir(), SelfSignedCertFilename)) &&
			key == filepath.Clean(filepath.Join(DataDir(), SelfSignedKeyFilename))
	}
	return filepath.Base(cert) == SelfSignedCertFilename && filepath.Base(key) == SelfSignedKeyFilename
}

// IsRemoteSwitchLocked 判断 Linux 无界面模式下是否因反向代理或 public 模式而禁止在网页中切换远程开关。
func IsRemoteSwitchLocked(cfg Config) bool {
	return IsLinuxHeadless() && (len(cfg.TrustedProxies) > 0 || cfg.EffectiveListenMode() == ListenModePublic || RuntimeListenMode == ListenModePublic)
}

// SetLinuxHeadlessForTest 在测试中临时覆盖 IsLinuxHeadless()，返回恢复函数。
func SetLinuxHeadlessForTest(force bool) func() {
	old := linuxHeadlessOverride.Load()
	if force {
		linuxHeadlessOverride.Store(2)
	} else {
		linuxHeadlessOverride.Store(1)
	}
	return func() { linuxHeadlessOverride.Store(old) }
}
