// Package cloudconn 管理本机窗口里的云服务器连接。每个窗口只保留一个中转口。
package cloudconn

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/cloudrelay"
)

// Store 与 app.Secrets() 一致，空串表示删除。
type Store interface {
	Get(name string) (string, error)
	Set(name, plain string) error
}

type Options struct {
	Port    int
	FrameOK func() bool
	Secrets Store // nil 使用 app.Secrets()
}

type Manager struct {
	// 只在探测和登录时释放锁。重新拿锁后必须核对 active，旧请求不能写回凭据或起中转口。
	mu           sync.Mutex
	active       *connection
	states       map[string]State
	closed       bool
	secrets      Store
	parentOrigin string
	frameOK      func() bool
	now          func() time.Time
	afterFunc    func(time.Duration, func()) *time.Timer
}

type connection struct {
	id              string
	target          cloudrelay.Target
	remember        bool
	pendingPassword string // 只在等用户核对证书时暂存本次输入
	cancel          context.CancelFunc
	relay           *cloudrelay.Relay
	retried         bool
	timer           *time.Timer
}

func New(opts Options) *Manager {
	if opts.Secrets == nil {
		opts.Secrets = app.Secrets()
	}
	return &Manager{
		states: make(map[string]State), secrets: opts.Secrets,
		parentOrigin: fmt.Sprintf("http://127.0.0.1:%d", opts.Port), frameOK: opts.FrameOK,
		now: time.Now, afterFunc: time.AfterFunc,
	}
}

func findServer(id string) (app.CloudServer, error) {
	for _, s := range app.ListCloudServers() {
		if s.ID == id {
			return s, nil
		}
	}
	return app.CloudServer{}, app.ErrCloudServerNotFound
}

var (
	errCanceled    = errors.New("这次连接已取消")
	errCert        = errors.New("证书指纹或连接目标与最近一次探测不符，请重新连接并核对")
	errCredentials = errors.New("无法读写本机保存的云服务器凭据")
)

// Connect 等到连上或需要用户处理时返回。remember 未传时沿用这台服务器的设置。
func (m *Manager) Connect(ctx context.Context, id, password string, remember *bool) (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return State{}, errors.New("云服务器连接管理已关闭")
	}
	s, err := findServer(id)
	if err != nil {
		return State{}, err
	}
	if s.Method != app.CloudMethodURL {
		return State{}, errors.New("目前只支持用网址连接云服务器")
	}
	if remember != nil {
		s.RememberPassword = *remember
	}
	m.stopLocked()
	c := &connection{id: id, remember: s.RememberPassword, target: cloudrelay.Target{BaseURL: s.URL, Fingerprint: s.CertFingerprint}}
	m.active = c
	return m.probeLocked(ctx, c, password)
}

// AcceptCert 只接受当前待确认的那次探测。复制切片，避免改到 GetConfig 已经给出去的副本。
func (m *Manager) AcceptCert(ctx context.Context, id, fingerprint string) (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.states[id]
	c := m.active
	if c == nil || c.id != id || (s.State != CertUnknown && s.State != CertChanged) ||
		fingerprint == "" || fingerprint != s.SeenFingerprint {
		if _, err := findServer(id); err != nil {
			return State{}, err
		}
		return State{}, errCert
	}
	_, err := app.UpdateConfig(func(cfg *app.Config) error {
		for i, server := range cfg.CloudServers {
			if server.ID != id {
				continue
			}
			if server.Method != app.CloudMethodURL || server.URL != c.target.BaseURL || server.CertFingerprint != c.target.Fingerprint {
				return errCert
			}
			cfg.CloudServers = slices.Clone(cfg.CloudServers)
			cfg.CloudServers[i].CertFingerprint = fingerprint
			return nil
		}
		return app.ErrCloudServerNotFound
	})
	if err != nil {
		return State{}, err
	}
	c.target.Fingerprint = fingerprint
	password := c.pendingPassword
	c.pendingPassword = ""
	return m.probeLocked(ctx, c, password)
}

// Entry 只在真正开框时签发一次性地址，每次都重新检查当前窗口。
func (m *Manager) Entry(id string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := findServer(id); err != nil {
		return "", err
	}
	c := m.active
	if c == nil || c.id != id || c.relay == nil {
		return "", errors.New("还没有连上这台云服务器")
	}
	if m.frameOK == nil || !m.frameOK() {
		return "", errors.New("当前窗口不支持安全打开云服务器，请使用已启用来源过滤的 MineDeck 窗口")
	}
	url, err := c.relay.NewEntry()
	if err != nil {
		return "", errors.New("云服务器连接已关闭，请重新连接")
	}
	c.stopTimer()
	return url, nil
}

func (c *connection) stopTimer() {
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
}

// Leave 计时按连接保留，期间换了会话也不延长。Stop 时回调可能已经排队，故再核对计时器。
func (m *Manager) Leave(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := findServer(id); err != nil {
		return err
	}
	c := m.active
	if c == nil || c.id != id {
		return nil
	}
	c.stopTimer()
	var timer *time.Timer
	timer = m.afterFunc(10*time.Minute, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.active == c && c.timer == timer {
			m.stopLocked()
		}
	})
	c.timer = timer
	return nil
}

func (m *Manager) stopLocked() {
	c := m.active
	if c == nil {
		return
	}
	m.active = nil
	c.stopTimer()
	c.pendingPassword = ""
	if c.cancel != nil {
		c.cancel()
	}
	if c.relay != nil {
		c.relay.Close()
	}
	m.setLocked(c.id, Idle)
}

func (m *Manager) Disconnect(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := findServer(id); err != nil {
		return err
	}
	if m.active != nil && m.active.id == id {
		m.stopLocked()
	}
	return nil
}

func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	m.stopLocked()
}
