package cloudconn

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/cloudrelay"
	"minedeck/internal/events"
)

const (
	Idle         = "idle"
	Connecting   = "connecting"
	CertUnknown  = "certUnknown"
	CertChanged  = "certChanged"
	NeedPassword = "needPassword"
	BadPassword  = "badPassword"
	RateLimited  = "rateLimited"
	TooOld       = "tooOld"
	Unreachable  = "unreachable"
	Connected    = "connected"
)

// State 是状态查询、连接响应和 cloud.state 事件共用的公开字段。错误说明只用本机文案。
type State struct {
	ID               string    `json:"id"`
	State            string    `json:"state"`
	SeenFingerprint  string    `json:"seenFingerprint,omitempty"`
	SavedFingerprint string    `json:"savedFingerprint,omitempty"`
	RetryAfter       *int64    `json:"retryAfter,omitempty"`
	Message          string    `json:"message"`
	ChangedAt        time.Time `json:"changedAt"`
}

var messages = map[string]string{
	Idle:         "尚未连接",
	Connecting:   "正在连接云服务器",
	CertUnknown:  "首次连接，请核对服务器的证书指纹",
	CertChanged:  "服务器的证书指纹变了，请核实后再连接",
	NeedPassword: "请输入访问密码",
	BadPassword:  "访问密码错误",
	RateLimited:  "登录过于频繁，请稍后再试",
	TooOld:       "远端不支持登录探测，请更新服务器上的 MineDeck",
	Unreachable:  "无法连接云服务器，请检查地址、网络和服务器运行状态",
	Connected:    "已连接",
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
	s.ChangedAt = m.now()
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
	case errors.As(err, &limit):
		seconds := retrySeconds(limit.RetryAfter, m.now())
		s.State, s.RetryAfter = RateLimited, &seconds
	case errors.Is(err, errCredentials):
		s.Message = errCredentials.Error()
	}
	return m.publishLocked(s)
}

func retrySeconds(raw string, now time.Time) int64 {
	raw = strings.TrimSpace(raw)
	if n, err := strconv.ParseUint(raw, 10, 31); err == nil {
		return int64(n)
	}
	if until, err := http.ParseTime(raw); err == nil {
		return max(0, until.Unix()-now.Unix())
	}
	return 0
}
