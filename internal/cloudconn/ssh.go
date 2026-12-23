package cloudconn

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/cloudrelay"
	"minedeck/internal/cloudssh"
)

func sshPasswordKey(id string) string { return "cloud." + id + ".sshpw" }
func keyPassKey(id string) string     { return "cloud." + id + ".keypass" }
func tokenKey(id string) string       { return "cloud." + id + ".token" }

type sshConnection struct {
	cfg    cloudssh.Config
	secret cloudssh.Secret // 本次人工连接，供确认主机密钥、贴令牌和一次静默重连使用
	stored bool            // 当前认证凭据来自存储或已在认证成功后存下
	client *cloudssh.Client
}

func (s *sshConnection) clearSecret() {
	s.secret = cloudssh.Secret{}
	s.stored = false
}

func (s *sshConnection) close() {
	if s.client != nil {
		s.client.Close()
		s.client = nil
	}
}

func sshConfig(s app.CloudServer, knownHosts string) cloudssh.Config {
	port := s.SSHPort
	if port == 0 {
		port = 22
	}
	return cloudssh.Config{Host: s.SSHHost, Port: port, User: s.SSHUser, Auth: s.SSHAuth, KeyPath: s.SSHKeyPath, HostKey: s.SSHHostKey, KnownHosts: knownHosts}
}

func (m *Manager) connectSSHLocked(ctx context.Context, c *connection, server app.CloudServer, in ConnectInput) (State, error) {
	s := &sshConnection{cfg: sshConfig(server, m.knownHosts)}
	c.ssh = s
	key, input, dest := sshPasswordKey(c.id), in.SSHPassword, &s.secret.Password
	if s.cfg.Auth == "key" {
		key, input, dest = keyPassKey(c.id), in.KeyPassphrase, &s.secret.Passphrase
	}
	if input != nil {
		*dest = *input
	} else {
		value, err := m.credentialLocked(key)
		if err != nil {
			return m.sshFailureLocked(c, errCredentials), nil
		}
		*dest = value
		s.stored = value != ""
	}
	return m.dialSSHLocked(ctx, c)
}

var errHostKey = errors.New("主机密钥或连接目标与最近一次 SSH 握手不符，请重新连接并核对")

// errDroppedAgain：上一次静默重来以后不到 silentRetryWindow 又断开（或又被拒），不再自动重来
var errDroppedAgain = errors.New("SSH 连接在一分钟内接连断开，已停止自动重连，请检查网络后重试")

// silentRetryWindow：断线和令牌失效共用「静默重来」的机会。上一次静默重来不到这么久又出状况，就停下，
// 免得断了连、连了断地兜圈子；超过这么久，说明上一次重来以后连接好好用了一阵，再给一次（12-19 真机：
// 原来每次人工连接只给一次，连几个小时网络抖一次就用掉了，再断只能手动重连）。
const silentRetryWindow = time.Minute

func (m *Manager) retryUsedLocked(c *connection) bool {
	return c.retried && m.now().Sub(c.retriedAt) < silentRetryWindow
}

// 人工确认和 known_hosts 命中共用同一个条件更新。后者的旧 HostKey 必须为空。
func (c *connection) saveHostKey(key string) error {
	s := c.ssh
	_, err := app.UpdateConfig(func(cfg *app.Config) error {
		for i, server := range cfg.CloudServers {
			if server.ID != c.id {
				continue
			}
			if server.Method != app.CloudMethodSSH || sshConfig(server, s.cfg.KnownHosts) != s.cfg {
				return errHostKey
			}
			cfg.CloudServers = slices.Clone(cfg.CloudServers)
			cfg.CloudServers[i].SSHHostKey = key
			return nil
		}
		return app.ErrCloudServerNotFound
	})
	if err == nil {
		s.cfg.HostKey = key
	}
	return err
}

func (m *Manager) AcceptHostKey(ctx context.Context, id, hostKey string) (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, state := m.active, m.states[id]
	if c == nil || c.id != id || c.ssh == nil || (state.State != HostKeyUnknown && state.State != HostKeyChanged) || hostKey == "" || state.SeenHostKey != hostKey {
		if _, err := findServer(id); err != nil {
			return State{}, err
		}
		return State{}, errHostKey
	}
	if err := c.saveHostKey(hostKey); err != nil {
		return State{}, err
	}
	// 用户亲手确认过，接下来算一次新的人工连接：之前静默重来用掉的那一次机会还给它（12-19 Carbon 复审）
	c.retried = false
	return m.dialSSHLocked(ctx, c)
}

func (m *Manager) PasteToken(ctx context.Context, id, line string) (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.active
	if c == nil || c.id != id || c.ssh == nil || m.states[id].State != NeedToken {
		if _, err := findServer(id); err != nil {
			return State{}, err
		}
		return State{}, errors.New("当前连接未处于等待本机令牌状态")
	}
	if _, err := cloudssh.ParseLocalURL(line); err != nil {
		return State{}, err
	}
	// 解析器只允许规范格式，唯一可选部分是首尾空白。
	if m.secrets.Set(tokenKey(id), strings.TrimSpace(line)) != nil {
		return State{}, errCredentials
	}
	c.retried = false // 同 AcceptHostKey：用户亲手贴的，算一次新的人工连接
	return m.dialSSHLocked(ctx, c)
}

func (m *Manager) dialSSHLocked(ctx context.Context, c *connection) (State, error) {
	m.setLocked(c.id, Connecting)
	s := c.ssh
	cfg, sec := s.cfg, s.secret
	dialCtx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	m.mu.Unlock()
	client, err := cloudssh.Dial(dialCtx, cfg, sec)
	cancel()
	m.mu.Lock()
	if m.active != c {
		if client != nil {
			client.Close()
		}
		return State{}, errCanceled
	}
	c.cancel = nil
	if err != nil {
		if s.stored {
			var rejected *cloudssh.SSHAuthFailedError
			var bad *cloudssh.BadKeyPassphraseError
			switch {
			case cfg.Auth == "password" && errors.As(err, &rejected):
				if m.secrets.Set(sshPasswordKey(c.id), "") != nil {
					err = errCredentials
				}
			case errors.As(err, &bad):
				if m.secrets.Set(keyPassKey(c.id), "") != nil {
					err = errCredentials
				}
			}
		}
		return m.sshFailureLocked(c, err), nil
	}
	s.client = client
	if cfg.HostKey == "" && c.saveHostKey(client.HostKey()) != nil {
		return m.sshFailureLocked(c, errHostKey), nil
	}
	if !c.remember {
		sec = cloudssh.Secret{}
	}
	if m.secrets.Set(sshPasswordKey(c.id), sec.Password) != nil || m.secrets.Set(keyPassKey(c.id), sec.Passphrase) != nil {
		return m.sshFailureLocked(c, errCredentials), nil
	}
	s.stored = c.remember
	line, err := m.credentialLocked(tokenKey(c.id))
	if err != nil {
		return m.sshFailureLocked(c, errCredentials), nil
	}
	return m.checkSSHLocked(ctx, c, line, true)
}

// 仅自动读取的令牌允许在首次核对返回 401 时重读一次。中转口的 401 已经算一次拒绝。
func checkToken(ctx context.Context, client *cloudssh.Client, line string, reread bool) (cloudssh.LocalURL, error) {
	for {
		var u cloudssh.LocalURL
		var err error
		if line != "" {
			u, err = cloudssh.ParseLocalURL(line)
		} else {
			u, err = client.ReadLocalURL(ctx)
		}
		if err != nil {
			return cloudssh.LocalURL{}, err
		}
		err = client.Check(ctx, u)
		var rejected *cloudssh.TokenRejectedError
		if line != "" || !reread || !errors.As(err, &rejected) {
			return u, err
		}
		reread = false
	}
}

func (m *Manager) checkSSHLocked(ctx context.Context, c *connection, line string, reread bool) (State, error) {
	client := c.ssh.client
	checkCtx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	m.mu.Unlock()
	u, err := checkToken(checkCtx, client, line, reread)
	cancel()
	m.mu.Lock()
	if m.active != c {
		return State{}, errCanceled
	}
	c.cancel = nil
	pasted := line != ""
	if err != nil {
		var rejected *cloudssh.TokenRejectedError
		var unavailable *cloudssh.MineDeckUnavailableError
		switch {
		case pasted && errors.As(err, &rejected):
			if m.secrets.Set(tokenKey(c.id), "") != nil {
				err = errCredentials
			}
		case pasted && errors.As(err, &unavailable) && unavailable.WrongResponse:
			// 协议或服务身份对不上才重贴。端口暂时不通时保留原地址供重试。
			if m.secrets.Set(tokenKey(c.id), "") != nil {
				err = errCredentials
			} else {
				err = &cloudssh.NeedTokenError{Detail: "粘贴的地址无法使用：" + unavailable.Detail}
			}
		}
		return m.sshFailureLocked(c, err), nil
	}

	var relay *cloudrelay.Relay
	relay, err = cloudrelay.StartTunnel(u.Scheme, u.Port, u.Token, client.DialLocal, cloudrelay.Options{
		ParentOrigin: m.parentOrigin,
		DisplayHost:  c.ssh.cfg.Host,
		OnUnauthorized: func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.active == c && c.relay == relay {
				m.sshLostLocked(c, true, pasted)
			}
		},
	})
	if err != nil {
		return m.sshFailureLocked(c, err), nil
	}
	c.relay = relay
	go func() {
		select {
		case <-relay.Done():
			return // 401 恢复可复用 client，不能一直持有旧中转口和令牌。
		case <-client.Done():
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.active == c && c.relay == relay {
			m.sshLostLocked(c, false, pasted)
		}
	}()
	return m.setLocked(c.id, Connected), nil
}

// 断线和中转口 401 共用静默重来的机会（见 silentRetryWindow）。先摘掉旧中转口，延迟到达的另一种通知便会失效。
func (m *Manager) sshLostLocked(c *connection, unauthorized, pasted bool) {
	c.relay.Close()
	c.relay = nil
	used := m.retryUsedLocked(c)
	if unauthorized && (pasted || used) {
		if pasted && m.secrets.Set(tokenKey(c.id), "") != nil {
			m.sshFailureLocked(c, errCredentials)
			return
		}
		m.sshFailureLocked(c, &cloudssh.TokenRejectedError{})
		return
	}
	if used {
		m.sshFailureLocked(c, errDroppedAgain)
		return
	}
	c.retried, c.retriedAt = true, m.now()
	if unauthorized {
		m.setLocked(c.id, Connecting)
		// 中转口在写回 401 前同步通知，不能让 HTTP 处理协程等待读取和核对令牌。
		go func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.active == c {
				m.checkSSHLocked(context.Background(), c, "", false)
			}
		}()
	} else {
		c.ssh.close()
		m.dialSSHLocked(context.Background(), c)
	}
}
