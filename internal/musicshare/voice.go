package musicshare

import (
	"context"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"minedeck/internal/bridge"
)

// ---- 远程语音（#48）：点「启动」时问一次、联机页的语音卡一键开启要用到的 ----
//
// 开启远程语音 = 装好 Simple Voice Chat、定好它的 UDP 端口、在游戏隧道旁边建一条语音隧道、把隧道的公网地址写进 voice_host。
// 建隧道要碰穿透平台账户和隧道列表，在 catalog 那边做（instance.voice.setup）；这里管 SVC 本身、它的配置和「问过没有」。

// 「开启远程语音」问过没有（存在 data/music/settings.json 每台服务器那一项的 voiceAsk）。
const (
	VoiceAskNo  = "no"  // 选了「不需要」：以后点「启动」不再问，联机页随时能开
	VoiceAskYes = "yes" // 开启过
)

// defaultVoicePort SVC 默认的语音端口（它的 ServerConfig 里 port 的默认值）。
const defaultVoicePort = 24454

// VoiceInfo 一台服务器的远程语音现在是什么样（instance.voice.get 的主体）。只读，不联网。
type VoiceInfo struct {
	Capable bool        `json:"capable"`
	Why     string      `json:"why,omitempty"`    // 装不了 SVC 的原因
	Loader  string      `json:"loader,omitempty"` // 在 Modrinth 上按哪个加载器找：neoforge / forge / fabric / paper / purpur / folia
	MC      string      `json:"mc"`
	SVC     SVCInfo     `json:"svc"`
	Config  VoiceConfig `json:"config"`
	// Port 语音的本地 UDP 端口：配置里的（-1 换成服务器的端口）；还没有配置时是默认的 24454（开启时可能另挑一个，见 PrepareVoicePort）
	Port     int        `json:"port"`
	PortFrom string     `json:"portFrom"` // config：取自 SVC 的配置；default：还没有配置
	Ask      string     `json:"ask"`      // "" 没回答过；no 选了「不需要」；yes 开启过
	Music    bool       `json:"music"`    // 能用音乐共享（桥接模组）：对话框里出「同时安装音乐共享组件」
	Bridge   bool       `json:"bridge"`   // 已经装着桥接模组
	Remote   RemoteView `json:"remote"`
}

// Voice 汇总远程语音的状态（SVC、配置、语音隧道和 voice_host、问过没有）。
func (s *Service) Voice(name string) (*VoiceInfo, error) {
	info, err := s.d.Instances.Info(name)
	if err != nil {
		return nil, &Error{Code: 404, Err: err}
	}
	v := &VoiceInfo{MC: info.MC}
	v.Capable, v.Why = SVCCapable(info.Core)
	v.Loader, _ = svcTarget(info.Core)
	v.SVC = s.detectSVC(info.Dir, info.Core)
	v.Config = readVoiceConfig(info.Dir, info.Core)
	v.Port, v.PortFrom = v.Config.effectivePort(info.Port), "default"
	if v.Config.Found {
		v.PortFrom = "config"
	}
	supported, _ := supportOf(info.Core, info.MC)
	// 装没装桥接模组和能不能用音乐共享分开算：核心支持就照实查装没装（从 Windows 搬过来、已经装着的，Linux 上也报已装）
	if supported {
		if st, err := bridge.InspectJar(modsDir(info.Dir)); err == nil {
			v.Bridge = st.Installed
		}
	}
	v.Music = supported && s.CanCapture()
	v.Remote = s.remoteView(name, v.Config)
	v.Ask = s.VoiceAskOf(name)
	return v, nil
}

func (vc VoiceConfig) effectivePort(gamePort int) int {
	if vc.Port == -1 {
		return gamePort
	}
	return vc.Port
}

// warnVoicePort 只检查启动时的配置，不占用端口，也不改写 SVC 首次启动要生成的文件。
// 先筛选正在启动或运行、配置可能冲突的服务器，再检查两边的 jar，避免单独开服时扫描整个整合包。
func (s *Service) warnVoicePort(self InstInfo) {
	if readVoiceConfig(self.Dir, self.Core).effectivePort(self.Port) != defaultVoicePort {
		return
	}
	for _, name := range s.d.Instances.Names() {
		if name == self.Name {
			continue
		}
		peer, err := s.d.Instances.Info(name)
		if err != nil || !(peer.Preparing || peer.Status == "starting" || peer.Status == "running") {
			continue
		}
		if ok, _ := SVCCapable(peer.Core); !ok || readVoiceConfig(peer.Dir, peer.Core).effectivePort(peer.Port) != defaultVoicePort {
			continue
		}
		if !s.detectSVC(self.Dir, self.Core).Installed {
			return
		}
		if s.detectSVC(peer.Dir, peer.Core).Installed {
			s.log(self.Name, "另一台服务器「%s」也安装了 Simple Voice Chat 且使用 UDP 端口 %d，端口冲突可能导致本服务器语音功能不可用（不阻止启动）。请先停止该服务器，或修改其中一台的 voicechat-server.properties 中的 port 后重启", name, defaultVoicePort)
			return
		}
	}
}

// VoiceAskOf 这台服务器的「开启远程语音」问过没有（见 VoiceAskNo、VoiceAskYes）。
func (s *Service) VoiceAskOf(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if is := s.set.Instances[name]; is != nil {
		return is.VoiceAsk
	}
	return ""
}

// SetVoiceAsk 记下回答：no（「不需要」）、yes（开启过）或空（清掉，下次点「启动」再问）。
func (s *Service) SetVoiceAsk(name, v string) error {
	if v != "" && v != VoiceAskNo && v != VoiceAskYes {
		return errorf(400, "ask 只能是 no、yes 或空")
	}
	if _, err := s.d.Instances.Info(name); err != nil {
		return &Error{Code: 404, Err: err}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	is := s.instSet(name)
	if is.VoiceAsk == v {
		return nil
	}
	prev := is.VoiceAsk
	is.VoiceAsk = v
	if err := s.saveSettingsLocked(); err != nil {
		is.VoiceAsk = prev
		return errorf(500, "保存设置失败：%v", err)
	}
	return nil
}

// EnsureSVC 装好 Simple Voice Chat：已经装着的不装，返回 nil；这次装的返回结果（同 InstallSVC）。
func (s *Service) EnsureSVC(ctx context.Context, name string) (*SVCResult, error) {
	info, err := s.d.Instances.Info(name)
	if err != nil {
		return nil, &Error{Code: 404, Err: err}
	}
	if s.detectSVC(info.Dir, info.Core).Installed {
		return nil, nil
	}
	return s.InstallSVC(ctx, name)
}

// VoicePort 语音隧道要指向的本地端口，和这次有没有为它预先写配置（见 PrewriteVoiceConfig）。
//   - SVC 的配置已经有了（开过服）：用里面的 port，-1 换成服务器的端口，配置不动；
//   - 还没有、装着的 SVC 认得预写的配置：从 24454 起挑一个空着的（别的服务器的 SVC、联机端口、桥接模组都没用，
//     avoid 也没说不行，这台电脑上 UDP 也绑得上），连同空的 voice_host 写进配置，记下这个端口；
//   - 还没有、又不能预写（找不到 SVC、老版本的 SVC 不带 configbuilder）：SVC 第一次启动会用默认的 24454。
func (s *Service) VoicePort(name string, avoid func(int) bool) (port int, prewritten bool, err error) {
	info, err := s.d.Instances.Info(name)
	if err != nil {
		return 0, false, &Error{Code: 404, Err: err}
	}
	vc := readVoiceConfig(info.Dir, info.Core)
	if vc.Found {
		if vc.Port == -1 {
			if info.Port <= 0 {
				return 0, false, errorf(400, "Simple Voice Chat 的端口设成了和服务器相同（-1），但认不出服务器的端口")
			}
			return info.Port, false, nil
		}
		if vc.Port <= 0 || vc.Port > 65535 {
			return 0, false, errorf(400, "Simple Voice Chat 配置里的端口不对：%d（%s）", vc.Port, vc.Path)
		}
		return vc.Port, false, nil
	}
	if !s.detectSVC(info.Dir, info.Core).prewrite {
		return defaultVoicePort, false, nil
	}
	used := s.voicePortsInUse(name)
	for p := defaultVoicePort; p < defaultVoicePort+100; p++ {
		if used[p] || p == info.Port || (avoid != nil && avoid(p)) || !udpFree(p) {
			continue
		}
		if err := s.PrewriteVoiceConfig(name, p, ""); err != nil {
			return 0, false, err
		}
		return p, true, nil
	}
	return 0, false, errorf(409, "从 %d 往上 100 个端口都有别的服务器或程序在用，挑不出语音端口", defaultVoicePort)
}

// voicePortsInUse 别的服务器的 SVC 端口（-1 换成它的服务器端口）、联机端口、桥接模组端口。
func (s *Service) voicePortsInUse(self string) map[int]bool {
	used := map[int]bool{}
	for _, n := range s.d.Instances.Names() {
		if n == self {
			continue
		}
		info, err := s.d.Instances.Info(n)
		if err != nil {
			continue
		}
		if info.Port > 0 {
			used[info.Port] = true
		}
		if vc := readVoiceConfig(info.Dir, info.Core); vc.Found {
			switch {
			case vc.Port == -1 && info.Port > 0:
				used[info.Port] = true
			case vc.Port > 0:
				used[vc.Port] = true
			}
		}
		if c, err := bridge.ReadConfig(info.Dir); err == nil && c.Port > 0 {
			used[c.Port] = true
		}
	}
	return used
}

// udpFree 这台电脑上 UDP 的这个端口现在绑得上（别的程序没占着）。测试里换掉。
var udpFree = func(port int) bool {
	c, err := net.ListenPacket("udp", ":"+strconv.Itoa(port))
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// PrewriteVoiceConfig 在 SVC 第一次启动之前先写一份只有 port 和 voice_host 两行的服务端配置（#48），
// 免得第一次开服以后还要为 voice_host 再重启一次，也免得几台服务器都用默认的 24454 撞上。
// 配置已经有了不写（返回 nil，不动它）；装着的 SVC 不带 configbuilder 时报错（不知道它认不认）。
// host 不为空时记成 MineDeck 写的（以后语音隧道的地址变了照常跟着改）。
//
// 依据（2026-12-09 核对，没有跑服务端）：SVC 2.6.27（Forge、Fabric、Bukkit 三种 jar）打包着 de.maxhenkel.configbuilder 2.1.0，
// 2.4.10 的 Bukkit 版打包着 1.1.2。两版里每一项建好时都先看文件里有没有这个键：有就用文件里的值（超出范围的按范围修正），
// 没有才用默认值，再整份存回去（2.1.0 的 AbstractConfigEntry.reload、1.1.2 的 ConfigEntryImpl.loadOrDefault，
// 反编译的字节码和 github.com/henkelmax/config-builder 2.1.0 标签的源码一致）。port 这一项的范围是 -1 到 65535，默认 24454。
func (s *Service) PrewriteVoiceConfig(name string, port int, host string) error {
	info, err := s.d.Instances.Info(name)
	if err != nil {
		return &Error{Code: 404, Err: err}
	}
	if port < 1 || port > 65535 {
		return errorf(400, "语音端口不对：%d", port)
	}
	if err := ValidVoiceHost(host); err != nil {
		return &Error{Code: 400, Err: err}
	}
	s.voiceMu.Lock()
	defer s.voiceMu.Unlock()
	path := svcConfigPath(info.Dir, info.Core)
	if _, err := os.Lstat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return errorf(500, "读 Simple Voice Chat 的配置失败：%v", err)
	}
	if !s.detectSVC(info.Dir, info.Core).prewrite {
		return errorf(400, "装着的 Simple Voice Chat 版本太旧，不能预先写配置：先开一次服让它生成")
	}
	p := bridge.NewProps(false)
	p.Set("port", strconv.Itoa(port))
	p.Set("voice_host", host)
	if err := s.saveVoiceHost(name, host, func() error {
		if err := bridge.WriteFileAtomic(path, p.Bytes()); err != nil {
			return errorf(500, "写 Simple Voice Chat 的配置失败：%v", err)
		}
		return nil
	}); err != nil {
		return err
	}
	s.log(name, "已为 Simple Voice Chat 预先写好配置：语音端口 %d%s（第一次启动时它会补上其余各项）", port,
		map[bool]string{true: "，voice_host=" + host, false: ""}[host != ""])
	return nil
}

// VoiceHostResult ApplyVoiceHost 的结果。
type VoiceHostResult struct {
	Addr    string // 语音隧道的公网地址（还没拿到时为空）
	Current string // voice_host 现在的值
	Pending bool   // 配置还没生成：SVC 第一次启动以后、隧道连上时再写
	Kept    bool   // voice_host 是别的值（多半是自己填的），没有改
	Restart bool   // 服务器正在运行，重启后才生效
}

// ApplyVoiceHost 开启远程语音的最后一步：把语音隧道的公网地址写进 voice_host（同开服前那一道：服务器停着时跟随启动的隧道也算），
// 只在 voice_host 空着、或者还是 MineDeck 上次写的值时写。
func (s *Service) ApplyVoiceHost(name string) (VoiceHostResult, error) {
	info, err := s.d.Instances.Info(name)
	if err != nil {
		return VoiceHostResult{}, &Error{Code: 404, Err: err}
	}
	if s.tunnelsUnknown() {
		return VoiceHostResult{}, errorf(503, "隧道配置没读出来，不知道语音隧道的地址：%v", s.tunnelsLoadErr())
	}
	stopped := info.Status == "stopped"
	s.syncVoiceHost(name, stopped)
	var r VoiceHostResult
	r.Addr = tunnelAddr(liveTunnels(s.voiceTunnels(name), stopped))
	vc := readVoiceConfig(info.Dir, info.Core)
	if !vc.Found {
		r.Pending = true
		return r, nil
	}
	r.Current = vc.VoiceHost
	r.Kept = r.Addr != "" && r.Current != r.Addr
	s.mu.Lock()
	r.Restart = s.restart[name][restartVoiceHost]
	s.mu.Unlock()
	return r, nil
}

// String 给任务日志的一句。
func (r VoiceHostResult) String() string {
	switch {
	case r.Pending:
		return "Simple Voice Chat 的配置还没生成：第一次开服以后，语音隧道连上时 MineDeck 会写进 voice_host，之后要再重启一次服务器"
	case r.Addr == "":
		return "语音隧道还没拿到公网地址：它第一次连上时 MineDeck 会写进 voice_host"
	case r.Kept:
		return fmt.Sprintf("voice_host 里是别的值（%s），可能是自己填的，没有改；要用语音隧道的地址 %s，请手动改", r.Current, r.Addr)
	case r.Restart:
		return "已写入 voice_host=" + r.Addr + "，服务器正在运行，重启后远程好友才连得上语音"
	}
	return "已写入 voice_host=" + strings.TrimSpace(r.Addr)
}
