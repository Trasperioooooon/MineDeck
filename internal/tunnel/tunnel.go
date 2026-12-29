// Package tunnel 内网穿透：托管各服务商的 frpc 客户端进程，
// 把本地 MC 服务器端口映射到公网。OpenFrp、樱花穿透的隧道可以在服务商官网建好后手动添加，
// 连着平台账户时也可以在 MineDeck 里新建、导入、连平台上的一起删（那一块在 internal/frpacct，经本包落进列表）。
// 本包负责凭据保存、frpc 下载、一键启动、公网地址提取与状态管理。
// 凭据加密后存进 tunnels.json，Windows 用 DPAPI，Linux 用数据目录下的主密钥文件，启动 frpc 时解开。
package tunnel

import (
	"bufio"
	"log"
	"os/exec"
	"strings"
	"sync"
	"time"

	"minedeck/internal/procutil"
	"minedeck/internal/secret"
)

// Tunnel 一条穿透隧道的配置。
type Tunnel struct {
	SwitchFrom string `json:"switchFrom,omitempty"` // 从自建 frps 切到平台尚未完成时的原游戏隧道编号
	ID         string `json:"id"`
	Provider   string `json:"provider"` // openfrp | natfrp | custom
	Name       string `json:"name"`
	Credential string `json:"credential"`           // openfrp 用户密钥 / natfrp 访问密钥 / custom auth token；存盘和内存里都是密文
	ProxyID    string `json:"proxyId,omitempty"`    // openfrp 隧道ID / natfrp 隧道ID
	ServerAddr string `json:"serverAddr,omitempty"` // custom: frps 地址
	ServerPort int    `json:"serverPort,omitempty"` // custom: frps 端口
	RemotePort int    `json:"remotePort,omitempty"` // custom: 公网端口
	// LocalPort 本地端口，只有自定义 frps 用（写进 frpc 配置）；樱花、OpenFrp 的本地端口和远程端口都在服务商后台填，
	// 启动时只传隧道 ID，这几项存着反而误导（测试报告第五轮），保存和加载时清掉。
	LocalIP    string `json:"localIp,omitempty"`
	LocalPort  int    `json:"localPort,omitempty"`
	Bound      string `json:"boundInstance,omitempty"`
	AutoStart  bool   `json:"autoStart"` // 跟随绑定实例启动
	PublicAddr string `json:"publicAddr,omitempty"`
	// Purpose 用途：game（游戏，默认；老数据没有这一项也按游戏算）或 voice（语音：Simple Voice Chat 的 UDP 端口，
	// 公网地址会自动写进绑定实例的 voice_host）。樱花、OpenFrp 的隧道类型在服务商后台定，MineDeck 看不出来，只能让用户标。
	Purpose string `json:"purpose,omitempty"`
	// Proto 自定义 frps 的协议：tcp（默认）或 udp（语音隧道用）。樱花、OpenFrp 的协议在服务商后台定，这一项不用。
	Proto string `json:"proto,omitempty"`
	// PlatformName、NodeID、NodeName 樱花、OpenFrp 的隧道在平台上的名字、所在节点的编号和名字：在平台上新建或导入时
	// 由 internal/frpacct 记下，账户没连着、在局域网里打开时界面照样写得出「平台 · 节点 · 隧道名」。只是给人看的，
	// 启动时不用；以前存下的没有这几项也照常能读、能存。自定义 frps 的隧道没有这几项（见 validateKeep）。
	PlatformName string `json:"platformName,omitempty"`
	NodeID       int    `json:"nodeId,omitempty"`
	NodeName     string `json:"nodeName,omitempty"`
}

const (
	PurposeGame  = "game"
	PurposeVoice = "voice"
)

// IsVoice 是不是语音隧道。
func (t Tunnel) IsVoice() bool { return t.Purpose == PurposeVoice }

// UsesGlobalFrps 这条自建 frps 隧道是否使用「全局设置 → 内网穿透」里配的 frps 服务端（地址为空、端口为 0）。
func (t Tunnel) UsesGlobalFrps() bool {
	return t.Provider == "custom" && strings.TrimSpace(t.ServerAddr) == "" && t.ServerPort == 0
}

// startState 只属于本次启动。停服时进程可能还没创建，准备结束时复查是否仍应取消。
type startState struct {
	stop *followEvent
}

type runState struct {
	cmd     *exec.Cmd
	stdin   *bufio.Writer
	stopped bool // 用户主动停止
	// serverAddr 本次启动实际连接的 frps 地址（用全局设置时 t.ServerAddr 为空，这里记下解析出来的那份，供拼公网地址）
	serverAddr string
	// sawDomain 这次运行已经抓到过域名形式的公网地址：之后再出现的 IP 形式不覆盖它（只在读输出的那个 goroutine 里用）
	sawDomain bool
	// online 这次运行报过成功或拿到过公网地址（在 m.mu 下读写）。PublicAddr 跨次保存着，
	// 界面靠它分辨卡片上的地址是不是这次连上的：新一次运行还没连上就报错时，错误不能被上次的地址盖住（Codex 复审发现）
	online bool
	// OpenFrp 的 frpc 退出前打过的两句：版本警告、没有拿到配置。两句都有时多半是旧版本被拒，退出说明不叫人先去查凭据（见 openfrpExitReason；
	// 只在读输出的那个 goroutine 里写）。
	openfrpOutdated bool
	openfrpNoConfig bool
}

type Manager struct {
	mu           sync.Mutex
	followEvents map[string]*followEvent // 每台服务器最近一次启停通知，旧的延迟操作不再生效
	tunnels      []*Tunnel
	seq          int
	running      map[string]*runState
	starting     map[string]*startState // 正在启动中的隧道ID（登记进 running 前的占位，防并发/重复 Start 双启 frpc）
	consoles     map[string]*procutil.Console
	lastErr      map[string]string // 隧道ID → 最近一次失败原因（启动前的失败、frpc 报的错、意外退出；运行态，不持久化）
	broken       map[string]bool   // 隧道ID → 凭据解不开，不能启动；主密钥文件暂时不可用不算
	// guardPort MineDeck 自己的网页端口（0 表示不查）：自定义 frps 的隧道不许指向它，见 SetGuardPort
	guardPort int
	trials    map[string]*Switch // 试连期间禁止修改或删除目标配置
	// loadErr tunnels.json 在、却没读成（见 LoadError）。不为空时列表是空的，一律不许保存；
	// 有人要列表、要保存、要启动时再读一次（retryLoad），读成了就清掉
	loadErr *LoadError
	// renum 读进来时给重复编号换了号、还没写进 tunnels.json 的那次换号（A58）。不为空时 save 先在旁边留一份
	// 读进来时的那份的备份再写，写成了才清掉：带重复编号的那份被换掉之前，旁边一定有它的备份
	renum *pendingRenumber

	autoMu   sync.Mutex
	autoHook func(AutoAction)            // 跟随实例自动启停之后的回调（操作层用它写操作记录）
	instSay  func(instance, line string) // 往服务器的控制台里写一句（操作层注入：隧道层够不着服务器）
	pending  []AutoAction                // 排着队、还没交给 autoHook 的操作记录（见 noteSoon）
	sealFn   func(string) (string, error)
}

// SetSealer 覆盖本 Manager 加密凭据用的函数（传 nil 恢复默认 secret.Seal）；仅供跨平台单元测试在无 DPAPI 时注入桩。
func (m *Manager) SetSealer(fn func(string) (string, error)) {
	m.mu.Lock()
	m.sealFn = fn
	m.mu.Unlock()
}

func (m *Manager) sealCredential(plain string) (string, error) {
	m.mu.Lock()
	fn := m.sealFn
	m.mu.Unlock()
	if fn != nil {
		return fn(plain)
	}
	return secret.Seal(plain)
}

// 启动时 tunnels.json 读不出来（多半是杀毒、同步盘这类程序刚好占着）隔多久再读、再读几次。做成变量是为了测试能调小。
// 坏文件再读也是坏的，不等。这几次都没读成也不要紧：之后有人要列表、要保存时还会再读（retryLoad）。
var (
	loadRetryWait = 200 * time.Millisecond
	loadRetries   = 3
)

func NewManager() *Manager {
	m := &Manager{running: map[string]*runState{}, starting: map[string]*startState{}, consoles: map[string]*procutil.Console{}, lastErr: map[string]string{}, broken: map[string]bool{}}
	m.load()
	for i := 0; i < loadRetries && m.loadErr != nil && !m.loadErr.Corrupt; i++ {
		time.Sleep(loadRetryWait)
		m.load()
	}
	if m.loadErr != nil {
		log.Printf("隧道配置没读出来，读成之前不许保存（免得盖掉原文件）: %v", m.loadErr)
	}
	scrubCustomConfigs() // 不管 tunnels.json 在不在、读不读得出来都清
	return m
}

// Status 隧道运行状态。
type Status struct {
	Tunnel
	SwitchTask string `json:"switchTask,omitempty"` // 正在试连，暂时不能编辑
	Running    bool   `json:"running"`
	LastError  string `json:"lastError,omitempty"`
	// FrpcBlocked 最近一次失败是 frpc 被杀毒软件拦下或删掉（lastError 是 frpcBlockedHint 给的那句）。
	// 窗口版的联机页据此在报错旁边给「加入排除项」的入口（跳到「设置 → 存储位置」）
	FrpcBlocked bool `json:"frpcBlocked,omitempty"`
	CredBroken  bool `json:"credBroken,omitempty"` // 凭据解不开，要重填；主密钥文件暂时不可用时不标记
	Online      bool `json:"online,omitempty"`     // 运行中，而且这次运行已经连上（报过成功或拿到过公网地址）
	// HasCredential 存着凭据（凭据本身不下发）。界面靠它决定给不给自定义 frps 的隧道显示「清除凭据」
	HasCredential bool `json:"hasCredential,omitempty"`
	// ServerFromSettings 自建 frps 隧道是否使用全局设置里的服务端（serverAddr 为空且 serverPort 为 0）。
	ServerFromSettings bool `json:"serverFromSettings"`
}

func (m *Manager) List() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Status, 0, len(m.tunnels))
	for _, t := range m.tunnels {
		rs := m.running[t.ID]
		st := Status{Tunnel: *t, Running: rs != nil, Online: rs != nil && rs.online, LastError: m.lastErr[t.ID], CredBroken: m.broken[t.ID],
			HasCredential: t.Credential != "", ServerFromSettings: t.UsesGlobalFrps()}
		if trial := m.trials[t.ID]; trial != nil {
			st.SwitchTask = trial.taskID
		}
		if st.SwitchFrom != "" {
			if old := m.get(st.SwitchFrom); old == nil || old.Bound != st.Bound || old.Bound == "" || old.Provider != "custom" || old.IsVoice() {
				st.SwitchFrom = ""
			}
		}
		st.FrpcBlocked = isFrpcBlockedMsg(st.LastError)
		st.Credential = "" // 凭据绝不下发（前端无需回显）
		if st.Purpose == "" {
			st.Purpose = PurposeGame
		}
		out = append(out, st)
	}
	return out
}

// setLastErr 记录/清除隧道最近一次失败原因（隧道卡片上直接显示）。
func (m *Manager) setLastErr(id, msg string) {
	m.mu.Lock()
	if msg == "" {
		delete(m.lastErr, id)
	} else {
		m.lastErr[id] = clipLastErr(msg)
	}
	m.mu.Unlock()
}

// clipLastErr 失败原因按字符截到 300 字：frpc 下载没成那几条带着目录和下载的原因，可能很长，中文按字节截会切在半个字上，下发时变成乱码。
func clipLastErr(msg string) string {
	if r := []rune(msg); len(r) > 300 {
		return string(r[:300]) + "…"
	}
	return msg
}

// lastError 隧道最近一次失败原因（没有时为空）。
func (m *Manager) lastError(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastErr[id]
}

func (m *Manager) get(id string) *Tunnel {
	for _, t := range m.tunnels {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// Console 返回隧道的日志缓冲（惰性创建）。
func (m *Manager) Console(id string) *procutil.Console {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.consoles[id] == nil {
		m.consoles[id] = procutil.NewConsole()
	}
	return m.consoles[id]
}
