package mobile

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
)

// SSE 回放与实时行格式相同。每次订阅拥有自己的有界队列。读取端落后时
// 让 TCP 流控生效，取消订阅或关闭会话都会打断读写。
type console struct {
	ctx    context.Context
	cancel context.CancelFunc
	lines  chan string
	result reply // 关闭 lines 后读取
}

func (h *host) watch(c *client, server string) reply {
	if !validName(server) {
		return fail("invalid")
	}
	ctx, cancel := context.WithCancel(h.ctx)
	s := &console{ctx: ctx, cancel: cancel, lines: make(chan string, 128)}
	h.mu.Lock()
	h.next++
	id := h.next
	h.streams[id] = s
	h.mu.Unlock()
	go func() {
		s.result = s.receive(c, server)
		close(s.lines)
	}()
	return ok(id)
}

func (s *console) receive(c *client, server string) reply {
	// MineDeck 每 20 秒发送一次心跳。半开连接也要能退出，供页面重订阅。
	idle := time.AfterFunc(55*time.Second, s.cancel)
	defer idle.Stop()
	res, err := c.api.Request(s.ctx, http.MethodGet, "/api/instances/"+server+"/console", nil, "")
	if err != nil {
		return c.broken(s.ctx, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return statusError(res)
	}
	typ, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if typ != "text/event-stream" {
		return fail("notMineDeck")
	}
	scan := bufio.NewScanner(res.Body)
	scan.Buffer(nil, 1<<20)
	named := false // 带名称的事件（event:）不是控制台的行，旧版应用要能跳过服务端后来增加的事件
	for scan.Scan() {
		idle.Reset(55 * time.Second)
		text := scan.Text()
		if text == "" {
			named = false
		} else if name, found := strings.CutPrefix(text, "event:"); found {
			named = strings.TrimSpace(name) != "message"
		}
		raw, found := strings.CutPrefix(text, "data:")
		if !found || named {
			continue
		}
		var line string
		if json.Unmarshal([]byte(raw), &line) != nil {
			return fail("notMineDeck")
		}
		if len(line) > 32768 {
			line = strings.ToValidUTF8(line[:32768], "") + "…"
		}
		select {
		case s.lines <- line:
		case <-s.ctx.Done():
			return fail("closed")
		}
	}
	return c.broken(s.ctx, io.ErrUnexpectedEOF)
}

func (h *host) unwatch(id int64) reply {
	h.mu.Lock()
	s := h.streams[id]
	delete(h.streams, id)
	h.mu.Unlock()
	if s != nil {
		s.cancel()
	}
	return ok(nil)
}

func (h *host) read(id int64) reply {
	h.mu.Lock()
	s := h.streams[id]
	h.mu.Unlock()
	if s == nil {
		return fail("closed")
	}
	batch := make([]string, 0, 64)
	select {
	case <-s.ctx.Done():
		return fail("closed")
	case <-time.After(15 * time.Second):
		return ok(batch)
	case line, open := <-s.lines:
		if !open {
			return s.result
		}
		batch = append(batch, line)
	}
	for len(batch) < cap(batch) {
		select {
		case line, open := <-s.lines:
			if !open {
				return ok(batch)
			}
			batch = append(batch, line)
		default:
			return ok(batch)
		}
	}
	return ok(batch)
}
