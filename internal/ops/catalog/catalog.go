// Package catalog 登记 MineDeck 的具体操作。网页接口只做 HTTP 适配（解析请求 → ops.Do → 写回响应），
// 以后的 AI 助手也从这里拿工具清单（设计文档 §5.2）。各操作的处理逻辑原样搬自原来的网页处理函数，
// 响应内容和状态码不变。
package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"

	"minedeck/internal/ai"
	"minedeck/internal/app"
	"minedeck/internal/cases"
	"minedeck/internal/chatai"
	"minedeck/internal/cloudconn"
	"minedeck/internal/companion"
	"minedeck/internal/dl"
	"minedeck/internal/frpacct"
	"minedeck/internal/inst"
	"minedeck/internal/mcdr"
	"minedeck/internal/modcart"
	"minedeck/internal/musicshare"
	"minedeck/internal/news"
	"minedeck/internal/ops"
	"minedeck/internal/toolbox"
	"minedeck/internal/tunnel"
	"minedeck/internal/worldimport"
)

// Env 操作要用到的东西，由 web.New 注入。
type Env struct {
	Mgr      *inst.Manager
	Tun      *tunnel.Manager
	AI       *ai.Service // nil 时按程序目录建一个（main 自己建好传进来，好在启动时调 Start）
	Port     int         // 实际监听端口
	Shutdown func()      // 退出程序（「退出 MineDeck」和自动更新用）

	// Music 音乐共享（第五阶段）；nil 时按程序目录建一个（Mgr、Tun 都有时）
	Music *musicshare.Service

	// GameChat 游戏内聊天 AI（第四阶段）；nil 时建一个（有 Mgr 时），服务器每输出一行都交给它认聊天。
	// Token 是 MineDeck 这次启动的访问令牌：和应用内助手一样，原样出现在要发给 AI 的内容里就换成 ***。
	GameChat *chatai.Service
	Token    string

	// Companion AI 伙伴（第七阶段）；nil 时建一个（有 Mgr 时）。任务做完或失败时经游戏内 AI 用模板通知发起的玩家。
	Companion *companion.Service

	// ModCart 自选模组的购物车；nil 时按程序目录建一个（存在 <程序目录>/data/modcart/，用真的 Modrinth）。测试换成假的 Modrinth。
	ModCart *modcart.Service

	// Cases 故障案例；nil 时建一个（有 Mgr 时）
	Cases *cases.Service
	// World 地图导入；nil 时建一个（有 Mgr 时），建好就先处理上次没走完的换地图记录（见 worldimport.RecoverAll）。
	World *worldimport.Service

	// Toolbox 工具箱（离线皮肤包、导出 Modrinth 整合包）；nil 时按程序目录自动建一个。
	Toolbox *toolbox.Service

	// News 资讯；nil 时建一个（见 NewNews）。main 自己建好传进来，启动后调 Start。
	News *news.Service

	// Accounts 穿透平台账户（OpenFrp、樱花穿透）；nil 时建一个（见 NewAccounts）。main 自己建好传进来，退出时调 Close。
	Accounts *frpacct.Service

	// CloudFrameOK 在每次打开云服务器框时检查宿主来源过滤。未提供时禁止打开。
	CloudFrameOK func() bool
	Cloud        *cloudconn.Manager
}

// InitCloud 由 main 在创建注册表前调用，以便退出时关闭同一个管理器。
func (env *Env) InitCloud() {
	if env.Cloud == nil {
		env.Cloud = cloudconn.New(cloudconn.Options{Port: env.Port, FrameOK: env.CloudFrameOK})
	}
}

// NewAI 按程序目录建 AI 接入层：设置、价格缓存和用量放在 <程序目录>/data/ai/，各家 Key 分别加密存进
// secrets.json，价格数据先从自家下载镜像取，取不到再经 GitHub 加速站、直连。只读设置，不联网。
func NewAI() *ai.Service { return ai.NewService(aiOptions()) }

// aiOptions NewAI 的构造选项。单独成一个函数，是为了用例能核对程序实际用的价格下载地址，不必真的联网。
func aiOptions() ai.Options {
	return ai.Options{Dir: filepath.Join(app.Base, "data", "ai"), Keys: app.Secrets(), Mirrors: dl.PriceMirrors}
}

type cat struct {
	Env
	reg       *ops.Registry
	mcdrCache *mcdr.Cache
	kept      propsKeeper // 各台服务器这一次运行里保存过的 server.properties 项，见 props_keep.go
}

// New 建好注册表并登记全部操作；操作记录写在 <程序目录>/logs/ops/。
// 定时任务和崩溃自动重启也经 inst 的回调各记一条（来源 schedule），隧道跟随实例自动启停经 tunnel 的回调记。
func New(env Env) *ops.Registry {
	opLog := ops.NewLog(filepath.Join(app.Base, "logs", "ops"))
	opLog.Skip = func() bool { return !app.StorageReady() }
	reg := ops.NewRegistry(opLog)
	if env.AI == nil {
		env.AI = NewAI()
	}
	// 音乐共享（第五阶段）：广播自己停下时记一条操作记录（来源 schedule）；开服前由它写好桥接模组的配置和 voice_host
	if env.Music == nil && env.Mgr != nil && env.Tun != nil {
		env.Music = NewMusic(env.Mgr, env.Tun, func(name, reason string, failed bool) {
			var err error
			if failed {
				err = errors.New(reason)
			}
			reg.Record(ops.Caller{Source: ops.SrcSchedule, Actor: "自动停止", Local: true}, "music.stop",
				ops.ArgsOf(map[string]string{"inst": name, "reason": reason}), err, 0)
		})
	}
	var gc *chatai.Service                      // 伙伴的任务通知要经游戏内 AI 发：先建伙伴，等游戏内 AI 建好再接上
	if env.Companion == nil && env.Mgr != nil { // AI 伙伴（第七阶段）
		env.Companion = NewCompanion(env.Mgr, func(f companion.Finished) {
			if gc != nil {
				gc.NotifyTask(f)
			}
		})
	}
	if env.Cases == nil && env.Mgr != nil {
		env.Cases = NewCases(env.Mgr, env.Tun, NewRedactor(env.Token, env.AI))
	}
	// 开服前：故障案例比对停服期间改过的配置，音乐共享写好桥接模组的配置和 voice_host，AI 伙伴补好伙伴模组的端口和令牌。
	// 回调只有一个位置，下面建好 c 以后和「补上没写回的设置」合在一起登记
	beforeStart := func(string) {}
	if env.Mgr != nil {
		music, comp := env.Music, env.Companion
		cs := env.Cases
		beforeStart = func(name string) {
			if cs != nil {
				cs.BeforeStart(name)
			}
			if music != nil {
				music.BeforeStart(name)
			}
			if comp != nil {
				comp.BeforeStart(name)
			}
		}
	}
	if env.GameChat == nil && env.Mgr != nil { // 游戏内 AI（第四阶段）
		var comps chatai.Companions
		if env.Companion != nil {
			comps = env.Companion
		}
		env.GameChat = NewGameChat(env.Mgr, reg, env.AI, env.Token, comps)
	}
	gc = env.GameChat
	if env.ModCart == nil {
		env.ModCart = modcart.New(filepath.Join(app.Base, "data", "modcart"), "")
	}
	if env.World == nil && env.Mgr != nil {
		env.World = worldimport.NewService(env.Mgr)
		env.World.RecoverAll() // 有没走完的记录的实例，加载时已经封住了启动；这里处理完再放开
	}
	if env.Toolbox == nil {
		env.Toolbox = toolbox.New(toolbox.Options{Mgr: env.Mgr, Cart: env.ModCart})
	}
	if env.News == nil {
		env.News = NewNews()
	}
	if env.Accounts == nil {
		env.Accounts = NewAccounts(env.Tun, env.Port)
	}
	env.InitCloud()
	c := &cat{Env: env, reg: reg, mcdrCache: mcdr.NewCache()}
	if env.Mgr != nil {
		// 起服务器进程以前：先把服务器改写掉、还没来得及写回的设置补上（新进程一启动就读这份文件），再做上面那几件事
		env.Mgr.SetStartHook(func(name string) {
			c.restorePendingProps(name)
			beforeStart(name)
		})
		// 服务器每输出一行：游戏内 AI 认聊天（NewGameChat 登记过，这里接着用它）；
		// 白名单开关变了的那一行出现时，把被服务器改写掉的设置写回去（props_keep.go）。回调只有一个位置，合在一起登记
		chat := env.GameChat
		env.Mgr.SetLineHook(func(name, line string) {
			if chat != nil {
				chat.OnLine(name, line)
			}
			c.onServerLine(name, line)
		})
	}
	c.appOps()
	c.instanceOps()
	c.transferOps() // 实例交接包（.mdpack）
	c.backupOps()
	c.playerOps()
	c.resourceOps()
	c.mcOps()
	c.creatingOps()
	c.tunnelOps()
	c.accountOps() // 穿透平台账户（OpenFrp、樱花穿透）
	c.logOps()
	c.aiOps()
	c.troubleshootOps()
	c.caseOps() // 故障案例
	c.fileOps()
	c.filesMgrOps() // 详情页「文件」（文件管理，2026-12-16）
	c.cloudOps()    // 云服务器列表和网址连接
	c.portOps()
	c.portSuggestOps()
	c.musicOps()
	c.voiceOps()             // 开启远程语音（#48），见 voice.go
	c.gameChatOps()          // 第四阶段
	c.companionOps()         // 第七阶段
	c.modcartOps()           // 自选模组 + 购物车
	c.newsOps()              // 资讯
	c.worldOps()             // 地图导入
	c.toolboxOps()           // 工具箱（皮肤包、导出 .mrpack）
	c.toolboxServerPackOps() // 工具箱：整合包转服务端包
	// v3.3.0 阶段 3 到 6 并行开发：每个阶段新加的操作登记在自己的文件里（create_import_ops.go、inst_detail_ops.go、settings_ops.go、assistant_toolbox_ops.go），见并行约定第四节
	c.stage3Ops()
	c.stage4Ops()
	c.stage5Ops()
	c.stage6Ops()
	if env.Mgr != nil {
		env.Mgr.SetAutoHook(func(a inst.AutoAction) {
			reg.Record(ops.Caller{Source: ops.SrcSchedule, Actor: a.Actor, Local: true}, a.Op, ops.ArgsOf(a.Args), a.Err, a.Dur)
		})
	}
	if env.Tun != nil { // 隧道跟着实例自动启停（「跟随实例」）、读 tunnels.json 时给重复编号换号，也各记一条，失败的带上错误
		env.Tun.SetAutoHook(func(a tunnel.AutoAction) {
			reg.Record(ops.Caller{Source: ops.SrcSchedule, Actor: a.Actor, Local: true}, a.Op, ops.ArgsOf(a.Args), a.Err, a.Dur)
		})
	}
	if env.Tun != nil && env.Mgr != nil { // 跟随启动整个拉不起来（隧道配置读不出来）时，在服务器的控制台里说一句
		env.Tun.SetInstanceConsole(func(name, line string) {
			if i, err := env.Mgr.Get(name); err == nil {
				i.Console.Append(line)
			}
		})
	}
	return reg
}

// bind 把参数解码进 T；解不开按 400 报（多半是类型不对）。
func bind[T any](a ops.Args) (T, error) {
	var v T
	if err := a.Bind(&v); err != nil {
		return v, ops.Wrap(400, err)
	}
	return v, nil
}

// instArgs 只带实例名的参数。
type instArgs struct {
	Inst string `json:"inst"`
}

var instName = ops.String("实例名称（实例列表里的 name）").Len(1, 100)

// withInst 参数说明：实例名 inst（必填）加上 props。
func withInst(props map[string]*ops.Schema, required ...string) *ops.Schema {
	p := map[string]*ops.Schema{"inst": instName}
	maps.Copy(p, props)
	return ops.Object(p, append([]string{"inst"}, required...)...)
}

// get 取实例；找不到按 404 报（原来直接调 Manager.Get 的接口是 404，其余经 Manager 方法报的是 400）。
func (c *cat) get(name string) (*inst.Instance, error) {
	i, err := c.Mgr.Get(name)
	return i, ops.Wrap(404, err)
}

// statusPre 写操作预览的前置条件：实例当前的状态（确认时状态变了，提案作废）。
func (c *cat) statusPre(name string) (*inst.Instance, map[string]string, error) {
	i, err := c.get(name)
	if err != nil {
		return nil, nil, err
	}
	return i, map[string]string{"服务器状态": i.Status()}, nil
}

// fileHash 文件内容的指纹；文件不存在记为「无」。
func fileHash(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "无"
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// onlineWarning 会让在线玩家掉线的操作，预览里写明当前在线人数。
func onlineWarning(i *inst.Instance, what string) string {
	if n := i.OnlineCount(); n > 0 {
		return fmt.Sprintf("%s：在线的 %d 人会掉线", what, n)
	}
	return what
}
