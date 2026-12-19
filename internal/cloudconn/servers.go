package cloudconn

import (
	"errors"
	"slices"

	"minedeck/internal/app"
)

// Forget 断开后清除所有凭据，正在登录的请求也不能把它们写回来。
func (m *Manager) Forget(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.forgetLocked(id)
}

func (m *Manager) forgetLocked(id string) error {
	if _, err := findServer(id); err != nil {
		return err
	}
	if m.active != nil && m.active.id == id {
		m.stopLocked()
	}
	return m.clearCredentialsLocked(id, true)
}

func (m *Manager) clearCredentialsLocked(id string, all bool) error {
	keys := []string{passwordKey(id), sshPasswordKey(id), keyPassKey(id)}
	if all {
		keys = append(keys, sessionKey(id), tokenKey(id))
	}
	var result error
	for _, k := range keys {
		if m.secrets.Set(k, "") != nil {
			result = errCredentials
		}
	}
	return result
}

// DeleteServer 与连接共用同一把锁，清理完凭据到删除列表项之间不能再连。
func (m *Manager) DeleteServer(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.forgetLocked(id); err != nil {
		return err
	}
	if err := app.DeleteCloudServer(id); err != nil {
		return err
	}
	delete(m.states, id)
	return nil
}

// UpdateServer 以校验、规范化后的目标为准。改名或修改公网地址不影响连接。
func (m *Manager) UpdateServer(id string, in app.CloudServerInput) (app.CloudServer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, err := findServer(id)
	if err != nil {
		return app.CloudServer{}, err
	}
	s, err := app.UpdateCloudServer(id, in)
	if err != nil {
		return app.CloudServer{}, err
	}
	changed := old.Method != s.Method || old.URL != s.URL || old.SSHHost != s.SSHHost ||
		old.SSHPort != s.SSHPort || old.SSHUser != s.SSHUser || old.SSHAuth != s.SSHAuth || old.SSHKeyPath != s.SSHKeyPath
	if !changed && (in.RememberPassword == nil || s.RememberPassword) {
		return s, nil
	}
	if m.active != nil && m.active.id == id {
		if changed {
			m.stopLocked()
		} else {
			m.active.remember = false
		}
	}
	if m.clearCredentialsLocked(id, changed) != nil {
		if changed {
			// 清理失败时不能让新目标继承旧凭据。只回退本次更新，保留其他列表项。
			_, err := app.UpdateConfig(func(cfg *app.Config) error {
				for i, cur := range cfg.CloudServers {
					if cur == s {
						cfg.CloudServers = slices.Clone(cfg.CloudServers)
						cfg.CloudServers[i] = old
						return nil
					}
				}
				return app.ErrCloudServerNotFound
			})
			if err == nil {
				return old, errCredentials
			}
		}
		return s, errors.New("云服务器信息已更新，但未能清除本机保存的旧凭据")
	}
	return s, nil
}
