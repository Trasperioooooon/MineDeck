package cloudssh

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Error 返回本机文案。Detail 单独供调用方按契约展示，不把原始错误挂进错误链。
type HostKeyUnknownError struct{ SeenHostKey string }
type HostKeyChangedError struct{ SavedHostKey, SeenHostKey string }
type NeedSSHPasswordError struct{}
type NeedKeyPassphraseError struct{}
type BadKeyPassphraseError struct{}
type SSHAuthFailedError struct{ Detail string }
type KeyError struct {
	Detail string
	PPK    bool
}
type NeedTokenError struct {
	Detail string
	cause  error
}
type ForwardingDisabledError struct{ Detail string }
type SSHUnreachableError struct {
	Detail string
	cause  error
}
type MineDeckUnavailableError struct {
	Detail        string
	WrongResponse bool // 有明确的协议、HTTP 状态或本机身份不匹配，排除连接失败、超时和取消。
	cause         error
}
type TokenRejectedError struct{}

func (*HostKeyUnknownError) Error() string    { return "请核对 SSH 主机密钥" }
func (*HostKeyChangedError) Error() string    { return "SSH 主机密钥已变更" }
func (*NeedSSHPasswordError) Error() string   { return "请输入 SSH 密码" }
func (*NeedKeyPassphraseError) Error() string { return "请输入私钥口令" }
func (*BadKeyPassphraseError) Error() string  { return "私钥口令错误" }
func (*SSHAuthFailedError) Error() string     { return "服务器拒绝了 SSH 认证" }
func (*KeyError) Error() string               { return "SSH 私钥无法使用" }
func (*NeedTokenError) Error() string {
	return "请粘贴 minedeck url 输出的整行本机地址，格式为 http(s)://127.0.0.1:<端口>/next/#token=<32 或 64 位小写十六进制>"
}
func (*ForwardingDisabledError) Error() string  { return "服务器禁止了 SSH 端口转发" }
func (*SSHUnreachableError) Error() string      { return "SSH 连接不可用" }
func (*MineDeckUnavailableError) Error() string { return "服务器上的 MineDeck 不可用" }
func (*TokenRejectedError) Error() string       { return "MineDeck 拒绝了本机令牌" }

func (e *NeedTokenError) Unwrap() error           { return e.cause }
func (e *SSHUnreachableError) Unwrap() error      { return e.cause }
func (e *MineDeckUnavailableError) Unwrap() error { return e.cause }

var sensitiveText = regexp.MustCompile(`(?i)https?://\S+|[0-9a-f]{32,}|(?:password|passphrase|token|口令|密码|令牌)\s*[:=]\s*.*`)

// cleanDetail 先遮掉敏感内容再截断，避免留下令牌前缀。控制字符和双向排版符不进界面。
func cleanDetail(raw string, secrets ...string) string {
	for _, s := range secrets {
		if s != "" && strings.Contains(raw, s) {
			return "[已隐藏]"
		}
	}
	line := singleLine(raw)
	for _, s := range secrets {
		if s = singleLine(s); s != "" && strings.Contains(line, s) {
			return "[已隐藏]"
		}
	}
	return LimitDetail(sensitiveText.ReplaceAllString(line, "[已隐藏]"))
}

func singleLine(raw string) string {
	line := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, raw)
	return strings.Join(strings.Fields(line), " ")
}

const detailLimit = 300

// LimitDetail 对已脱敏的单行详情按字符截断，供调用方拼接本机提示后再次限长。
func LimitDetail(line string) string {
	if chars := []rune(line); len(chars) > detailLimit {
		return string(chars[:detailLimit])
	}
	return line
}

// 握手结束后仍可能在 stderr、通道拒绝原因中收到凭据回显。只保留本次连接
// 随机加键的匹配标记，不保留原文，不落盘。每次检查独立创建 HMAC 实例。
type detailFilter struct {
	key  [32]byte
	tags []detailTag
}

type detailTag struct {
	size   int
	digest []byte
}

func newDetailFilter(sec Secret) *detailFilter {
	f := &detailFilter{}
	rand.Read(f.key[:])
	for _, s := range []string{sec.Password, sec.Passphrase} {
		if s = singleLine(s); s == "" {
			continue
		}
		mac := hmac.New(sha256.New, f.key[:])
		mac.Write([]byte(s))
		f.tags = append(f.tags, detailTag{size: len(s), digest: mac.Sum(nil)})
	}
	return f
}

// detailScanLimit 是清洗时最多看的字节数。超出的部分直接丢掉，不会出现在 detail 里，
// 所以不用比对；比对范围之内每个起点都要看。
const detailScanLimit = 16 << 10

func (f *detailFilter) clean(raw string) string {
	line := singleLine(raw)
	if len(line) > detailScanLimit {
		// 有凭据要比对时，超长的说明整条隐藏：回显若正好跨过截断处，比对不上完整凭据，
		// 前半截又可能因为前面的网址被替换得很短而挪进显示范围（12-19 GPT 复审）
		if len(f.tags) > 0 {
			return "[已隐藏]"
		}
		n := detailScanLimit
		for n > 0 && !utf8.RuneStart(line[n]) {
			n--
		}
		line = line[:n]
	}
	// 先在原文上比对凭据回显，再做正则替换：先替换的话，凭据里恰好有网址、32 位十六进制、
	// password= 这类片段时会被正则改掉一半，整段比对失配，剩下那一半就留在 detail 里（12-19 Carbon 复审）
	if f.echoes(line) {
		return "[已隐藏]"
	}
	return LimitDetail(sensitiveText.ReplaceAllString(line, "[已隐藏]"))
}

func (f *detailFilter) echoes(line string) bool {
	if len(f.tags) == 0 || line == "" {
		return false
	}
	data := []byte(line)
	mac := hmac.New(sha256.New, f.key[:])
	var sum [sha256.Size]byte
	for _, tag := range f.tags {
		n := tag.size
		for i := 0; i+n <= len(data); i++ {
			mac.Reset()
			mac.Write(data[i : i+n])
			if hmac.Equal(mac.Sum(sum[:0]), tag.digest) {
				return true
			}
		}
	}
	return false
}
