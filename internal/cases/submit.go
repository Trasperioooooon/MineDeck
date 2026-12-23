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
	"time"

	"minedeck/internal/casewire"
)

// ErrChanged 现在整理出来的和人看过的不一样了（又认出一个玩家名、别的窗口改了字）：不发，让人再看一眼。
var ErrChanged = errors.New("报告内容已变化，请重新查看")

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
	s.mu.Lock()
	c := s.findLocked(id)
	if c == nil {
		s.mu.Unlock()
		return ErrNoCase
	}
	if c.Token == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		c.Token = hex.EncodeToString(b)
		s.keepLocked(c)
	}
	token := c.Token
	s.mu.Unlock()

	body, err := json.Marshal(casewire.Submission{Schema: casewire.Schema, Token: token, Text: r.Text})
	if err != nil {
		return err
	}
	if err := s.call(ctx, http.MethodPost, "", body); err != nil {
		return err
	}
	return s.edit(id, func(c *Case) { c.SubmittedAt = s.o.Now() })
}

// Withdraw 撤回提交过的。凭证用过就换：再提交是新的一份。
func (s *Service) Withdraw(ctx context.Context, id string) error {
	s.mu.Lock()
	c := s.findLocked(id)
	if c == nil {
		s.mu.Unlock()
		return ErrNoCase
	}
	token := c.Token
	s.mu.Unlock()
	if token != "" {
		if err := s.call(ctx, http.MethodDelete, token, nil); err != nil {
			return err
		}
	}
	return s.edit(id, func(c *Case) { c.Token, c.SubmittedAt = "", time.Time{} })
}

// call 调官网的接口。报错写成给人看的一句。
func (s *Service) call(ctx context.Context, method, token string, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, submitTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, s.o.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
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
		return fmt.Errorf("连不上官网：%w", err)
	}
	defer resp.Body.Close()
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&out)
	switch {
	case resp.StatusCode == http.StatusOK && out.OK:
		return nil
	case resp.StatusCode == http.StatusTooManyRequests:
		return errors.New("提交得太频繁，请过几分钟再试")
	case out.Error != "":
		return fmt.Errorf("官网没有接收：%s", out.Error)
	}
	return fmt.Errorf("官网没有接收（HTTP %d）", resp.StatusCode)
}
