package catalog

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/bridge"
	"minedeck/internal/frpacct"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/musicshare"
	"minedeck/internal/ops"
	"minedeck/internal/tunnel"
)

// ---- #48 开启远程语音：档位、本机限制、开不了的原因、后台任务的几种走法 ----

// fakeVoiceEnv 假的隧道列表加穿透平台账户（只实现开启远程语音用到的几样）。
type fakeVoiceEnv struct {
	mu        sync.Mutex
	seq       int
	list      []tunnel.Status
	connected map[string]bool
	created   []frpacct.CreateRequest
	createErr error
	added     []tunnel.Tunnel
	started   []string
	stopped   []string
	bound     map[string]bool // 隧道编号 → BindActive 设的跟随
}

func newFakeVoiceEnv(list ...tunnel.Status) *fakeVoiceEnv {
	return &fakeVoiceEnv{list: list, connected: map[string]bool{frpacct.OpenFrp: true, frpacct.NatFrp: true}, bound: map[string]bool{}}
}

func (f *fakeVoiceEnv) LoadErr() error { return nil }

func (f *fakeVoiceEnv) List() []tunnel.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.list)
}

func (f *fakeVoiceEnv) Add(t tunnel.Tunnel) (*tunnel.Tunnel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	t.ID = "v" + strconv.Itoa(f.seq)
	f.added = append(f.added, t)
	f.list = append(f.list, tunnel.Status{Tunnel: t})
	return &t, nil
}

func (f *fakeVoiceEnv) Start(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, id)
	for i := range f.list {
		if f.list[i].ID == id {
			f.list[i].Running = true
		}
	}
	return nil
}

func (f *fakeVoiceEnv) Stop(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, id)
	for i := range f.list {
		if f.list[i].ID == id {
			f.list[i].Running = false
		}
	}
	return nil
}

func (f *fakeVoiceEnv) BindActive(id, bound string, autoStart *bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.list {
		if f.list[i].ID == id {
			f.list[i].Bound = bound
			if autoStart != nil {
				f.list[i].AutoStart = *autoStart
				f.bound[id] = *autoStart
			}
		}
	}
	return nil
}

func (f *fakeVoiceEnv) PlatformStatus(p string) frpacct.PlatformStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.connected[p] {
		return frpacct.PlatformStatus{State: "connected"}
	}
	return frpacct.PlatformStatus{State: "disconnected"}
}

func (f *fakeVoiceEnv) CreateTunnel(_ context.Context, r frpacct.CreateRequest) (tunnel.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, r)
	if f.createErr != nil {
		return tunnel.Status{}, f.createErr
	}
	f.seq++
	st := tunnel.Status{Tunnel: tunnel.Tunnel{ID: "p" + strconv.Itoa(f.seq), Provider: r.Provider, Name: "mc_voice_" + strconv.Itoa(r.LocalPort),
		Bound: r.Bound, Purpose: r.Purpose, NodeID: r.Node, NodeName: "镇江多线", PublicAddr: "cn-zj.example.net:4" + strconv.Itoa(1000+f.seq)}}
	f.list = append(f.list, st)
	return st, nil
}

// voiceCat 「生存服」（Paper 1.21.4，停着）的 plugins 里放好带 configbuilder 的 SVC，音乐共享接到假的隧道列表上。
func voiceCat(t *testing.T, env *fakeVoiceEnv) (*cat, string) {
	t.Helper()
	_, mgr := newCatalogMgr(t)
	i, err := mgr.Get("生存服")
	if err != nil {
		t.Fatal(err)
	}
	jar := filepath.Join(i.Dir, "plugins", "voicechat-bukkit-2.6.27.jar")
	if err := os.MkdirAll(filepath.Dir(jar), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(jar)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range map[string]string{
		"plugin.yml": "name: voicechat\nversion: 2.6.27\nmain: de.maxhenkel.voicechat.Voicechat\n",
		"de/maxhenkel/voicechat/configbuilder/ConfigBuilder.class": "x",
	} {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	music := NewMusic(mgr, env, nil)
	return &cat{Env: Env{Mgr: mgr, Port: 27333, Music: music}}, i.Dir
}

func voiceCfg(t *testing.T, dir string) *bridge.Props {
	t.Helper()
	p, err := bridge.LoadProps(filepath.Join(dir, "plugins", "voicechat", "voicechat-server.properties"))
	if err != nil {
		t.Fatalf("SVC 的配置：%v", err)
	}
	return p
}

func stubFrps(t *testing.T, addr string) {
	old := globalFrpsAddr
	globalFrpsAddr = func() string { return addr }
	t.Cleanup(func() { globalFrpsAddr = old })
}

// 平台隧道：语音隧道建在游戏隧道的节点上、本地端口是预写进 SVC 配置的那个，跟随启动同游戏隧道（服务器停着就不当场启动），
// 公网地址写进 Paper 的 plugins/voicechat/ 配置，记下「开启过」。再来一次不再建。
func TestVoiceSetupPlatform(t *testing.T) {
	game := tunnel.Status{Tunnel: tunnel.Tunnel{ID: "g1", Provider: frpacct.OpenFrp, Name: "生存服", PlatformName: "survival", Bound: "生存服",
		AutoStart: true, Purpose: tunnel.PurposeGame, NodeID: 42, NodeName: "镇江多线"}}
	env := newFakeVoiceEnv(game)
	c, dir := voiceCat(t, env)

	res, err := c.startVoiceSetup(voiceSetupArgs{Inst: "生存服"}, env, env)
	if err != nil {
		t.Fatal(err)
	}
	snap := waitTaskEnded(t, c.Mgr.Tasks, res["taskId"].(string))
	if snap.Err != "" || snap.Kind != "voice" || snap.Inst != "生存服" || len(snap.Steps) != 3 {
		t.Fatalf("任务：%+v", snap)
	}
	for _, s := range snap.Steps {
		if s.Status != "done" {
			t.Fatalf("每一步都该做完：%+v", snap.Steps)
		}
	}
	if len(env.created) != 1 || env.created[0].Node != 42 || env.created[0].Purpose != tunnel.PurposeVoice || env.created[0].Bound != "生存服" ||
		env.created[0].NameHint != "survival" {
		t.Fatalf("新建的平台隧道：%+v", env.created)
	}
	cfg := voiceCfg(t, dir)
	if port, _ := cfg.Get("port"); port != strconv.Itoa(env.created[0].LocalPort) {
		t.Fatalf("隧道的本地端口 %d 应和 SVC 配置里的 %q 一样", env.created[0].LocalPort, port)
	}
	if host, _ := cfg.Get("voice_host"); host != "cn-zj.example.net:41001" {
		t.Fatalf("voice_host：%q", host)
	}
	if !env.bound["p1"] || len(env.started) != 0 {
		t.Fatalf("游戏隧道跟随启动、服务器停着：语音隧道应设成跟随、不当场启动：%v %v", env.bound, env.started)
	}
	if c.Music.VoiceAskOf("生存服") != musicshare.VoiceAskYes {
		t.Fatal("做完应记下开启过")
	}
	// 再来一次：已经有语音隧道，不再建
	res, err = c.startVoiceSetup(voiceSetupArgs{Inst: "生存服"}, env, env)
	if err != nil {
		t.Fatal(err)
	}
	if snap := waitTaskEnded(t, c.Mgr.Tasks, res["taskId"].(string)); snap.Err != "" || len(env.created) != 1 ||
		!slices.ContainsFunc(snap.Log, func(l string) bool { return strings.Contains(l, "不再新建") }) {
		t.Fatalf("再来一次：%+v %d", snap, len(env.created))
	}
}

// 自建 frps：UDP、公网端口号和游戏隧道一样，公网地址按全局 frps 先填上；游戏隧道不跟随时当场启动。
// 平台建隧道失败：停在第二步（第一步已做完），没有记「开启过」；修好再来从第二步接着做。
func TestVoiceSetupCustomAndRetry(t *testing.T) {
	stubFrps(t, "frps.example.com")
	game := tunnel.Status{Tunnel: tunnel.Tunnel{ID: "g1", Provider: "custom", Name: "生存服游戏", Bound: "生存服", RemotePort: 30001,
		LocalPort: 25565, Purpose: tunnel.PurposeGame, Proto: "tcp"}}
	env := newFakeVoiceEnv(game)
	c, dir := voiceCat(t, env)
	res, err := c.startVoiceSetup(voiceSetupArgs{Inst: "生存服"}, env, env)
	if err != nil {
		t.Fatal(err)
	}
	if snap := waitTaskEnded(t, c.Mgr.Tasks, res["taskId"].(string)); snap.Err != "" {
		t.Fatalf("自建 frps：%+v", snap)
	}
	if len(env.added) != 1 {
		t.Fatalf("应新建一条：%+v", env.added)
	}
	a := env.added[0]
	if a.Provider != "custom" || a.Proto != "udp" || a.Purpose != tunnel.PurposeVoice || a.RemotePort != 30001 || a.AutoStart ||
		a.PublicAddr != "frps.example.com:30001" || a.Name != "生存服游戏-voice" || a.Bound != "生存服" {
		t.Fatalf("自建 frps 语音隧道：%+v", a)
	}
	if port, _ := voiceCfg(t, dir).Get("port"); port != strconv.Itoa(a.LocalPort) {
		t.Fatalf("本地端口 %d、配置 %q", a.LocalPort, port)
	}
	if host, _ := voiceCfg(t, dir).Get("voice_host"); host != "frps.example.com:30001" {
		t.Fatalf("voice_host：%q", host)
	}
	if !slices.Equal(env.started, []string{"v1"}) {
		t.Fatalf("不跟随的应当场启动：%v", env.started)
	}

	// 另一台：平台建隧道失败
	env2 := newFakeVoiceEnv(tunnel.Status{Tunnel: tunnel.Tunnel{ID: "g2", Provider: frpacct.NatFrp, Name: "游戏", Bound: "生存服",
		Purpose: tunnel.PurposeGame, NodeID: 7}})
	env2.createErr = errors.New("隧道数量已达账户上限")
	c2, _ := voiceCat(t, env2)
	res, err = c2.startVoiceSetup(voiceSetupArgs{Inst: "生存服"}, env2, env2)
	if err != nil {
		t.Fatal(err)
	}
	snap := waitTaskEnded(t, c2.Mgr.Tasks, res["taskId"].(string))
	if snap.Err != "隧道数量已达账户上限" || snap.Steps[0].Status != "done" || snap.Steps[1].Status != "error" || snap.Steps[2].Status == "done" {
		t.Fatalf("建隧道失败：%+v", snap)
	}
	if c2.Music.VoiceAskOf("生存服") != "" {
		t.Fatal("失败了不该记开启过")
	}
	env2.createErr = nil
	res, _ = c2.startVoiceSetup(voiceSetupArgs{Inst: "生存服"}, env2, env2)
	if snap := waitTaskEnded(t, c2.Mgr.Tasks, res["taskId"].(string)); snap.Err != "" || len(env2.created) != 2 ||
		!slices.ContainsFunc(snap.Log, func(l string) bool { return strings.Contains(l, "已经装着 Simple Voice Chat") }) {
		t.Fatalf("修好再来：%+v", snap)
	}
	// 游戏隧道不跟随、服务器停着：语音隧道当场启动
	if !slices.Contains(env2.started, "p1") {
		t.Fatalf("不跟随的应当场启动：%v", env2.started)
	}
}

// 开不了的情况同步报错（不起任务）：没有游戏隧道、账户没连、单独填的 frps、全局 frps 没填、Paper 要装音乐共享组件。
func TestVoiceSetupBlocked(t *testing.T) {
	cases := []struct {
		name  string
		list  []tunnel.Status
		frps  string
		down  bool
		args  voiceSetupArgs
		code  int
		label string
	}{
		{"没有游戏隧道", nil, "", false, voiceSetupArgs{}, 400, "先为这台服务器开启游戏隧道"},
		{"账户没连", []tunnel.Status{{Tunnel: tunnel.Tunnel{ID: "g", Provider: frpacct.OpenFrp, Bound: "生存服", NodeID: 3}}}, "", true, voiceSetupArgs{}, 409, "连接 OpenFrp 账户"},
		{"没记节点", []tunnel.Status{{Tunnel: tunnel.Tunnel{ID: "g", Provider: frpacct.NatFrp, Bound: "生存服"}}}, "", false, voiceSetupArgs{}, 400, "没有记下所在的节点"},
		{"单独的 frps", []tunnel.Status{{Tunnel: tunnel.Tunnel{ID: "g", Provider: "custom", Bound: "生存服", ServerAddr: "a.example", ServerPort: 7000, RemotePort: 1}}}, "x", false, voiceSetupArgs{}, 400, "单独填写的 frps"},
		{"全局 frps 没填", []tunnel.Status{{Tunnel: tunnel.Tunnel{ID: "g", Provider: "custom", Bound: "生存服", RemotePort: 1}}}, "", false, voiceSetupArgs{}, 409, "填写自建 frps"},
		{"Paper 装音乐共享组件", []tunnel.Status{{Tunnel: tunnel.Tunnel{ID: "g", Provider: "custom", Bound: "生存服", RemotePort: 1}}}, "x", false, voiceSetupArgs{Bridge: true}, 400, "用不了音乐共享组件"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stubFrps(t, tc.frps)
			env := newFakeVoiceEnv(tc.list...)
			if tc.down {
				env.connected = map[string]bool{}
			}
			c, _ := voiceCat(t, env)
			tc.args.Inst = "生存服"
			if _, err := c.startVoiceSetup(tc.args, env, env); ops.CodeOf(err) != tc.code || !strings.Contains(err.Error(), tc.label) {
				t.Fatalf("%v（应 %d、含「%s」）", err, tc.code, tc.label)
			}
			if len(env.created)+len(env.added) != 0 {
				t.Fatal("开不了时不该建隧道")
			}
		})
	}
}

// 经操作层：看状态是读操作（局域网、AI 都能看，局域网看到的 block 是「仅本机」、不问）；开启仅人工、仅本机；
// 记「不需要」仅人工（局域网能记），记了以后点「启动」不再问。
func TestVoiceOpsPermissions(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	stubFrps(t, "frps.example.com")
	ctx := context.Background()
	ui := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.9"}
	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "远程管理员", SessionID: "s-voice", RemoteAdmin: true}
	asst := ops.Caller{Source: ops.SrcAssistant, Actor: "本机", Session: "s1", Local: true}
	mcp := ops.Caller{Source: ops.SrcMCP, Actor: "某个客户端", Local: true}
	get := func(c ops.Caller) *voiceView {
		t.Helper()
		v, err := reg.Do(ctx, c, "instance.voice.get", ops.Args(`{"inst":"生存服"}`))
		if err != nil {
			t.Fatal(err)
		}
		return v.(*voiceView)
	}
	if v := get(ui); v.Game != nil || v.AskNow || !strings.Contains(v.Block, "游戏隧道") || !v.Capable || v.Loader != "paper" || v.Music {
		t.Fatalf("没有游戏隧道：%+v", v)
	}
	// 用真的隧道列表加一条自建 frps（全局服务端）的游戏隧道
	if _, err := reg.Do(ctx, ui, "tunnel.add", ops.Args(`{"provider":"custom","name":"生存服游戏","remotePort":30001,"localPort":25565,"boundInstance":"生存服"}`)); err != nil {
		t.Fatal(err)
	}
	v := get(ui)
	if v.Game == nil || !v.Game.GlobalFrps || v.Game.RemotePort != 30001 || v.Block != "" || !v.AskNow || !v.Local {
		t.Fatalf("本机、有游戏隧道、没问过：%+v %+v", v, v.Game)
	}
	if v := get(lan); v.AskNow || v.Block != voiceLocalMsg || v.Local {
		t.Fatalf("普通局域网：%+v", v)
	}
	if v := get(remoteAdmin); !v.AskNow || v.Block != "" || v.Local {
		t.Fatalf("远程管理员应解除 voiceBlock（保持 Local=false）：%+v", v)
	}
	if v := get(asst); v.Game == nil {
		t.Fatal("AI 能看")
	}
	// 开启：非 RemoteAdmin 局域网 403（仅本机）、AI 403（仅人工），都不起任务
	for _, c := range []ops.Caller{lan, asst, mcp} {
		if _, err := reg.Do(ctx, c, "instance.voice.setup", ops.Args(`{"inst":"生存服"}`)); ops.CodeOf(err) != 403 {
			t.Fatalf("%s 开启远程语音应 403：%v", c.Source, err)
		}
	}
	// 远程管理员过得了权限这一关，任务起得来（成不成不管：测试里不联网，装不上 SVC）。
	// 要等它结束：不等的话它还占着「生存服」，后面的用例开同名服务器的语音会撞上（12-22 CI 上碰到过）
	res, err := reg.Do(ctx, remoteAdmin, "instance.voice.setup", ops.Args(`{"inst":"生存服"}`))
	if err != nil {
		t.Fatalf("RemoteAdmin 应能开启远程语音：%v", err)
	}
	waitTaskEnded(t, mgr.Tasks, res.(map[string]any)["taskId"].(string))
	// 记「不需要」：AI 不行，局域网可以；记了不再问；清掉又问
	if _, err := reg.Do(ctx, asst, "instance.voice.ask.set", ops.Args(`{"inst":"生存服","ask":"no"}`)); ops.CodeOf(err) != 403 {
		t.Fatalf("AI 记不需要应 403：%v", err)
	}
	if _, err := reg.Do(ctx, lan, "instance.voice.ask.set", ops.Args(`{"inst":"生存服","ask":"yes"}`)); ops.CodeOf(err) != 400 {
		t.Fatalf("ask 只收 no 和空：%v", err)
	}
	if _, err := reg.Do(ctx, lan, "instance.voice.ask.set", ops.Args(`{"inst":"生存服","ask":"no"}`)); err != nil {
		t.Fatal(err)
	}
	if v := get(ui); v.AskNow || v.Ask != "no" || v.Block != "" {
		t.Fatalf("记了不需要：%+v", v)
	}
	if _, err := reg.Do(ctx, ui, "instance.voice.ask.set", ops.Args(`{"inst":"生存服","ask":""}`)); err != nil {
		t.Fatal(err)
	}
	if v := get(ui); !v.AskNow {
		t.Fatalf("清掉以后又问：%+v", v)
	}
}

// voiceRegCore 把夹具里的「生存服」换成别的核心（1.20.1，停着），用真的隧道列表。svc 是自己装的 SVC 的样子（都带 configbuilder）：
// "mod" 在 mods 里放一个 Fabric 版，"plugin" 只建 plugins 文件夹、放一个 Bukkit 插件版，空串不装。
func voiceRegCore(t *testing.T, core mcsrc.Core, svc string) (*ops.Registry, *inst.Manager, string) {
	t.Helper()
	newCatalog(t) // 定好数据目录，写好「生存服」的文件夹
	dir := filepath.Join(app.ServersDir, "s1")
	s, _ := json.Marshal(inst.Settings{Name: "生存服", Core: core, MC: "1.20.1", XmxMB: 2048, XmsMB: 1024})
	if err := os.WriteFile(filepath.Join(dir, "instance.json"), s, 0o644); err != nil {
		t.Fatal(err)
	}
	if svc != "" {
		jar, meta, body := filepath.Join(dir, "mods", "voicechat-fabric-1.20.1-2.5.26.jar"), "fabric.mod.json", `{"id":"voicechat","version":"1.20.1-2.5.26"}`
		if svc == "plugin" {
			jar, meta, body = filepath.Join(dir, "plugins", "voicechat-bukkit-2.6.27.jar"), "plugin.yml", "name: voicechat\nversion: 2.6.27\nmain: de.maxhenkel.voicechat.Voicechat\n"
		}
		if err := os.MkdirAll(filepath.Dir(jar), 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(jar)
		if err != nil {
			t.Fatal(err)
		}
		zw := zip.NewWriter(f)
		for name, body := range map[string]string{
			meta: body,
			"de/maxhenkel/voicechat/configbuilder/ConfigBuilder.class": "x",
		} {
			w, _ := zw.Create(name)
			_, _ = w.Write([]byte(body))
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	return New(Env{Mgr: mgr, Tun: tunnel.NewManager(), Port: 27333}), mgr, dir
}

// 一键装不了 SVC 的核心（Banner、「其他」）：自己装好了 SVC 的照样能开（v3.3.x 的联机页对它们就给「新建语音隧道」），
// 不用装那一步，建隧道、写地址照做；只是点「启动」时不问。没装的同步报原因、不起任务、不建隧道。
func TestVoiceSetupManualSVCOnOtherCores(t *testing.T) {
	ctx := context.Background()
	ui := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	const addGame = `{"provider":"custom","name":"生存服游戏","remotePort":30001,"localPort":25565,"boundInstance":"生存服","autoStart":true}`
	voiceTunnels := func(reg *ops.Registry) int {
		t.Helper()
		v, err := reg.Do(ctx, ui, "instance.voice.get", ops.Args(`{"inst":"生存服"}`))
		if err != nil {
			t.Fatal(err)
		}
		return len(v.(*voiceView).Remote.Tunnels)
	}
	for _, core := range []mcsrc.Core{mcsrc.CoreBanner, mcsrc.CoreOther} {
		t.Run(string(core)+"/自己装好了", func(t *testing.T) {
			stubFrps(t, "frps.example.com")
			reg, mgr, dir := voiceRegCore(t, core, "mod")
			if _, err := reg.Do(ctx, ui, "tunnel.add", ops.Args(addGame)); err != nil {
				t.Fatal(err)
			}
			got, err := reg.Do(ctx, ui, "instance.voice.get", ops.Args(`{"inst":"生存服"}`))
			if err != nil {
				t.Fatal(err)
			}
			if v := got.(*voiceView); v.Capable || v.Why == "" || !v.SVC.Installed || v.Block != "" || v.AskNow || v.Game == nil {
				t.Fatalf("一键装不了、自己装好了：应开得了（block 为空）、点启动不问：%+v", v)
			}
			res, err := reg.Do(ctx, ui, "instance.voice.setup", ops.Args(`{"inst":"生存服"}`))
			if err != nil {
				t.Fatalf("自己装好了 SVC 应开得了：%v", err)
			}
			snap := waitTaskEnded(t, mgr.Tasks, res.(map[string]any)["taskId"].(string))
			if snap.Err != "" || !slices.ContainsFunc(snap.Log, func(l string) bool { return strings.Contains(l, "已经装着 Simple Voice Chat") }) {
				t.Fatalf("任务：%+v", snap)
			}
			if n := voiceTunnels(reg); n != 1 {
				t.Fatalf("应建好一条语音隧道，现在 %d 条", n)
			}
			p, err := bridge.LoadProps(filepath.Join(dir, "config", "voicechat", "voicechat-server.properties"))
			if err != nil {
				t.Fatalf("SVC 的配置（模组版在 config/voicechat/）：%v", err)
			}
			if host, _ := p.Get("voice_host"); host != "frps.example.com:30001" {
				t.Fatalf("voice_host：%q", host)
			}
		})
		t.Run(string(core)+"/没装", func(t *testing.T) {
			stubFrps(t, "frps.example.com")
			reg, _, _ := voiceRegCore(t, core, "")
			if _, err := reg.Do(ctx, ui, "tunnel.add", ops.Args(addGame)); err != nil {
				t.Fatal(err)
			}
			got, err := reg.Do(ctx, ui, "instance.voice.get", ops.Args(`{"inst":"生存服"}`))
			if err != nil {
				t.Fatal(err)
			}
			if v := got.(*voiceView); v.Capable || v.SVC.Installed || !strings.Contains(v.Block, "暂不支持一键安装") || v.AskNow {
				t.Fatalf("一键装不了、也没装：应说原因、不问：%+v", v)
			}
			if _, err := reg.Do(ctx, ui, "instance.voice.setup", ops.Args(`{"inst":"生存服"}`)); ops.CodeOf(err) != 400 || !strings.Contains(err.Error(), "暂不支持一键安装") {
				t.Fatalf("没装 SVC 应 400 说原因：%v", err)
			}
			if n := voiceTunnels(reg); n != 0 {
				t.Fatalf("开不了时不该建隧道，现在 %d 条", n)
			}
		})
	}
}

// 「其他」核心上只有 plugins 文件夹的（按原样接管的 Spigot 一类插件服），自己装的是 Bukkit 插件版：照样认得出、开得了，
// 配置按插件版的位置（plugins/voicechat/）读写。v3.3.x 的联机页是照模组清单认的，那份清单对这种服务器读的就是 plugins。
func TestVoiceSetupManualPluginSVCOnOtherCore(t *testing.T) {
	ctx := context.Background()
	ui := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	stubFrps(t, "frps.example.com")
	reg, mgr, dir := voiceRegCore(t, mcsrc.CoreOther, "plugin")
	if _, err := reg.Do(ctx, ui, "tunnel.add", ops.Args(`{"provider":"custom","name":"生存服游戏","remotePort":30001,"localPort":25565,"boundInstance":"生存服","autoStart":true}`)); err != nil {
		t.Fatal(err)
	}
	got, err := reg.Do(ctx, ui, "instance.voice.get", ops.Args(`{"inst":"生存服"}`))
	if err != nil {
		t.Fatal(err)
	}
	if v := got.(*voiceView); v.Capable || !v.SVC.Installed || v.SVC.Place != "plugins" || v.SVC.Loader != "bukkit" ||
		v.Config.Path != "plugins/voicechat/voicechat-server.properties" || v.Block != "" || v.AskNow {
		t.Fatalf("只有 plugins 的「其他」核心、插件版 SVC：%+v", v)
	}
	res, err := reg.Do(ctx, ui, "instance.voice.setup", ops.Args(`{"inst":"生存服"}`))
	if err != nil {
		t.Fatal(err)
	}
	if snap := waitTaskEnded(t, mgr.Tasks, res.(map[string]any)["taskId"].(string)); snap.Err != "" {
		t.Fatalf("任务：%+v", snap)
	}
	p, err := bridge.LoadProps(filepath.Join(dir, "plugins", "voicechat", "voicechat-server.properties"))
	if err != nil {
		t.Fatalf("插件版的配置应在 plugins/voicechat/：%v", err)
	}
	if host, _ := p.Get("voice_host"); host != "frps.example.com:30001" {
		t.Fatalf("voice_host：%q", host)
	}
	if _, err := os.Stat(filepath.Join(dir, "config", "voicechat")); err == nil {
		t.Fatal("不该在 config/voicechat/ 下再写一份")
	}
}

// 语音隧道只认和游戏隧道同一家的。游戏隧道换了一家以后还绑着的旧语音隧道不算「已经有了」：
// 在新的这一家照常新建，旧的那条停掉、解除绑定（隧道本身留着）。以前不分哪家，会直接复用旧的、报成功。
func TestVoiceSetupDoesNotReuseOtherProvidersVoiceTunnel(t *testing.T) {
	find := func(env *fakeVoiceEnv, id string) tunnel.Status {
		t.Helper()
		for _, st := range env.List() {
			if st.ID == id {
				return st
			}
		}
		t.Fatalf("列表里没有 %s", id)
		return tunnel.Status{}
	}
	t.Run("从平台换到自建 frps", func(t *testing.T) {
		stubFrps(t, "frps.example.com")
		game := tunnel.Status{Tunnel: tunnel.Tunnel{ID: "g1", Provider: "custom", Name: "生存服-frps", Bound: "生存服", RemotePort: 30001,
			LocalPort: 25565, AutoStart: true, Purpose: tunnel.PurposeGame, Proto: "tcp"}}
		old := tunnel.Status{Tunnel: tunnel.Tunnel{ID: "old", Provider: frpacct.OpenFrp, Name: "mc_voice_old", Bound: "生存服", AutoStart: true,
			Purpose: tunnel.PurposeVoice, NodeID: 42, PublicAddr: "old.example.net:41000"}, Running: true}
		env := newFakeVoiceEnv(game, old)
		c, dir := voiceCat(t, env)
		res, err := c.startVoiceSetup(voiceSetupArgs{Inst: "生存服"}, env, env)
		if err != nil {
			t.Fatal(err)
		}
		snap := waitTaskEnded(t, c.Mgr.Tasks, res["taskId"].(string))
		if snap.Err != "" {
			t.Fatalf("任务：%+v", snap)
		}
		if len(env.added) != 1 || env.added[0].Provider != "custom" || env.added[0].Proto != "udp" || len(env.created) != 0 {
			t.Fatalf("应在自建 frps 上新建一条 UDP 语音隧道：added=%+v created=%+v", env.added, env.created)
		}
		if o := find(env, "old"); o.Bound != "" || o.AutoStart || o.Running || !slices.Contains(env.stopped, "old") {
			t.Fatalf("旧的平台语音隧道应停掉、解除绑定：%+v（停过的 %v）", o.Tunnel, env.stopped)
		}
		if !slices.ContainsFunc(snap.Log, func(l string) bool {
			return strings.Contains(l, "mc_voice_old") && strings.Contains(l, "已停止并解除绑定")
		}) {
			t.Fatalf("任务日志里应说旧的那条怎么处理了：%q", snap.Log)
		}
		if host, _ := voiceCfg(t, dir).Get("voice_host"); host != "frps.example.com:30001" {
			t.Fatalf("voice_host 应是新隧道的地址：%q", host)
		}
	})
	t.Run("从自建 frps 换到平台", func(t *testing.T) {
		stubFrps(t, "frps.example.com")
		game := tunnel.Status{Tunnel: tunnel.Tunnel{ID: "g1", Provider: frpacct.OpenFrp, Name: "生存服", PlatformName: "survival", Bound: "生存服",
			AutoStart: true, Purpose: tunnel.PurposeGame, NodeID: 42, NodeName: "镇江多线"}}
		old := tunnel.Status{Tunnel: tunnel.Tunnel{ID: "old", Provider: "custom", Name: "生存服-frps-voice", Bound: "生存服", AutoStart: true,
			Purpose: tunnel.PurposeVoice, Proto: "udp", RemotePort: 30001, LocalPort: 24454, PublicAddr: "frps.example.com:30001"}}
		env := newFakeVoiceEnv(game, old)
		c, _ := voiceCat(t, env)
		res, err := c.startVoiceSetup(voiceSetupArgs{Inst: "生存服"}, env, env)
		if err != nil {
			t.Fatal(err)
		}
		if snap := waitTaskEnded(t, c.Mgr.Tasks, res["taskId"].(string)); snap.Err != "" {
			t.Fatalf("任务：%+v", snap)
		}
		if len(env.created) != 1 || env.created[0].Provider != frpacct.OpenFrp || env.created[0].Node != 42 || len(env.added) != 0 {
			t.Fatalf("应在游戏隧道的平台和节点上新建：created=%+v added=%+v", env.created, env.added)
		}
		if o := find(env, "old"); o.Bound != "" || o.AutoStart {
			t.Fatalf("旧的自建 frps 语音隧道应解除绑定：%+v", o.Tunnel)
		}
		if len(env.stopped) != 0 {
			t.Fatalf("旧的那条没在运行，不该去停它：%v", env.stopped)
		}
	})
	t.Run("同一家的照旧复用，没有游戏隧道时第一条算数", func(t *testing.T) {
		list := []tunnel.Status{
			{Tunnel: tunnel.Tunnel{ID: "g", Provider: frpacct.NatFrp, Bound: "生存服", Purpose: tunnel.PurposeGame, NodeID: 7}},
			{Tunnel: tunnel.Tunnel{ID: "vc", Provider: "custom", Bound: "生存服", Purpose: tunnel.PurposeVoice}},
			{Tunnel: tunnel.Tunnel{ID: "vn", Provider: frpacct.NatFrp, Bound: "生存服", Purpose: tunnel.PurposeVoice}},
			{Tunnel: tunnel.Tunnel{ID: "x", Provider: frpacct.NatFrp, Bound: "别的服", Purpose: tunnel.PurposeVoice}},
		}
		game, voice, others := voiceTunnelsOf(list, "生存服")
		if game == nil || game.ID != "g" || voice == nil || voice.ID != "vn" || len(others) != 1 || others[0].ID != "vc" {
			t.Fatalf("有游戏隧道：game=%v voice=%v others=%v", game, voice, others)
		}
		game, voice, others = voiceTunnelsOf(list[1:], "生存服")
		if game != nil || voice == nil || voice.ID != "vc" || len(others) != 0 {
			t.Fatalf("没有游戏隧道：第一条算数，分不出别家的：game=%v voice=%v others=%v", game, voice, others)
		}
		// 同一家多出来的第二条不算别家的（照旧不管它，不会被停掉解绑）
		two := append(slices.Clone(list[:1]), list[2], tunnel.Status{Tunnel: tunnel.Tunnel{ID: "vn2", Provider: frpacct.NatFrp, Bound: "生存服", Purpose: tunnel.PurposeVoice}})
		if _, voice, others = voiceTunnelsOf(two, "生存服"); voice == nil || voice.ID != "vn" || len(others) != 0 {
			t.Fatalf("同一家的两条：voice=%v others=%v", voice, others)
		}
	})
	// 游戏走平台、语音特意另走自建 frps 的人，试着在平台上新建一次语音隧道却失败了（额度、网络）：原来的那条不能跟着没了
	t.Run("新的没建成时不动旧的", func(t *testing.T) {
		stubFrps(t, "frps.example.com")
		game := tunnel.Status{Tunnel: tunnel.Tunnel{ID: "g1", Provider: frpacct.OpenFrp, Name: "生存服", Bound: "生存服",
			AutoStart: true, Purpose: tunnel.PurposeGame, NodeID: 42, NodeName: "镇江多线"}}
		old := tunnel.Status{Tunnel: tunnel.Tunnel{ID: "old", Provider: "custom", Name: "自己配的语音", Bound: "生存服", AutoStart: true,
			Purpose: tunnel.PurposeVoice, Proto: "udp", ServerAddr: "voice.example.org", ServerPort: 7000, RemotePort: 31000, LocalPort: 24454,
			PublicAddr: "voice.example.org:31000"}, Running: true}
		env := newFakeVoiceEnv(game, old)
		env.createErr = errors.New("隧道数量已达账户上限")
		c, _ := voiceCat(t, env)
		res, err := c.startVoiceSetup(voiceSetupArgs{Inst: "生存服"}, env, env)
		if err != nil {
			t.Fatal(err)
		}
		if snap := waitTaskEnded(t, c.Mgr.Tasks, res["taskId"].(string)); snap.Err != "隧道数量已达账户上限" {
			t.Fatalf("应停在建隧道那一步：%+v", snap)
		}
		if o := find(env, "old"); o.Bound != "生存服" || !o.AutoStart || !o.Running || len(env.stopped) != 0 {
			t.Fatalf("新的没建成，原来的语音隧道应原样留着：%+v（停过的 %v）", o.Tunnel, env.stopped)
		}
		// 修好再来：这回建成了，再交接
		env.createErr = nil
		res, err = c.startVoiceSetup(voiceSetupArgs{Inst: "生存服"}, env, env)
		if err != nil {
			t.Fatal(err)
		}
		if snap := waitTaskEnded(t, c.Mgr.Tasks, res["taskId"].(string)); snap.Err != "" {
			t.Fatalf("修好再来：%+v", snap)
		}
		if o := find(env, "old"); o.Bound != "" || o.AutoStart || o.Running {
			t.Fatalf("新的建成以后，原来的那条应停掉、解除绑定：%+v", o.Tunnel)
		}
	})
}

// 游戏走平台、语音另走自建 frps（平台节点不支持 UDP 时有人这样配）：已经绑着语音隧道，点「启动」时不问。
func TestVoiceAskNowFalseWhenVoiceGoesThroughAnotherProvider(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		t.Skip("此用例覆盖 Windows 和 macOS")
	}
	reg, _ := newCatalog(t)
	stubFrps(t, "frps.example.com")
	ctx := context.Background()
	ui := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	for _, body := range []string{
		`{"provider":"custom","name":"生存服游戏","remotePort":30001,"localPort":25565,"boundInstance":"生存服"}`,
	} {
		if _, err := reg.Do(ctx, ui, "tunnel.add", ops.Args(body)); err != nil {
			t.Fatal(err)
		}
	}
	get := func() *voiceView {
		t.Helper()
		v, err := reg.Do(ctx, ui, "instance.voice.get", ops.Args(`{"inst":"生存服"}`))
		if err != nil {
			t.Fatal(err)
		}
		return v.(*voiceView)
	}
	if v := get(); !v.AskNow {
		t.Fatalf("只有游戏隧道、没问过：应当问：%+v", v)
	}
	// 再绑一条别家的语音隧道（这里用樱花的，手动添加的那种）
	if _, err := reg.Do(ctx, ui, "tunnel.add", ops.Args(`{"provider":"natfrp","name":"语音","credential":"test-credential-000","proxyId":"12345","purpose":"voice","boundInstance":"生存服"}`)); err != nil {
		t.Fatal(err)
	}
	if v := get(); v.AskNow || len(v.Remote.Tunnels) != 1 {
		t.Fatalf("已经绑着语音隧道（走另一家）：不该再问：askNow=%v 语音隧道 %d 条", v.AskNow, len(v.Remote.Tunnels))
	}
}
