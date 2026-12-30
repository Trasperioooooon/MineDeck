package errhint

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"runtime"
	"syscall"
	"testing"

	"minedeck/internal/msg"
)

func dialError(err error) error {
	return &url.Error{Op: "Get", URL: "https://a.invalid", Err: &net.OpError{Op: "dial", Net: "tcp",
		Addr: &net.TCPAddr{IP: net.ParseIP("203.0.113.5"), Port: 443}, Err: err}}
}

// 兜底提示的中文是界面、助手和日志共用的原文，加编号不能改动它。
func TestFallbackHintMessages(t *testing.T) {
	full, busy := syscall.ENOSPC, syscall.ETXTBSY
	if runtime.GOOS == "windows" {
		full, busy = syscall.Errno(112), syscall.Errno(32) // ERROR_DISK_FULL、ERROR_SHARING_VIOLATION
	}
	cases := []struct {
		err      error
		id, text string
	}{
		{&os.PathError{Op: "write", Path: "a", Err: full}, "request.hint.diskFull", "磁盘剩余空间不足，请清理磁盘空间或更换存放位置后再试"},
		{&os.PathError{Op: "open", Path: "a", Err: busy}, "request.hint.fileBusy", "文件正被其他程序占用，请先停止服务器或关闭相关程序再试"},
		{os.ErrPermission, "request.hint.permission", "没有读写权限，请检查文件夹权限或关闭占用它的程序"},
		{zip.ErrFormat, "request.hint.archive", "压缩包损坏或没有下载完整，请重新下载后再试"},
		{errors.New("remote error: tls: handshake failure"), "request.hint.tls", "安全连接握手失败，请检查系统时间、代理或网络环境"},
		{dialError(timeoutErr{}), "request.hint.timeout", "网络请求超时，请检查网络或代理后再试"},
		{&net.DNSError{Err: "no such host", Name: "a.invalid"}, "request.hint.unreachable", "连不上远端服务器，请检查网络、代理或稍后再试"},
		{dialError(errors.New("connection refused")), "request.hint.unreachable", "连不上远端服务器，请检查网络、代理或稍后再试"},
	}
	if runtime.GOOS != "windows" { // Windows 没有对应的错误码，见 os_windows.go
		cases = append(cases, struct {
			err      error
			id, text string
		}{&os.PathError{Op: "mkdir", Path: "a", Err: syscall.EROFS}, "request.hint.readOnly", "目录为只读文件系统，若由服务沙箱限制请按报错详情配置 ReadWritePaths"})
	}
	for _, c := range cases {
		err := fmt.Errorf("外层说明：%w", c.err)
		hint := FromError(err)
		if hint != c.text {
			t.Errorf("%s：提示原文变成 %q", c.id, hint)
		}
		if m := MessageFor(err, hint); m == nil || m.ID != c.id || m.Text != hint || m.Args != nil {
			t.Errorf("%s：消息为 %#v", c.id, m)
		}
	}
}

// 错误链自带的提示比兜底具体。它没有编号时界面显示原文，不能换成兜底那一句的译文。
func TestChainHintBeforeFallback(t *testing.T) {
	cause := dialError(errors.New("connection refused"))
	own := WrapMessage(cause, msg.New("test.own", nil, "请换一个下载源"))
	hint := FromError(own)
	if m := MessageFor(own, hint); hint != "请换一个下载源" || m == nil || m.ID != "test.own" {
		t.Errorf("自带消息的提示：%q，%#v", hint, m)
	}
	plain := Wrap(cause, "请换一个下载源")
	if hint := FromError(plain); hint != "请换一个下载源" || MessageFor(plain, hint) != nil {
		t.Errorf("没有消息的提示：%q，%#v", hint, MessageFor(plain, hint))
	}
	for _, err := range []error{nil, errors.New("请先停止服务器再删除"), fmt.Errorf("下载：%w", context.Canceled), dialError(context.Canceled)} {
		if hint := FromError(err); hint != "" || MessageFor(err, hint) != nil || MessageFor(err, "连不上远端服务器，请检查网络、代理或稍后再试") != nil {
			t.Errorf("%v 不应有提示：%q", err, hint)
		}
	}
}
