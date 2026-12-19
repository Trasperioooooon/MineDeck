package cloudconn

import (
	"errors"

	"minedeck/internal/app"
)

// Forget 断开后清除两项凭据，正在登录的请求也不能把它们写回来。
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
	sessionErr := m.secrets.Set(sessionKey(id), "")
	passwordErr := m.secrets.Set(passwordKey(id), "")
	if sessionErr != nil || passwordErr != nil {
		return errCredentials
	}
	return nil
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
	var sessionErr, passwordErr error
	// 网址或连法变了，会话和记住的密码一起作废（主控 12-19 改）：新地址可能是 http、也可能打错了主机，
	// 记住的密码不能不经用户再输一次就发过去。只改名、改公网地址不影响连接和凭据。
	if old.Method != s.Method || old.URL != s.URL {
		if m.active != nil && m.active.id == id {
			m.stopLocked()
		}
		sessionErr = m.secrets.Set(sessionKey(id), "")
		passwordErr = m.secrets.Set(passwordKey(id), "")
	}
	if in.RememberPassword != nil && !s.RememberPassword {
		if m.active != nil && m.active.id == id {
			m.active.remember = false
		}
		if err := m.secrets.Set(passwordKey(id), ""); err != nil {
			passwordErr = err
		}
	}
	if sessionErr != nil || passwordErr != nil {
		return s, errors.New("云服务器信息已更新，但未能清除本机保存的旧凭据")
	}
	return s, nil
}
