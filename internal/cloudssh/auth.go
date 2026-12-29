package cloudssh

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"slices"

	"golang.org/x/crypto/ssh"
)

type Secret struct {
	Password, Passphrase string
	// 手机的文件选择器只交出内容，避免把私钥复制到应用缓存里。
	KeyData []byte
}

func (Secret) String() string   { return "[已隐藏]" }
func (Secret) GoString() string { return "[已隐藏]" }

// authAttempt 只活到握手结束。AuthCallback 让我们在服务器公布支持的方式后
// 只选一次，拒绝后连第二个认证请求都不发（包括 partial success）。
type authAttempt struct {
	signer   ssh.Signer
	password string
	tried    bool
	answered bool
	empty    int // 已回答的不带问题的信息请求次数
}

// OpenSSH 配 PAM 时，键盘交互里会夹着不带问题的信息请求（横幅、密码答对后的收尾），
// 回空答案即可、不含任何秘密；限次数，防止服务器一直发下去。
const maxEmptyChallenges = 5

func prepareAuth(cfg Config, sec Secret) (*authAttempt, error) {
	switch cfg.Auth {
	case "password":
		if sec.Password == "" {
			return nil, &NeedSSHPasswordError{}
		}
		return &authAttempt{password: sec.Password}, nil
	case "key":
		var signer ssh.Signer
		var err error
		if sec.KeyData != nil {
			if cfg.KeyPath != "" || len(sec.KeyData) > maxKeySize {
				return nil, &KeyError{Detail: "请选择一份不超过 64 KB 的私钥"}
			}
			signer, err = parseSigner(sec.KeyData, sec.Passphrase)
		} else {
			signer, err = loadSigner(cfg.KeyPath, sec.Passphrase)
		}
		if err != nil {
			return nil, err
		}
		return &authAttempt{signer: signer}, nil
	default:
		return nil, &SSHAuthFailedError{Detail: "不支持的 SSH 认证方式"}
	}
}

func (a *authAttempt) next(info *ssh.ClientAuthContext) (ssh.AuthMethod, error) {
	if len(info.PartialSuccessMethods) > 0 {
		return nil, &SSHAuthFailedError{Detail: "不支持多步 SSH 认证"}
	}
	if a.tried {
		// Config.Auth 为空，返回 nil 后库会交还本次错误（包括断网和提问被拒）。
		return nil, nil
	}
	a.tried = true
	allowed := info.AllowedMethods
	switch {
	case a.signer != nil:
		if slices.Contains(allowed, "publickey") {
			return ssh.PublicKeys(a.signer), nil
		}
	case slices.Contains(allowed, "password"):
		return ssh.Password(a.password), nil
	case slices.Contains(allowed, "keyboard-interactive"):
		return ssh.KeyboardInteractive(a.challenge), nil
	}
	return nil, &SSHAuthFailedError{Detail: "服务器不接受所选的认证方式"}
}

func (a *authAttempt) challenge(_, _ string, questions []string, echo []bool) ([]string, error) {
	if len(questions) == 0 && len(echo) == 0 {
		if a.empty++; a.empty > maxEmptyChallenges {
			return nil, &SSHAuthFailedError{Detail: "服务器发来过多不带问题的认证请求"}
		}
		return []string{}, nil
	}
	if a.answered || len(questions) != 1 || len(echo) != 1 || echo[0] {
		return nil, &SSHAuthFailedError{Detail: "只支持一次、单个不回显的密码提问"}
	}
	a.answered = true
	return []string{a.password}, nil
}

const maxKeySize = 64 << 10

func loadSigner(path, passphrase string) (ssh.Signer, error) {
	data, err := readKey(path)
	if err != nil {
		return nil, err
	}
	defer clear(data)
	return parseSigner(data, passphrase)
}

func parseSigner(data []byte, passphrase string) (ssh.Signer, error) {
	if bytes.HasPrefix(data, []byte("PuTTY-User-Key-File")) {
		return nil, &KeyError{PPK: true, Detail: "不支持 PuTTY .ppk 私钥，请用 PuTTYgen 转成 OpenSSH 格式"}
	}
	block, rest := pem.Decode(data)
	if block == nil || len(bytes.TrimSpace(rest)) != 0 || bytes.Count(data, []byte("-----BEGIN ")) != 1 {
		return nil, &KeyError{Detail: "请选择只含一把私钥的 OpenSSH 或 PEM 文件"}
	}
	defer clear(block.Bytes)
	if block.Type == "ENCRYPTED PRIVATE KEY" {
		return nil, &KeyError{Detail: "不支持加密的 PKCS#8 私钥，请用 ssh-keygen -p -f <文件> 转成 OpenSSH 格式"}
	}
	signer, err := ssh.ParsePrivateKey(data)
	var missing *ssh.PassphraseMissingError
	if errors.As(err, &missing) {
		if passphrase == "" {
			return nil, &NeedKeyPassphraseError{}
		}
		signer, err = ssh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase))
		// 旧格式（PEM）的加密私钥没有校验码，只能看解开以后末尾几个字节像不像样：口令错了也偶尔碰巧像样，
		// 错误就落到后面的解析上。给了口令、解开以后解析不了的，也按口令不对报
		if errors.Is(err, x509.IncorrectPasswordError) || err != nil && block.Headers["DEK-Info"] != "" {
			return nil, &BadKeyPassphraseError{}
		}
	}
	if err != nil {
		// 解析错误可能引用文件内容。
		return nil, &KeyError{Detail: "无法解析 OpenSSH 或 PEM 私钥"}
	}
	switch signer.PublicKey().Type() {
	case ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521, ssh.KeyAlgoRSA:
		return signer, nil
	}
	return nil, &KeyError{Detail: "只支持 ED25519、ECDSA 或 RSA 私钥"}
}

func readKey(path string) ([]byte, error) {
	// 打开前排除管道和设备，打开后核实实际文件，并限制读取时增长的文件。
	info, err := os.Stat(path)
	if err != nil {
		return nil, keyFileError(err)
	}
	if !info.Mode().IsRegular() {
		return nil, &KeyError{Detail: "请选择普通私钥文件"}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, keyFileError(err)
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return nil, keyFileError(err)
	}
	if !info.Mode().IsRegular() {
		return nil, &KeyError{Detail: "请选择普通私钥文件"}
	}
	if info.Size() > maxKeySize {
		return nil, &KeyError{Detail: "私钥文件超过 64 KB"}
	}
	data, err := io.ReadAll(io.LimitReader(f, maxKeySize+1))
	if err != nil {
		return nil, keyFileError(err)
	}
	if len(data) > maxKeySize {
		return nil, &KeyError{Detail: "私钥文件超过 64 KB"}
	}
	return data, nil
}

func keyFileError(err error) error {
	var e *os.PathError
	if errors.As(err, &e) {
		err = e.Err
	}
	return &KeyError{Detail: cleanDetail(err.Error())}
}
