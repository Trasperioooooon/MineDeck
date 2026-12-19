// Package cloudrelay 把一个远端 MineDeck 会话交给本机窗口的跨源框使用。
// 每个中转口固定转到一个源，不把远端凭据发给浏览器。
package cloudrelay

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Target 对应 CloudServer 的 URL 和 CertFingerprint。
type Target struct {
	BaseURL     string // scheme://host[:port]
	Fingerprint string // HTTPS 叶证书 DER 的 SHA-256，小写十六进制。仅首次 Probe 可留空。
}

// UnknownCertError 表示需要用户先核对指纹，再带上确认过的指纹重新探测。
type UnknownCertError struct{ Fingerprint string }

func (*UnknownCertError) Error() string { return "需要先核对云服务器的证书指纹" }

// CertChangedError 表示握手时看到的指纹和已记下的不同。
type CertChangedError struct{ Expected, Actual string }

func (*CertChangedError) Error() string { return "云服务器的证书指纹已变更" }

func parseOrigin(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.Scheme+"://"+u.Host != raw || strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("需要不带路径、查询、片段和用户信息的 HTTP 或 HTTPS 源")
	}
	// 源也将写进 CSP。只接受 IP 字面量和云服务器列表使用的 ASCII 主机名。
	if strings.HasPrefix(u.Host, "[") {
		if !strings.Contains(u.Hostname(), ":") || net.ParseIP(u.Hostname()) == nil {
			return nil, errors.New("无效的 IPv6 地址")
		}
	} else {
		for _, c := range u.Hostname() {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune(".-_", c)) {
				return nil, errors.New("无效的主机名")
			}
		}
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.ParseUint(p, 10, 16); err != nil || n == 0 {
			return nil, errors.New("无效的端口")
		}
	}
	return u, nil
}

func (t Target) validate(probing bool) (*url.URL, error) {
	u, err := parseOrigin(t.BaseURL)
	if err != nil {
		return nil, err
	}
	if u.Scheme == "http" {
		if t.Fingerprint != "" {
			return nil, errors.New("已指定证书指纹，不能使用 HTTP")
		}
	} else if !probing || t.Fingerprint != "" {
		pin, err := hex.DecodeString(t.Fingerprint)
		if err != nil || len(pin) != sha256.Size || strings.ToLower(t.Fingerprint) != t.Fingerprint {
			return nil, errors.New("HTTPS 需要有效的 SHA-256 证书指纹")
		}
	}
	return u, nil
}

func (t Target) transport() *http.Transport {
	// Proxy 留空。只直连选定的目标，不能让环境代理接触密码或会话。
	return &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second, // 请求发完才开始计时，收完响应头即停止
		IdleConnTimeout:       60 * time.Second,
		DisableCompression:    true,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			// 允许自签证书，用每次握手的叶证书指纹代替系统信任链。
			InsecureSkipVerify: true,
			VerifyConnection:   t.verifyConnection,
		},
	}
}

func (t Target) verifyConnection(cs tls.ConnectionState) error {
	if len(cs.PeerCertificates) == 0 {
		return errors.New("云服务器未出示证书")
	}
	sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
	actual := hex.EncodeToString(sum[:])
	if t.Fingerprint == "" {
		return &UnknownCertError{Fingerprint: actual}
	}
	if actual != t.Fingerprint {
		return &CertChangedError{Expected: t.Fingerprint, Actual: actual}
	}
	return nil
}

func (t Target) setOrigin(req *http.Request) {
	req.Host = req.URL.Host
	req.Header.Set("Origin", t.BaseURL)
	req.Header.Set("Referer", t.BaseURL+"/")
}
