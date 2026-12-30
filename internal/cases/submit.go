package cases

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"sync/atomic"
	"time"

	"minedeck/internal/casewire"
)

// ErrChanged 现在整理出来的和人看过的不一样了（又认出一个玩家名、别的窗口改了字）：不发，让人再看一眼。
var ErrChanged = errors.New("报告内容已变化，请重新查看")

// ErrBusy 同一条还在提交或撤回：两边交错着做，官网上那份可能留着、撤回用的凭证却没了。
var ErrBusy = errors.New("正在提交或撤回，请稍候")

const submitTimeout = 20 * time.Second

// Submit 把报告发到官网。omit 是人去掉的段，want 是他看到的那一份的摘要：对不上就不发，保证发出去的就是看到的。
func (s *Service) Submit(ctx context.Context, id string, omit []string, want string) error {
	r, err := s.Report(id, omit)
	if err != nil {
		return err
	}
	if r.Digest != want {
		return ErrChanged
	}
	if r.Sections[0].Text == "" { // 只有反馈会空着
		return ErrEmpty
	}
	token, first := "", false
	done, err := s.begin(id, false, func(c *Case) error {
		if first = c.Token == ""; first {
			b := make([]byte, 16)
			_, _ = rand.Read(b)
			c.Token = hex.EncodeToString(b)
			if err := s.saveLocked(c); err != nil {
				c.Token = ""
				return err
			}
		}
		token = c.Token
		return nil
	})
	if err != nil {
		return err
	}
	defer done()

	body, err := json.Marshal(casewire.Submission{Schema: casewire.Schema, Token: token, Text: r.Text})
	if err != nil {
		return err
	}
	if maybe, err := s.call(ctx, http.MethodPost, "", body); err != nil {
		if first && !maybe { // 肯定没存进去，凭证作废。说不准的留着：得让人能撤回
			_ = s.updateSubmission(id, func(c *Case) { c.Token = "" })
		}
		return err
	}
	return s.updateSubmission(id, func(c *Case) { c.SubmittedAt = s.o.Now() })
}

// Withdraw 撤回提交过的。凭证用过就换：再提交是新的一份。
func (s *Service) Withdraw(ctx context.Context, id string) error {
	token := ""
	done, err := s.begin(id, true, func(c *Case) error { token = c.Token; return nil })
	if err != nil {
		return err
	}
	defer done()
	if token != "" {
		if _, err := s.call(ctx, http.MethodDelete, token, nil); err != nil {
			return err
		}
	}
	return s.updateSubmission(id, func(c *Case) { c.Token, c.SubmittedAt = "", time.Time{} })
}

// begin 占住一条，提交、撤回、删除不交错。做完调返回的函数放开。
func (s *Service) begin(id string, withdraw bool, fn func(*Case) error) (done func(), err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var c *Case
	if withdraw {
		c = s.submittedLocked(id)
	} else {
		c = s.findLocked(id)
	}
	if c == nil {
		return nil, ErrNoCase
	}
	if s.sending[id] {
		return nil, ErrBusy
	}
	if err := fn(c); err != nil {
		return nil, err
	}
	s.sending[id] = true
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.sending, id)
	}, nil
}

// 请求在途时原服务器也可能被删除。只更新当前记录的提交状态，不能把已清理的正文写回去。
func (s *Service) updateSubmission(id string, fn func(*Case)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.submittedLocked(id)
	if c == nil {
		return ErrNoCase
	}
	if s.parked[id] == nil {
		fn(c)
		s.keepLocked(c)
		return nil
	}
	next := *c
	fn(&next)
	if !next.sent() && next.ReceiptTitle != "" {
		return s.dropLocked(c)
	}
	if err := s.saveLocked(&next); err != nil {
		return err
	}
	*c = next
	return nil
}

// sent 提交过，或者发出去以后没等到回应、说不准到没到：都要能撤回，也不能当没提交过的删掉。
func (c *Case) sent() bool { return c.Token != "" }

// call 调官网的接口。报错写成给人看的一句；maybe 是没成功、但说不准官网处理了没有。
func (s *Service) call(ctx context.Context, method, token string, body []byte) (maybe bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, submitTimeout)
	defer cancel()
	var connected atomic.Bool // 连上了才可能发出去
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }})
	req, err := http.NewRequestWithContext(ctx, method, s.o.Endpoint, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set(casewire.TokenHeader, token)
	}
	client := s.o.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		if connected.Load() {
			return true, fmt.Errorf("没有收到官网的回应，结果未确认：%w", err)
		}
		return false, fmt.Errorf("连不上官网：%w", err)
	}
	defer resp.Body.Close()
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&out)
	switch {
	case resp.StatusCode == http.StatusOK && out.OK:
		return false, nil
	case resp.StatusCode == http.StatusTooManyRequests:
		return false, errors.New("提交得太频繁，请过几分钟再试")
	case out.Error != "":
		return false, fmt.Errorf("官网没有接收：%s", out.Error)
	case resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusGatewayTimeout: // 回应断在半路，或者官网自己没等到
		return true, fmt.Errorf("没有收到官网的回应，结果未确认（HTTP %d）", resp.StatusCode)
	}
	return false, fmt.Errorf("官网没有接收（HTTP %d）", resp.StatusCode)
}
