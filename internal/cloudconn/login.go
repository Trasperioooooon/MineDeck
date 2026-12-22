package cloudconn

import (
	"context"
	"errors"
	"net/url"

	"minedeck/internal/cloudrelay"
	"minedeck/internal/secret"
)

func sessionKey(id string) string  { return "cloud." + id + ".session" }
func passwordKey(id string) string { return "cloud." + id + ".password" }

// 换了 Windows 用户等情况下旧密文解不开，允许重新输入，等登录成功再覆盖。
// 文件或主密钥暂时不可用时保留原值，不能当作凭据缺失。
func (m *Manager) credentialLocked(key string) (string, error) {
	value, err := m.secrets.Get(key)
	if errors.Is(err, secret.ErrUnreadable) && !errors.Is(err, secret.ErrKeyUnusable) {
		return "", nil
	}
	return value, err
}

// 调用者持锁。只让本次网络请求受 HTTP 上下文约束，已经启动的中转口跨请求使用。
func (m *Manager) probeLocked(ctx context.Context, c *connection, password string) (State, error) {
	m.setLocked(c.id, Connecting)
	probeCtx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	m.mu.Unlock()
	_, err := cloudrelay.Probe(probeCtx, c.target)
	cancel()
	m.mu.Lock()
	if m.active != c {
		return State{}, errCanceled
	}
	c.cancel = nil
	if err != nil {
		return m.failureLocked(c, err, password), nil
	}
	raw, err := m.credentialLocked(sessionKey(c.id))
	if err != nil {
		return m.failureLocked(c, errCredentials, ""), nil
	}
	if raw != "" {
		if session, err := cloudrelay.ImportSession(c.target, []byte(raw)); err == nil {
			if !c.remember && m.secrets.Set(passwordKey(c.id), "") != nil {
				return m.failureLocked(c, errCredentials, ""), nil
			}
			return m.startLocked(c, session), nil
		}
		// 过期、损坏或指纹变了，不能再用。
		if m.secrets.Set(sessionKey(c.id), "") != nil {
			return m.failureLocked(c, errCredentials, ""), nil
		}
	}
	return m.loginLocked(ctx, c, password)
}

func (m *Manager) loginLocked(ctx context.Context, c *connection, password string) (State, error) {
	fromStore := password == ""
	if fromStore {
		var err error
		password, err = m.credentialLocked(passwordKey(c.id))
		if err != nil {
			return m.failureLocked(c, errCredentials, ""), nil
		}
		if password == "" {
			return m.setLocked(c.id, NeedPassword), nil
		}
	}
	loginCtx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	m.mu.Unlock()
	session, err := cloudrelay.Login(loginCtx, c.target, password)
	cancel()
	m.mu.Lock()
	if m.active != c {
		return State{}, errCanceled
	}
	c.cancel = nil
	if err != nil {
		// 记住的密码已明确被拒，下一次连接不能继续拿它试。
		if fromStore && errors.Is(err, cloudrelay.ErrBadPassword) {
			if m.secrets.Set(passwordKey(c.id), "") != nil {
				return m.failureLocked(c, errCredentials, ""), nil
			}
		}
		if fromStore {
			password = "" // 证书再次变化时，确认后重新取凭据
		}
		return m.failureLocked(c, err, password), nil
	}
	raw, err := session.Export()
	if !c.remember {
		password = ""
	}
	if err != nil || m.secrets.Set(passwordKey(c.id), password) != nil || m.secrets.Set(sessionKey(c.id), string(raw)) != nil {
		return m.failureLocked(c, errCredentials, ""), nil
	}
	return m.startLocked(c, session), nil
}

func (m *Manager) startLocked(c *connection, session *cloudrelay.Session) State {
	renewed := c.retried
	relay, err := cloudrelay.Start(c.target, session, cloudrelay.Options{
		ParentOrigin:   m.parentOrigin,
		OnUnauthorized: func() { m.unauthorized(c, renewed) },
		DisplayHost:    urlHost(c.target.BaseURL),
	})
	if err != nil {
		return m.failureLocked(c, err, "")
	}
	c.relay = relay
	return m.setLocked(c.id, Connected)
}

// 回调来自中转口的 HTTP 处理线程。旧中转口的迟到通知不能删除新会话。
// 每次人工连接最多静默登录一次，避免远端刚发会话就回 401 导致换框死循环。
func (m *Manager) unauthorized(c *connection, renewed bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != c || c.relay == nil || c.retried != renewed {
		return
	}
	c.relay.Close()
	c.relay = nil
	if m.secrets.Set(sessionKey(c.id), "") != nil {
		m.publishLocked(State{ID: c.id, State: NeedPassword, Message: errCredentials.Error()})
		return
	}
	if renewed || !c.remember {
		m.setLocked(c.id, NeedPassword)
		return
	}
	c.retried = true
	m.setLocked(c.id, Connecting)
	go func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.active == c {
			m.loginLocked(context.Background(), c, "")
		}
	}()
}

// urlHost 访问地址里的主机名（不带端口和方括号），解析不了给空串；只用来告诉远端界面这台的公网地址。
func urlHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}
