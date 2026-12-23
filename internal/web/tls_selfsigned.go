package web

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
)

const (
	SelfSignedCertFilename = app.SelfSignedCertFilename
	SelfSignedKeyFilename  = app.SelfSignedKeyFilename
)

// IsSelfSignedTLS 判断当前配置是否使用 MineDeck 内置生成的自签证书。
func IsSelfSignedTLS(cfg app.Config) bool {
	return app.IsSelfSignedTLS(cfg)
}

// ErrTLSRegenRequiresForce 表示未传入 --force 时拒绝覆盖自定义证书或擅自开启内置 HTTPS。
var ErrTLSRegenRequiresForce = errors.New("未传入 --force 拒绝更改当前 TLS 证书状态")

// ErrTLSRegenInvalidArg 表示自签证书重签请求的端口或主机参数不合法。
var ErrTLSRegenInvalidArg = errors.New("自签证书重签参数无效")

// ValidateAllowedHostEntries 校验 allowedHosts 条目格式，拒绝协议头、路径、查询串、锚点、空白与非法 host:port。
func ValidateAllowedHostEntries(hosts []string) error {
	for _, raw := range hosts {
		h := strings.TrimSpace(raw)
		if h == "" {
			return errors.New("allowedHosts 不能包含空项，请只填域名、IP 或「域名:端口」")
		}
		for _, r := range h {
			if unicode.IsSpace(r) {
				return fmt.Errorf("allowedHosts 条目 %q 不能包含空白字符，请只填域名、IP 或「域名:端口」", raw)
			}
		}
		if strings.Contains(h, "://") || strings.ContainsAny(h, "/?#\\@") {
			return fmt.Errorf("allowedHosts 条目 %q 格式无效：请只填域名、IP 或「域名:端口」（不要包含 http://、路径、查询参数或 #）", raw)
		}
		if err := validateSingleAllowedHost(h); err != nil {
			return fmt.Errorf("allowedHosts 条目 %q 格式无效（%v）：请只填域名、IP 或「域名:端口」", raw, err)
		}
	}
	return nil
}

func validateSingleAllowedHost(h string) error {
	bare := strings.TrimPrefix(strings.TrimSuffix(h, "]"), "[")
	if (strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]")) || (!strings.ContainsAny(h, "[]") && strings.Count(h, ":") != 1) {
		if a, err := netip.ParseAddr(bare); err == nil && !a.IsUnspecified() && a.Zone() == "" {
			return nil
		}
	}
	host := h
	if strings.Contains(h, ":") {
		hPart, portStr, err := net.SplitHostPort(h)
		if err != nil || hPart == "" || portStr == "" {
			return errors.New("无效的主机或端口格式")
		}
		p, err := strconv.Atoi(portStr)
		if err != nil || p < 1 || p > 65535 {
			return fmt.Errorf("端口号无效：%q", portStr)
		}
		host = hPart
	}
	if strings.ContainsAny(host, "[]") {
		return errors.New("无效的主机名或 IPv6 格式")
	}
	if a, err := netip.ParseAddr(host); err == nil {
		if a.IsUnspecified() || a.Zone() != "" {
			return errors.New("不能使用未指定地址或带网卡区号的 IP")
		}
		return nil
	}
	low := strings.ToLower(strings.TrimSuffix(host, "."))
	if low == "" || len(low) > 253 {
		return errors.New("域名长度无效")
	}
	for _, lbl := range strings.Split(low, ".") {
		if !isValidHostLabel(lbl) {
			return fmt.Errorf("主机名标签 %q 不合法", lbl)
		}
	}
	return nil
}

// ValidateListenConfig 校验监听配置组合是否满足安全前提（例如 public 模式下必须具备非空 allowedHosts 以及内置 TLS 或受信任反代）。
func ValidateListenConfig(cfg app.Config) error {
	if cfg.EffectiveListenMode() == app.ListenModePublic {
		hasAllowed := false
		for _, h := range cfg.AllowedHosts {
			if strings.TrimSpace(h) != "" {
				hasAllowed = true
				break
			}
		}
		if !hasAllowed {
			return errors.New("public 模式必须通过 --allowed-hosts 配置至少一个允许访问的域名或 IP（可运行 minedeck setup --mode public 一键配置）")
		}
		if !cfg.HasTLS() && len(cfg.TrustedProxies) == 0 {
			return errors.New("public 模式必须具备已配置的 TLS 证书，或配置 --trusted-proxies（可运行 minedeck setup --mode public 一键配置）")
		}
	}
	return nil
}

var selfSignedMu sync.Mutex

// HasExplicitPort 判断 host 字符串是否已显式携带端口。
func HasExplicitPort(h string) bool {
	_, p, err := net.SplitHostPort(strings.TrimSpace(h))
	return err == nil && p != ""
}

// FormatHostWithPort 格式化带端口的主机名或 IP（IPv6 自动加方括号）。
func FormatHostWithPort(host string, port int) string {
	h := strings.TrimSpace(host)
	if h == "" || port <= 0 {
		return h
	}
	if HasExplicitPort(h) {
		return h
	}
	bare := strings.Trim(h, "[]")
	if strings.Contains(bare, ":") {
		return fmt.Sprintf("[%s]:%d", bare, port)
	}
	return fmt.Sprintf("%s:%d", bare, port)
}

// MergeAllowedHosts 合并既有 allowedHosts 与新增 hosts（去重）；
// 当 addPortIfMissing 为 true 且 port 非 0/443 时，为未带端口的新增项自动补齐带端口条目。
func MergeAllowedHosts(existing, additions []string, port int, addPortIfMissing bool) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(raw string) {
		s := strings.TrimSpace(raw)
		if s == "" {
			return
		}
		key := strings.ToLower(s)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, s)
	}
	for _, h := range existing {
		add(h)
	}
	for _, raw := range additions {
		h := strings.TrimSpace(raw)
		if h == "" {
			continue
		}
		add(h)
		if addPortIfMissing && port > 0 && port != 443 && !HasExplicitPort(h) {
			add(FormatHostWithPort(h, port))
		}
	}
	return out
}

// ActiveNonLoopbackLANIPs 收集本机活跃网卡上的非回环局域网/私网/Tailscale IP（严格经 IsAllowedLANClient 过滤，绝不收录公网 IP）。
func ActiveNonLoopbackLANIPs() []netip.Addr {
	addrs, err := interfaceAddrsFn()
	if err != nil {
		return nil
	}
	var out []netip.Addr
	seen := map[netip.Addr]bool{}
	for _, a := range addrs {
		var ip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip == nil {
			continue
		}
		if addr, ok := netip.AddrFromSlice(ip); ok {
			addr = addr.Unmap()
			if addr.IsLoopback() || addr.IsUnspecified() || addr.IsMulticast() {
				continue
			}
			if !IsAllowedLANClient(addr) {
				continue
			}
			if !seen[addr] {
				seen[addr] = true
				out = append(out, addr)
			}
		}
	}
	return out
}

// CertFingerprint 计算证书 DER 字节的 SHA-256 指纹：大写十六进制、两位一组、冒号隔开。
// BuildSelfSignedCert 生成证书时和 `minedeck tls-fingerprint` 读证书文件时都走它，两处写法必须一致。
func CertFingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// BuildSelfSignedCert 在内存中生成 ECDSA P-256 自签名证书与私钥 PEM（不写盘）。
// 当 includeLocalLANIPs 为 true（lan 模式）时，自动附加经 IsAllowedLANClient 过滤后的本机私网/Tailscale 网卡 IP 至 SAN。
func BuildSelfSignedCert(hosts []string, includeLocalLANIPs bool) (certPEM, keyPEM []byte, fingerprint string, addedSANs []string, err error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, "", nil, err
	}
	serialMax := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialMax)
	if err != nil {
		return nil, nil, "", nil, err
	}

	var ips []net.IP
	var dns []string
	seenIP := map[string]bool{}
	seenDNS := map[string]bool{}
	addIP := func(ip net.IP) {
		if ip == nil {
			return
		}
		if v4 := ip.To4(); v4 != nil {
			ip = v4
		}
		s := ip.String()
		if !seenIP[s] {
			seenIP[s] = true
			ips = append(ips, ip)
			addedSANs = append(addedSANs, s)
		}
	}
	addDNS := func(name string) {
		n := strings.ToLower(strings.TrimSpace(name))
		if n == "" || seenDNS[n] {
			return
		}
		seenDNS[n] = true
		dns = append(dns, n)
		addedSANs = append(addedSANs, n)
	}

	addIP(net.ParseIP("127.0.0.1"))
	addIP(net.ParseIP("::1"))
	addDNS("localhost")

	for _, raw := range hosts {
		h := strings.TrimSpace(raw)
		if h == "" {
			continue
		}
		if hostOnly, _, serr := net.SplitHostPort(h); serr == nil {
			h = hostOnly
		}
		h = strings.Trim(h, "[]")
		if a, perr := netip.ParseAddr(h); perr == nil {
			addIP(a.Unmap().AsSlice())
		} else {
			addDNS(h)
		}
	}

	if includeLocalLANIPs {
		for _, nicIP := range ActiveNonLoopbackLANIPs() {
			addIP(nicIP.AsSlice())
		}
	}

	now := time.Now()
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "MineDeck Self-Signed",
			Organization: []string{"MineDeck"},
		},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           ips,
		DNSNames:              dns,
	}

	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, nil, "", nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return nil, nil, "", nil, err
	}

	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	fingerprint = CertFingerprint(der)
	return certPEM, keyPEM, fingerprint, addedSANs, nil
}

// WriteSelfSignedCertPEM 将已生成的自签名证书与私钥以原子方式写入 <dataDir>/data/。
func WriteSelfSignedCertPEM(dataDir string, certPEM, keyPEM []byte) (certPath, keyPath string, err error) {
	dataSub := filepath.Join(dataDir, "data")
	if err := os.MkdirAll(dataSub, 0o750); err != nil {
		return "", "", err
	}
	certPath = filepath.Join(dataSub, SelfSignedCertFilename)
	keyPath = filepath.Join(dataSub, SelfSignedKeyFilename)
	if err := atomicfile.Write(certPath, certPEM, 0o644); err != nil {
		return "", "", err
	}
	if err := atomicfile.Write(keyPath, keyPEM, 0o600); err != nil {
		return "", "", err
	}
	return certPath, keyPath, nil
}

// GenerateSelfSignedCert 在 <dataDir>/data/ 下原子生成 ECDSA P-256 自签名证书与 0600 私钥。
// 当 includeLocalLANIPs 为 true（lan 模式）时，自动附加经 IsAllowedLANClient 过滤后的本机私网/Tailscale 网卡 IP 至 SAN。
func GenerateSelfSignedCert(dataDir string, hosts []string, includeLocalLANIPs bool) (certPath, keyPath, fingerprint string, addedSANs []string, err error) {
	certPEM, keyPEM, fp, sans, err := BuildSelfSignedCert(hosts, includeLocalLANIPs)
	if err != nil {
		return "", "", "", nil, err
	}
	certPath, keyPath, err = WriteSelfSignedCertPEM(dataDir, certPEM, keyPEM)
	if err != nil {
		return "", "", "", nil, err
	}
	return certPath, keyPath, fp, sans, nil
}

// RegenerateSelfSignedResult 描述单写者重新签发自签名证书后的结果。
type RegenerateSelfSignedResult struct {
	CertFile        string   `json:"certFile"`
	KeyFile         string   `json:"keyFile"`
	Fingerprint     string   `json:"fingerprint"`
	AllowedHosts    []string `json:"allowedHosts"`
	SANs            []string `json:"sans"`
	HotReloaded     bool     `json:"hotReloaded"`
	RestartRequired bool     `json:"restartRequired"`
}

// RegenerateSelfSignedTLS 统一实现离线与运行期（/_local/tls-regen）的单写者自签名证书重签逻辑：
// 合并既有 AllowedHosts 与新增 hosts（去重），lan 模式下自动附带私网/Tailscale 网卡 SAN，并原子更新配置与热加载证书。
// 未传入 force=true 时，拒绝覆盖自定义证书或为未开启内置 TLS 的配置擅自启用内置 HTTPS。
func RegenerateSelfSignedTLS(dataDir string, extraHosts []string, forceLAN bool, port int, force bool) (RegenerateSelfSignedResult, error) {
	selfSignedMu.Lock()
	defer selfSignedMu.Unlock()

	if port < 0 || port > 65535 {
		return RegenerateSelfSignedResult{}, fmt.Errorf("%w：端口超出范围（%d），有效范围 1-65535", ErrTLSRegenInvalidArg, port)
	}
	if port == 0 {
		port = app.DefaultWebPort
	}
	if len(extraHosts) > 0 {
		if err := ValidateAllowedHostEntries(extraHosts); err != nil {
			return RegenerateSelfSignedResult{}, fmt.Errorf("%w：%v", ErrTLSRegenInvalidArg, err)
		}
	}
	cfg := app.GetConfig()
	if !force {
		certTrim := strings.TrimSpace(cfg.TLSCertFile)
		if certTrim != "" && !IsSelfSignedTLS(cfg) {
			return RegenerateSelfSignedResult{}, fmt.Errorf("%w：当前使用的是自定义证书（%s），请确认后传入 --force 覆盖为自签证书", ErrTLSRegenRequiresForce, certTrim)
		}
		if certTrim == "" {
			return RegenerateSelfSignedResult{}, fmt.Errorf("%w：当前未启用内置 TLS 证书（例如明文局域网或反向代理终止 TLS），请使用 minedeck setup 或传入 --force 开启内置 HTTPS", ErrTLSRegenRequiresForce)
		}
	}
	merged := MergeAllowedHosts(cfg.AllowedHosts, extraHosts, port, true)
	includeLAN := forceLAN || cfg.EffectiveListenMode() == app.ListenModeLAN

	certPath, keyPath, fp, sans, err := GenerateSelfSignedCert(dataDir, merged, includeLAN)
	if err != nil {
		return RegenerateSelfSignedResult{}, err
	}
	if _, err := app.UpdateConfigStrict(func(c *app.Config) error {
		c.TLSCertFile = certPath
		c.TLSKeyFile = keyPath
		c.AllowedHosts = append([]string(nil), merged...)
		return nil
	}); err != nil {
		return RegenerateSelfSignedResult{}, err
	}
	hotReloaded := reloadActiveCertIfMatching(certPath, keyPath)
	return RegenerateSelfSignedResult{
		CertFile:        certPath,
		KeyFile:         keyPath,
		Fingerprint:     fp,
		AllowedHosts:    merged,
		SANs:            sans,
		HotReloaded:     hotReloaded,
		RestartRequired: !hotReloaded,
	}, nil
}
