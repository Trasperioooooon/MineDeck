package musicshare

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"minedeck/internal/atomicfile"
	"minedeck/internal/bridge"
	"minedeck/internal/errhint"
	"minedeck/internal/mcsrc"
	"minedeck/internal/music"
	"minedeck/internal/zipguard"
)

// ---- 核心和版本 ----

// supported 桥接模组只有 Forge 系的元数据（mods.toml、neoforge.mods.toml），Fabric 版还没做。
func supported(core mcsrc.Core) bool {
	return core == mcsrc.CoreNeoForge || core == mcsrc.CoreForge || core == mcsrc.CoreMohist
}

// Applies 这个核心有没有「音乐共享」（界面据此决定显不显示这个标签）。
func Applies(core mcsrc.Core) bool { return supported(core) }

// supportOf 核心和版本支不支持；不支持时给出原因。
func supportOf(core mcsrc.Core, mc string) (bool, string) {
	switch core {
	case mcsrc.CoreNeoForge:
		if versionLess(mc, "1.20.5") {
			return false, "桥接模组要 NeoForge 1.20.5 或更新（这台是 " + mc + "）：更早的 NeoForge 读的是旧的 mods.toml，模组会加载失败"
		}
		return true, ""
	case mcsrc.CoreForge, mcsrc.CoreMohist:
		if versionLess(mc, "1.20.1") {
			return false, "桥接模组要 Forge 1.20.1 或更新（这台是 " + mc + "）：更早的 Forge 没有它用的加载方式"
		}
		return true, ""
	case mcsrc.CoreFabric, mcsrc.CoreBanner:
		return false, "Fabric 版的桥接模组还没做，现在只支持 NeoForge 和 Forge 服"
	}
	return false, "音乐共享要用 Simple Voice Chat 和桥接模组，只支持 NeoForge、Forge 服"
}

// ---- Simple Voice Chat 装在哪（#48，作者 2026-12-09 定：Forge、NeoForge、Mohist 含老版本，Fabric，Paper 系；不做代理端和 Banner）----

// svcTarget 这种核心上的 SVC 是什么形态：Modrinth 上按哪个加载器找、装进服务器文件夹里的哪一层（mods 或 plugins）。
// 装不了时 loader 为空。桥接模组只有 Forge 系的（见 supported），SVC 本身 Fabric、Paper 系也有：
// Paper 系上它是 Bukkit 插件（Modrinth 上同一个 bukkit-* 版本同时标着 bukkit、paper、purpur、folia、spigot），
// 配置在 plugins/voicechat/ 下（见 svcConfigRelOf）。Mohist 是 Forge 加 Bukkit 的混合服，装 Forge 版的模组（同以前）；
// Leaves 是 Paper 的分支，按 paper 找。不看 MC 版本：Modrinth 上那个版本有没有 SVC，装的时候才知道。
func svcTarget(core mcsrc.Core) (loader, place string) {
	switch core {
	case mcsrc.CoreNeoForge:
		return "neoforge", "mods"
	case mcsrc.CoreForge, mcsrc.CoreMohist:
		return "forge", "mods"
	case mcsrc.CoreFabric:
		return "fabric", "mods"
	case mcsrc.CorePaper, mcsrc.CoreLeaves:
		return "paper", "plugins"
	case mcsrc.CorePurpur:
		return "purpur", "plugins"
	case mcsrc.CoreFolia:
		return "folia", "plugins"
	}
	return "", ""
}

// SVCCapable 这种核心能不能一键装 Simple Voice Chat、开远程语音；不能时给原因。
func SVCCapable(core mcsrc.Core) (bool, string) {
	if l, _ := svcTarget(core); l != "" {
		return true, ""
	}
	switch {
	case mcsrc.KindOf(core) == mcsrc.KindProxy:
		return false, "代理端暂不支持一键开启远程语音，请在后端服务器上开启"
	case core == mcsrc.CoreVanilla:
		return false, "原版服务器装不了模组和插件，用不了 Simple Voice Chat"
	}
	return false, "这种核心暂不支持一键安装 Simple Voice Chat"
}

// svcPlace SVC 在这台服务器上放在哪一层（mods 或 plugins）。一键装得了的核心照 svcTarget。
// 「其他」核心（按原样接管的）看文件夹：没有 mods、有 plugins 的（多半是 Spigot 一类的插件服）算 plugins，
// 同模组清单认文件夹的办法（catalog.modsDir）；v3.3.x 的联机页就是照那份清单认出自己装的 SVC 的。别的按 mods 算。
func svcPlace(dir string, core mcsrc.Core) string {
	if _, place := svcTarget(core); place != "" {
		return place
	}
	if core == mcsrc.CoreOther && !isDir(filepath.Join(dir, "mods")) && isDir(filepath.Join(dir, "plugins")) {
		return "plugins"
	}
	return "mods"
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// svcLoaderOK 下载来的 jar 里认出的加载器（scanJarForSVC 的第三项）能不能用在这种核心上。
// NeoForge 1.20.5 以前读的是 Forge 的 mods.toml，Modrinth 上给它的也是 Forge 版（标着 neoforge），所以那以前 forge 也认。
func svcLoaderOK(core mcsrc.Core, mc, got string) bool {
	want, place := svcTarget(core)
	switch {
	case place == "plugins":
		return got == "bukkit"
	case core == mcsrc.CoreNeoForge && got == "forge":
		return versionLess(mc, "1.20.5")
	}
	return got == want
}

// versionLess 比较 Minecraft 版本号（1.20.1、1.21、26.1 这类，按数字逐段比；快照等后缀忽略）。
func versionLess(a, b string) bool {
	pa, pb := versionParts(a), versionParts(b)
	for i := 0; i < max(len(pa), len(pb)); i++ {
		x, y := 0, 0
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			return x < y
		}
	}
	return false
}

var leadingNum = regexp.MustCompile(`^\d+`)

func versionParts(v string) []int {
	var out []int
	for _, p := range strings.Split(v, ".") {
		m := leadingNum.FindString(p)
		if m == "" {
			break
		}
		n, _ := strconv.Atoi(m)
		out = append(out, n)
		if len(m) != len(p) {
			break
		}
	}
	return out
}

// ---- Simple Voice Chat ----

// SVCInfo mods 里的 Simple Voice Chat。
type SVCInfo struct {
	Installed bool     `json:"installed"`
	File      string   `json:"file,omitempty"`
	Version   string   `json:"version,omitempty"`  // 模组版本，如 1.21.1-2.6.27
	Loader    string   `json:"loader,omitempty"`   // neoforge / forge / fabric / bukkit：从哪份元数据认出来的
	Disabled  []string `json:"disabled,omitempty"` // 被停用的（改成了 .disabled）
	Place     string   `json:"place"`              // 装在哪一层：mods，或者 Paper 系的 plugins（#48）
	prewrite  bool     // jar 里带着 configbuilder：能在它第一次启动前预先写好配置（见 PrewriteVoiceConfig）
}

type svcEntry struct {
	size     int64
	mod      time.Time
	isSVC    bool
	version  string
	loader   string
	prewrite bool // jar 里带着 configbuilder（见 jarHasConfigBuilder）
}

// detectSVC 读 mods（Paper 系是 plugins，见 svcPlace）里每个 jar 的元数据找模组 ID（插件名）voicechat
// （不看文件名：整合包里可能改过名）。结果按文件大小和修改时间缓存；名字里带 voice 的先看。
func (s *Service) detectSVC(dir string, core mcsrc.Core) SVCInfo {
	out := SVCInfo{Place: svcPlace(dir, core)}
	mods := filepath.Join(dir, out.Place)
	ents, err := os.ReadDir(mods)
	if err != nil {
		return out
	}
	var first, rest []os.DirEntry
	for _, e := range ents {
		n := strings.ToLower(e.Name())
		switch {
		case e.IsDir():
		case strings.HasSuffix(n, ".jar.disabled") && strings.Contains(n, "voicechat"):
			out.Disabled = append(out.Disabled, e.Name())
		case !strings.HasSuffix(n, ".jar") || strings.HasPrefix(n, "minedeck-voicebridge"):
		case strings.Contains(n, "voice"):
			first = append(first, e)
		default:
			rest = append(rest, e)
		}
	}
	for _, e := range append(first, rest...) {
		fi, err := e.Info()
		if err != nil {
			continue
		}
		path := filepath.Join(mods, e.Name())
		s.mu.Lock()
		ce, ok := s.svcCache[path]
		s.mu.Unlock()
		if !ok || ce.size != fi.Size() || !ce.mod.Equal(fi.ModTime()) {
			ce = svcEntry{size: fi.Size(), mod: fi.ModTime()}
			ce.isSVC, ce.version, ce.loader = scanJarForSVC(path)
			ce.prewrite = ce.isSVC && jarHasConfigBuilder(path)
			s.mu.Lock()
			s.svcCache[path] = ce
			s.mu.Unlock()
		}
		if ce.isSVC {
			out.Installed, out.File, out.Version, out.Loader, out.prewrite = true, e.Name(), ce.version, ce.loader, ce.prewrite
			return out
		}
	}
	return out
}

// scanJarForSVC 看一个 jar 是不是 Simple Voice Chat（模组 ID voicechat），顺便取版本号。
func scanJarForSVC(path string) (bool, string, string) {
	zr, err := zipguard.Open(path, zipguard.Default)
	if err != nil {
		return false, "", ""
	}
	defer zr.Close()
	read := func(name string) []byte {
		for _, f := range zr.File {
			if f.Name == name {
				rc, err := f.Open()
				if err != nil {
					return nil
				}
				defer rc.Close()
				b, _ := io.ReadAll(io.LimitReader(rc, 1<<20))
				return b
			}
		}
		return nil
	}
	manifestVersion := func() string {
		for _, l := range strings.Split(string(read("META-INF/MANIFEST.MF")), "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(l), "Implementation-Version:"); ok {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	for _, m := range []struct{ file, loader string }{{"META-INF/neoforge.mods.toml", "neoforge"}, {"META-INF/mods.toml", "forge"}} {
		if b := read(m.file); b != nil {
			if v, ok := tomlModVersion(b, "voicechat"); ok {
				if strings.Contains(v, "${") {
					v = manifestVersion()
				}
				return true, v, m.loader
			}
		}
	}
	if b := read("fabric.mod.json"); b != nil {
		var fm struct {
			ID      string `json:"id"`
			Version string `json:"version"`
		}
		if json.Unmarshal(b, &fm) == nil && fm.ID == "voicechat" {
			return true, fm.Version, "fabric"
		}
	}
	// Paper 系上的 Bukkit 插件版（#48）：plugin.yml 里 name: voicechat（2.6.27 的 jar 里就是这样写的）
	if b := read("plugin.yml"); b != nil {
		if name, ver := pluginYML(b); name == "voicechat" {
			return true, ver, "bukkit"
		}
	}
	return false, "", ""
}

// pluginYML 从 plugin.yml 里取顶层的 name 和 version（只认「键: 值」这种一行的写法，够认 SVC 了）。
func pluginYML(b []byte) (name, version string) {
	for _, l := range strings.Split(string(b), "\n") {
		if l == "" || l[0] == ' ' || l[0] == '\t' || l[0] == '#' {
			continue
		}
		k, v, ok := strings.Cut(strings.TrimRight(l, "\r"), ":")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch strings.TrimSpace(k) {
		case "name":
			name = v
		case "version":
			version = v
		}
	}
	return name, version
}

// jarHasConfigBuilder SVC 的 jar 里带没带它自己的配置库（de.maxhenkel.configbuilder，打包进 de/maxhenkel/voicechat/configbuilder/）。
// 带着的版本读配置文件时，文件里已有的键照读、缺的键才补默认值再存回去（核对过 2.6.27 带的 2.1.0、2.4.10 带的 1.1.2，见 PrewriteVoiceConfig），
// MineDeck 才敢在它第一次启动前先写一份只有端口和 voice_host 两行的配置。
func jarHasConfigBuilder(path string) bool {
	zr, err := zipguard.Open(path, zipguard.Default)
	if err != nil {
		return false
	}
	defer zr.Close()
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "de/maxhenkel/voicechat/configbuilder/") {
			return true
		}
	}
	return false
}

var tomlKV = regexp.MustCompile(`^\s*([A-Za-z_]+)\s*=\s*["']([^"']*)["']`)

// tomlModVersion 在 mods.toml 的 [[mods]] 里找 modId，返回它的 version（只认这两个键，够用了）。
func tomlModVersion(b []byte, modID string) (string, bool) {
	in, id, ver := false, "", ""
	flush := func() (string, bool) { return ver, in && id == modID }
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			if v, ok := flush(); ok {
				return v, true
			}
			in, id, ver = line == "[[mods]]", "", ""
			continue
		}
		if m := tomlKV.FindStringSubmatch(line); m != nil && in {
			switch m[1] {
			case "modId":
				id = m[2]
			case "version":
				ver = m[2]
			}
		}
	}
	return flush()
}

// ---- SVC 的服务端配置（语音端口、voice_host）----

const svcConfigRel = "config/voicechat/voicechat-server.properties"

// svcPluginConfigRel Paper 系上 SVC（Bukkit 插件）的服务端配置：插件自己的数据文件夹 plugins/voicechat/ 下（#48）。
// 依据：SVC Bukkit 2.6.27 的 Voicechat.class 用 getDataFolder() 加上 "voicechat-server.properties"，plugin.yml 里 name 是 voicechat。
// 以前一律写 config/voicechat/，Paper 系上 voice_host 从来没自动写成过。
const svcPluginConfigRel = "plugins/voicechat/voicechat-server.properties"

// svcConfigRelOf 这台服务器上 SVC 服务端配置的相对路径。
func svcConfigRelOf(dir string, core mcsrc.Core) string {
	if svcPlace(dir, core) == "plugins" {
		return svcPluginConfigRel
	}
	return svcConfigRel
}

// VoiceConfig SVC 服务端配置里和音乐共享有关的两项。
type VoiceConfig struct {
	Found     bool   `json:"found"`     // 文件存在（SVC 第一次启动后才生成）
	Port      int    `json:"port"`      // 语音的 UDP 端口；-1 表示和 MC 服务器同一个端口
	VoiceHost string `json:"voiceHost"` // 告诉客户端连哪个地址（穿透时要填）
	Path      string `json:"path"`      // 相对实例目录
}

func svcConfigPath(dir string, core mcsrc.Core) string {
	return filepath.Join(dir, filepath.FromSlash(svcConfigRelOf(dir, core)))
}

func readVoiceConfig(dir string, core mcsrc.Core) VoiceConfig {
	vc := VoiceConfig{Port: defaultVoicePort, Path: svcConfigRelOf(dir, core)}
	p, err := bridge.LoadProps(svcConfigPath(dir, core))
	if err != nil {
		return vc
	}
	vc.Found = true
	if v, ok := p.Get("port"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			vc.Port = n
		}
	}
	v, _ := p.Get("voice_host")
	vc.VoiceHost = strings.TrimSpace(v)
	return vc
}

// ---- 远程语音：语音隧道和 voice_host ----

// RemoteTunnel 绑定到实例的一条语音隧道。
type RemoteTunnel struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Provider   string `json:"provider"`
	Running    bool   `json:"running"`
	AutoStart  bool   `json:"autoStart"`
	PublicAddr string `json:"publicAddr,omitempty"`
	LastError  string `json:"lastError,omitempty"`
	LocalPort  int    `json:"localPort,omitempty"` // 只有自定义 frps 的有意义：应该等于 SVC 的端口
}

// RemoteView 远程好友的语音。
type RemoteView struct {
	Tunnels []RemoteTunnel `json:"tunnels"`        // 绑定到这个实例、用途为语音的隧道
	Addr    string         `json:"addr,omitempty"` // 语音隧道的公网地址
	// State none：没有语音隧道（只有局域网好友就不用管）；waiting：隧道还没拿到公网地址；
	// same：voice_host 已经是隧道地址；pending：SVC 的配置还没生成，开一次服后自动写；
	// differ：voice_host 是别的值（可能是用户自己填的），不自动覆盖，让用户选；
	// idle：有地址，但隧道停着、开服时也不会跟着拉起（地址是上次的），voice_host 为空、由 MineDeck 维护或与上次地址相同；
	// unknown：隧道配置（tunnels.json）在却没读出来，有没有语音隧道不知道，这时 MineDeck 也不动 voice_host。
	State   string `json:"state"`
	Managed bool   `json:"managed"` // voice_host 是 MineDeck 写的
	// LoadErr、LoadHint 只在 unknown 时有：tunnel.LoadError 的原文和给人看的那句（同隧道列表接口回 503 时的 error、hint）
	LoadErr  string `json:"loadErr,omitempty"`
	LoadHint string `json:"loadHint,omitempty"`
}

// tunnelsLoadErr 隧道配置没读出来时返回 tunnel.Manager.LoadErr 给的 *tunnel.LoadError，读出来了返回 nil。
// LoadErr 每次被问都会在锁里再读一次（同隧道页：有人要列表、保存、启动时再读），所以音乐共享页每次刷新状态也会触发重读，
// 读成了下一次就照常显示。接口里只要求 List，测试用的假隧道没有 LoadErr 时按读出来了算。
func (s *Service) tunnelsLoadErr() error {
	if l, ok := s.d.Tunnels.(interface{ LoadErr() error }); ok {
		return l.LoadErr()
	}
	return nil
}

// tunnelsUnknown 隧道配置没读出来（见 tunnel.LoadError）。
func (s *Service) tunnelsUnknown() bool { return s.tunnelsLoadErr() != nil }

func (s *Service) voiceTunnels(name string) []RemoteTunnel {
	var out []RemoteTunnel
	if s.d.Tunnels == nil {
		return out
	}
	for _, t := range s.d.Tunnels.List() {
		if t.IsVoice() && t.Bound == name {
			rt := RemoteTunnel{ID: t.ID, Name: t.Name, Provider: t.Provider, Running: t.Running, AutoStart: t.AutoStart, PublicAddr: t.PublicAddr, LastError: t.LastError}
			if t.Provider == "custom" {
				rt.LocalPort = t.LocalPort
			}
			out = append(out, rt)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Running && !out[j].Running })
	return out
}

// liveTunnels 能用的语音隧道：正在运行的；followable（服务器停着、马上要开或者刚开）时，勾了跟随实例启动的也算——会跟着拉起来。
func liveTunnels(ts []RemoteTunnel, followable bool) []RemoteTunnel {
	var out []RemoteTunnel
	for _, t := range ts {
		if t.Running || (followable && t.AutoStart) {
			out = append(out, t)
		}
	}
	return out
}

// tunnelAddr 语音隧道的公网地址（优先正在运行的）。
func tunnelAddr(ts []RemoteTunnel) string {
	for _, t := range ts {
		if t.PublicAddr != "" {
			return t.PublicAddr
		}
	}
	return ""
}

func (s *Service) remoteView(name string, vc VoiceConfig) RemoteView {
	// 先问隧道配置读没读出来（这一问会触发重读），再取列表：没读出来时列表是空的，不能说成「没有语音隧道」、引导去添加
	loadErr := s.tunnelsLoadErr()
	var rv RemoteView
	if loadErr == nil {
		rv.Tunnels = s.voiceTunnels(name)
	}
	rv.Addr = tunnelAddr(rv.Tunnels)
	written := s.voiceHostWritten(name)
	rv.Managed = vc.VoiceHost != "" && vc.VoiceHost == written
	if loadErr != nil {
		rv.State, rv.LoadErr = "unknown", loadErr.Error()
		var h interface{ Hint() string }
		if errors.As(loadErr, &h) {
			rv.LoadHint = h.Hint()
		}
		return rv
	}
	followable := true // 跟随启动的隧道还会跟着拉起来：服务器停着，或者刚开、隧道还没轮到（开服 2 秒后才拉）
	if info, err := s.d.Instances.Info(name); err == nil {
		followable = info.Status == "stopped" || info.Status == "starting"
	}
	switch {
	case len(rv.Tunnels) == 0:
		rv.State = "none"
	case rv.Addr == "":
		rv.State = "waiting"
	case tunnelAddr(liveTunnels(rv.Tunnels, followable)) == "" && (vc.VoiceHost == "" || rv.Managed || vc.VoiceHost == rv.Addr):
		rv.State = "idle" // 隧道停着（地址是上次的）：不能说「远程好友连服后就能听到」（测试报告 G-07）
	case !vc.Found:
		rv.State = "pending"
	case vc.VoiceHost == rv.Addr:
		rv.State = "same"
	case vc.VoiceHost == "" || vc.VoiceHost == written:
		rv.State = "pending" // 下次开服前写（运行中 tunnel.up 时就写了；走到这里多半是还没轮到）
	default:
		rv.State = "differ"
	}
	return rv
}

func (s *Service) voiceHostWritten(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if is := s.set.Instances[name]; is != nil {
		return is.VoiceHostWritten
	}
	return ""
}

// saveVoiceHost 在持有 voiceMu 时调用。先保存归属，避免写出一个重启后会被误认为手填的地址。
// 写语音配置失败时还原归属，这样下次同步还能重试。
func (s *Service) saveVoiceHost(name, managed string, write func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	is := s.instSet(name)
	before := is.VoiceHostWritten
	if before == managed {
		return write()
	}
	is.VoiceHostWritten = managed
	if err := s.saveSettingsLocked(); err != nil {
		is.VoiceHostWritten = before
		return errorf(500, "保存设置失败：%v", err)
	}
	if err := write(); err != nil {
		is.VoiceHostWritten = before
		if rollback := s.saveSettingsLocked(); rollback != nil {
			return errors.Join(err, errorf(500, "保存设置失败：%v", rollback))
		}
		return err
	}
	return nil
}

// syncVoiceHost 把语音隧道的公网地址写进 voice_host：只在 voice_host 为空、或者还是 MineDeck 上次写的值时写；
// 用户自己填了别的就不覆盖（界面上让用户选）。改之前把原文件备份成 .bak。starting 为真表示马上要开服：
// 这时勾了跟随实例启动的隧道也算数；一条能用的都没有，就把 MineDeck 上次写的地址清回空。
func (s *Service) syncVoiceHost(name string, starting bool) {
	// 隧道配置没读出来（tunnels.json 被占着、坏了）：这时列表是空的，不等于「没有语音隧道」，
	// 照常往下走会把 MineDeck 上次写的地址清回空（2026-11-15 Codex 复审）。不知道就不动
	if s.tunnelsUnknown() {
		return
	}
	info, err := s.d.Instances.Info(name)
	if err != nil {
		return
	}
	voices := s.voiceTunnels(name)
	addr := tunnelAddr(liveTunnels(voices, starting))
	if addr == "" && !starting {
		return
	}
	s.voiceMu.Lock()
	defer s.voiceMu.Unlock()
	path := svcConfigPath(info.Dir, info.Core)
	p, err := bridge.LoadProps(path)
	if err != nil {
		return // SVC 还没生成配置：开过一次服之后再写
	}
	cur, _ := p.Get("voice_host")
	cur = strings.TrimSpace(cur)
	// 配置中已有相同地址不能证明是 MineDeck 写入的。手动填写的其他值也不覆盖。
	if cur == addr || (cur != "" && cur != s.voiceHostWritten(name)) {
		return
	}
	// Fabric、Paper 等服务器可以先开服，稍后再手动开隧道。地址没变时不会再次收到
	// tunnel.up，保留已绑定隧道的地址才能在这次运行里使用语音。删掉隧道后才清空。
	if addr == "" && !supported(info.Core) && len(voices) > 0 {
		return
	}
	if err := s.saveVoiceHost(name, addr, func() error {
		return writeVoiceHost(path, p, addr)
	}); err != nil {
		s.log(name, "写 voice_host 失败：%v", err)
		return
	}
	if addr == "" {
		s.log(name, "语音隧道没开，已把 voice_host 清回空（本机和局域网的语音照常；要远程好友能听，开语音隧道或勾上「跟随服务器启动」）")
		return
	}
	if running := info.Status != "stopped" && !starting; running {
		s.markRestart(name, restartVoiceHost)
		s.log(name, "语音隧道的公网地址变了：已写进 voice_host=%s，重启服务器后远程好友才连得上语音", addr)
	} else {
		s.log(name, "已把语音隧道的公网地址写进 voice_host=%s", addr)
	}
}

// writeVoiceHost 只改 voice_host 这一行，其余原样保留；改之前把原文件备份成 voicechat-server.properties.bak。
// 备份的名字固定、每次覆盖，所以用替换写（A11）：.bak 要是服务器文件夹外某个文件的硬链接，原地写会改到外面那份，
// 替换只换掉这台服务器自己的目录项。Windows 和 Mac 上只读的 .bak 照旧报错不覆盖，和以前的 os.WriteFile 一样
// （Linux 的替换就是改名，只读的也会被换掉）。
func writeVoiceHost(path string, p *bridge.Props, value string) error {
	if orig, err := os.ReadFile(path); err == nil {
		if err := atomicfile.WriteProtected(path+".bak", orig, 0o644); err != nil {
			return fmt.Errorf("备份原配置 %s 失败：%w", filepath.Base(path)+".bak", err)
		}
	}
	p.Set("voice_host", value)
	return bridge.WriteFileAtomic(path, p.Bytes())
}

var hostRe = regexp.MustCompile(`^(\[[0-9A-Fa-f:.]+\]|[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?)$`)

// ValidVoiceHost 校验 voice_host：主机名或 IP，可以带端口（example.com:24454、[::1]:24454）；空串表示清掉。
func ValidVoiceHost(v string) error {
	if v == "" {
		return nil
	}
	const voiceHostHint = "请填写域名或地址，不带「http://」，可以带端口"
	host, port := v, ""
	if strings.HasPrefix(v, "[") || strings.Count(v, ":") == 1 {
		h, p, err := net.SplitHostPort(v)
		if err != nil || p == "" {
			return errhint.Wrap(fmt.Errorf("语音地址写得不对：%q（应为 域名或 IP，可以带端口，如 frp-xxx.natfrp.cloud:12345）", v), voiceHostHint)
		}
		host, port = h, p
		if strings.Contains(h, ":") {
			host = "[" + h + "]"
		}
	}
	if !hostRe.MatchString(host) || len(host) > 253 {
		return errhint.Wrap(fmt.Errorf("语音地址写得不对：%q（应为 域名或 IP，可以带端口，如 frp-xxx.natfrp.cloud:12345）", v), voiceHostHint)
	}
	if port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return errhint.Wrap(fmt.Errorf("语音地址的端口不对：%q", port), "端口要在 1 到 65535 之间")
		}
	}
	return nil
}

// VoiceHostChange SetVoiceHost 的结果。Changed 仅指地址变化，维护方式单独用于操作预览。
type VoiceHostChange struct {
	Before        string `json:"before"`
	After         string `json:"after"`
	Changed       bool   `json:"changed"`
	Restart       bool   `json:"restart"` // 服务器运行中改的：重启后生效
	ManagedBefore bool   `json:"-"`
}

type voiceHostEdit struct {
	change VoiceHostChange
	path   string
	data   []byte
}

// VoiceHostPlan 返回地址和维护方式的变化，以及预览时配置文件的内容指纹。
func (s *Service) VoiceHostPlan(name, value string, fromTunnel bool) (VoiceHostChange, string, error) {
	s.voiceMu.Lock()
	defer s.voiceMu.Unlock()
	edit, err := s.planVoiceHost(name, value, fromTunnel)
	if err != nil {
		return VoiceHostChange{}, "", err
	}
	sum := sha256.Sum256(edit.data)
	return edit.change, hex.EncodeToString(sum[:]), nil
}

func (s *Service) planVoiceHost(name, value string, fromTunnel bool) (voiceHostEdit, error) {
	info, err := s.d.Instances.Info(name)
	if err != nil {
		return voiceHostEdit{}, &Error{Code: 404, Err: err}
	}
	if fromTunnel {
		value = tunnelAddr(s.voiceTunnels(name))
		if value == "" {
			return voiceHostEdit{}, errorf(400, "语音隧道还没拿到公网地址：先启动隧道，或者手动填写语音地址")
		}
	}
	value = strings.TrimSpace(value)
	if err := ValidVoiceHost(value); err != nil {
		return voiceHostEdit{}, &Error{Code: 400, Err: err}
	}
	path := svcConfigPath(info.Dir, info.Core)
	b, err := os.ReadFile(path)
	if err != nil {
		return voiceHostEdit{}, errorf(400, "Simple Voice Chat 的配置还没生成。先开一次服。第一次启动时会生成 %s。", svcConfigRelOf(info.Dir, info.Core))
	}
	cur, _ := bridge.ParseProps(b).Get("voice_host")
	cur = strings.TrimSpace(cur)
	ch := VoiceHostChange{Before: cur, After: value, Changed: cur != value, Restart: cur != value && info.Status != "stopped",
		ManagedBefore: cur != "" && cur == s.voiceHostWritten(name)}
	return voiceHostEdit{change: ch, path: path, data: b}, nil
}

// SetVoiceHost 改 voice_host：fromTunnel 时用语音隧道的公网地址（以后隧道地址变了也会跟着改），
// 否则用 value（手动填的，MineDeck 以后不会自动覆盖；空串清掉，局域网好友不需要）。
func (s *Service) SetVoiceHost(name, value string, fromTunnel bool) (VoiceHostChange, error) {
	s.voiceMu.Lock()
	defer s.voiceMu.Unlock()
	edit, err := s.planVoiceHost(name, value, fromTunnel)
	if err != nil {
		return VoiceHostChange{}, err
	}
	ch := edit.change
	// 用户可以把自动填写的值改为手动维护，即使地址没有变化也应解除关联。
	managed := ""
	if fromTunnel {
		managed = ch.After
	}
	if err := s.saveVoiceHost(name, managed, func() error {
		if !ch.Changed {
			return nil
		}
		if err := writeVoiceHost(edit.path, bridge.ParseProps(edit.data), ch.After); err != nil {
			return errorf(500, "写 voice_host 失败：%v", err)
		}
		return nil
	}); err != nil {
		return ch, err
	}
	if ch.Restart {
		s.markRestart(name, restartVoiceHost)
	}
	return ch, nil
}

// ---- 装桥接模组 ----

// InstallResult InstallBridge 的结果。
type InstallResult struct {
	bridge.JarStatus
	Removed []string `json:"removed,omitempty"`
	Restart bool     `json:"restart"` // 服务器运行中装的：重启后生效
}

// InstallPreview 装之前算出来的：现在装着什么、要装哪个文件、要删掉哪些（给操作层的预览用，InstallBridge 也按它装）。
type InstallPreview struct {
	Current bridge.JarStatus
	File    string   // 要装的文件
	Remove  []string // 要删掉的别的版本
	Noop    bool     // 已经装着同一个、也没有别的版本：什么都不用改
	Running bool     // 服务器没停：装好后重启才生效
	Status  string   // 实例的状态
}

// PreviewInstall 检查能不能装：核心和版本、加载方式、有没有 SVC（桥接模组声明了必须有它，没有的话服务器会起不来）、
// 服务器运行中要不要替换已经装着的（Windows 上加载器占着旧 jar，删不掉）。不改任何文件。
func (s *Service) PreviewInstall(name string, v bridge.Variant) (*InstallPreview, error) {
	if v == "" {
		v = bridge.VariantMain
	}
	info, err := s.d.Instances.Info(name)
	if err != nil {
		return nil, &Error{Code: 404, Err: err}
	}
	if ok, why := supportOf(info.Core, info.MC); !ok {
		return nil, errorf(400, "%s", why)
	}
	if v != bridge.VariantMain && v != bridge.VariantFallback {
		return nil, errorf(400, "加载方式只能是 main（默认）或 javafml（备用）")
	}
	st, err := bridge.InspectJar(modsDir(info.Dir))
	if err != nil {
		return nil, errorf(500, "读取 mods 文件夹失败：%v", err)
	}
	if svc := s.detectSVC(info.Dir, info.Core); !svc.Installed {
		return nil, errorf(400, "先装 Simple Voice Chat。桥接模组需要它。没装的话服务器起不来。")
	}
	p := &InstallPreview{Current: st, File: bridge.JarName(v), Running: info.Status != "stopped", Status: info.Status}
	p.Remove = append(p.Remove, st.Others...)
	if st.File != "" && st.File != p.File {
		p.Remove = append(p.Remove, st.File)
	}
	sort.Strings(p.Remove)
	p.Noop = st.File == p.File && len(p.Remove) == 0
	if p.Running && len(p.Remove) > 0 {
		return nil, errorf(409, "服务器运行中不能替换已经装着的桥接模组（文件被服务器占用）：先停服再安装")
	}
	return p, nil
}

// InstallBridge 把内置的桥接模组装进实例的 mods，删掉别的版本，写好它的配置。
// 没有 SVC 时不装；服务器运行中不能替换旧版本，只能装新的，重启后生效（见 PreviewInstall）。
func (s *Service) InstallBridge(name string, v bridge.Variant) (*InstallResult, error) {
	first, err := s.d.Instances.Info(name)
	if err != nil {
		return nil, &Error{Code: 404, Err: err}
	}
	defer atomicfile.LockPath(filepath.Join(modsDir(first.Dir), ".minedeck-bridge-operation"))()
	if v == "" {
		v = bridge.VariantMain
	}
	p, err := s.PreviewInstall(name, v)
	if err != nil {
		return nil, err
	}
	if p.Running && p.Noop {
		return &InstallResult{JarStatus: p.Current}, nil
	}
	info, err := s.d.Instances.Info(name)
	if err != nil {
		return nil, &Error{Code: 404, Err: err}
	}
	nst, removed, err := bridge.InstallJar(modsDir(info.Dir), v)
	if err != nil {
		return nil, errorf(500, "%v", err)
	}
	if _, _, err := bridge.EnsureConfig(info.Dir, bridge.EnsureOptions{Avoid: s.portsInUse(name)}); err != nil {
		return nil, errorf(500, "写桥接模组的配置失败：%v", err)
	}
	res := &InstallResult{JarStatus: nst, Removed: removed, Restart: p.Running}
	if p.Running {
		s.markRestart(name, restartBridge)
	}
	s.log(name, "已安装桥接模组 %s%s", nst.File, map[bool]string{true: "，重启服务器后生效", false: ""}[p.Running])
	return res, nil
}

// ---- 设置、音源 ----

// SetSettings 改「我在游戏里的名字」（写进桥接模组配置的 exclude，2 秒内生效）和音量（正在广播时立刻生效）。
func (s *Service) SetSettings(name string, exclude *string, volume *int) error {
	info, err := s.d.Instances.Info(name)
	if err != nil {
		return &Error{Code: 404, Err: err}
	}
	if volume != nil && (*volume < 0 || *volume > maxVolume) {
		return errorf(400, "音量要在 0 到 %d 之间", maxVolume)
	}
	if exclude != nil {
		ex, err := bridge.NormalizeExclude(*exclude)
		if err != nil {
			return &Error{Code: 400, Err: err}
		}
		if _, err := bridge.SetExclude(info.Dir, ex); os.IsNotExist(err) {
			_, _, err = bridge.EnsureConfig(info.Dir, bridge.EnsureOptions{Exclude: &ex, Avoid: s.portsInUse(name)})
			if err != nil {
				return errorf(500, "写桥接模组的配置失败：%v", err)
			}
		} else if err != nil {
			return errorf(500, "写桥接模组的配置失败：%v", err)
		}
	}
	if volume != nil {
		s.mu.Lock()
		v := *volume
		s.instSet(name).Volume = &v
		err := s.saveSettingsLocked()
		if s.cur != nil && s.cur.inst == name {
			s.cur.volume.Store(int32(v))
		}
		s.mu.Unlock()
		if err != nil {
			return errorf(500, "保存设置失败：%v", err)
		}
	}
	return nil
}

// ConfirmSystem 记下「这台电脑确认过整机录音的提醒」（每台电脑一次）。
func (s *Service) ConfirmSystem() error {
	if err := checkCaptureMode(s.d.Detect(), "system"); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.set.SystemConfirmed = true
	if err := s.saveSettingsLocked(); err != nil {
		return errorf(500, "保存设置失败：%v", err)
	}
	return nil
}

// CapView 这台电脑能怎么录。
type CapView struct {
	OS         string `json:"os"`   // 如「Windows 11（10.0.26300）」
	Mode       string `json:"mode"` // 推荐的采集方式：process / system；不能录时为空
	CanProcess bool   `json:"canProcess"`
	CanSystem  bool   `json:"canSystem"`
	Warn       bool   `json:"warn"`    // 只能录整机，要先提醒
	Warning    string `json:"warning"` // 提醒的原文
}

// CanCapture 由主机采集后端决定，与访问页面的设备无关。
func (s *Service) CanCapture() bool {
	c := s.d.Detect()
	return c.CanProcess || c.CanSystem
}

func (s *Service) capability() CapView {
	c := s.d.Detect()
	cv := CapView{CanProcess: c.CanProcess, CanSystem: c.CanSystem, Warn: c.Warn}
	if c.CanSystem {
		cv.Warning = ErrNeedConfirm.Error()
	}
	if c.Mode != 0 {
		cv.Mode = modeName(c.Mode)
		cv.OS = c.OS()
	}
	return cv
}

// SourceView 一个可选的音源。
type SourceView struct {
	PID     uint32   `json:"pid"`
	Exe     string   `json:"exe"`
	Name    string   `json:"name,omitempty"`
	Playing bool     `json:"playing"`
	Peak    float32  `json:"peak"` // 0–1
	Devices []string `json:"devices,omitempty"`
}

// SourcesView 音源列表（按程序录时选哪个）和播放设备（整机录时选哪个）。
type SourcesView struct {
	Capability      CapView        `json:"capability"`
	SystemConfirmed bool           `json:"systemConfirmed"`
	Sources         []SourceView   `json:"sources"`
	Devices         []music.Device `json:"devices"`
	Device          string         `json:"device"` // 上次选的播放设备；空为系统默认
	Error           string         `json:"error,omitempty"`
}

// hiddenExe 不列出来的程序：游戏本身，录进去会有回声。Mac 上的文件名没有扩展名。MineDeck 自己在 ListSources 里已经去掉了。
var hiddenExe = map[string]bool{"java.exe": true, "javaw.exe": true, "java": true}

// Sources 列出正在用声音的程序（带当时的电平）和播放设备。
func (s *Service) Sources() SourcesView {
	s.mu.Lock()
	sv := SourcesView{SystemConfirmed: s.set.SystemConfirmed, Device: s.set.Device, Sources: []SourceView{}, Devices: []music.Device{}}
	s.mu.Unlock()
	sv.Capability = s.capability()
	if !sv.Capability.CanProcess && !sv.Capability.CanSystem {
		return sv
	}
	list, err := s.d.ListSources()
	for _, src := range list {
		if hiddenExe[strings.ToLower(src.Exe)] {
			continue
		}
		sv.Sources = append(sv.Sources, SourceView{PID: src.PID, Exe: src.Exe, Name: src.Name, Playing: src.Playing, Peak: src.Peak, Devices: src.Devices})
	}
	if err != nil {
		sv.Error = err.Error()
	}
	if !sv.Capability.CanSystem {
		return sv
	}
	if devs, err := s.d.ListDevices(); err == nil {
		sv.Devices = append(sv.Devices, devs...)
	} else if sv.Error == "" {
		sv.Error = err.Error()
	}
	return sv
}
