package musicshare

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/bridge"
	"minedeck/internal/mcsrc"
	"minedeck/internal/music"
	"minedeck/internal/tunnel"
)

// ---- #48 远程语音：各种核心的 SVC、配置路径、预写配置、挑端口、问过没有 ----

// pluginJarBytes 一个只有 plugin.yml 的 Bukkit 插件 jar（SVC 的 Bukkit 版就是这样认的）；cb 为真时带上 SVC 打包的 configbuilder。
func pluginJarBytes(t *testing.T, name, version string, cb bool) []byte {
	t.Helper()
	files := map[string]string{
		"plugin.yml": "name: " + name + "\nversion: " + version + "\nmain: de.maxhenkel.voicechat.Voicechat\n" +
			"commands:\n  voicechat:\n    description: Manage voice chat\n",
		"pad.txt": incompressible(name + version),
	}
	if cb {
		files["de/maxhenkel/voicechat/configbuilder/ConfigBuilder.class"] = "x"
	}
	p := filepath.Join(t.TempDir(), "p.jar")
	writeZip(t, p, files)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// incompressible 压不小的填充，让 jar 大于 1 KB（下载时小于 1 KB 的当错误页面）。
func incompressible(seed string) string {
	var b strings.Builder
	for i := 0; i < 40; i++ {
		s := sha1.Sum([]byte(seed + string(rune('a'+i))))
		b.WriteString(hex.EncodeToString(s[:]))
	}
	return b.String()
}

// 哪些核心装得了 SVC、装进哪一层、配置在哪（Paper 系是 Bukkit 插件，配置在 plugins/voicechat/）。
func TestSVCTargets(t *testing.T) {
	cases := []struct {
		core          mcsrc.Core
		loader, place string
		cfg           string
	}{
		{mcsrc.CoreNeoForge, "neoforge", "mods", svcConfigRel},
		{mcsrc.CoreForge, "forge", "mods", svcConfigRel},
		{mcsrc.CoreMohist, "forge", "mods", svcConfigRel},
		{mcsrc.CoreFabric, "fabric", "mods", svcConfigRel},
		{mcsrc.CorePaper, "paper", "plugins", "plugins/voicechat/voicechat-server.properties"},
		{mcsrc.CoreLeaves, "paper", "plugins", svcPluginConfigRel},
		{mcsrc.CorePurpur, "purpur", "plugins", svcPluginConfigRel},
		{mcsrc.CoreFolia, "folia", "plugins", svcPluginConfigRel},
	}
	for _, c := range cases {
		l, p := svcTarget(c.core)
		if ok, why := SVCCapable(c.core); l != c.loader || p != c.place || !ok || why != "" || svcConfigRelOf(t.TempDir(), c.core) != c.cfg {
			t.Errorf("%s：%s %s %v %q %s", c.core, l, p, ok, why, svcConfigRelOf(t.TempDir(), c.core))
		}
	}
	for _, c := range []mcsrc.Core{mcsrc.CoreVanilla, mcsrc.CoreVelocity, mcsrc.CoreWaterfall, mcsrc.CoreBanner, mcsrc.CoreOther} {
		if ok, why := SVCCapable(c); ok || why == "" {
			t.Errorf("%s 不该能装：%v %q", c, ok, why)
		}
	}
	// NeoForge 1.20.5 以前用的是 Forge 版的 jar（mods.toml）
	if !svcLoaderOK(mcsrc.CoreNeoForge, "1.20.1", "forge") || svcLoaderOK(mcsrc.CoreNeoForge, "1.21.1", "forge") ||
		!svcLoaderOK(mcsrc.CorePurpur, "1.21.1", "bukkit") || svcLoaderOK(mcsrc.CorePaper, "1.21.1", "fabric") || svcLoaderOK(mcsrc.CoreFabric, "1.21.1", "bukkit") {
		t.Error("加载器核对不对")
	}
}

// Paper 系：从 Modrinth 按 paper 找 Bukkit 版，装进 plugins，认 plugin.yml；开服前把语音隧道的地址写进 plugins/voicechat/ 下的配置。
func TestPaperSVCAndVoiceHost(t *testing.T) {
	e := newEnv(t)
	mr := newFakeMR(t)
	e.useModrinth(mr)
	dir := filepath.Join(t.TempDir(), "paper")
	e.inst.add(InstInfo{Name: "插件服", Dir: dir, Core: mcsrc.CorePaper, MC: "1.21.1", Status: "stopped", Port: 25565})
	mr.version("bukkit-2.6.27", "release", "2026-10-28T10:00:00Z", []string{"bukkit", "folia", "paper", "purpur", "spigot"}, []string{"1.21.1"},
		"voicechat-bukkit-2.6.27.jar", pluginJarBytes(t, "voicechat", "2.6.27", true))
	res, err := e.s.EnsureSVC(context.Background(), "插件服")
	if err != nil || res == nil || res.Place != "plugins" || res.Version != "2.6.27" {
		t.Fatalf("装 Paper 的 SVC：%+v %v", res, err)
	}
	if q := mr.queries; len(q) != 1 || q[0] != `["paper"] ["1.21.1"]` {
		t.Fatalf("查询：%q", q)
	}
	if _, err := os.Stat(filepath.Join(dir, "plugins", "voicechat-bukkit-2.6.27.jar")); err != nil {
		t.Fatal(err)
	}
	if svc := e.s.detectSVC(dir, mcsrc.CorePaper); !svc.Installed || svc.Loader != "bukkit" || !svc.prewrite {
		t.Fatalf("认 plugins 里的 SVC：%+v", svc)
	}
	if res, err := e.s.EnsureSVC(context.Background(), "插件服"); res != nil || err != nil {
		t.Fatalf("装过了再来不该再装：%+v %v", res, err)
	}
	// SVC 开过一次服、生成了配置（voice_host 空着）：开服前把语音隧道的地址写进 plugins/voicechat/ 的那一份
	cfg := filepath.Join(dir, "plugins", "voicechat", "voicechat-server.properties")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("port=24454\nvoice_host=\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.tun.set(tunnel.Status{Tunnel: tunnel.Tunnel{ID: "tun9", Name: "语音", Provider: "natfrp", Bound: "插件服", Purpose: tunnel.PurposeVoice,
		AutoStart: true, PublicAddr: "frp-abc.natfrp.cloud:31234"}})
	e.s.BeforeStart("插件服")
	if p, _ := bridge.LoadProps(cfg); p == nil {
		t.Fatal("配置读不出来")
	} else if v, _ := p.Get("voice_host"); v != "frp-abc.natfrp.cloud:31234" {
		t.Fatalf("Paper 上开服前应写 plugins/voicechat/ 的 voice_host：%q", v)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(svcConfigRel))); !os.IsNotExist(err) {
		t.Fatalf("Paper 上不该再写 config/voicechat/：%v", err)
	}
	// 隧道停着、也不跟随时开服：Paper 上不清（v3.3.x 开服前不动 Paper 的 voice_host，先开服、后手动开隧道的人靠它留着；
	// 清回空只对能用音乐共享的三种核心做，见 TestVoiceHostWhenTunnelStopped）
	e.tun.set(tunnel.Status{Tunnel: tunnel.Tunnel{ID: "tun9", Name: "语音", Provider: "natfrp", Bound: "插件服", Purpose: tunnel.PurposeVoice,
		PublicAddr: "frp-abc.natfrp.cloud:31234"}})
	e.s.BeforeStart("插件服")
	if p, _ := bridge.LoadProps(cfg); p == nil {
		t.Fatal("配置读不出来")
	} else if v, _ := p.Get("voice_host"); v != "frp-abc.natfrp.cloud:31234" {
		t.Fatalf("Paper 上隧道没开时开服，不该把 voice_host 清掉：%q", v)
	}
	// 自己填的地址（和隧道的一样、MineDeck 没写过）：同步时不能接管，隧道停用时也不清
	e.s.mu.Lock()
	e.s.instSet("插件服").VoiceHostWritten = ""
	e.s.mu.Unlock()
	e.tun.set(tunnel.Status{Tunnel: tunnel.Tunnel{ID: "tun9", Name: "语音", Provider: "natfrp", Bound: "插件服", Purpose: tunnel.PurposeVoice,
		PublicAddr: "frp-abc.natfrp.cloud:31234"}, Running: true})
	e.s.BeforeStart("插件服")
	if v, err := e.s.Voice("插件服"); err != nil || v.Remote.Managed {
		t.Errorf("同步不能接管相同的手填地址：%+v %v", v, err)
	}
	e.tun.set(tunnel.Status{Tunnel: tunnel.Tunnel{ID: "tun9", Name: "语音", Provider: "natfrp", Bound: "插件服", Purpose: tunnel.PurposeVoice,
		PublicAddr: "frp-abc.natfrp.cloud:31234"}})
	e.s.BeforeStart("插件服")
	if p, _ := bridge.LoadProps(cfg); p == nil {
		t.Fatal("配置读不出来")
	} else if v, _ := p.Get("voice_host"); v != "frp-abc.natfrp.cloud:31234" {
		t.Fatalf("隧道停用后不应清空手动填写的地址：%q", v)
	}
	e.tun.set()
	e.s.BeforeStart("插件服")
	if v, err := e.s.Voice("插件服"); err != nil || v.Remote.Managed || v.Config.VoiceHost != "frp-abc.natfrp.cloud:31234" {
		t.Fatalf("删除隧道后手填地址应保留：%+v %v", v, err)
	}
	e.tun.set(tunnel.Status{Tunnel: tunnel.Tunnel{ID: "tun9", Name: "语音", Provider: "natfrp", Bound: "插件服", Purpose: tunnel.PurposeVoice,
		PublicAddr: "frp-abc.natfrp.cloud:31234"}})
	// 明确选择使用隧道地址以后才由 MineDeck 管理。语音隧道删掉以后，Paper 上也清回空。
	if _, err := e.s.SetVoiceHost("插件服", "", true); err != nil {
		t.Fatal(err)
	}
	e.tun.set()
	e.s.BeforeStart("插件服")
	if p, _ := bridge.LoadProps(cfg); p == nil {
		t.Fatal("配置读不出来")
	} else if v, _ := p.Get("voice_host"); v != "" {
		t.Fatalf("语音隧道删了以后开服，MineDeck 管着的 voice_host 应清回空：%q", v)
	}
}

// 挑语音端口并预写配置：别的服务器的 SVC、联机端口、avoid、绑不上的都跳过；写的是只有 port 和 voice_host 两行的配置。
// 配置有了以后用配置里的（-1 换成服务器端口），不再写；SVC 不带 configbuilder 时不预写，用默认的 24454。
func TestVoicePortPrewrite(t *testing.T) {
	e := newEnv(t)
	busy := map[int]bool{24456: true}
	old := udpFree
	udpFree = func(p int) bool { return !busy[p] }
	t.Cleanup(func() { udpFree = old })
	// 「生存服」（NeoForge）装着带 configbuilder 的 SVC，还没开过服
	writeZip(t, filepath.Join(e.dir, "mods", "voicechat-neoforge.jar"), map[string]string{
		"META-INF/neoforge.mods.toml":                              "[[mods]]\nmodId = \"voicechat\"\nversion = \"1.21.1-2.6.27\"\n",
		"de/maxhenkel/voicechat/configbuilder/ConfigBuilder.class": "x",
	})
	// 无法记录归属时不要先创建配置，否则重试会把地址当成手填值。
	if err := os.MkdirAll(e.s.settingsPath(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := e.s.PrewriteVoiceConfig(instName, 24470, "voice.example.com:24470"); codeOf(err) != 500 {
		t.Errorf("预写未报告保存失败：%v", err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, filepath.FromSlash(svcConfigRel))); !os.IsNotExist(err) {
		t.Fatalf("预写失败应保留未配置状态：%v", err)
	}
	if err := os.Remove(e.s.settingsPath()); err != nil {
		t.Fatal(err)
	}
	e.inst.setPort(instName, 25565)
	// 另一台的 SVC 用 24454，联机端口是 24455
	other := filepath.Join(t.TempDir(), "other")
	e.inst.add(InstInfo{Name: "另一台", Dir: other, Core: mcsrc.CoreFabric, MC: "1.21.1", Status: "stopped", Port: 24455})
	if err := os.MkdirAll(filepath.Join(other, "config", "voicechat"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, filepath.FromSlash(svcConfigRel)), []byte("port=24454\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	port, pre, err := e.s.VoicePort(instName, func(p int) bool { return p == 24457 })
	if err != nil || port != 24458 || !pre {
		t.Fatalf("挑端口：%d %v %v", port, pre, err)
	}
	b, err := os.ReadFile(filepath.Join(e.dir, filepath.FromSlash(svcConfigRel)))
	if err != nil || string(b) != "port=24458\nvoice_host=\n" {
		t.Fatalf("预写的配置：%q %v", b, err)
	}
	if v, _ := e.s.Voice(instName); v.Port != 24458 || v.PortFrom != "config" || !v.Config.Found {
		t.Fatalf("预写以后的状态：%+v", v)
	}
	// 再来一次：用配置里的，不改
	if port, pre, err := e.s.VoicePort(instName, nil); port != 24458 || pre || err != nil {
		t.Fatalf("配置有了以后：%d %v %v", port, pre, err)
	}
	// -1：和服务器同一个端口
	if err := os.WriteFile(filepath.Join(e.dir, filepath.FromSlash(svcConfigRel)), []byte("port=-1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if port, _, err := e.s.VoicePort(instName, nil); port != 25565 || err != nil {
		t.Fatalf("-1：%d %v", port, err)
	}
	// 预写不覆盖已有的配置
	if err := e.s.PrewriteVoiceConfig(instName, 24470, "a.example:1"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(e.dir, filepath.FromSlash(svcConfigRel))); string(b) != "port=-1\n" {
		t.Fatalf("已有的配置被改了：%q", b)
	}
	// 老版本的 SVC（没有 configbuilder）：不预写，按默认的 24454
	e.inst.add(InstInfo{Name: "老服", Dir: filepath.Join(t.TempDir(), "old"), Core: mcsrc.CoreForge, MC: "1.12.2", Status: "stopped"})
	oldDir := e.mustInfo("老服").Dir
	writeZip(t, filepath.Join(oldDir, "mods", "voicechat-old.jar"), map[string]string{
		"META-INF/mods.toml": "[[mods]]\nmodId = \"voicechat\"\nversion = \"1.12.2-2.0.0\"\n",
	})
	if port, pre, err := e.s.VoicePort("老服", nil); port != 24454 || pre || err != nil {
		t.Fatalf("不能预写时：%d %v %v", port, pre, err)
	}
	if _, err := os.Stat(filepath.Join(oldDir, filepath.FromSlash(svcConfigRel))); !os.IsNotExist(err) {
		t.Fatalf("不能预写时不该写配置：%v", err)
	}
	if err := e.s.PrewriteVoiceConfig("老服", 24460, ""); codeOf(err) != 400 {
		t.Fatalf("老版本硬要预写应报错：%v", err)
	}
}

// 写语音地址：预写的配置里 voice_host 空着，语音隧道有地址就写进去；服务器停着时跟随启动的也算；自己填过别的不改。
func TestApplyVoiceHost(t *testing.T) {
	e := newEnv(t)
	cfg := filepath.Join(e.dir, filepath.FromSlash(svcConfigRel))
	if r, err := e.s.ApplyVoiceHost(instName); err != nil || !r.Pending || !strings.Contains(r.String(), "重启") {
		t.Fatalf("配置还没生成：%+v %v", r, err)
	}
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("port=24458\nvoice_host=\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.tun.set(tunnel.Status{Tunnel: tunnel.Tunnel{ID: "tun2", Name: "语音", Provider: "openfrp", Bound: instName, Purpose: tunnel.PurposeVoice,
		AutoStart: true, PublicAddr: "cn-sq.example.net:40001"}})
	r, err := e.s.ApplyVoiceHost(instName)
	if err != nil || r.Addr != "cn-sq.example.net:40001" || r.Current != r.Addr || r.Kept || r.Restart || r.Pending {
		t.Fatalf("写语音地址：%+v %v", r, err)
	}
	// 自己填了别的：不改
	if err := os.WriteFile(cfg, []byte("port=24458\nvoice_host=my.host:1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r, _ := e.s.ApplyVoiceHost(instName); !r.Kept || r.Current != "my.host:1" || !strings.Contains(r.String(), "没有改") {
		t.Fatalf("自己填过的：%+v", r)
	}
	e.tun.setLoadErr(os.ErrPermission)
	if _, err := e.s.ApplyVoiceHost(instName); codeOf(err) != 503 {
		t.Fatalf("隧道配置没读出来：%v", err)
	}
}

// 「开启远程语音」问过没有：存进 settings.json，重开以后还在；只收 no、yes、空。
func TestVoiceAsk(t *testing.T) {
	e := newEnv(t)
	if e.s.VoiceAskOf(instName) != "" {
		t.Fatal("默认没问过")
	}
	if err := e.s.SetVoiceAsk(instName, "maybe"); codeOf(err) != 400 {
		t.Fatalf("乱填：%v", err)
	}
	if err := e.s.SetVoiceAsk("没有这台", VoiceAskNo); codeOf(err) != 404 {
		t.Fatalf("没有这台：%v", err)
	}
	if err := e.s.SetVoiceAsk(instName, VoiceAskNo); err != nil {
		t.Fatal(err)
	}
	if got := e.newService().VoiceAskOf(instName); got != VoiceAskNo {
		t.Fatalf("重开以后：%q", got)
	}
	if v, err := e.s.Voice(instName); err != nil || v.Ask != VoiceAskNo || !v.Capable || v.Loader != "neoforge" || !v.Music || v.Port != 24454 || v.PortFrom != "default" {
		t.Fatalf("状态：%+v %v", v, err)
	}
	if err := e.s.SetVoiceAsk(instName, ""); err != nil || e.s.VoiceAskOf(instName) != "" {
		t.Fatalf("清掉：%v", err)
	}
	e.inst.add(InstInfo{Name: "群组", Dir: t.TempDir(), Core: mcsrc.CoreVelocity, MC: "3.4.0"})
	if v, _ := e.s.Voice("群组"); v.Capable || v.Why == "" || v.Music {
		t.Fatalf("代理端：%+v", v)
	}
}

// 不支持采集的主机仍应报告迁移过来的桥接模组已经安装。
func TestVoiceMusicAndBridgeSeparate(t *testing.T) {
	e := newEnv(t)
	if v, err := e.s.Voice(instName); err != nil || v.Bridge {
		t.Fatalf("还没装桥接模组：%+v %v", v, err)
	}
	e.addSVC()
	if _, err := e.s.InstallBridge(instName, bridge.VariantMain); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		cap             music.Capability
		mode            string
		process, system bool
	}{
		{win11, "process", true, true},
		{win10, "system", false, true},
		{macTap, "process", true, false},
		{music.Capability{}, "", false, false},
	} {
		e.setCap(tc.cap)
		want := tc.process || tc.system
		if v, err := e.s.Voice(instName); err != nil || !v.Bridge || v.Music != want || e.s.CanCapture() != want {
			t.Fatalf("应报已装、音乐共享 %v，实际 %+v %v", want, v, err)
		}
		sv := e.s.Sources()
		c := sv.Capability
		if c != e.status().Capability || c.CanProcess != tc.process || c.CanSystem != tc.system || c.Mode != tc.mode {
			t.Fatalf("音源和广播状态应使用相同的采集能力，得到 %+v，期望 %+v", c, tc)
		}
		if !tc.system && (c.Warning != "" || sv.Devices == nil || len(sv.Devices) != 0 || sv.Error != "") {
			t.Fatalf("不支持整机录音时不应列设备或提示整机录音：%+v", sv)
		}
		if sv.Sources == nil || !want && len(sv.Sources) != 0 || tc.process && len(sv.Sources) == 0 {
			t.Fatalf("音源列表与能力不符：%+v", sv)
		}
	}
}

func (f *fakeInst) setPort(name string, port int) {
	f.mu.Lock()
	f.infos[name].Port = port
	f.mu.Unlock()
}

func (e *env) mustInfo(name string) InstInfo {
	e.t.Helper()
	info, err := e.inst.Info(name)
	if err != nil {
		e.t.Fatal(err)
	}
	return info
}
