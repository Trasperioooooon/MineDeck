package tunnel

import "time"

// AutoAction 隧道层自己做的一次操作，交给操作层写一条操作记录（来源 schedule）：跟着实例自动启停隧道，
// 事后在 logs\ops 里查得到「隧道是谁拉起来、谁停掉的」；读 tunnels.json 时给重复的编号换号。和 inst.AutoAction 一个样子。
type AutoAction struct {
	Op    string         // tunnel.start | tunnel.stop | tunnel.renumber
	Actor string         // followActor | renumberActor
	Args  map[string]any // 启停：id、隧道名 tunnel、实例名 inst；换号：renamed、backup、backupSealed、backupSealFailed
	Err   error
	Dur   time.Duration
}

// SetAutoHook 登记自动启停的回调（操作层在启动时注入）。程序启动时读 tunnels.json 换过编号的话，那时回调还没登记，
// 那条记录在这里补交。
func (m *Manager) SetAutoHook(fn func(AutoAction)) {
	m.autoMu.Lock()
	m.autoHook = fn
	m.autoMu.Unlock()
	m.flushNotes()
}

func (m *Manager) noteAuto(a AutoAction) {
	m.autoMu.Lock()
	fn := m.autoHook
	m.autoMu.Unlock()
	if fn != nil {
		fn(a)
	}
}

// noteSoon 同 noteAuto，但不在调用方手里调回调：读 tunnels.json（load）、保存（save）时可能持着 m.mu，
// 程序启动时（NewManager）操作层又还没登记回调。先排队，回调在就另起一个 goroutine 交出去，不在就等 SetAutoHook 时补交。
func (m *Manager) noteSoon(a AutoAction) {
	m.autoMu.Lock()
	m.pending = append(m.pending, a)
	ready := m.autoHook != nil
	m.autoMu.Unlock()
	if ready {
		go m.flushNotes()
	}
}

// flushNotes 把排着队的操作记录交给回调；回调还没登记时留着不动。
func (m *Manager) flushNotes() {
	m.autoMu.Lock()
	fn, notes := m.autoHook, m.pending
	if fn != nil {
		m.pending = nil
	}
	m.autoMu.Unlock()
	if fn == nil {
		return
	}
	for _, a := range notes {
		fn(a)
	}
}

// SetInstanceConsole 登记往服务器控制台写一句的办法（操作层在启动时注入）。
func (m *Manager) SetInstanceConsole(fn func(instance, line string)) {
	m.autoMu.Lock()
	m.instSay = fn
	m.autoMu.Unlock()
}

func (m *Manager) sayToInstance(instance, line string) {
	m.autoMu.Lock()
	fn := m.instSay
	m.autoMu.Unlock()
	if fn != nil {
		fn(instance, line)
	}
}
