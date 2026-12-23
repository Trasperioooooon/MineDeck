package cloudconn

import (
	"errors"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/cloudrelay"
	"minedeck/internal/cloudssh"
	"minedeck/internal/events"
)

const (
	Idle               = "idle"
	Connecting         = "connecting"
	CertUnknown        = "certUnknown"
	CertChanged        = "certChanged"
	NeedPassword       = "needPassword"
	BadPassword        = "badPassword"
	RateLimited        = "rateLimited"
	TooOld             = "tooOld"
	Unreachable        = "unreachable"
	Connected          = "connected"
	HostKeyUnknown     = "hostKeyUnknown"
	HostKeyChanged     = "hostKeyChanged"
	NeedSSHPassword    = "needSSHPassword"
	NeedKeyPassphrase  = "needKeyPassphrase"
	BadKeyPassphrase   = "badKeyPassphrase"
	SSHAuthFailed      = "sshAuthFailed"
	KeyError           = "keyError"
	NeedToken          = "needToken"
	ForwardingDisabled = "forwardingDisabled"
)

// State 是状态查询、连接响应和 cloud.state 事件共用的公开字段。错误说明只用本机文案。
type State struct {
	ID               string    `json:"id"`
	State            string    `json:"state"`
	SeenFingerprint  string    `json:"seenFingerprint,omitempty"`
	SavedFingerprint string    `json:"savedFingerprint,omitempty"`
	SeenHostKey      string    `json:"seenHostKey,omitempty"`
	SavedHostKey     string    `json:"savedHostKey,omitempty"`
	Detail           string    `json:"detail,omitempty"`
	Command          string    `json:"command,omitempty"`
	RetryAfter       *int64    `json:"retryAfter,omitempty"`
	Message          string    `json:"message"`
	ChangedAt        time.Time `json:"changedAt"`
}

var messages = map[string]string{
	Idle:               "尚未连接",
	Connecting:         "正在连接云服务器",
	CertUnknown:        "首次连接，请核对服务器的证书指纹",
	CertChanged:        "服务器的证书指纹已变更，请核实后再连接",
	NeedPassword:       "请输入访问密码",
	BadPassword:        "访问密码错误",
	RateLimited:        "登录过于频繁，请稍后再试",
	TooOld:             "服务器上的 MineDeck 不支持登录探测，请先更新",
	Unreachable:        "无法连接云服务器，请检查地址、网络及服务器运行状态",
	Connected:          "已连接",
	HostKeyUnknown:     "首次连接，请核对 SSH 主机密钥",
	HostKeyChanged:     "SSH 主机密钥已变更，请核实后再连接",
	NeedSSHPassword:    "请输入 SSH 密码",
	NeedKeyPassphrase:  "请输入私钥口令",
	BadKeyPassphrase:   "私钥口令错误",
	SSHAuthFailed:      "服务器拒绝了 SSH 认证",
	KeyError:           "SSH 私钥无法使用",
	NeedToken:          "无法读取本机令牌，请粘贴服务器上的 MineDeck 本机地址",
	ForwardingDisabled: "服务器禁止了 SSH 端口转发",
}

// Status 按列表顺序返回快照。倒计时从上次状态变化起算，读状态不重置计时。
func (m *Manager) Status() []State {
	m.mu.Lock()
	defer m.mu.Unlock()
	servers := app.ListCloudServers()
	out := make([]State, 0, len(servers))
	now := m.now()
	for _, server := range servers {
		s, ok := m.states[server.ID]
		if !ok {
			s = State{ID: server.ID, State: Idle, Message: messages[Idle], ChangedAt: now}
			m.states[server.ID] = s
		}
		out = append(out, s.snapshot(now))
	}
	return out
}

func (s State) snapshot(now time.Time) State {
	if s.RetryAfter != nil {
		remaining := max(0, *s.RetryAfter-int64(max(0, now.Sub(s.ChangedAt))/time.Second))
		s.RetryAfter = &remaining
	}
	return s
}

func (m *Manager) setLocked(id, state string) State {
	return m.publishLocked(State{ID: id, State: state})
}

func (m *Manager) publishLocked(s State) State {
	s.Detail = cloudssh.LimitDetail(s.Detail)
	s.ChangedAt = m.now()
	if c := m.active; c != nil && c.id == s.ID && c.ssh != nil {
		if s.State == Connecting {
			s.Message = "正在建立 SSH 连接、读取本机令牌并打开管理页"
		}
		if prev := m.states[s.ID].ChangedAt; !s.ChangedAt.After(prev) {
			s.ChangedAt = prev.Add(time.Nanosecond)
		}
	}
	if s.Message == "" {
		s.Message = messages[s.State]
	}
	m.states[s.ID] = s
	data := map[string]any{"id": s.ID, "state": s.State, "message": s.Message, "changedAt": s.ChangedAt}
	if s.SeenFingerprint != "" {
		data["seenFingerprint"] = s.SeenFingerprint
	}
	if s.SavedFingerprint != "" {
		data["savedFingerprint"] = s.SavedFingerprint
	}
	if s.RetryAfter != nil {
		data["retryAfter"] = *s.RetryAfter
	}
	if s.SeenHostKey != "" {
		data["seenHostKey"] = s.SeenHostKey
	}
	if s.SavedHostKey != "" {
		data["savedHostKey"] = s.SavedHostKey
	}
	if s.Detail != "" {
		data["detail"] = s.Detail
	}
	if s.Command != "" {
		data["command"] = s.Command
	}
	events.Publish("cloud.state", data)
	return s.snapshot(s.ChangedAt)
}

func (m *Manager) failureLocked(c *connection, err error, password string) State {
	if c.retried {
		return m.setLocked(c.id, NeedPassword)
	}
	var unknown *cloudrelay.UnknownCertError
	var changed *cloudrelay.CertChangedError
	var limit *cloudrelay.RateLimitedError
	s := State{ID: c.id, State: Unreachable}
	switch {
	case errors.As(err, &unknown):
		s.State, s.SeenFingerprint = CertUnknown, unknown.Fingerprint
		c.pendingPassword = password
	case errors.As(err, &changed):
		s.State, s.SeenFingerprint, s.SavedFingerprint = CertChanged, changed.Actual, changed.Expected
		c.pendingPassword = password
	case errors.Is(err, cloudrelay.ErrUnsupportedProbe):
		s.State = TooOld
	case errors.Is(err, cloudrelay.ErrBadPassword):
		s.State = BadPassword
		var bad *cloudrelay.BadPasswordError
		if errors.As(err, &bad) {
			if seconds, ok := cloudrelay.ParseRetryAfter(bad.RetryAfter, m.now()); ok {
				s.RetryAfter = &seconds
			}
		}
	case errors.As(err, &limit):
		seconds := retrySeconds(limit.RetryAfter, m.now())
		s.State, s.RetryAfter = RateLimited, &seconds
	case errors.Is(err, errCredentials):
		s.Message = errCredentials.Error()
	}
	return m.publishLocked(s)
}

func retrySeconds(raw string, now time.Time) int64 {
	seconds, _ := cloudrelay.ParseRetryAfter(raw, now)
	return seconds
}

const pasteCommand = "sudo -u minedeck minedeck url"

// statusCommand：SSH 连上了、MineDeck 却不通时，让用户在服务器上看服务状态的命令（12-19 真机：原来只提示放行 22 端口，SSH 明明是通的）
const statusCommand = "sudo systemctl status minedeck"

func (m *Manager) sshFailureLocked(c *connection, err error) State {
	// 等待手贴时也关掉通道。只在等待用户确认或粘贴时保留这次认证输入。
	c.ssh.close()
	s := State{ID: c.id, State: Unreachable}
	switch e := err.(type) {
	case *cloudssh.HostKeyUnknownError:
		s.State, s.SeenHostKey = HostKeyUnknown, e.SeenHostKey
	case *cloudssh.HostKeyChangedError:
		s.State, s.SeenHostKey, s.SavedHostKey = HostKeyChanged, e.SeenHostKey, e.SavedHostKey
	case *cloudssh.NeedSSHPasswordError:
		s.State = NeedSSHPassword
	case *cloudssh.NeedKeyPassphraseError:
		s.State = NeedKeyPassphrase
	case *cloudssh.BadKeyPassphraseError:
		s.State = BadKeyPassphrase
	case *cloudssh.SSHAuthFailedError:
		s.State, s.Detail = SSHAuthFailed, e.Detail
	case *cloudssh.KeyError:
		s.State, s.Detail = KeyError, e.Detail
	case *cloudssh.NeedTokenError:
		s.State, s.Detail, s.Command = NeedToken, e.Detail, pasteCommand
	case *cloudssh.TokenRejectedError:
		s.State, s.Detail, s.Command = NeedToken, e.Error(), pasteCommand
	case *cloudssh.ForwardingDisabledError:
		s.State, s.Detail = ForwardingDisabled, e.Detail
	case *cloudssh.MineDeckUnavailableError:
		s.Message, s.Detail, s.Command = "SSH 已连接，但服务器上的 MineDeck 未运行或端口有误", e.Detail, statusCommand
	case *cloudssh.SSHUnreachableError:
		s.Message, s.Detail = "无法连接 SSH，请检查主机和端口", e.Detail
		if c.retried {
			s.Message = "SSH 连接已断开，自动重连失败"
		}
	default:
		if err == errCredentials || err == errHostKey || err == errDroppedAgain {
			s.Message = err.Error()
		}
	}
	if s.State != HostKeyUnknown && s.State != HostKeyChanged && s.State != NeedToken {
		c.ssh.clearSecret()
	}
	return m.publishLocked(s)
}
