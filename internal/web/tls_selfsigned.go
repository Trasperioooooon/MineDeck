package web

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
)

const (
	SelfSignedCertFilename = "tls-selfsigned.crt"
	SelfSignedKeyFilename  = "tls-selfsigned.key"
)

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

// GenerateSelfSignedCert 在 <dataDir>/data/ 下原子生成 ECDSA P-256 自签名证书与 0600 私钥。
// 当 includeLocalLANIPs 为 true（lan 模式）时，自动附加经 IsAllowedLANClient 过滤后的本机私网/Tailscale 网卡 IP 至 SAN。
func GenerateSelfSignedCert(dataDir string, hosts []string, includeLocalLANIPs bool) (certPath, keyPath, fingerprint string, addedSANs []string, err error) {
	dataSub := filepath.Join(dataDir, "data")
	if err := os.MkdirAll(dataSub, 0o750); err != nil {
		return "", "", "", nil, err
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", "", nil, err
	}
	serialMax := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialMax)
	if err != nil {
		return "", "", "", nil, err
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
		return "", "", "", nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return "", "", "", nil, err
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	certPath = filepath.Join(dataSub, SelfSignedCertFilename)
	keyPath = filepath.Join(dataSub, SelfSignedKeyFilename)
	if err := atomicfile.Write(certPath, certPEM, 0o644); err != nil {
		return "", "", "", nil, err
	}
	if err := atomicfile.Write(keyPath, keyPEM, 0o600); err != nil {
		return "", "", "", nil, err
	}

	sum := sha256.Sum256(der)
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	fingerprint = strings.Join(parts, ":")
	return certPath, keyPath, fingerprint, addedSANs, nil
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
func RegenerateSelfSignedTLS(dataDir string, extraHosts []string, forceLAN bool, port int) (RegenerateSelfSignedResult, error) {
	selfSignedMu.Lock()
	defer selfSignedMu.Unlock()

	if port <= 0 {
		port = app.DefaultWebPort
	}
	cfg := app.GetConfig()
	merged := MergeAllowedHosts(cfg.AllowedHosts, extraHosts, port, true)
	includeLAN := forceLAN || cfg.EffectiveListenMode() == app.ListenModeLAN

	certPath, keyPath, fp, sans, err := GenerateSelfSignedCert(dataDir, merged, includeLAN)
	if err != nil {
		return RegenerateSelfSignedResult{}, err
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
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
