package cloudssh

import (
	"bytes"
	"context"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type LocalURL struct {
	Scheme string
	Port   int
	Token  string
}

func (u LocalURL) String() string {
	return u.Scheme + "://" + localAddress(u.Port) + "/next/#token=[已隐藏]"
}
func (u LocalURL) GoString() string { return u.String() }

const tokenPattern = `([0-9a-f]{32}|[0-9a-f]{64})`

var localURLPattern = regexp.MustCompile(`^(http|https)://127\.0\.0\.1:([1-9][0-9]{0,4})/next/#token=` + tokenPattern + `$`)

func ParseLocalURL(line string) (LocalURL, error) {
	parts := localURLPattern.FindStringSubmatch(strings.TrimSpace(line))
	if parts != nil {
		port, _ := strconv.Atoi(parts[2])
		if port <= 65535 {
			return LocalURL{Scheme: strings.Clone(parts[1]), Port: port, Token: strings.Clone(parts[3])}, nil
		}
	}
	return LocalURL{}, &NeedTokenError{Detail: "需要 minedeck url 输出的一行本机地址"}
}

const commandOutputLimit = 4 << 10

// session.Run 同时复制 stdout、stderr。超时时调用方可取出已收到的
// stderr，不依赖对方及时回复 SSH_MSG_CHANNEL_CLOSE。
type commandOutput struct {
	mu       sync.Mutex
	buf      bytes.Buffer
	overflow bool
	tooLarge chan<- struct{}
}

// Session.Run 通过 io.Copy 复制。只多探测一个字节来区分恰好满 4 KB 和超限，
// 防止有效的第一行后还有未检查的内容。
func (o *commandOutput) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{o}, io.LimitReader(r, commandOutputLimit+1))
}

func (o *commandOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(p) > commandOutputLimit-o.buf.Len() {
		o.overflow = true
		o.tooLarge <- struct{}{}
		return 0, io.ErrShortWrite
	}
	return o.buf.Write(p)
}

func (o *commandOutput) text() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.overflow {
		return ""
	}
	return o.buf.String()
}

func (c *Client) ReadLocalURL(ctx context.Context) (LocalURL, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return LocalURL{}, &NeedTokenError{Detail: err.Error(), cause: err}
	}
	cmd := "sudo -n -u minedeck /usr/local/bin/minedeck url"
	if c.root {
		cmd = "/usr/local/bin/minedeck url"
	}
	tooLarge := make(chan struct{}, 2)
	stdout, stderr := commandOutput{tooLarge: tooLarge}, commandOutput{tooLarge: tooLarge}
	done := make(chan error, 1)
	// NewSession 和 Run 都没有 Context 接口，超时也覆盖通道打开和 exec 确认。
	go func() {
		s, err := c.ssh.NewSession()
		if err == nil {
			defer s.Close()
			stop := context.AfterFunc(ctx, func() { s.Close() })
			defer stop()
			if err = ctx.Err(); err == nil {
				s.Stdout, s.Stderr = &stdout, &stderr
				err = s.Run(cmd)
			}
		}
		done <- err
	}()
	var err error
	select {
	case err = <-done:
	case <-tooLarge:
		err = io.ErrShortWrite
	case <-ctx.Done():
		err = ctx.Err()
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err == nil {
		u, parseErr := ParseLocalURL(stdout.text())
		if parseErr == nil {
			return u, nil
		}
		err = parseErr
	}
	detail := c.filter.clean(stderr.text())
	if detail == "" {
		switch {
		case ctx.Err() != nil:
			detail = ctx.Err().Error()
		case err == io.ErrShortWrite:
			detail = "命令输出超过 4 KB"
		default:
			detail = "minedeck url 未返回有效的本机地址"
		}
	}
	return LocalURL{}, &NeedTokenError{Detail: detail, cause: ctx.Err()}
}
