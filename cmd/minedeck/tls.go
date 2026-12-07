package main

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
	"time"

	"minedeck/internal/atomicfile"
)

const (
	selfSignedCertFile = "tls-selfsigned.crt"
	selfSignedKeyFile  = "tls-selfsigned.key"
)

func generateSelfSignedCert(dataDir string, hosts []string, includeLocalNICs bool) (certPath, keyPath, fingerprint string, addedSANs []string, err error) {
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

	if includeLocalNICs {
		for _, nicIP := range activeNonLoopbackNICIPs() {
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

	certPath = filepath.Join(dataSub, selfSignedCertFile)
	keyPath = filepath.Join(dataSub, selfSignedKeyFile)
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

func activeNonLoopbackNICIPs() []netip.Addr {
	var out []netip.Addr
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return out
	}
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
			if !addr.IsLoopback() && !addr.IsUnspecified() && !addr.IsMulticast() {
				out = append(out, addr)
			}
		}
	}
	return out
}
