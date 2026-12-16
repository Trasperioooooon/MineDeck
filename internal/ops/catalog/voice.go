package catalog

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"unicode/utf8"

	"minedeck/internal/app"
	"minedeck/internal/frpacct"
	"minedeck/internal/musicshare"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
	"minedeck/internal/tunnel"
)

// ---- 开启远程语音（#48，作者 2026-12-09 定）----
//
// 点「启动」时问一次、联机页的语音卡一键开启，两条路用同一个后台任务（kind voice）：装好 Simple Voice Chat → 定语音端口、
// 在游戏隧道旁边建一条语音隧道（平台隧道建在游戏隧道的节点上，自建 frps 用 UDP、公网端口号和游戏的一样；跟随服务器启动和游戏隧道一样，
// 不跟随或者服务器开着时马上启动）→ 把隧道的公网地址写进 voice_host →（可选）装音乐共享的桥接模组 → 记下「开启过」。
// 做过的步骤会跳过：失败以后再来一次，从没做完的那一步接着做。
// 要建平台隧道、占账户的隧道名额，和 tunnel.move 一样「仅人工、仅本机」；问过没有存在 data/music/settings.json（见 musicshare.SetVoiceAsk）。

const voiceLocalMsg = "开启远程语音仅支持在运行 MineDeck 的电脑上操作"

// voiceTunnelStore 开启远程语音要用到的隧道列表（*tunnel.Manager），测试里换成假的。
type voiceTunnelStore interface {
	LoadErr() error
	List() []tunnel.Status
	Add(t tunnel.Tunnel) (*tunnel.Tunnel, error)
	Start(id string) error
	Stop(id string) error
	BindActive(id, bound string, autoStart *bool) error
}

// voiceAcct 穿透平台账户（*frpacct.Service），测试里换成假的。
type voiceAcct interface {
	PlatformStatus(provider string) frpacct.PlatformStatus
	CreateTunnel(ctx context.Context, r frpacct.CreateRequest) (tunnel.Status, error)
}

// globalFrpsAddr 全局设置里自建 frps 的地址（空表示没填）；测试里换掉。
var globalFrpsAddr = func() string { return strings.TrimSpace(app.GetConfig().FrpsAddr) }

// voiceGame 语音隧道要跟着的那条游戏隧道（instance.voice.get 里的 game）。
type voiceGame struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Provider   string `json:"provider"` // openfrp | natfrp | custom
	NodeID     int    `json:"nodeId,omitempty"`
	NodeName   string `json:"nodeName,omitempty"`
	AutoStart  bool   `json:"autoStart"`
	Running    bool   `json:"running"`
	RemotePort int    `json:"remotePort,omitempty"` // 自建 frps 的公网端口
	GlobalFrps bool   `json:"globalFrps,omitempty"` // 自建 frps 用的是全局设置里的服务端
}

// voiceView instance.voice.get 的结果。
type voiceView struct {
	*musicshare.VoiceInfo
	Game *voiceGame `json:"game,omitempty"` // 绑定的游戏隧道（运行中的优先）；没有时没有这一项
	// Block 现在开不了的原因（界面据此灰掉按钮，悬停说明）；能开时为空
	Block string `json:"block,omitempty"`
	// AskNow 点「启动」时该不该问：本机打开、装得了 SVC、有游戏隧道、还没有语音隧道、开得了、没回答过
	AskNow    bool `json:"askNow"`
	Local     bool `json:"local"`
	CanManage bool `json:"canManage"`
}

// voiceTunnelsOf 绑定到 inst 的游戏隧道（运行中的优先，其次第一条）、跟着它的语音隧道 voice、别家的语音隧道 others。
// 语音隧道是跟着游戏隧道的（平台的建在游戏隧道的节点上，自建 frps 的和游戏用同一个公网端口），所以 voice 只认和游戏隧道
// 同一家的那条；游戏隧道换了一家以后还绑着的旧语音隧道算 others，不能当成「已经有语音隧道」（不然在新的这一家开启时会直接
// 复用旧的、报成功，语音地址却还指着旧的）。同一家多出来的第二条不算 others（照旧不管它）。
// 没有游戏隧道时分不出哪条是跟着谁的，第一条算 voice，others 为空。
func voiceTunnelsOf(list []tunnel.Status, inst string) (game, voice *tunnel.Status, others []*tunnel.Status) {
	var voices []*tunnel.Status
	for i := range list {
		st := &list[i]
		if st.Bound != inst {
			continue
		}
		if st.IsVoice() {
			voices = append(voices, st)
			continue
		}
		if game == nil || (st.Running && !game.Running) {
			game = st
		}
	}
	for _, v := range voices {
		switch {
		case game != nil && v.Provider != game.Provider:
			others = append(others, v)
		case voice == nil:
			voice = v
		}
	}
	return game, voice, others
}

func platformTitle(p string) string {
	if p == frpacct.OpenFrp {
		return "OpenFrp"
	}
	return "樱花穿透"
}

// voiceProvTitle 隧道是哪一家的（任务日志里用）：自建 frps 或者平台的名字。
func voiceProvTitle(p string) string {
	if p == "custom" {
		return "自建 frps"
	}
	return platformTitle(p)
}

// voiceBlock 现在开不了远程语音的原因和对应的状态码；能开时为空。已经有语音隧道时只差装 SVC、写地址，不再看游戏隧道和账户。
// 一键装不了 SVC 的核心（Banner、「其他」）上，自己装好了 SVC 的照样能开：只是不用装那一步，建语音隧道、写地址照做
// （v3.3.x 的联机页对它们就给「新建语音隧道」，不能因为加了一键安装反而没了入口）。
func voiceBlock(v *musicshare.VoiceInfo, canOperate bool, game, voice *tunnel.Status, acct voiceAcct) (string, int) {
	switch {
	case !v.Capable && !v.SVC.Installed:
		return v.Why, 400
	case !canOperate:
		return voiceLocalMsg, 403
	case v.Remote.State == "unknown":
		if v.Remote.LoadHint != "" {
			return v.Remote.LoadHint, 503
		}
		return "隧道配置没读出来，请先到「联机」页处理", 503
	case voice != nil:
		return "", 0
	case game == nil:
		return "先为这台服务器开启游戏隧道，再开启远程语音", 400
	}
	switch game.Provider {
	case frpacct.OpenFrp, frpacct.NatFrp:
		if acct == nil || acct.PlatformStatus(game.Provider).State != "connected" {
			return "请先在「设置 → 内网穿透」连接 " + platformTitle(game.Provider) + " 账户", 409
		}
		if game.NodeID <= 0 {
			return "游戏隧道没有记下所在的节点，请在「联机」页手动新建语音隧道", 400
		}
	case "custom":
		if !game.UsesGlobalFrps() {
			return "游戏隧道用的是单独填写的 frps 服务端，请在「联机」页手动添加 UDP 语音隧道", 400
		}
		if globalFrpsAddr() == "" {
			return "请先在「设置 → 内网穿透」填写自建 frps 服务端", 409
		}
	default:
		return "这种穿透方式暂不支持一键开启远程语音", 400
	}
	return "", 0
}

type voiceSetupArgs struct {
	Inst   string `json:"inst"`
	Bridge bool   `json:"bridge"`
}

type voiceAskArgs struct {
	Inst string `json:"inst"`
	Ask  string `json:"ask"`
}

func (c *cat) voiceOps() {
	c.reg.Register(&ops.Op{
		Name: "instance.voice.get", Title: "查看远程语音", Level: ops.Read,
		Desc: "远程语音（Simple Voice Chat 和语音隧道）现在的样子，不联网：capable 这种核心能不能一键装 SVC（why 是原因；装不了但自己装好了的照样能开）；" +
			"svc 装没装（place 是 mods 还是 plugins）；config 是 SVC 的服务端配置（found、port、voiceHost、path）；port 是语音的本地 UDP 端口，" +
			"portFrom 为 config 表示取自配置、default 表示还没有配置；remote 是语音隧道和 voice_host 的状态（同 music.status 的 remote）；" +
			"game 是绑定的游戏隧道；ask 是点「启动」时问过没有（空、no、yes）；block 是现在开不了的原因；askNow 是点「启动」时该不该问。",
		Params: withInst(nil),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[instArgs](a)
			if err != nil {
				return nil, err
			}
			if c.Music == nil {
				return nil, ops.Errorf(500, "音乐共享服务尚未就绪")
			}
			v, err := c.Music.Voice(p.Inst)
			if err != nil {
				return nil, musicErr(err)
			}
			out := &voiceView{VoiceInfo: v, Local: caller.Local, CanManage: caller.Local || caller.RemoteAdmin}
			var game, voice *tunnel.Status
			var others []*tunnel.Status
			if c.Tun != nil && v.Remote.State != "unknown" {
				game, voice, others = voiceTunnelsOf(c.Tun.List(), p.Inst)
			}
			if game != nil {
				out.Game = &voiceGame{ID: game.ID, Name: game.Name, Provider: game.Provider, NodeID: game.NodeID, NodeName: game.NodeName,
					AutoStart: game.AutoStart, Running: game.Running}
				if game.Provider == "custom" {
					out.Game.RemotePort, out.Game.GlobalFrps = game.RemotePort, game.UsesGlobalFrps()
				}
			}
			var acct voiceAcct
			if c.Accounts != nil {
				acct = c.Accounts
			}
			out.Block, _ = voiceBlock(v, caller.Local || caller.RemoteAdmin, game, voice, acct)
			// 点「启动」时只对一键装得了 SVC 的核心问；自己装好 SVC 的别种核心不问，要开去联机页。
			// 已经绑着语音隧道的不问，哪怕它走的是另一家（游戏走平台、语音另走自建 frps 是有人特意这样配的）
			out.AskNow = v.Capable && out.Block == "" && game != nil && voice == nil && len(others) == 0 && v.Ask == ""
			return out, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.voice.setup", Title: "开启远程语音", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, LocalMsg: voiceLocalMsg,
		Desc: "给服务器开启远程语音，返回后台任务编号 taskId（kind voice）：装好 Simple Voice Chat（从 Modrinth，已经装着的跳过）；" +
			"在游戏隧道旁边建一条语音隧道（平台隧道建在游戏隧道的节点上，自建 frps 用 UDP、公网端口号和游戏的一样；跟随服务器启动同游戏隧道，" +
			"不跟随或服务器开着时马上启动；已经有了的不再建——只认和游戏隧道同一家的，游戏隧道换过一家以后还绑着的旧语音隧道会先停掉、解除绑定）；" +
			"把隧道的公网地址写进 voice_host；bridge 为 true 时再装音乐共享的桥接模组。" +
			"做过的步骤会跳过，失败后再调一次从没做完的那一步接着做。做完记下「开启过」，点「启动」时不再问。",
		Params: withInst(map[string]*ops.Schema{
			"bridge": ops.Boolean("同时安装音乐共享组件（MineDeck 桥接模组，只有能用音乐共享的服务器能装）"),
		}),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[voiceSetupArgs](a)
			if err != nil {
				return nil, err
			}
			var tun voiceTunnelStore
			if c.Tun != nil {
				tun = c.Tun
			}
			var acct voiceAcct
			if c.Accounts != nil {
				acct = c.Accounts
			}
			return c.startVoiceSetupWithCaller(caller, p, tun, acct)
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.voice.ask.set", Title: "记下要不要开启远程语音", Level: ops.HumanOnly, NoLog: true,
		Desc:   "点「启动」时问的「开启远程语音」：ask 为 no 表示选了「不需要」，以后不再问（联机页随时能开）；空串清掉，下次点「启动」再问。",
		Params: withInst(map[string]*ops.Schema{"ask": ops.String("no 或空串").OneOf("", "no")}),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[voiceAskArgs](a)
			if err != nil {
				return nil, err
			}
			if c.Music == nil {
				return nil, ops.Errorf(500, "音乐共享服务尚未就绪")
			}
			if err := c.Music.SetVoiceAsk(p.Inst, p.Ask); err != nil {
				return nil, musicErr(err)
			}
			return "ok", nil
		},
	})
}

// startVoiceSetup 同步查一遍能不能开（装不装得了 SVC、有没有游戏隧道、账户连没连），能开就起后台任务。
func (c *cat) startVoiceSetup(p voiceSetupArgs, tun voiceTunnelStore, acct voiceAcct) (map[string]any, error) {
	return c.startVoiceSetupWithCaller(ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}, p, tun, acct)
}

func (c *cat) startVoiceSetupWithCaller(caller ops.Caller, p voiceSetupArgs, tun voiceTunnelStore, acct voiceAcct) (map[string]any, error) {
	if c.Music == nil || tun == nil || c.Mgr == nil {
		return nil, ops.Errorf(500, "隧道或实例服务尚未就绪")
	}
	v, err := c.Music.Voice(p.Inst)
	if err != nil {
		return nil, musicErr(err)
	}
	if p.Bridge && !v.Music {
		return nil, ops.Errorf(400, "这台服务器用不了音乐共享组件")
	}
	if err := tun.LoadErr(); err != nil {
		return nil, ops.Wrap(503, err)
	}
	game, voice, _ := voiceTunnelsOf(tun.List(), p.Inst)
	if why, code := voiceBlock(v, true, game, voice, acct); why != "" {
		return nil, ops.Errorf(code, "%s", why)
	}
	release, ok := acquireMoveKeys("inst:" + p.Inst)
	if !ok {
		return nil, ops.Errorf(409, "这台服务器正在迁移隧道或开启远程语音，请等它做完")
	}
	steps := []string{"安装 Simple Voice Chat", "新建语音隧道", "写入语音地址"}
	if p.Bridge {
		steps = append(steps, "安装音乐共享组件")
	}
	t, ctx := c.Mgr.Tasks.New(fmt.Sprintf("为「%s」开启远程语音", p.Inst), steps)
	t.SetKind("voice")
	t.SetInst(p.Inst)
	go func() {
		defer release()
		c.runVoiceSetup(ctx, caller, t, tun, acct, p)
	}()
	return map[string]any{"taskId": t.ID()}, nil
}

func (c *cat) runVoiceSetup(ctx context.Context, caller ops.Caller, t *tasks.Task, tun voiceTunnelStore, acct voiceAcct, p voiceSetupArgs) {
	restart := false
	fail := func(err error) {
		var me *musicshare.Error
		if errors.As(err, &me) {
			err = me.Err
		}
		t.Fail(err)
	}

	t.StartStep(0)
	svc, err := c.Music.EnsureSVC(ctx, p.Inst)
	if err != nil {
		fail(err)
		return
	}
	if svc == nil {
		t.Logf("已经装着 Simple Voice Chat，跳过")
	} else {
		t.Logf("已从 Modrinth 安装 Simple Voice Chat %s（%s/%s）", svc.Name, svc.Place, svc.File)
		restart = restart || svc.Restart
	}

	t.StartStep(1)
	st, err := c.ensureVoiceTunnel(ctx, caller, t, tun, acct, p.Inst)
	if err != nil {
		fail(err)
		return
	}
	status := ""
	if i, err := c.Mgr.Get(p.Inst); err == nil {
		status = i.Status()
	}
	if !st.Running && (!st.AutoStart || status != "stopped") {
		if err := tun.Start(st.ID); err != nil {
			fail(fmt.Errorf("语音隧道「%s」没能启动：%w", st.Name, err))
			return
		}
		t.Logf("已启动语音隧道「%s」", st.Name)
	} else if !st.Running {
		t.Logf("语音隧道「%s」跟随服务器启动，下次开服时一起启动", st.Name)
	}

	t.StartStep(2)
	r, err := c.Music.ApplyVoiceHost(p.Inst)
	if err != nil {
		fail(err)
		return
	}
	t.Logf("%s", r.String())
	restart = restart || r.Restart

	if p.Bridge {
		t.StartStep(3)
		if v, err := c.Music.Voice(p.Inst); err == nil && v.Bridge {
			t.Logf("已经装着音乐共享组件，跳过")
		} else {
			res, err := c.Music.InstallBridge(p.Inst, "")
			if err != nil {
				fail(err)
				return
			}
			t.Logf("已安装音乐共享组件 %s", res.File)
			restart = restart || res.Restart
		}
	}

	if err := c.Music.SetVoiceAsk(p.Inst, musicshare.VoiceAskYes); err != nil {
		t.Logf("没能记下「开启过」：%v（下次点「启动」可能还会再问）", err)
	}
	result := "远程语音已开启"
	if restart {
		result += "：服务器正在运行，重启后生效"
	}
	t.Finish(result)
}

// ensureVoiceTunnel 已经有语音隧道就用它；没有就定好语音端口（必要时预写 SVC 的配置），在游戏隧道旁边建一条。
// 返回建好（或原有）的那条的最新状态。
func (c *cat) ensureVoiceTunnel(ctx context.Context, caller ops.Caller, t *tasks.Task, tun voiceTunnelStore, acct voiceAcct, inst string) (tunnel.Status, error) {
	if err := tun.LoadErr(); err != nil {
		return tunnel.Status{}, err
	}
	game, voice, others := voiceTunnelsOf(tun.List(), inst)
	// 游戏隧道换过一家以后还绑着的旧语音隧道：等同一家的语音隧道有了（本来就有，或者下面新建成功）再停掉、解除绑定，
	// 隧道本身留着（「设置 → 内网穿透」里还看得到）。新的没建成时不动旧的：游戏走平台、语音特意另走自建 frps 的人
	// 试着在平台上新建一次失败了，原来能用的语音不能跟着没了。留着绑定不放的话，开服前写 voice_host 时可能挑到旧的地址
	handOver := func() error {
		for _, old := range others {
			if old.Running {
				if err := tun.Stop(old.ID); err != nil {
					return fmt.Errorf("新的语音隧道有了，但原来的语音隧道「%s」没能停掉：%w", old.Name, err)
				}
			}
			off := false
			if err := tun.BindActive(old.ID, "", &off); err != nil {
				return fmt.Errorf("新的语音隧道有了，但原来的语音隧道「%s」没能解除绑定：%w", old.Name, err)
			}
			t.Logf("原来的语音隧道「%s」走的是%s，和现在的游戏隧道不是同一家：已停止并解除绑定", old.Name, voiceProvTitle(old.Provider))
		}
		return nil
	}
	if voice != nil {
		t.Logf("已经有语音隧道「%s」，不再新建", voice.Name)
		if err := handOver(); err != nil {
			return tunnel.Status{}, err
		}
		return *voice, nil
	}
	if game == nil {
		return tunnel.Status{}, errors.New("这台服务器的游戏隧道不见了：先为它开启游戏隧道，再开启远程语音")
	}
	port, pre, err := c.Music.VoicePort(inst, func(p int) bool {
		if c.Port > 0 && p == c.Port {
			return true
		}
		lp := app.LocalAdminPort()
		return lp > 0 && p == lp
	})
	if err != nil {
		return tunnel.Status{}, err
	}
	if pre {
		t.Logf("语音端口选了 %d（UDP），已预先写进 Simple Voice Chat 的配置", port)
	} else {
		t.Logf("语音端口 %d（UDP）", port)
	}
	var checkPort func(int) error
	if !caller.Local && isLinuxHeadless() {
		checkPort = c.nonLocalPortChecker(tunnel.PurposeVoice)
	}
	var id string
	switch game.Provider {
	case frpacct.OpenFrp, frpacct.NatFrp:
		if acct == nil {
			return tunnel.Status{}, errors.New("穿透平台账户服务尚未就绪")
		}
		hint := game.PlatformName
		if hint == "" {
			hint = game.Name
		}
		st, err := acct.CreateTunnel(ctx, frpacct.CreateRequest{Provider: game.Provider, Node: game.NodeID, LocalPort: port,
			Purpose: tunnel.PurposeVoice, Bound: inst, NameHint: hint, NonLocal: !caller.Local && isLinuxHeadless(), CheckAllowedPort: checkPort})
		if err != nil {
			return tunnel.Status{}, err
		}
		id = st.ID
		t.Logf("已在 %s 的「%s」节点上新建语音隧道「%s」", platformTitle(game.Provider), orNode(st.NodeName, st.NodeID), st.Name)
		if game.AutoStart {
			on := true
			if err := tun.BindActive(id, inst, &on); err != nil {
				t.Logf("没能把语音隧道设成跟随服务器启动（游戏隧道是跟随的）：%v；这次先直接启动它", err)
			}
		}
	case "custom":
		frps := globalFrpsAddr()
		if !game.UsesGlobalFrps() || frps == "" {
			return tunnel.Status{}, errors.New("游戏隧道用的不是全局设置里的自建 frps，请在「联机」页手动添加 UDP 语音隧道")
		}
		// 公网地址照 frpc 连上以后的算法（frps 地址 + 公网端口）先填上：开服前那一道写 voice_host 时就有地址可写，不用等第一次连上再重启
		added, err := tun.Add(tunnel.Tunnel{Provider: "custom", Name: voiceTunnelName(game.Name, tun.List()), RemotePort: game.RemotePort,
			LocalPort: port, Bound: inst, AutoStart: game.AutoStart, Purpose: tunnel.PurposeVoice, Proto: "udp",
			PublicAddr: net.JoinHostPort(frps, strconv.Itoa(game.RemotePort))})
		if err != nil {
			return tunnel.Status{}, err
		}
		id = added.ID
		t.Logf("已新建自建 frps 语音隧道「%s」（UDP，公网端口 %d）", added.Name, added.RemotePort)
	default:
		return tunnel.Status{}, errors.New("这种穿透方式暂不支持一键开启远程语音")
	}
	if err := handOver(); err != nil {
		return tunnel.Status{}, err
	}
	for _, st := range tun.List() {
		if st.ID == id {
			return st, nil
		}
	}
	return tunnel.Status{}, errors.New("语音隧道建好了，但列表里一时找不到它，请到「联机」页查看")
}

func orNode(name string, id int) string {
	if name != "" {
		return name
	}
	return "#" + strconv.Itoa(id)
}

// voiceTunnelName 自建 frps 语音隧道的名字：游戏隧道的名字加「-voice」（最多 30 个字，撞名时加 -2、-3……）。
func voiceTunnelName(game string, list []tunnel.Status) string {
	taken := map[string]bool{}
	for _, st := range list {
		taken[st.Name] = true
	}
	base := []rune(strings.TrimSpace(game))
	for n := 1; ; n++ {
		suffix := "-voice"
		if n > 1 {
			suffix += "-" + strconv.Itoa(n)
		}
		room := 30 - utf8.RuneCountInString(suffix)
		b := base
		if len(b) > room {
			b = b[:room]
		}
		if name := string(b) + suffix; !taken[name] {
			return name
		}
	}
}
