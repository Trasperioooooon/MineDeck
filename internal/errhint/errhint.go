package errhint

import (
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/tls"
	"errors"
	"io/fs"
	"net"
	"net/url"
	"strings"

	"minedeck/internal/msg"
)

type hintedError struct {
	message *msg.Message
	err     error
	hint    string
}

func (e *hintedError) Error() string { return e.err.Error() }
func (e *hintedError) Unwrap() error { return e.err }
func (e *hintedError) Hint() string  { return e.hint }

func (e *hintedError) HintMessage() *msg.Message { return e.message }

// WrapMessage 与 Wrap 共用提示选择规则，避免覆盖底层已经提供的提示。
func WrapMessage(err error, m *msg.Message) error {
	return wrap(err, m.String(), m)
}

// Wrap 为错误附上一句给界面展示的中文修复提示；已有非空 Hint 或用户取消时原样返回，原文和错误链保留。
func Wrap(err error, hint string) error { return wrap(err, hint, nil) }
func wrap(err error, hint string, message *msg.Message) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	hint = strings.TrimSpace(hint)
	if hint == "" {
		return err
	}
	var h interface{ Hint() string }
	if errors.As(err, &h) && h.Hint() != "" {
		return err
	}
	return &hintedError{err: err, hint: hint, message: message}
}

const readOnlyFSSandboxNote = "（若 MineDeck 以 systemd 服务运行，默认沙箱仅允许写入数据目录；请执行 sudo systemctl edit minedeck 添加 [Service] 与 ReadWritePaths=/你的目录 后重启服务）"

// IsReadOnlyFS 报告错误是否为 Linux 只读文件系统（EROFS）。
func IsReadOnlyFS(err error) bool {
	return isReadOnlyFS(err)
}

// ReadOnlyFSSandboxNote 当 err 为 Linux 只读文件系统（EROFS）时返回可附在 Error() 原文后的可复制命令说明，其余情况返回空串。
func ReadOnlyFSSandboxNote(err error) string {
	if !isReadOnlyFS(err) {
		return ""
	}
	return readOnlyFSSandboxNote
}

// FromError 在错误链没有显式 Hint() 时，依据底层标准错误补充简短中文修复提示；认不出或用户取消返回空串。
func FromError(err error) string {
	if err == nil {
		return ""
	}
	var h interface{ Hint() string }
	if errors.As(err, &h) {
		if s := strings.TrimSpace(h.Hint()); s != "" {
			return s
		}
	}
	if m := fallback(err); m != nil {
		return m.Text
	}
	return ""
}

// MessageFor 返回 FromError 给出的那句提示对应的消息，供界面按语言显示。
// 提示来自错误链时取它自带的消息，兜底的固定提示各有编号。提示没有消息时返回 nil，界面显示原文。
func MessageFor(err error, hint string) *msg.Message {
	if hint == "" {
		return nil
	}
	if m := msg.Hint(err, hint); m != nil {
		return m
	}
	if m := fallback(err); m != nil && m.Text == hint {
		return m
	}
	return nil
}

// fallback 依据底层标准错误给出兜底提示；认不出或用户取消返回 nil。
func fallback(err error) *msg.Message {
	if err == nil || errors.Is(err, context.Canceled) {
		return nil
	}
	if isDiskFull(err) {
		return msg.New("request.hint.diskFull", nil, "磁盘剩余空间不足，请清理磁盘空间或更换存放位置后再试")
	}
	if isFileBusy(err) {
		return msg.New("request.hint.fileBusy", nil, "文件正被其他程序占用，请先停止服务器或关闭相关程序再试")
	}
	if isReadOnlyFS(err) {
		return msg.New("request.hint.readOnly", nil, "目录为只读文件系统，若由服务沙箱限制请按报错详情配置 ReadWritePaths")
	}
	if errors.Is(err, fs.ErrPermission) {
		return msg.New("request.hint.permission", nil, "没有读写权限，请检查文件夹权限或关闭占用它的程序")
	}
	if errors.Is(err, zip.ErrFormat) || errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrAlgorithm) ||
		errors.Is(err, gzip.ErrChecksum) || errors.Is(err, gzip.ErrHeader) {
		return msg.New("request.hint.archive", nil, "压缩包损坏或没有下载完整，请重新下载后再试")
	}
	var certErr *tls.CertificateVerificationError
	var recErr tls.RecordHeaderError
	text := err.Error()
	if errors.As(err, &certErr) || errors.As(err, &recErr) || strings.Contains(text, "x509: ") || strings.Contains(text, "tls: ") {
		return msg.New("request.hint.tls", nil, "安全连接握手失败，请检查系统时间、代理或网络环境")
	}
	var ne net.Error
	if errors.As(err, &ne) && ne != context.DeadlineExceeded && ne.Timeout() && !isListenOpErr(err) && !isLoopbackErr(err) {
		return msg.New("request.hint.timeout", nil, "网络请求超时，请检查网络或代理后再试")
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && !isLoopbackHost(dnsErr.Name) {
		return msg.New("request.hint.unreachable", nil, "连不上远端服务器，请检查网络、代理或稍后再试")
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" && !isLoopbackAddr(opErr.Addr) && !isLoopbackURL(err) {
		return msg.New("request.hint.unreachable", nil, "连不上远端服务器，请检查网络、代理或稍后再试")
	}
	return nil
}

func isListenOpErr(err error) bool {
	var opErr *net.OpError
	return errors.As(err, &opErr) && opErr.Op == "listen"
}

func isLoopbackErr(err error) bool {
	var opErr *net.OpError
	if errors.As(err, &opErr) && isLoopbackAddr(opErr.Addr) {
		return true
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && isLoopbackHost(dnsErr.Name) {
		return true
	}
	return isLoopbackURL(err)
}

func isLoopbackURL(err error) bool {
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		return false
	}
	u, perr := url.Parse(urlErr.URL)
	if perr != nil {
		return false
	}
	return isLoopbackHost(u.Hostname())
}

func isLoopbackAddr(addr net.Addr) bool {
	if addr == nil {
		return false
	}
	switch a := addr.(type) {
	case *net.TCPAddr:
		return a.IP != nil && a.IP.IsLoopback()
	case *net.UDPAddr:
		return a.IP != nil && a.IP.IsLoopback()
	case *net.IPAddr:
		return a.IP != nil && a.IP.IsLoopback()
	}
	s := addr.String()
	if host, _, err := net.SplitHostPort(s); err == nil {
		return isLoopbackHost(host)
	}
	return isLoopbackHost(s)
}

func isLoopbackHost(host string) bool {
	host = strings.TrimSpace(strings.Trim(host, "[]"))
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}
