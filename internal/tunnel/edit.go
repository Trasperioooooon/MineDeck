package tunnel

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"minedeck/internal/events"
)

// Add 新增隧道配置。
func (m *Manager) Add(t Tunnel) (*Tunnel, error) {
	t.SwitchFrom = "" // 只有切换任务可以建立重试关联
	if err := validate(&t); err != nil {
		return nil, err
	}
	if err := checkProxyID(&t, nil); err != nil {
		return nil, err
	}
	// tunnels.json 没读成时先拦下，避免 Seal 在目录缺失时触盘或白做加密。
	if err := m.LoadErr(); err != nil {
		return nil, err
	}
	sealed, err := m.sealCredential(t.Credential)
	if err != nil {
		return nil, fmt.Errorf("凭据：%w", err)
	}
	t.Credential = sealed
	m.mu.Lock()
	defer m.mu.Unlock()
	// tunnels.json 没读成：先于改内存挡下（编号、列表都不动），不然这一条存下去就把原文件盖掉了
	if err := m.retryLoad(); err != nil {
		return nil, err
	}
	if err := checkGuardPort(&t, m.guardPort); err != nil {
		return nil, err
	}
	if err := m.checkProxyWriteLocked(t); err != nil {
		return nil, err
	}
	if err := m.checkDupNameLocked(t.Name, ""); err != nil {
		return nil, err
	}
	prev := m.tunnels
	m.seq++
	t.ID = "tun" + strconv.Itoa(m.seq)
	nt := &t
	m.tunnels = append(m.tunnels, nt)
	if err := m.save(); err != nil {
		// 写不进磁盘就当没加过：编号也退回去。这个编号还没交给过任何人（报的是失败），下次新增再用不会撞上
		m.tunnels, m.seq = prev, m.seq-1
		return nil, err
	}
	resp := *nt
	resp.Credential = "" // 响应不回显凭据
	return &resp, nil
}

// UpdateOpts 修改隧道时的附加要求。它不是隧道配置的一部分，不存盘。
type UpdateOpts struct {
	// ClearCredential 删掉存着的凭据，之后启动不带凭据。要明说，不能靠凭据留空来猜：留空表示「不改」。
	// 只有自定义 frps 能这样（frps 可以不设 token）；OpenFrp、樱花穿透启动时必须带凭据，validate 也要求填。
	ClearCredential bool
}

// Patch 修改隧道时只带要改的项：nil 表示不改，沿用存着的那份。
// 两个窗口同时开着同一条隧道时，以前「编辑」把整份配置带回去，后存的一边就把另一边刚存的改动（比如刚打开的跟随启动）
// 改回原样；现在界面只发自己改了的项（2026-11-17）。
// 没有公网地址：那是运行中从 frpc 的输出里记下的，不是配置，修改时始终留着存着的那个。
type Patch struct {
	Provider   *string `json:"provider"`
	Name       *string `json:"name"`
	Credential *string `json:"credential"` // 不给或留空表示不改（列表接口不回显凭据）
	ProxyID    *string `json:"proxyId"`
	ServerAddr *string `json:"serverAddr"`
	ServerPort *int    `json:"serverPort"`
	RemotePort *int    `json:"remotePort"`
	LocalIP    *string `json:"localIp"`
	LocalPort  *int    `json:"localPort"`
	Bound      *string `json:"boundInstance"`
	AutoStart  *bool   `json:"autoStart"`
	Purpose    *string `json:"purpose"`
	Proto      *string `json:"proto"`
}

// mergeInto 把给了的项合到 t（存着的那份的副本）上。凭据换成这次填的明文（没填是空，表示沿用），
// 和 UpdateOpt 收到的整份配置一个样子，后面的检查才能共用。
func (p Patch) mergeInto(t Tunnel, cred string) Tunnel {
	set := func(dst, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	setInt := func(dst, v *int) {
		if v != nil {
			*dst = *v
		}
	}
	set(&t.Provider, p.Provider)
	set(&t.Name, p.Name)
	set(&t.ProxyID, p.ProxyID)
	set(&t.ServerAddr, p.ServerAddr)
	setInt(&t.ServerPort, p.ServerPort)
	setInt(&t.RemotePort, p.RemotePort)
	set(&t.LocalIP, p.LocalIP)
	setInt(&t.LocalPort, p.LocalPort)
	set(&t.Bound, p.Bound)
	if p.AutoStart != nil {
		t.AutoStart = *p.AutoStart
	}
	set(&t.Purpose, p.Purpose)
	set(&t.Proto, p.Proto)
	t.Credential = cred
	return t
}

// Update 更新隧道配置（运行中不可改）。凭据留空表示不改。
func (m *Manager) Update(id string, t Tunnel) error { return m.UpdateOpt(id, t, UpdateOpts{}) }

// UpdateOpt 同 Update，另带附加要求（比如清除凭据）。整份替换：没带的项按零值存（公网地址也取 t 里的）。
// 界面和操作层现在走 PatchOpt；这里留给整份替换的调用方，检查和写盘与 PatchOpt 共用 checkEdit、replaceLocked。
func (m *Manager) UpdateOpt(id string, t Tunnel, opt UpdateOpts) error {
	// 整份配置在拿锁前就能查完：报错的先后和以前一样（填错了先报填错，再看隧道在不在、是不是在运行）
	if err := checkEdit(&t, opt); err != nil {
		return err
	}
	if err := m.LoadErr(); err != nil {
		return err
	}
	sealed, err := m.sealCredential(t.Credential)
	if err != nil {
		return fmt.Errorf("凭据：%w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.retryLoad(); err != nil { // 没读成时列表是空的，不能报成「隧道不存在」
		return err
	}
	return m.replaceLocked(id, t, sealed, opt)
}

// PatchOpt 只改 p 里给了的项，其余沿用存着的配置（公网地址始终留着）；opt 同 UpdateOpt。
// 合并在 m.mu 里做：拿锁以后再取存着的那份，两个窗口先后保存，后一个合在前一个存下的结果上，不会把它改回去。
// 合好以后的检查和写盘和 UpdateOpt 是同一段（checkEdit、replaceLocked）。
func (m *Manager) PatchOpt(id string, p Patch, opt UpdateOpts) error {
	if err := m.LoadErr(); err != nil {
		return err
	}
	// 凭据在拿锁前加密（加密可能耗时，不占着锁）。先去掉前后空白：UpdateOpt 那边是 validateKeep 修剪过以后才加密的
	cred := ""
	if p.Credential != nil {
		cred = strings.TrimSpace(*p.Credential)
	}
	sealed, err := m.sealCredential(cred)
	if err != nil {
		return fmt.Errorf("凭据：%w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.retryLoad(); err != nil { // 没读成时列表是空的，不能报成「隧道不存在」
		return err
	}
	old := m.get(id)
	if old == nil {
		return fmt.Errorf("隧道不存在")
	}
	t := p.mergeInto(*old, cred)
	// 「清凭据只许自定义 frps」、validateKeep 这些要看合好以后的整份：只发 {clearCredential:true} 时，服务商是存着的那个
	if err := checkEdit(&t, opt); err != nil {
		return err
	}
	return m.replaceLocked(id, t, sealed, opt)
}

// BindActive 在不重启运行中 frpc 的前提下，更新隧道的绑定实例与跟随启动标记（C9 隧道原子迁移）。
// 若隧道当前在线且已有公网地址，保存后重新发布 tunnel.up 事件，供音乐共享等联动模块即时同步（如 voice_host）。
func (m *Manager) BindActive(id, bound string, autoStart *bool) error {
	bound = strings.TrimSpace(bound)
	if utf8.RuneCountInString(bound) > 100 {
		return fmt.Errorf("服务器名称太长")
	}
	m.mu.Lock()
	if err := m.retryLoad(); err != nil {
		m.mu.Unlock()
		return err
	}
	t := m.get(id)
	if t == nil {
		m.mu.Unlock()
		return fmt.Errorf("隧道不存在")
	}
	if m.trials[id] != nil {
		m.mu.Unlock()
		return errSwitchBusy
	}
	if t.SwitchFrom != "" && t.Bound == bound && autoStart != nil && *autoStart {
		m.mu.Unlock()
		return ErrSwitchPending
	}
	prev := *t
	if t.Bound != bound {
		t.SwitchFrom = ""
	}
	t.Bound = bound
	if autoStart != nil {
		t.AutoStart = *autoStart
	}
	if err := m.save(); err != nil {
		*t = prev
		m.mu.Unlock()
		return err
	}
	rs := m.running[id]
	online := rs != nil && rs.online
	name, addr := t.Name, t.PublicAddr
	m.mu.Unlock()

	if online && addr != "" && bound != "" {
		events.Publish("tunnel.up", map[string]any{"tunnel": name, "id": id, "addr": addr})
	}
	return nil
}

// SetAutoStart 在不重启运行中 frpc、也不改动绑定实例的前提下，仅更新隧道的跟随启动标记并落盘。
func (m *Manager) SetAutoStart(id string, autoStart bool) error {
	m.mu.Lock()
	if err := m.retryLoad(); err != nil {
		m.mu.Unlock()
		return err
	}
	t := m.get(id)
	if t == nil {
		m.mu.Unlock()
		return fmt.Errorf("隧道不存在")
	}
	if m.trials[id] != nil {
		m.mu.Unlock()
		return errSwitchBusy
	}
	if t.SwitchFrom != "" && autoStart {
		m.mu.Unlock()
		return ErrSwitchPending
	}
	prevAuto := t.AutoStart
	t.AutoStart = autoStart
	if err := m.save(); err != nil {
		t.AutoStart = prevAuto
		m.mu.Unlock()
		return err
	}
	m.mu.Unlock()
	return nil
}

// checkEdit 修改隧道时对新的整份配置的检查（不看 Manager 的状态；顺手规范化 t：去空格、补默认的用途和协议）。
// UpdateOpt 在拿锁前查，PatchOpt 合好以后在锁里查。
func checkEdit(t *Tunnel, opt UpdateOpts) error {
	if opt.ClearCredential {
		// 先于 validate 查：服务商的隧道凭据留空时 validate 只会说「请填写凭据」，说不清为什么不能清
		if t.Provider != "custom" {
			return fmt.Errorf("只有自定义 frps 的隧道能清除凭据，OpenFrp 和樱花穿透启动时必须带凭据")
		}
		if strings.TrimSpace(t.Credential) != "" {
			return fmt.Errorf("要清除凭据，就不要同时填新的凭据")
		}
	}
	// 凭据留空表示不改（列表接口不回显凭据，界面上的「编辑」只改名称、绑定和跟随，手里没有凭据）。
	// OpenFrp、樱花穿透启动时必须带凭据，validate 本来要求填：这里先按「沿用存着的那份」查其余各项，
	// 存着的那份有没有、能不能带过去，拿锁找到旧配置以后再查（以前这两家的隧道只要不重填凭据，什么都改不了）
	keep := !opt.ClearCredential && strings.TrimSpace(t.Credential) == ""
	return validateKeep(t, keep)
}

// replaceLocked 用查过的整份配置 t 换掉存着的那份，调用方持有 m.mu、已经 retryLoad 过。sealed 是这次填的凭据的密文
// （没填是空）。网页端口、运行中、正在启动、凭据能不能沿用这几道在这里查，写不进磁盘就退回。
func (m *Manager) replaceLocked(id string, t Tunnel, sealed string, opt UpdateOpts) error {
	if m.trials[id] != nil {
		return errSwitchBusy
	}
	if err := checkGuardPort(&t, m.guardPort); err != nil {
		return err
	}
	if m.running[id] != nil {
		return fmt.Errorf("请先停止隧道再修改")
	}
	if m.starting[id] != nil { // 启动拿的是改之前的那份：这时候改，存下的和实际跑起来的就对不上了（见 errStarting）
		return errStarting("改")
	}
	old := m.get(id)
	if old == nil {
		return fmt.Errorf("隧道不存在")
	}
	if err := checkProxyID(&t, old); err != nil {
		return err
	}
	if err := m.checkProxyWriteLocked(t); err != nil {
		return err
	}
	// 平台上的名字、节点跟着平台隧道编号走：换了服务商或编号，记着的那几项就不是这条的了
	if t.Provider != old.Provider || t.ProxyID != old.ProxyID {
		t.PlatformName, t.NodeID, t.NodeName = "", 0, ""
	}
	t.ID = id
	t.SwitchFrom = ""
	if t.Bound == old.Bound && t.Provider == old.Provider && t.ProxyID == old.ProxyID && !t.IsVoice() {
		t.SwitchFrom = old.SwitchFrom
		if t.SwitchFrom != "" && t.AutoStart {
			return ErrSwitchPending
		}
	}
	fixed := false // 换掉了存着的凭据：解不开的标记要清掉。等写进磁盘以后再清，写不进去时这条隧道仍是解不开的那份凭据
	if t.UsesGlobalFrps() {
		// 改用全局设置里的 frps 服务端：不保留单条隧道自己的凭据，启动时读全局设置
		t.Credential = ""
		fixed = true
	} else if opt.ClearCredential {
		// 明说了不要凭据：换了地址、端口也放行（没有凭据可带走）。存着的密文只在 tunnels.json 和内存里这一份，
		// 下面 save 写回去就没了；frpc 的配置文件里从来只有模板，下次启动时重写，不带 auth.token
		t.Credential = ""
		fixed = true // 解不开的凭据也一起清掉，这条隧道又能启动了
	} else if sealed == "" {
		// 凭据留空表示不修改（列表接口不回显凭据）。但换了服务商，或者自定义 frps 换了地址、端口，要重新填：
		// 不然留着的凭据会被带到新的服务器上去。局域网登录的人读不到凭据，却能改隧道，
		// 改个地址就能把令牌送到自己的服务器（v3.1.0 正式版前检查 B-5）。
		// 以前存下的地址没去空格和方括号，按同样的写法比
		if old.Credential != "" && (t.Provider != old.Provider ||
			(t.Provider == "custom" && (t.ServerAddr != normServerAddr(old.ServerAddr) || t.ServerPort != old.ServerPort))) {
			return fmt.Errorf("换了服务商或 frps 地址、端口，要重新填一次凭据")
		}
		// 没有存着的凭据可沿用（原来是不带 token 的自定义 frps，现在改成了要凭据的服务商）：和新增时一样要填
		if old.Credential == "" && needsCredential(t.Provider) {
			return errNeedCredential
		}
		t.Credential = old.Credential
	} else {
		t.Credential = sealed
		fixed = true
	}
	if !strings.EqualFold(strings.TrimSpace(old.Name), t.Name) {
		if err := m.checkDupNameLocked(t.Name, id); err != nil {
			return err
		}
	}
	// 原地改（运行中的 frpc 那边拿的是这个指针），写不进磁盘就把旧内容放回去
	prev := *old
	*old = t
	if err := m.save(); err != nil {
		*old = prev
		return err
	}
	if fixed {
		delete(m.broken, id)
	}
	return nil
}

type proxyRef struct {
	provider string
	id       int
}

var errProxyDeleting = errors.New("这条隧道正在从平台删除，请稍后再试")

func (m *Manager) checkProxyWriteLocked(t Tunnel) error {
	if id, ok := ParseProxyID(t.ProxyID); ok && m.deleting[proxyRef{t.Provider, id}] {
		return errProxyDeleting
	}
	return nil
}

func (m *Manager) checkProxyDeleteLocked(ref proxyRef) error {
	if err := m.retryLoad(); err != nil {
		return err
	}
	for _, t := range m.tunnels {
		if id, ok := ParseProxyID(t.ProxyID); ok && t.Provider == ref.provider && id == ref.id {
			return fmt.Errorf("这条隧道正在 MineDeck 中使用（「%s」），请刷新后在「全部隧道」中删除", t.Name)
		}
	}
	if m.deleting[ref] {
		return errProxyDeleting
	}
	return nil
}

// CheckProxyDelete 在查询平台前拒绝本机仍在使用的隧道。
func (m *Manager) CheckProxyDelete(provider string, id int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.checkProxyDeleteLocked(proxyRef{provider, id})
}

// ReserveProxyDelete 在同一次加锁中复查并占用编号。调用方等平台回复期间不持有管理器的锁，
// 其他编号仍可编辑。无论删除是否成功，调用方都须调用返回的函数释放编号。
func (m *Manager) ReserveProxyDelete(provider string, id int) (func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ref := proxyRef{provider, id}
	if err := m.checkProxyDeleteLocked(ref); err != nil {
		return nil, err
	}
	if m.deleting == nil {
		m.deleting = make(map[proxyRef]bool)
	}
	m.deleting[ref] = true
	return sync.OnceFunc(func() {
		m.mu.Lock()
		delete(m.deleting, ref)
		m.mu.Unlock()
	}), nil
}

func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.retryLoad(); err != nil {
		return err
	}
	if err := m.busyLocked(id); err != nil {
		return err
	}
	for i, t := range m.tunnels {
		if t.ID == id {
			// 删掉以后的列表放进新的数组：原地挪（append(s[:i], s[i+1:]...)）会改动旧数组，写不进磁盘时就退不回去了。
			// 先复制再删，删光了也是空列表、存成 []（slices.Concat 拼出空的会是 nil，存成 null）
			prev := m.tunnels
			m.tunnels = slices.Delete(slices.Clone(prev), i, i+1)
			if err := m.save(); err != nil {
				m.tunnels = prev
				return err
			}
			delete(m.broken, id)
			return nil
		}
	}
	return fmt.Errorf("隧道不存在")
}

// CheckDelete 这条隧道现在删不删得掉：运行中、正在启动（点了启动、frpc 还没起来：第一次用某家平台要先下载 frpc，可能要一阵子）
// 时删不掉，返回和 Delete 一样的说法，都不是时返回 nil。不重读 tunnels.json，也不查这条在不在。
// internal/frpacct 连平台一起删之前用它，免得平台上的删了、本机的删不掉。两样在同一次加锁里查：准备完成时从启动中转为运行中，
// 分两次加锁查的话，frpc 起来的那一刻夹在中间，两样都会放过去。
func (m *Manager) CheckDelete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.busyLocked(id)
}

// busyLocked 运行中、正在启动的隧道删不掉（Delete、CheckDelete 共用这两句说法）。调用方持有 m.mu。
func (m *Manager) busyLocked(id string) error {
	if m.trials[id] != nil {
		return errSwitchBusy
	}
	if m.running[id] != nil {
		return fmt.Errorf("请先停止隧道再删除")
	}
	if m.starting[id] != nil { // 删了的话，准备好的 frpc 还会照着旧配置起来，列表里却已经没有它，停不掉
		return errStarting("删")
	}
	return nil
}

// errStarting 隧道正在准备启动（m.starting：第一次用要先下载 frpc，可能要一阵子）时拒绝修改、删除的说法，what 是「改」或「删」。
// 启动在准备之前就拍下了配置，准备期间改了的话，存下的（跟随关系、卡片上的内容）和之后实际起来的那份就对不上了（2026-11-16 Codex 复审 beta.3）。
// 界面直接把这句接在「没能保存修改」后面，所以要短、不带英文和冒号（见 ui/js/kit/toast.js 的 errSummary）。
func errStarting(what string) error {
	return fmt.Errorf("这条隧道正在启动，等它起来或停掉以后再%s", what)
}

// sameConfig 两份隧道配置是不是一样（不比公网地址：那是运行中记下的，不是配置）。启动登记进 running 之前拿它核对配置没被改过。
func sameConfig(a, b Tunnel) bool {
	a.PublicAddr, b.PublicAddr = "", ""
	return a == b
}
