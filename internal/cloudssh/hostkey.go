package cloudssh

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"net"
	"os"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func hostAlgorithms(saved string) []string {
	// RSA 公钥的类型仍为 ssh-rsa。只协商 SHA-2 签名。
	rsa := []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	if saved == "" {
		return append([]string{ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521}, rsa...)
	}
	kind, _, _ := strings.Cut(saved, " ")
	switch kind {
	case ssh.KeyAlgoRSA:
		return rsa
	case ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521:
		return []string{kind}
	}
	return nil
}

// 首次核对成功后，重新协商也只能用这一把密钥。
type hostVerifier struct {
	saved string
	known map[string]bool
}

func (v *hostVerifier) check(_ string, _ net.Addr, key ssh.PublicKey) error {
	seen := key.Type() + " " + ssh.FingerprintSHA256(key)
	if v.saved != "" {
		if v.saved != seen {
			return &HostKeyChangedError{SavedHostKey: v.saved, SeenHostKey: seen}
		}
		return nil
	}
	if !v.known[seen] {
		return &HostKeyUnknownError{SeenHostKey: seen}
	}
	v.saved = seen
	v.known = nil
	return nil
}

// knownhosts.New 还接受通配符。这里只接受精确地址（含 OpenSSH 的哈希地址）
// 的普通公钥行，整份读完再决定，后面的 @revoked 也要生效。
func knownKeys(path, addr string) map[string]bool {
	if path == "" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	target := knownhosts.Normalize(addr)
	keys := make(map[string]bool)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := bytes.Trim(scanner.Bytes(), " \t")
		if len(line) == 0 || line[0] == '#' {
			continue
		}
		// ParseKnownHosts 对字段数有限制，忽略公钥后的自由格式注释。
		fields := bytes.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == '\t' })
		n := 3
		if line[0] == '@' {
			if len(fields[0]) == 1 {
				return nil
			}
			n++
		}
		if len(fields) < n {
			return nil
		}
		// 与 OpenSSH 一样，只让 ASCII 空格和制表符分隔字段。
		for _, field := range fields[:n] {
			if bytes.IndexFunc(field, unicode.IsSpace) >= 0 {
				return nil
			}
		}
		marker, hosts, key, _, _, err := ssh.ParseKnownHosts(bytes.Join(fields[:n], []byte(" ")))
		if err != nil {
			return nil
		}
		fp := key.Type() + " " + ssh.FingerprintSHA256(key)
		switch marker {
		case "revoked":
			keys[fp] = false
		case "":
			if _, exists := keys[fp]; !exists && exactHost(hosts, target) {
				keys[fp] = true
			}
		case "cert-authority":
			continue
		default:
			return nil
		}
	}
	if scanner.Err() != nil {
		return nil
	}
	return keys
}

func exactHost(hosts []string, target string) bool {
	if len(hosts) == 1 && strings.HasPrefix(hosts[0], "|1|") {
		// OpenSSH HashKnownHosts 的 |1| 格式固定为 HMAC-SHA1，仅用于查地址。
		salt, digest, ok := strings.Cut(hosts[0][3:], "|")
		key, err := base64.StdEncoding.DecodeString(salt)
		if !ok || err != nil || len(key) != sha1.Size {
			return false
		}
		mac := hmac.New(sha1.New, key)
		mac.Write([]byte(target))
		return base64.StdEncoding.EncodeToString(mac.Sum(nil)) == digest
	}
	for _, h := range hosts {
		if strings.ContainsAny(h, "!*?|") {
			return false
		}
	}
	return slices.Contains(hosts, target)
}
