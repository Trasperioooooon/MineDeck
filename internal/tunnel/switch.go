package tunnel

import (
	"errors"

	"minedeck/internal/msg"
)

// Switch 保存试连前的配置和进程。只在管理器锁内比较快照，网络操作不占锁。
type Switch struct {
	taskID string
	m      *Manager
	old    []switchSnapshot
	target *Tunnel
	before Tunnel
	run    *runState
	stop   *followEvent // 保留试连目标之后、进程启动之前到达的停服通知
}

type switchSnapshot struct {
	t     *Tunnel
	saved Tunnel
	run   *runState
}

var errSwitchChanged = msg.With(errors.New("切换期间隧道配置或绑定已被修改，已中止切换并保留原隧道，请刷新后重试"), "detail.address.changed", nil)
var errSwitchBusy = errors.New("当前隧道或服务器正在切换隧道，请等待完成")

// ErrSwitchPending 只有明确重试切换才能启用目标，防止两条游戏隧道同时启动。
var ErrSwitchPending = errors.New("该隧道上次切换未完成，请在服务器的「联机」页重试切换")

// clearStaleSwitches 在读入和保存时统一清除失效的重试来源。仅在列表中隐藏会导致
// 试连时配置快照永远不同，原隧道重新绑定后还会错误恢复上次的重试关系。
func (m *Manager) clearStaleSwitches() map[*Tunnel]string {
	var removed map[*Tunnel]string
	for _, t := range m.tunnels {
		if t.SwitchFrom == "" {
			continue
		}
		old := m.get(t.SwitchFrom)
		if old != nil && old.Provider == "custom" && !old.IsVoice() && t.Provider != "custom" && !t.IsVoice() && t.Bound != "" && t.Bound == old.Bound {
			continue
		}
		if removed == nil {
			removed = make(map[*Tunnel]string)
		}
		removed[t] = t.SwitchFrom
		t.SwitchFrom = ""
	}
	return removed
}

// 匹配列表返回的配置。公网地址会在连接后刷新，凭据不出管理器。
func matchesSwitch(t *Tunnel, expected Status) bool {
	if t == nil {
		return false
	}
	now := *t
	now.Credential = ""
	if now.Purpose == "" {
		now.Purpose = PurposeGame
	}
	return sameConfig(now, expected.Tunnel)
}

// 原进程可能在等平台或试连期间退出。只拒绝另一轮启动、试连或替代进程。
func (m *Manager) switchRunMatches(id string, run *runState) bool {
	current := m.running[id]
	return m.starting[id] == nil && m.trials[id] == nil && (current == nil || current == run)
}

// PrepareSwitch 为试连保留目标。old 的第一项是原游戏隧道，其余是随它解绑的语音隧道。
// 新建、导入的目标先不绑定，核对后才将绑定和重试关系一同保存。改选目标时仅解绑
// 上次失败的记录，不删除本机或平台上的隧道。
func (m *Manager) PrepareSwitch(taskID string, old []Status, next Status, localPort, remotePort int, replace *Status) (*Switch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.retryLoad(); err != nil {
		return nil, err
	}
	t := m.get(next.ID)
	if len(old) == 0 || old[0].Bound == "" || old[0].SwitchFrom != "" || !matchesSwitch(t, next) || t.IsVoice() || m.busyLocked(next.ID) != nil {
		return nil, errSwitchChanged
	}
	game := old[0]
	if (game.Provider == "custom") == (t.Provider == "custom") ||
		t.Bound != "" && (t.Bound != game.Bound || t.Provider != "custom" && t.SwitchFrom != game.ID) {
		return nil, errSwitchChanged
	}
	x := &Switch{taskID: taskID, m: m, target: t, before: *t}
	for i, st := range old {
		prev := m.get(st.ID)
		rs := m.running[st.ID]
		if !matchesSwitch(prev, st) || prev.Bound != game.Bound || prev.IsVoice() != (i > 0) || prev.ID == t.ID ||
			(!st.Running && rs != nil) || !m.switchRunMatches(st.ID, rs) {
			return nil, errSwitchChanged
		}
		x.old = append(x.old, switchSnapshot{prev, *prev, rs})
	}
	var prior *Tunnel
	if replace != nil {
		prior = m.get(replace.ID)
		if !matchesSwitch(prior, *replace) || prior == t || prior.SwitchFrom != game.ID || prior.Bound != game.Bound || m.busyLocked(prior.ID) != nil {
			return nil, errSwitchChanged
		}
	}
	for _, other := range m.tunnels {
		if other.Bound == game.Bound && !other.IsVoice() && other.ID != game.ID && other != t && other != prior {
			return nil, errSwitchChanged
		}
	}
	// 试连失败后保留本次目标及其重试关系。已有的自建隧道仍恢复原端口。
	x.before.Bound = game.Bound
	if t.Provider != "custom" {
		x.before.SwitchFrom = game.ID
	}
	prepared := x.before
	prepared.AutoStart = false
	if t.Provider == "custom" {
		prepared.LocalPort, prepared.RemotePort = localPort, remotePort
		if err := validate(&prepared); err != nil {
			return nil, err
		}
		if err := checkGuardPort(&prepared, m.guardPort); err != nil {
			return nil, err
		}
	}
	return x.reserveLocked(prepared, prior)
}

// ResumeSwitchVoice 在游戏隧道切换成功后联动原来共用端口的自建语音隧道。
// 不改运行中的其他入口。试连期间仍保留配置，失败时只恢复语音自己的改动。
func (m *Manager) ResumeSwitchVoice(taskID string, st Status, remotePort int) error {
	m.mu.Lock()
	t := m.get(st.ID)
	if !matchesSwitch(t, st) || !t.IsVoice() || !t.UsesGlobalFrps() || t.Bound == "" || m.busyLocked(st.ID) != nil {
		m.mu.Unlock()
		return errSwitchChanged
	}
	prepared := *t
	prepared.RemotePort, prepared.AutoStart = remotePort, false
	if err := validate(&prepared); err != nil {
		m.mu.Unlock()
		return err
	}
	x := &Switch{m: m, taskID: taskID, target: t, before: *t}
	_, err := x.reserveLocked(prepared, nil)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	if err = x.Start(); err == nil {
		err = x.Commit()
	}
	if err != nil {
		return errors.Join(err, x.Abort())
	}
	return nil
}

func (x *Switch) reserveLocked(prepared Tunnel, prior *Tunnel) (*Switch, error) {
	m, t := x.m, x.target
	if prepared != *t || prior != nil {
		var restore Tunnel
		if prior != nil {
			restore = *prior
			prior.Bound, prior.SwitchFrom, prior.AutoStart = "", "", false
		}
		prev := *t
		*t = prepared
		if err := m.save(); err != nil {
			*t = prev
			if prior != nil {
				*prior = restore
			}
			return nil, err
		}
	}
	if m.trials == nil {
		m.trials = make(map[string]*Switch)
	}
	m.trials[t.ID] = x
	return x, nil
}

func (x *Switch) followsAfterCommit() bool {
	return x.before.Provider == "custom" || x.before.AutoStart
}

// 试连时暂时禁用自动启动，以免和任务重复拉起。停服则按接管后的设置处理。
func (m *Manager) followsStopLocked(t *Tunnel) bool {
	return t.AutoStart || (m.trials[t.ID] != nil && m.trials[t.ID].followsAfterCommit())
}

// Start 试连只启动新进程，原有绑定和进程等 Commit 确认新映射可用后再处理。
func (x *Switch) Start() error {
	return x.m.start(x.before.ID, "启动失败：", nil, x)
}

// Commit 在同一份 tunnels.json 里完成全部绑定变更。保存失败时，旧进程尚未被停止。
func (x *Switch) Commit() error {
	m := x.m
	m.mu.Lock()
	if err := x.commitLocked(); err != nil {
		m.mu.Unlock()
		return err
	}
	var stops []switchSnapshot
	for _, o := range x.old {
		if o.run != nil && m.running[o.saved.ID] == o.run && !o.run.stopped {
			o.run.stopped = true
			stops = append(stops, o)
		}
	}
	delete(m.trials, x.before.ID)
	m.mu.Unlock()
	for _, o := range stops {
		m.terminateRun(o.saved.ID, o.run)
	}
	return nil
}

// PendingStops 列出提交后仍未退出的原进程，另行启动的同名进程不计入。
func (x *Switch) PendingStops() []string {
	m := x.m
	m.mu.Lock()
	defer m.mu.Unlock()
	var names []string
	for _, o := range x.old {
		if o.run != nil && m.running[o.saved.ID] == o.run {
			names = append(names, o.saved.Name)
		}
	}
	return names
}

func (x *Switch) commitLocked() error {
	m := x.m
	id := x.before.ID
	if x.stop != nil && m.followEvents[x.stop.instance] == x.stop {
		return errStartStopped
	}
	if m.trials[id] != x || x.run == nil || m.running[id] != x.run || x.run.stopped || (!x.target.IsVoice() && !x.run.online) {
		return errSwitchChanged
	}
	// 试连期间另一个入口新绑定的游戏隧道不能一起留在原实例上。
	if !x.target.IsVoice() {
		for _, t := range m.tunnels {
			if t.Bound == x.target.Bound && !t.IsVoice() && t != x.target && t != x.old[0].t {
				return errSwitchChanged
			}
		}
	}
	for _, o := range x.old {
		if m.get(o.saved.ID) != o.t || !sameConfig(*o.t, o.saved) || !m.switchRunMatches(o.saved.ID, o.run) {
			return errSwitchChanged
		}
	}
	for _, o := range x.old {
		o.t.Bound, o.t.AutoStart, o.t.SwitchFrom = "", false, ""
	}
	prev := *x.target
	x.target.AutoStart = x.followsAfterCommit()
	x.target.SwitchFrom = ""
	if err := m.save(); err != nil {
		*x.target = prev
		for _, o := range x.old {
			o.t.Bound, o.t.AutoStart, o.t.SwitchFrom = o.saved.Bound, o.saved.AutoStart, o.saved.SwitchFrom
		}
		return err
	}
	return nil
}

// Abort 只停止本次试连，保留已有的平台记录。外部已另行启动时不覆盖其配置。
func (x *Switch) Abort() error {
	m := x.m
	id := x.before.ID
	m.mu.Lock()
	if m.trials[id] != x {
		m.mu.Unlock()
		return nil
	}
	if run := m.running[id]; run != nil && run == x.run {
		run.stopped = true
		m.mu.Unlock()
		m.terminateRun(id, run)
		m.mu.Lock()
	}
	defer m.mu.Unlock()
	delete(m.trials, id)
	if m.busyLocked(id) != nil {
		return errors.New("隧道运行状态或绑定已改变")
	}
	if sameConfig(x.before, *x.target) {
		return nil
	}
	current := *x.target
	*x.target = x.before
	if err := m.save(); err != nil {
		*x.target = current
		return err
	}
	return nil
}
