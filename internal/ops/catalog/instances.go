package catalog

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/mcdr"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
	"minedeck/internal/msg"
	"minedeck/internal/ops"
	"minedeck/internal/serverprops"
	"minedeck/internal/tasks"
)

type instSummary struct {
	Name            string `json:"name"`
	Core            string `json:"core"`
	Kind            string `json:"kind"`
	MC              string `json:"mc"`
	Build           string `json:"build"`
	JavaMajor       int    `json:"javaMajor"`
	MinJava         int    `json:"minJava"`    // 该核心与 MC 版本要求的最低 Java 大版本（第 23 条 / B4-21）
	JavaSource      string `json:"javaSource"` // portable：MineDeck 的便携版；local：本机装的 Java
	JavaPath        string `json:"javaPath"`   // 现在用的 java.exe（「设置 → 启动与内存」里换 Java 时标出当前这一个）
	Adopted         bool   `json:"adopted"`    // 接管进来的：目录是用户原来的文件夹（删除时默认不删文件）
	XmxMB           int    `json:"xmxMb"`
	XmsMB           int    `json:"xmsMb"`
	Port            int    `json:"port"`
	Status          string `json:"status"`
	MOTD            string `json:"motd"`
	Dir             string `json:"dir"`
	CreatedAt       string `json:"createdAt"`
	ConsoleEncoding string `json:"consoleEncoding"`
	OnlineCount     int    `json:"onlineCount"`
	UptimeSec       int    `json:"uptimeSec"`
	LastStartedAt   string `json:"lastStartedAt,omitempty"`
	TotalUptimeSec  int64  `json:"totalUptimeSec,omitempty"`
	// StartStep 启动中走到哪一步：开始加载存档（控制台出现 Preparing level）以后是 world，别的时候省略
	StartStep  string   `json:"startStep,omitempty"`
	MaxPlayers int      `json:"maxPlayers"`
	ExtraJVM   []string `json:"extraJvm"`
	// ConnectPort 朋友在游戏里连这台服务器用的端口（界面上的「连接地址」）：游戏服务器同 port；
	// 代理端是它自己配置文件里的监听端口（port 对代理端恒为 25565，不是它监听的），配置文件还没生成时为 0
	ConnectPort int `json:"connectPort"`
	// LastStartError 上一次启动没起来的原因（端口被占、找不到 Java……）；记在 .minedeck 下，下次启动成功或手动关闭提示时清空
	LastStartErrorMsg *msg.Message `json:"lastStartErrorMsg,omitempty"`
	LastStartError    string       `json:"lastStartError,omitempty"`
	// StartPortBusy 上一次没启动起来是因为端口被占着（R08）：哪个端口、占着的是不是本软件的另一台服务器、能改成哪个。
	// 界面按它给「改成 N 并启动」或「改端口」，不去解析 lastStartError 那句话。跟着 lastStartError 一起清
	StartPortBusy *inst.PortBusy `json:"startPortBusy,omitempty"`
	// MineDeckFiles 接管来的服务器：文件夹里 MineDeck 写的、移出列表以后会留下的文件（相对路径）。别的服务器没有这一项
	MineDeckFiles []string `json:"mdFiles,omitempty"`
	// JavaMissing 配的 java.exe 现在找不到了（卸载了、挪走了）：卡片和详情页头常驻警告，带路去「设置 → 启动与内存」（可用性走查 R21）
	JavaMissing bool `json:"javaMissing,omitempty"`
	// BackupDir 这台服务器的新备份放在哪个文件夹（当前备份根下面，还没备份过时可能还不存在）
	BackupDir string `json:"backupDir"`
	// WorldFrom 现在的世界是从哪份备份还原来的（R11）；没还原过、还原以后换过地图时没有这一项
	WorldFrom *inst.WorldFrom `json:"worldFrom,omitempty"`
	// ImportPending 导入整合包时没装上的文件个数（还没处理的加上跳过了的，口径同 GET /api/instances/{name}/import-pending）；没有时省略
	ImportPending int `json:"importPending,omitempty"`
	// LanBroadcast 运行时是否在局域网列表中显示（B3-07）；在代理端后的群组子服强制为 false 并带 LanBroadcastHold 原因
	LanBroadcast     bool   `json:"lanBroadcast"`
	LanBroadcastHold string `json:"lanBroadcastHold,omitempty"`
	// IconURL 服务器文件夹里有合格的 64×64 server-icon.png 时给图标接口地址（带文件修改时间防缓存）；没有或不合格时省略
	IconURL string `json:"iconUrl,omitempty"`
	// ReinstallWhy 不管开没开，这台服务器的核心为什么不能重新安装（核心是「其他」、没记下版本或构建号）；能装时省略（B5-34）
	ReinstallWhy string `json:"reinstallWhy,omitempty"`
	// ReinstallJava 重新安装核心时会连 Java 一起换成哪个大版本（代理端现有的 Java 低于这个版本的要求时）；不换时省略（见 inst.ReinstallJava）
	ReinstallJava int `json:"reinstallJava,omitempty"`
	// ReinstallJavaFrom 同上，从哪个大版本换：现有那个路径上实际的版本，可能和 javaMajor（配置里记的）不一样；不换时省略
	ReinstallJavaFrom int `json:"reinstallJavaFrom,omitempty"`
	// CoreForeign 核心不是 MineDeck 装的（接管来的，原地接管和复制一份再接管都算；导入现成服务端用包里的核心；交接包完整模式照抄包里
	// 记着的原服这一项，老版本导出的包没记的算是）：
	// 重新安装核心的确认框多一句提醒（见 inst.CoreForeignOf）
	CoreForeign bool `json:"coreForeign,omitempty"`
	// ForwardingSecret 文件夹根下有整份都是转发密钥的文件（forwarding.secret）：导出交接包时瘦身、完整两种模式都会带上它，也不分核心
	// （transfer 的 slimFiles），界面据此在导出框里多一句提醒。只说在不在，不带路径和内容，没有时省略
	ForwardingSecret bool `json:"forwardingSecret,omitempty"`
	// AutoStart 随 MineDeck 启动（#47，策略里的 autoStart）：界面拿它判断「另一台也开着、端口相同」、在全局设置的悬停里列出这几台
	AutoStart bool `json:"autoStart,omitempty"`
	// MCDR 目录对得上 MCDReforged 时才有。只读，不表示 MineDeck 会启动 MCDR。
	MCDR *mcdr.Info `json:"mcdr,omitempty"`
	// MCDRNoticeDismissed 用户已关闭详情页头的 MCDR 提示（记在 instance.json 里，该服务器不再显示页头提示）。
	MCDRNoticeDismissed bool `json:"mcdrNoticeDismissed,omitempty"`
}

var (
	reVelocityMaxPlayers  = regexp.MustCompile(`(?m)^[ \t]*show-max-players[ \t]*=[ \t]*(\d[\d_]*)[ \t]*(?:#.*)?\r?$`)
	reWaterfallMaxPlayers = regexp.MustCompile(`(?m)^[ \t]*-?[ \t]*max_players:[ \t]*(\d[\d_]*)[ \t]*(?:#.*)?\r?$`)
)

// proxyMaxPlayers 代理端在服务器列表里显示的人数上限。代理端没有 server.properties，写在它自己的主配置里（文件同代理配置页那两份）：
// Velocity 是 velocity.toml 的 show-max-players，Waterfall 是 config.yml 里 listeners 的 max_players。
// 还没启动过、读不出来、没写时返回 0，界面只显示在线人数，不拿一个猜的数冒充（同 inst 的 ConnectPort）。
func proxyMaxPlayers(dir string, core mcsrc.Core) int {
	name, re := "velocity.toml", reVelocityMaxPlayers
	if core == mcsrc.CoreWaterfall {
		name, re = "config.yml", reWaterfallMaxPlayers
	}
	f, err := inst.OpenFileInside(filepath.Join(dir, name), dir)
	if err != nil {
		return 0
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return 0
	}
	s := string(b)
	if core == mcsrc.CoreWaterfall { // 只看 listeners 下面的（同读监听端口那边）
		if _, rest, ok := strings.Cut(s, "listeners:"); ok {
			s = rest
		}
	}
	m := re.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(strings.ReplaceAll(m[1], "_", "")) // 两种配置都允许写成 1_000
	if err != nil {
		return 0
	}
	return n
}

// hasForwardingSecret 文件夹根下有没有「整份都是转发密钥」的文件。不看核心：接管、换过核心的服务器里可能留着它，打包时照样带上
// （transfer 的 slimFiles）。只看一眼在不在，不读它；是链接的也算有，打包会照它指到的文件带。
func hasForwardingSecret(dir string) bool {
	for _, f := range ops.ProxyMainFiles {
		if f.Kind != ops.ProxyConfigSecret {
			continue
		}
		if st, err := os.Lstat(filepath.Join(dir, f.Name)); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

func summarize(i *inst.Instance) instSummary {
	return summarizeWith(nil, nil, i)
}

func summarizeWith(mgr *inst.Manager, mcdrCache *mcdr.Cache, i *inst.Instance) instSummary {
	return summarizeFor(mgr, mcdrCache, i, false)
}

func summarizeFor(mgr *inst.Manager, mcdrCache *mcdr.Cache, i *inst.Instance, web bool) instSummary {
	last, message := i.StartFailure()
	if !web {
		message = nil
	}
	motd := ""
	maxP := 20
	if p, err := serverprops.LoadProps(i.PropsPath()); err == nil {
		motd, _ = p.Get("motd")
		if v, ok := p.Get("max-players"); ok {
			if n, e := strconv.Atoi(strings.TrimSpace(v)); e == nil && n > 0 {
				maxP = n
			}
		}
	}
	if mcsrc.KindOf(i.Core) == mcsrc.KindProxy {
		maxP = proxyMaxPlayers(i.Dir, i.Core)
	}
	xmx, xms, enc := i.MemSnapshot() // 加锁快照，避免与并发的 UpdateSettings 写入构成数据竞争
	javaMajor, javaPath := i.JavaSnapshot()
	snap := i.SettingsSnapshot() // 能不能重新安装核心看核心、版本、构建（更换构建时会改，加锁取）
	reJavaFrom, reJavaTo := inst.ReinstallJava(snap)
	javaSource := "local"
	if rel, err := filepath.Rel(app.RuntimesDir, javaPath); err == nil && !strings.HasPrefix(rel, "..") {
		javaSource = "portable"
	}
	if enc == "" {
		enc = "auto"
	}
	importPending := 0
	if mgr != nil {
		importPending = mgr.ImportPendingCount(i)
	} else {
		importPending = i.ImportPendingCount()
	}
	lastStartedAt, totalUptimeSec := i.PlayStats()
	lanHold := i.ProxySubServerReason()
	iconURL := ""
	if mt, ok := inst.CheckServerIcon(i.Dir); ok {
		iconURL = fmt.Sprintf("/api/instances/%s/icon?v=%d", url.PathEscape(i.Name), mt.Unix())
	}
	return instSummary{
		Name: i.Name, Core: string(i.Core), Kind: string(mcsrc.KindOf(i.Core)),
		MC: i.MC, Build: i.Build,
		JavaMajor: javaMajor, MinJava: mcsrc.MinJavaCached(i.Core, i.MC), JavaSource: javaSource, JavaPath: javaPath, Adopted: i.Adopted, XmxMB: xmx, XmsMB: xms,
		Port: i.Port(), Status: i.Status(), MOTD: motd, Dir: i.Dir,
		CreatedAt:       i.CreatedAt.Format("2006-01-02 15:04"),
		ConsoleEncoding: enc,
		OnlineCount:     i.OnlineCount(), UptimeSec: i.UptimeSec(), StartStep: i.StartStep(), LastStartedAt: lastStartedAt, TotalUptimeSec: totalUptimeSec, MaxPlayers: maxP,
		ExtraJVM:    i.ExtraJVMSnapshot(),
		ConnectPort: i.ConnectPort(), LastStartError: last, LastStartErrorMsg: message, StartPortBusy: i.LastStartPortBusy(), MineDeckFiles: i.MineDeckFiles(),
		JavaMissing: i.JavaMissing(), BackupDir: i.BackupDir(), WorldFrom: i.WorldFromSnapshot(),
		ImportPending: importPending,
		LanBroadcast:  i.LanBroadcastSnapshot() && lanHold == "", LanBroadcastHold: lanHold,
		IconURL:      iconURL,
		ReinstallWhy: inst.ReinstallBlock(snap), ReinstallJava: reJavaTo, ReinstallJavaFrom: reJavaFrom, CoreForeign: inst.CoreForeignOf(snap),
		ForwardingSecret:    hasForwardingSecret(i.Dir),
		AutoStart:           snap.Policies.AutoStart,
		MCDR:                mcdrCache.Inspect(i.Dir),
		MCDRNoticeDismissed: snap.MCDRNoticeDismissed,
	}
}

// createParams 新建实例、导入整合包共用的参数说明。
var createParams = map[string]*ops.Schema{
	"name":             ops.String("实例名称，1–40 个字，不能含 \\ / : * ? \" < > |"),
	"core":             ops.String("核心 id（见 mc.cores），如 paper、neoforge、forge、fabric、vanilla"),
	"mc":               ops.String("Minecraft 版本（见 mc.versions）"),
	"build":            ops.String("构建号或加载器版本（见 mc.builds）；空则取推荐的"),
	"xmxMb":            ops.Integer("最大内存（MB），低于 512 时取 2048 与当前可用上限中的较小值"),
	"port":             ops.Integer("端口，不在 1–65535 内按 25565 算"),
	"eula":             ops.Boolean("是否同意 Minecraft EULA（必须由用户本人同意）"),
	"onlineMode":       ops.Boolean("正版验证。AI 新建游戏服时默认开启，关闭须明确传 false"),
	"allowFlight":      ops.Boolean("允许飞行"),
	"motd":             ops.String("服务器列表里显示的简介"),
	"difficulty":       ops.String("难度：peaceful、easy、normal、hard；空则用服务端默认"),
	"gamemode":         ops.String("默认游戏模式：survival、creative、adventure、spectator；空则用服务端默认"),
	"whitelist":        ops.Boolean("只允许白名单里的玩家进入（写进 server.properties 的 white-list，不论版本）；不传为关，任何知道地址的人都能进"),
	"root":             ops.String("存放目录（仅本机生效；空则用全局默认）"),
	"worldPlan":        ops.String("用已有地图开服：地图导入的计划编号（world.import.plan 生成，只能由人选择）"),
	"worldAck":         ops.Boolean("地图预览里要确认的项已确认"),
	"lanBroadcast":     ops.Boolean("服务器运行时是否在局域网列表中显示（默认开）"),
	"icon":             ops.String("服务器图标（64×64 PNG，data:image/png;base64,... 或 base64；只能由人提供）"),
	"whitelistPlayers": ops.Array("初始白名单玩家名列表（1~16 位字母数字下划线）", ops.String("玩家名")).MaxLen(100),
	"tunnel": ops.Object(map[string]*ops.Schema{
		"provider":   ops.String("穿透服务商：custom、openfrp、natfrp").OneOf("custom", "openfrp", "natfrp"),
		"remotePort": ops.Integer("自建 frps 公网端口（1–65535）"),
		"node":       ops.Integer("平台节点编号（新建平台隧道时必填）"),
		"publicGame": ops.Boolean("樱花穿透是否公开招人（默认开）"),
		"proxyId":    ops.String("导入平台上已有隧道的编号"),
	}),
}

// createRequest 预览与执行共用同一套默认值。先设置初值再解码，显式的 false 会覆盖初值，省略或 null 则不会。
func (c *cat) createRequest(caller ops.Caller, a ops.Args) (inst.CreateReq, error) {
	req := inst.CreateReq{OnlineMode: caller.Source.AI()}
	if err := a.Bind(&req); err != nil {
		return req, ops.Wrap(400, err)
	}
	if caller.Source.AI() {
		// 只认参数表里的拼写，避免结构体解码时大小写不同的同名字段覆盖确认值或带入人工专属参数。
		fields, err := bind[map[string]json.RawMessage](a)
		if err != nil {
			return req, err
		}
		for key := range fields {
			if createParams[key] == nil {
				return req, ops.Errorf(400, "未知建服参数：%s", key)
			}
		}
		if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.MC) == "" {
			return req, ops.Errorf(400, "服务器名称和版本不能为空")
		}
		if !mcsrc.ValidCore(req.Core) || req.Core == mcsrc.CoreOther {
			return req, ops.Errorf(400, "请选择支持新建服务器的核心")
		}
	}
	xmx, err := c.defaultOrCheckMem(req.XmxMB)
	req.XmxMB = xmx
	return req, err
}

// 确认卡直接展示变更清单。代理端不写 server.properties，不把未生效的参数当作实际设置。
func createChanges(req inst.CreateReq) []ops.Change {
	port, _ := inst.DefaultPort(nil, req.Port)
	online, whitelist, listen := onOff(req.OnlineMode), onOff(req.Whitelist), strconv.Itoa(port)
	if mcsrc.KindOf(req.Core) == mcsrc.KindProxy {
		online, whitelist, listen = "由代理端配置", "不适用", "由代理端配置"
	}
	lan := inst.Settings{LanBroadcast: req.LanBroadcast}.LanBroadcastEnabled()
	return []ops.Change{
		{What: "正版验证", After: online},
		{What: "白名单", After: whitelist},
		{What: "端口", After: listen},
		{What: "最大内存", After: fmt.Sprintf("%d MB", req.XmxMB)},
		{What: "局域网广播", After: onOff(lan)},
	}
}

const (
	createPreNameTaken = "nameTaken"
	createPreXmxMB     = "xmxMB"
)

func (c *cat) instanceOps() {
	c.taskCancelOps()
	c.verifyOps()
	c.reg.Register(&ops.Op{
		Name: "instance.list", Title: "查看服务器列表", Level: ops.Read,
		Desc: "所有实例：核心、版本、Java、内存、端口、状态、在线人数、运行时长、MOTD；connectPort 是玩家连进来用的端口（代理端以它为准），" +
			"lastStartError 是上一次没启动起来的原因（端口被占、找不到 Java 等，下次启动成功后清空），端口被占时 startPortBusy 写着端口、" +
			"占着它的是哪台服务器（owner，空是别的程序）、可以改成的端口（suggest）；javaMissing 为 true 表示配的 java 程序现在找不到了；" +
			"worldFrom 是现在的世界从哪份备份还原来的（没有就是没还原过，或者还原以后换过地图）；" +
			"其中 carried 为 true 的是随交接包带来的：还原是在交出服务器的那台电脑上做的，那份备份不在这台电脑的备份列表里；" +
			"importPending 是导入整合包时没装上的文件个数（还没处理的加上跳过了的，没有时省略）；" +
			"uptimeSec 是这次启动以来过了多少秒（启动中、运行中、停止中都算，停着为 0）；startStep 为 world 表示启动中已经开始加载存档；" +
			"lastStartedAt 是上次启动的时间（从没启动过时省略），totalUptimeSec 是历史累计运行秒数（没停着时含这一次已经过的，为 0 时省略）；" +
			"autoStart 为 true 表示开了「随 MineDeck 启动」（MineDeck 每次启动时自动启动它，见 instance.policies.set）。" +
			"mcdr 仅在目录对得上 MCDReforged 时出现（where 为 self / parent / root）：只读识别，MineDeck 不会启动 MCDR，只看 permission.yml 的默认权限档，不读名单、不修改；" +
			"!! 插件不会加载。不要据此执行 !! 指令、安装 Python 或下载 MCDR 插件。",
		Run: func(_ context.Context, caller ops.Caller, _ ops.Args) (any, error) {
			out := []instSummary{}
			for _, i := range c.Mgr.List() {
				summary := summarizeFor(c.Mgr, c.mcdrCache, i, caller.Source.Human())
				out = append(out, summary)
			}
			return out, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.create", Title: "新建服务器", Level: ops.Write,
		Desc: "在后台下载核心与 Java 并生成配置，返回任务编号（用 task_wait 等待结果）。Minecraft EULA 由用户在确认卡片上自己勾选同意，" +
			"不用也不能替用户传；存放目录用默认的。",
		Params: ops.Object(createParams, "name", "core", "mc"),
		// EULA 只能由人同意（§5.1）、存放目录 / 图标 / 内网穿透隧道只能由人指定：AI 提出时这些项去掉，确认卡片上由用户自己勾选同意
		HumanParams: []string{"eula", "root", "worldPlan", "worldAck", "icon", "tunnel"},
		Consent: &ops.Consent{Param: "eula", Text: "我已阅读并同意 Minecraft EULA", URL: "https://aka.ms/MinecraftEULA",
			Need: func(a ops.Args) bool {
				req, _ := bind[inst.CreateReq](a)
				return mcsrc.KindOf(req.Core) != mcsrc.KindProxy // 代理端不运行 Minecraft 本体，不用同意 EULA
			}},
		Preview: func(_ context.Context, caller ops.Caller, a ops.Args) (*ops.Plan, error) {
			req, err := c.createRequest(caller, a)
			if err != nil {
				return nil, err
			}
			_, lookupErr := c.Mgr.Get(strings.TrimSpace(req.Name))
			return &ops.Plan{Summary: fmt.Sprintf("新建服务器「%s」（%s %s）", req.Name, req.Core, req.MC),
				Changes:   createChanges(req),
				Pre:       map[string]string{createPreNameTaken: strconv.FormatBool(lookupErr == nil), createPreXmxMB: strconv.Itoa(req.XmxMB)},
				PreLabels: map[string]string{createPreNameTaken: "服务器名称", createPreXmxMB: "最大内存"}}, nil
		},
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			req, err := c.createRequest(caller, a)
			if err != nil {
				return nil, err
			}
			if pre := ops.ConfirmedPre(ctx); pre != nil && pre[createPreXmxMB] != strconv.Itoa(req.XmxMB) {
				return nil, ops.Errorf(409, "可分配的内存已变化，请重新确认建服参数")
			}
			if err := checkInstancePortNonLocal(c, caller, req.Port); err != nil {
				return nil, err
			}
			if !caller.Local || caller.Source.AI() {
				req.Root = "" // 远程 / 局域网请求和 AI 都不得指定主机任意路径，强制落到默认根，防越界写入
				if req.Tunnel != nil && (caller.Source.AI() || !caller.RemoteAdmin) {
					if isLinuxHeadless() {
						return nil, ops.Wrap(403, msg.Errorf("create.server.tunnelAdmin", nil, "配置内网穿透隧道仅支持在本机或由远程管理员操作"))
					}
					return nil, ops.Wrap(403, msg.Errorf("create.server.tunnelLocal", nil, "配置内网穿透隧道仅支持在本机操作"))
				}
			}
			if req.Tunnel != nil {
				req.Tunnel.NonLocal = !caller.Local
			}
			if req.WorldPlan != "" { // 用已有地图开服：计划只认发起检测的那个人，核心和版本要对得上
				if err := c.worldCreateCheck(caller, req.WorldPlan, req.Core, req.MC, req.WorldAck); err != nil {
					return nil, err
				}
				req.WorldOwner = worldOwner(caller)
			}
			id, err := c.Mgr.CreateAsync(req)
			if err != nil {
				if req.WorldPlan != "" { // 建服没能开始（重名之类）：放掉刚收下的导入计划（没过期会放回去，改一改还能接着用）
					c.World.ReleaseCreate(req.WorldOwner, req.WorldPlan)
				}
				return nil, err
			}
			retryArgs := json.RawMessage(a)
			if caller.Source.AI() {
				// 重试由人发起，须保留本次已确认的正版验证和内存，不能重新套用人工默认值。
				retryArgs = json.RawMessage(ops.ArgsOf(req))
			}
			if !caller.Local || caller.Source.AI() {
				retryArgs = stripJSONFields(retryArgs, "root")
			}
			spec := tasks.RetrySpec{
				Op:      "instance.create",
				Args:    retryArgs,
				Persist: req.WorldPlan == "",
			}
			if req.WorldPlan != "" {
				owner, planID := req.WorldOwner, req.WorldPlan
				spec.CanRetryFn = func() bool {
					return c.World != nil && c.World.CanReuseCreatePlan(owner, planID)
				}
			}
			c.Mgr.Tasks.SetRetry(id, spec)
			return map[string]string{"taskId": id}, nil
		},
	})

	importParams := map[string]*ops.Schema{
		"file":     ops.String("已上传到缓存目录的整合包文件"),
		"fileName": ops.String("上传时的原文件名（只用来显示，不参与任何路径）"),
	}
	for k, v := range createParams {
		if k == "name" || k == "xmxMb" || k == "port" || k == "eula" || k == "onlineMode" || k == "allowFlight" || k == "motd" || k == "root" || k == "whitelist" || k == "whitelistPlayers" || k == "lanBroadcast" || k == "icon" || k == "tunnel" {
			importParams[k] = v
		}
	}
	importParams["localSource"] = ops.String("本地来源目录（可选）：用户还留着的老服务器目录，待决文件凡在这里有的按原样保留，不要求线上匹配（仅本机生效）")
	// 单步导入。界面早已改用两步导入（instance.import.scan → instance.import.create），这个操作留着是因为两步导入建的任务
	// 失败以后，「重试」回放的就是它（见 import_modpack.go 的 SetRetry，记录存盘、升级以后还在），POST /api/import/modpack 也走它。
	// 谁能用和两步导入一样：仅本机，加上无界面版的远程管理员。
	c.reg.Register(&ops.Op{
		Name: "instance.import", Title: "导入整合包", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true,
		Desc: "从已上传的 Modrinth / CurseForge 整合包创建实例（核心、版本、加载器由整合包决定），返回任务编号。" +
			"没有清单、但看得出是现成服务端的压缩包（mods、plugins、libraries 文件夹，server.properties、eula.txt，或认得出名字的服务端 jar；" +
			"可以套在文件夹里），按现成服务端解压，核心和版本用接管已有服务器的同一套识别，jar 里没写版本时最后看压缩包里的 logs/latest.log（pack.mcFromLog）。" +
			"只带启动脚本、没装加载器的服务端包（ServerPackCreator 这类），要哪个加载器写在包里的 variables.txt 或它自己的 manifest.json 里：" +
			"先按写明的版本下载安装 Forge / NeoForge / Fabric，再把包里的文件解上去（pack.installCore）。",
		Params: ops.Object(importParams, "file"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				File     string `json:"file"`
				FileName string `json:"fileName"`
				inst.CreateReq
			}](a)
			if err != nil {
				return nil, err
			}
			// 只认网页接口刚存进缓存目录的上传文件，不能拿它去读主机上别的文件
			if filepath.Dir(filepath.Clean(p.File)) != filepath.Join(app.CacheDir, "import") {
				return nil, fmt.Errorf("整合包文件不在上传文件夹里")
			}
			xmx, err := c.defaultOrCheckMem(p.CreateReq.XmxMB)
			if err != nil {
				return nil, err
			}
			pack, err := modpack.Parse(p.File)
			if err != nil {
				os.Remove(p.File)
				return nil, err
			}
			if pack.Format == modpack.FormatServer && pack.Root == "" {
				if name := modpack.DisplayNameFromUpload(p.FileName); name != "" {
					pack.Name = name
				}
			}
			req := p.CreateReq
			req.XmxMB = xmx
			if err := checkModpackPortsNonLocal(c, caller, pack, req.Port); err != nil {
				return nil, err
			}
			if !caller.Local { // 远程管理员不得指定主机任意路径（存放根、本地来源目录）
				req.Root, req.LocalSource = "", ""
			}
			if req.Tunnel != nil {
				req.Tunnel.NonLocal = !caller.Local
			}
			stash, _ := c.Mgr.Tasks.StashUpload(p.File)
			id, err := c.Mgr.ImportModpackAsync(pack, req, app.CFKey())
			if err != nil {
				c.Mgr.Tasks.RemoveStash(stash)
				os.Remove(p.File)
				return nil, err
			}
			retryArgs := json.RawMessage(a)
			if !caller.Local {
				retryArgs = stripJSONFields(retryArgs, "root", "localSource")
			}
			c.Mgr.Tasks.SetRetry(id, tasks.RetrySpec{
				Op:         "instance.import",
				Args:       retryArgs,
				StashFile:  stash,
				RestoreRel: filepath.ToSlash(filepath.Join("import", filepath.Base(p.File))),
				Persist:    true,
			})
			return map[string]any{
				"taskId": id,
				"pack": map[string]any{
					"name": pack.Name, "mc": pack.MC, "core": pack.Core, "loader": pack.Loader, "mcFromLog": pack.MCFromLog,
					"format": pack.Format, "installCore": pack.InstallCore, "files": len(pack.Files) + len(pack.CFRefs), "pending": len(pack.Pending),
				},
			}, nil
		},
	})

	// pendingResolveMax 一次「处理没装上的文件」最多带多少项。整合包里白名单外的文件可以有几百个，
	// 50 会让界面一次提交就报「参数 items 最多 50 项」。500 接受、501 拒绝。界面按这个数分批提交。
	// 不因此把 forgecdn 放进全局白名单：每一项仍要用户选 trust，并按原来的规则确认站点、校验 SHA-1。
	const pendingResolveMax = 500

	// 逐项处置导入的待决文件：跳过、保留本地已有 / 手动指定的文件、确认信任自定义站点后下载。
	// 触到主机上的任意路径（local 的路径、来源目录），和接管一样只许本机的人操作。
	importPendingLocalMsg := ops.LocalOnlyMsg("处理没装上的文件仅支持在本机操作（要读、要收这台电脑上的文件）", "处理没装上的文件仅支持在经 SSH 转发打开的管理页里操作（要读、要收这台电脑上的文件）")
	c.reg.Register(&ops.Op{
		Name: "instance.import.pending", Title: "处理导入任务里没装上的文件", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true,
		LocalMsg: importPendingLocalMsg,
		Desc: "整合包导入完成后的待决文件（白名单外的下载地址、缺校验值、下载后校验不符、CurseForge 未解析）逐个处置：" +
			"skip 跳过并记录、local 用本地已有的文件或手动指定的文件原样代替（不校验，仅本机）、trust 确认信任自定义站点后下载（必须 https、公网，下载后过 SHA-1 校验）。" +
			"处置成功的那几项移出清单，失败的留在清单里；一批里单项失败不影响其他项。",
		Params: ops.Object(map[string]*ops.Schema{
			"taskId": ops.String("导入任务编号（GET /api/tasks/{id} 的 pending 字段列有待决文件）"),
			"items": ops.Array(fmt.Sprintf("这一批要处理的「没装上的文件」（整合包导入时没能自动装上的）：一次最多 %d 项，多的分批提交；和待装清单的条数上限无关", pendingResolveMax), ops.Object(map[string]*ops.Schema{
				"id":   ops.String("待决文件编号（p1、p2…）"),
				"act":  ops.String("处理方式：skip 跳过、local 用本地文件代替、trust 信任站点后下载").OneOf("skip", "local", "trust"),
				"path": ops.String("act=local：本地文件路径，或目录路径（按待决文件的相对路径和 mods 下的同名文件找）").Len(0, 300),
				"url":  ops.String("act=trust：从候选地址的哪一条下载（要和待决记录里列出的一致）").Len(0, 2000),
				"ack":  ops.Boolean("act=trust：用户已读过风险说明、确认信任这个站点（每个站点第一次必须确认）"),
			}, "id", "act")).MaxLen(pendingResolveMax),
		}, "taskId", "items"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				TaskID string               `json:"taskId"`
				Items  []inst.PendingAction `json:"items"`
			}](a)
			if err != nil {
				return nil, err
			}
			if !caller.Local {
				for _, it := range p.Items {
					if strings.EqualFold(strings.TrimSpace(it.Act), "local") || strings.TrimSpace(it.Path) != "" {
						return nil, ops.Errorf(403, "非本机请求禁止传入主机本地路径处理待决文件（仅允许信任站点下载或跳过）")
					}
				}
			}
			resolved, pending, err := c.Mgr.ResolveImportPending(ctx, p.TaskID, p.Items)
			if err != nil {
				if strings.HasPrefix(err.Error(), "没有这个任务") {
					return nil, ops.Wrap(404, msg.Errorf("create.server.missingTask", nil, "任务不存在"))
				}
				return nil, err
			}
			return map[string]any{"resolved": resolved, "pending": pending}, nil
		},
	})

	// 按服务器查、处置整合包导入时没装上的文件（可用性走查 R09）：清单存在服务器文件夹里，程序重开以后也在，
	// 不再只挂在这次运行的导入任务上。清单是从服务器文件夹里读的不可信文字，不给 AI 看（仅人工）；
	// 查看不限本机（局域网打开的管理页也能看到缺了什么），处置和上面按任务的那个一样只许本机。
	c.reg.Register(&ops.Op{
		// NoLog：只读。详情页每换一次标签都查一次（页头那一条「N 个整合包文件没装上」，R09），记进操作记录只会把真正的修改淹掉
		Name: "instance.import.pending.get", Title: "查看整合包里没装上的文件", Level: ops.HumanOnly, NoLog: true,
		Desc: "一台服务器导入整合包时没能自动装上的文件：pending 是还没处理的，skipped 是跳过了的（也没装上，还能改成别的处理）。" +
			"每一项的 options 是现在能用的处理方式。没有的话两个列表都是空的。",
		Params: withInst(nil),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Inst string `json:"inst"`
			}](a)
			if err != nil {
				return nil, err
			}
			if _, err := c.get(p.Inst); err != nil {
				return nil, err
			}
			return c.Mgr.ImportPending(p.Inst)
		},
	})
	c.reg.Register(&ops.Op{
		Name: "instance.import.pending.resolve", Title: "处理整合包里没装上的文件", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true,
		LocalMsg: importPendingLocalMsg,
		Desc: "按服务器处置导入整合包时没装上的文件，程序重开以后也能用（不需要导入任务还在）。处理方式同 instance.import.pending：" +
			"skip 跳过（留在清单里标成已跳过，以后还能改成别的处理）、local 用本地文件原样代替（仅本机）、trust 确认信任站点后下载。" +
			"落点每一次都重新检查（只许 mods、plugins、config 这类九个文件夹，不许世界、server.properties 和 MineDeck 自己的文件），清单里写的不作数。" +
			"返回处置结果和处置以后的清单。",
		Params: withInst(map[string]*ops.Schema{
			"items": ops.Array(fmt.Sprintf("这一批要处理的「没装上的文件」（整合包导入时没能自动装上的）：一次最多 %d 项，多的分批提交；和待装清单的条数上限无关", pendingResolveMax), ops.Object(map[string]*ops.Schema{
				"id":   ops.String("文件编号（p1、p2…，见 instance.import.pending.get）"),
				"act":  ops.String("处理方式：skip 跳过、local 用本地文件代替、trust 信任站点后下载").OneOf("skip", "local", "trust"),
				"path": ops.String("act=local：本地文件路径，或目录路径（按文件的相对路径和 mods 下的同名文件找）").Len(0, 300),
				"url":  ops.String("act=trust：从候选地址的哪一条下载（要和清单里列出的一致）").Len(0, 2000),
				"ack":  ops.Boolean("act=trust：用户已读过风险说明、确认信任这个站点（每个站点第一次必须确认）"),
			}, "id", "act")).MaxLen(pendingResolveMax),
		}, "items"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Inst  string               `json:"inst"`
				Items []inst.PendingAction `json:"items"`
			}](a)
			if err != nil {
				return nil, err
			}
			if !caller.Local {
				for _, it := range p.Items {
					if strings.EqualFold(strings.TrimSpace(it.Act), "local") || strings.TrimSpace(it.Path) != "" {
						return nil, ops.Errorf(403, "非本机请求禁止传入主机本地路径处理待决文件（仅允许信任站点下载或跳过）")
					}
				}
			}
			if _, err := c.get(p.Inst); err != nil {
				return nil, err
			}
			resolved, view, err := c.Mgr.ResolveInstancePending(ctx, p.Inst, p.Items)
			if err != nil {
				return nil, err
			}
			return map[string]any{"resolved": resolved, "pending": view.Pending, "skipped": view.Skipped}, nil
		},
	})

	c.adoptOps()

	c.reg.Register(&ops.Op{ // 后台任务：查单个任务的进度
		Name: "task.get", Title: "查看任务进度", Level: ops.Read,
		Desc:   "新建实例、导入整合包、接管已有服务器、换 Java、交接包导入导出、换地图的后台任务：各步骤状态、下载进度、日志、告警；inst 是任务操作的服务器。",
		Params: ops.Object(map[string]*ops.Schema{"id": ops.String("任务编号")}, "id"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				ID string `json:"id"`
			}](a)
			if err != nil {
				return nil, err
			}
			t := c.Mgr.Tasks.Get(p.ID)
			if t == nil {
				return nil, ops.Wrap(404, msg.Errorf("create.server.missingTask", nil, "任务不存在"))
			}
			if caller.Source.Human() {
				return t.WebSnapshot(), nil
			}
			return t.Snapshot(), nil
		},
	})

	c.reg.Register(&ops.Op{ // 后台任务：本次运行里建过的全部任务，首页的「后台任务」一栏和找回进度页用
		Name: "task.list", Title: "查看后台任务列表", Level: ops.Read,
		Desc: "本次运行里建过的全部后台任务（进行中、做完、失败、取消的都在），新建的在前。程序重开后只保留可以重试的失败任务。每项 id、title、kind（同 task.get）、" +
			"inst（任务操作的服务器，有才写）；进行中的另有 step（正在做的那一步）和 label（这一步里正在下的那一项）；ended 是否结束，" +
			"error 失败或取消时的原因，cancelling 收下取消、正在清理，cancelled 已取消（不是失败）；pendingCount 整合包导入还剩几个没装上的文件，" +
			"warnKinds 结果里有哪几类告警（空串是没写类别的告警）。步骤、日志、告警内容用 task.get 按编号查。",
		Run: func(_ context.Context, caller ops.Caller, _ ops.Args) (any, error) {
			if caller.Source.Human() {
				return c.Mgr.Tasks.WebList(), nil
			}
			return c.Mgr.Tasks.List(), nil
		},
	})

	// 启停：预览以实例状态为前置条件，停服、强杀写明在线人数
	lifecycle := []struct {
		name, title string
		level       ops.Level
		desc        string
		run         func(name string) error
		plan        func(i *inst.Instance) (summary, warning string)
	}{
		{"instance.start", "启动服务器", ops.Write, "启动实例；绑定且开启跟随启动的隧道会随之启动。提交成功不表示已就绪，请用 instance_verify 验收。",
			func(name string) error { return c.Mgr.Start(name) }, // 隧道跟随启停在 tunnel.FollowInstances 里（崩溃自动重启也算）
			func(i *inst.Instance) (string, string) { return fmt.Sprintf("启动「%s」", i.Name), "" }},
		{"instance.stop", "停止服务器", ops.Danger, "发送 stop 命令，保存世界后停止；30 秒没停下就强制结束。开了跟随启动的隧道随后跟着停。",
			func(name string) error { return c.Mgr.Stop(name) },
			func(i *inst.Instance) (string, string) {
				return fmt.Sprintf("停止「%s」（先保存世界）", i.Name), onlineWarning(i, "停服")
			}},
		{"instance.kill", "强制结束服务器", ops.Danger, "立即结束进程，不保存世界。",
			func(name string) error { return c.Mgr.Kill(name) },
			func(i *inst.Instance) (string, string) {
				return fmt.Sprintf("强制结束「%s」", i.Name), onlineWarning(i, "不会保存世界，可能丢失最近的进度")
			}},
	}
	for _, l := range lifecycle {
		l := l
		c.reg.Register(&ops.Op{
			Name: l.name, Title: l.title, Level: l.level, Desc: l.desc, Params: withInst(nil),
			Preview: func(_ context.Context, _ ops.Caller, a ops.Args) (*ops.Plan, error) {
				p, err := bind[instArgs](a)
				if err != nil {
					return nil, err
				}
				i, pre, err := c.statusPre(p.Inst)
				if err != nil {
					return nil, err
				}
				summary, warning := l.plan(i)
				return &ops.Plan{Summary: summary, Warning: warning, Pre: pre}, nil
			},
			Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
				p, err := bind[instArgs](a)
				if err != nil {
					return nil, err
				}
				if err := l.run(p.Inst); err != nil {
					return nil, err
				}
				return "ok", nil
			},
		})
	}

	c.reg.Register(&ops.Op{
		Name: "instance.restart", Title: "重启服务器", Level: ops.Danger, Params: withInst(nil),
		Desc: "先保存世界并停止（最多等 40 秒），停下来之后再启动。改了配置、换了 Java、禁用了模组之后，用它让改动生效。服务器要在运行。",
		Preview: func(_ context.Context, _ ops.Caller, a ops.Args) (*ops.Plan, error) {
			p, err := bind[instArgs](a)
			if err != nil {
				return nil, err
			}
			i, pre, err := c.statusPre(p.Inst)
			if err != nil {
				return nil, err
			}
			if st := i.Status(); st != "running" && st != "starting" {
				return nil, ops.Errorf(400, "「%s」没在运行，不用重启；要启动请用 instance.start", i.Name)
			}
			return &ops.Plan{Summary: fmt.Sprintf("重启「%s」（先保存世界）", i.Name), Warning: onlineWarning(i, "重启"), Pre: pre}, nil
		},
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[instArgs](a)
			if err != nil {
				return nil, err
			}
			if err := c.Mgr.Restart(p.Inst); err != nil {
				return nil, err
			}
			return "ok", nil
		},
	})

	type cmdArgs struct {
		Inst string `json:"inst"`
		Cmd  string `json:"cmd"`
	}
	c.reg.Register(&ops.Op{
		Name: "instance.command", Title: "执行控制台命令", Level: ops.Danger,
		Desc:   "向服务器控制台发送一条命令（不带开头的 /）。控制台命令能做任何事。",
		Params: withInst(map[string]*ops.Schema{"cmd": ops.String("命令，如 say hi")}),
		Preview: func(_ context.Context, _ ops.Caller, a ops.Args) (*ops.Plan, error) {
			p, err := bind[cmdArgs](a)
			if err != nil {
				return nil, err
			}
			_, pre, err := c.statusPre(p.Inst)
			if err != nil {
				return nil, err
			}
			return &ops.Plan{Summary: fmt.Sprintf("在「%s」的控制台执行：%s", p.Inst, strings.TrimSpace(p.Cmd)),
				Warning: "控制台命令可以做任何事，请确认命令无误", Pre: pre}, nil
		},
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[cmdArgs](a)
			if err != nil {
				return nil, err
			}
			if err := c.Mgr.Command(p.Inst, p.Cmd); err != nil {
				return nil, err
			}
			return "ok", nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.delete", Title: "删除服务器", Level: ops.HumanOnly,
		Desc:   "从列表移除实例；files 为 true 时连实例目录一起删掉。服务器必须已停止。",
		Params: withInst(map[string]*ops.Schema{"files": ops.Boolean("同时删除实例目录")}),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Inst  string `json:"inst"`
				Files bool   `json:"files"`
			}](a)
			if err != nil {
				return nil, err
			}
			if err := c.Mgr.Delete(p.Inst, p.Files); err != nil {
				return nil, err
			}
			// 这台服务器的购物车跟着清掉：购物车按实例名存，不清的话以后新建一台同名的，
			// 旧车里剩下的东西会被当成新服务器的。人从电脑上添加、暂存着的本地文件也一起删。
			// 草稿清单记的目标是这台的，记号同理也清掉（草稿清单本身留着）。cart.json 读不出来时记下来，读出来以后补清（A30）。
			// 清不掉也记不下来时服务器照样删了，在结果里说一声
			if c.ModCart != nil {
				if err := c.ModCart.ForgetInstance(p.Inst); err != nil {
					return map[string]string{"note": "服务器已经删了，但待装清单里这台的东西没清掉：" + err.Error() +
						"。以后再建一台同名的服务器，打开它的待装清单看一眼，用不上的清空就行"}, nil
				}
			}
			return "ok", nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.starterr.clear", Title: "关闭上次启动失败提示", Level: ops.HumanOnly, NoLog: true,
		Desc:   "用户在界面上关掉实例「上次没能启动」的常驻提示，清除内存与磁盘记录。",
		Params: withInst(nil),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[instArgs](a)
			if err != nil {
				return nil, err
			}
			if _, err := c.get(p.Inst); err != nil {
				return nil, err
			}
			if err := c.Mgr.DismissStartError(p.Inst); err != nil {
				return nil, err
			}
			return "ok", nil
		},
	})

	// 与 host.pickdir / host.openpath 同理：资源管理器窗口开在主机桌面上，对远程用户无意义，故仅限本机
	c.reg.Register(&ops.Op{
		Name: "instance.opendir", Title: "打开服务器文件夹", Level: ops.HumanOnly, LocalOnly: true, NoLog: true,
		LocalMsg: unsupportedOnLinuxMsg("打开文件夹仅支持在本机操作（远程管理时请在主机上操作）", "打开服务器文件夹"),
		Desc:     "在主机的资源管理器里打开实例目录，或它下面的 mods、plugins、world、logs、crash-reports。",
		Params:   withInst(map[string]*ops.Schema{"sub": ops.String("子目录；空则打开实例目录本身")}),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			if isLinuxHeadless() {
				return nil, headlessUnsupportedErr("打开服务器文件夹")
			}
			p, err := bind[struct {
				Inst string `json:"inst"`
				Sub  string `json:"sub"`
			}](a)
			if err != nil {
				return nil, err
			}
			if err := c.Mgr.OpenDir(p.Inst, p.Sub); err != nil {
				return nil, err
			}
			return "ok", nil
		},
	})

	// 关掉详情页头的 MCDR 提示（作者 12-12 定、12-16 定为单独一步）。只改 instance.json 里的一项，不重写 run.bat；
	// 不占世界，还原备份、换地图时也能关。只给界面用，AI 和 MCP 看不到；要进操作记录，所以不是 NoLog。
	c.reg.Register(&ops.Op{
		Name: "instance.mcdrnotice.dismiss", Title: "关掉 MCDR 提示", Level: ops.HumanOnly,
		Desc:   "用户在界面上关掉详情页头「有 MCDR 配置」的提示，记进这台服务器的 instance.json（mcdrNoticeDismissed），以后不再显示。",
		Params: withInst(nil),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[instArgs](a)
			if err != nil {
				return nil, err
			}
			if _, err := c.get(p.Inst); err != nil {
				return nil, err
			}
			if err := c.Mgr.DismissMCDRNotice(p.Inst); err != nil {
				return nil, err
			}
			return "ok", nil
		},
	})

	type settingsArgs struct {
		Inst            string    `json:"inst"`
		XmxMB           int       `json:"xmxMb"`
		XmsMB           int       `json:"xmsMb"`
		ConsoleEncoding string    `json:"consoleEncoding"`
		ExtraJVM        *[]string `json:"extraJvm"`
	}
	c.reg.Register(&ops.Op{
		Name: "instance.settings.set", Title: "修改启动与内存", Level: ops.Write,
		Desc: "改最大 / 最小内存、控制台编码、自定义 JVM 参数，并重新生成启动脚本；下次启动生效。",
		Params: withInst(map[string]*ops.Schema{
			"xmxMb":           ops.Integer("最大内存（MB），不低于 512；0 表示不改"),
			"xmsMb":           ops.Integer("最小内存（MB）；不合理时按 min(1024, 最大内存) 算"),
			"consoleEncoding": ops.String("控制台编码：auto、utf-8、gbk；空表示不改"),
			"extraJvm":        ops.Array("自定义 JVM 参数，一行一个，传了就整体替换（老版本的 log4shell 缓解参数始终保留）", ops.String("一个参数")),
		}),
		Preview: func(_ context.Context, caller ops.Caller, a ops.Args) (*ops.Plan, error) {
			p, err := bind[settingsArgs](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			xmx, xms, enc := i.MemSnapshot()
			if p.XmxMB > 0 && p.XmxMB != xmx {
				if err := c.checkMemCap(p.Inst, p.XmxMB); err != nil {
					return nil, err
				}
			}
			jvm := i.ExtraJVMSnapshot()
			restrictJVM := isLinuxHeadless() && (!caller.Local || caller.Source.AI())
			allowJavaAgent := restrictedJavaAgentAllowed(caller)
			prev, err := i.PreviewSettingsRestrictedWithJavaAgent(p.XmxMB, p.XmsMB, p.ConsoleEncoding, p.ExtraJVM, restrictJVM, allowJavaAgent)
			if err != nil {
				return nil, wrapRestrictedJVMError(caller, err)
			}
			plan := &ops.Plan{Summary: fmt.Sprintf("修改「%s」的运行参数（下次启动生效）", p.Inst),
				Pre: map[string]string{"运行参数": fmt.Sprintf("%d/%d/%s/%q", xmx, xms, enc, jvm)}}
			if p.XmxMB > 0 && prev.XmxMB != xmx {
				plan.Changes = append(plan.Changes, ops.Change{What: "最大内存（MB）", Before: strconv.Itoa(xmx), After: strconv.Itoa(prev.XmxMB)})
			}
			if p.ConsoleEncoding != "" && p.ConsoleEncoding != enc {
				plan.Changes = append(plan.Changes, ops.Change{What: "控制台编码", Before: enc, After: p.ConsoleEncoding})
			}
			if p.ExtraJVM != nil && (!slices.Equal(prev.ExtraJVM, jvm) || !slices.Equal(prev.ExtraJVM, *p.ExtraJVM)) {
				plan.Changes = append(plan.Changes, ops.Change{What: "JVM 参数", Before: strings.Join(jvm, " "), After: strings.Join(prev.ExtraJVM, " ")})
			}
			if prev.Note != "" {
				plan.Warning = prev.Note
			}
			if !restrictJVM {
				if warn := inst.NonLoopbackDebugJVMWarning(prev.ExtraJVM); warn != "" {
					if plan.Warning != "" {
						plan.Warning += "；" + warn
					} else {
						plan.Warning = warn
					}
				}
			}
			return plan, nil
		},
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[settingsArgs](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			curXmx, _, _ := i.MemSnapshot()
			if p.XmxMB > 0 && p.XmxMB != curXmx {
				if err := c.checkMemCap(p.Inst, p.XmxMB); err != nil {
					return nil, err
				}
			}
			restrictJVM := isLinuxHeadless() && (!caller.Local || caller.Source.AI())
			allowJavaAgent := restrictedJavaAgentAllowed(caller)
			if restrictJVM && p.ExtraJVM != nil {
				allowDir := ""
				if allowJavaAgent {
					allowDir = i.Dir
				}
				if err := inst.ValidateRestrictedExtraJVMWithDir(*p.ExtraJVM, i.ExtraJVMSnapshot(), allowDir); err != nil {
					return nil, wrapRestrictedJVMError(caller, err)
				}
			}
			res, err := c.Mgr.UpdateSettingsWithResultRestrictedWithJavaAgent(p.Inst, p.XmxMB, p.XmsMB, p.ConsoleEncoding, p.ExtraJVM, restrictJVM, allowJavaAgent)
			if err != nil {
				if restrictJVM && (errors.Is(err, inst.ErrRestrictedJavaAgentDisabled) || strings.Contains(err.Error(), "JVM 参数") || strings.Contains(err.Error(), "Java 代理")) {
					return nil, wrapRestrictedJVMError(caller, err)
				}
				return nil, err
			}
			return res, nil
		},
	})

	c.reg.Register(&ops.Op{
		// NoLog：只读，界面输入变化即实时试算，不记操作记录
		Name: "instance.settings.preview", Title: "预览启动与内存参数", Level: ops.HumanOnly, NoLog: true,
		Desc: "不落盘地算出「启动与内存」页当前填写内容会存下、会使用的完整参数与提示，仅供界面实时预览（A28，A25 保存参数校验）。",
		Params: withInst(map[string]*ops.Schema{
			"xmxMb":           ops.Integer("最大内存（MB），不低于 512；0 表示不改"),
			"xmsMb":           ops.Integer("最小内存（MB）；不合理时按 min(1024, 最大内存) 算"),
			"consoleEncoding": ops.String("控制台编码：auto、utf-8、gbk；空表示不改"),
			"extraJvm":        ops.Array("自定义 JVM 参数，一行一个，传了就整体替换", ops.String("一个参数")),
		}),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[settingsArgs](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			curXmx, _, _ := i.MemSnapshot()
			if p.XmxMB > 0 && p.XmxMB != curXmx {
				if err := c.checkMemCap(p.Inst, p.XmxMB); err != nil {
					return nil, err
				}
			}
			restrictJVM := isLinuxHeadless() && (!caller.Local || caller.Source.AI())
			allowJavaAgent := restrictedJavaAgentAllowed(caller)
			res, err := i.PreviewSettingsRestrictedWithJavaAgent(p.XmxMB, p.XmsMB, p.ConsoleEncoding, p.ExtraJVM, restrictJVM, allowJavaAgent)
			if err != nil {
				return nil, wrapRestrictedJVMError(caller, err)
			}
			return res, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.props.get", Title: "读取 server.properties", Level: ops.Read,
		Desc:   "server.properties 的全部键值（按文件里的顺序），以及服务器是否在运行（运行中改的要重启才生效）。",
		Params: withInst(nil),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[instArgs](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			props, err := serverprops.LoadProps(i.PropsPath())
			if err != nil {
				return nil, ops.Wrap(500, err)
			}
			pairs := props.Pairs()
			if pairs == nil {
				pairs = []serverprops.KV{}
			}
			return map[string]any{"pairs": pairs, "running": i.Status() != "stopped"}, nil
		},
	})

	type propsArgs struct {
		Inst  string           `json:"inst"`
		Pairs []serverprops.KV `json:"pairs"`
	}
	c.reg.Register(&ops.Op{
		Name: "instance.props.set", Title: "修改 server.properties", Level: ops.Write,
		Desc: "改 server.properties 里的若干项（其余保持原样）；服务器运行中改的要重启才生效。",
		Params: withInst(map[string]*ops.Schema{
			"pairs": ops.Array("要改的键值对", ops.Object(map[string]*ops.Schema{
				"key":   ops.String("键名，如 max-players"),
				"value": ops.String("新的值（一律写成字符串）"),
			}, "key", "value")),
		}),
		Preview: func(_ context.Context, caller ops.Caller, a ops.Args) (*ops.Plan, error) {
			p, err := bind[propsArgs](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			if err := checkPropsUpdateGuard(c, caller, i, p.Pairs); err != nil {
				return nil, err
			}
			props, err := serverprops.LoadProps(i.PropsPath())
			if err != nil {
				return nil, ops.Wrap(500, err)
			}
			plan := &ops.Plan{Summary: fmt.Sprintf("修改「%s」的 server.properties", p.Inst),
				Pre: map[string]string{"server.properties": fileHash(i.PropsPath())}}
			for _, kv := range p.Pairs {
				key, val := cleanProp(kv)
				if key == "" {
					continue
				}
				if old, ok := props.Get(key); !ok || old != val {
					plan.Changes = append(plan.Changes, ops.Change{What: key, Before: old, After: val})
				}
			}
			if i.Status() != "stopped" {
				plan.Warning = "服务器正在运行，改动要重启后才生效"
			}
			return plan, nil
		},
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[propsArgs](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			// 带着 white-list 时和白名单开关排队：开关写完文件、命令没发成要把文件改回原值，
			// 中间插进来的这一次保存会被它盖掉
			for _, kv := range p.Pairs {
				if key, _ := cleanProp(kv); key == "white-list" {
					unlock, err := c.lockWhitelist(ctx, i)
					if err != nil {
						return nil, err
					}
					defer unlock()
					break
				}
			}
			if err := c.setProps(ctx, caller, i, p.Pairs, nil); err != nil {
				return nil, err
			}
			return "ok", nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.policies.get", Title: "查看崩溃重启与定时任务", Level: ops.Read,
		Desc:   "崩溃自动重启（crashRestart）、随 MineDeck 启动（autoStart）和定时任务（schedules）。",
		Params: withInst(nil),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[instArgs](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			pol := i.PoliciesSnapshot()
			if pol.Schedules == nil {
				pol.Schedules = []inst.Schedule{}
			}
			return pol, nil
		},
	})

	// 两个窗口同时开着「定时任务」时，界面只发改了的：拨开关发 crashRestart，加一条发 addSchedules，删一条发 removeSchedules，
	// 不再整页发回来把另一边刚存的改回去（2026-11-17）。schedules 整张替换是老写法，照旧能用。
	// 2026-11-27 加了每隔多久（every）和文件夹（group），都可以不给：老的 {type, at, args} 照旧是每天定时、不放文件夹
	schedItem := func() *ops.Schema {
		return ops.Object(map[string]*ops.Schema{
			"type":  ops.String("restart（重启）、command（执行命令）、backup（备份）"),
			"at":    ops.String("每天几点，HH:MM（和 every 二选一）"),
			"every": ops.Integer("每隔多少分钟执行一次（和 at 二选一），按钟点对齐：从每天 0 点起算，60 就是每个整点。命令最短 5、备份最短 30、重启最短 60，最长 720"),
			"args":  ops.String("type 为 command 时要执行的命令"),
			"group": ops.String("放进哪个文件夹（只影响界面上怎么分组），不给就不放文件夹"),
		})
	}
	type policiesArgs struct {
		Inst string `json:"inst"`
		inst.PolicyPatch
	}
	c.reg.Register(&ops.Op{
		Name: "instance.policies.set", Title: "修改崩溃重启与定时任务", Level: ops.Write,
		Desc: "只改传了的：crashRestart、autoStart 给了才改；schedules 给了就整张替换定时任务（重启、命令、备份）；" +
			"新增或修改定时命令属于危险操作，用户须额外确认完整命令与执行时间。" +
			"removeSchedules、addSchedules 按条删、加（删的是类型、时刻或间隔、命令、文件夹都一样的那一条，找不到不算错；" +
			"挪文件夹就是删掉原来那条、加一条换了 group 的）。先整张替换，再删，再加。" +
			"每条任务填 at（每天几点）或 every（每隔多少分钟）其中一个；每隔多久的备份在服务器停着时不做。" +
			"例：每小时备份 {type:backup, every:60, group:存档}；每小时清掉落物 {type:command, every:60, args:kill @e[type=item], group:扫地}。" +
			"autoStart 是「随 MineDeck 启动」：MineDeck 每次启动（包括开机时自动启动）时依次启动开了这一项的服务器，失败不重试；" +
			"另一台也开着这一项、联机端口又相同时打不开。",
		Params: withInst(map[string]*ops.Schema{
			"crashRestart":    ops.Boolean("崩溃后自动重启（10 / 30 / 60 秒退避，连续 3 次放弃）"),
			"autoStart":       ops.Boolean("随 MineDeck 启动：MineDeck 每次启动时自动启动这台服务器"),
			"schedules":       ops.Array("定时任务（给了就整张替换）", schedItem()),
			"removeSchedules": ops.Array("要删掉的定时任务，每项删一条完全相同的", schedItem()),
			"addSchedules":    ops.Array("要加上的定时任务", schedItem()),
		}),
		RiskPreview: func(_ context.Context, _ ops.Caller, a ops.Args) (*ops.Plan, bool, error) {
			p, err := bind[policiesArgs](a)
			if err != nil {
				return nil, false, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, false, err
			}
			cur := i.PoliciesSnapshot()
			// 和真正保存用同一个合并：预览里列的「改成」就是确认以后存进去的
			next, err := p.ApplyForCore(cur, i.Core)
			if err != nil {
				return nil, false, ops.Wrap(400, err)
			}
			plan := &ops.Plan{Summary: fmt.Sprintf("修改「%s」的崩溃重启与定时任务", p.Inst), Pre: map[string]string{"运维策略": cur.Fingerprint()}}
			if cur.CrashRestart != next.CrashRestart {
				plan.Changes = append(plan.Changes, ops.Change{What: "崩溃自动重启", Before: onOff(cur.CrashRestart), After: onOff(next.CrashRestart)})
			}
			if cur.AutoStart != next.AutoStart {
				plan.Changes = append(plan.Changes, ops.Change{What: "随 MineDeck 启动", Before: onOff(cur.AutoStart), After: onOff(next.AutoStart)})
			}
			if !slices.Equal(cur.Schedules, next.Schedules) {
				plan.Changes = append(plan.Changes, ops.Change{What: "定时任务", Before: schedText(cur.Schedules), After: schedText(next.Schedules)})
			}
			danger := next.ChangesCommands(cur)
			if danger {
				plan.Warning = "服务器将按上述时间自动执行控制台命令。请核对命令全文与执行时间。"
			}
			return plan, danger, nil
		},
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[policiesArgs](a)
			if err != nil {
				return nil, err
			}
			expected := ops.ConfirmedPre(ctx)["运维策略"]
			if caller.Source.AI() && expected == "" {
				return nil, ops.Errorf(409, "缺少确认过的运维策略，请重新预览")
			}
			if _, err := c.Mgr.PatchPoliciesIf(p.Inst, p.PolicyPatch, expected); err != nil {
				if errors.Is(err, inst.ErrPoliciesChanged) {
					return nil, ops.Wrap(409, err)
				}
				return nil, err
			}
			return "ok", nil
		},
	})
}

// adoptOps 接管已有的服务器：把用户自己以前开的服务器文件夹就地登记成实例（inst/adopt.go）。
// 两个操作都要读主机上任意一个文件夹，和 host.pickdir、java.add 一样只许人在本机操作，AI 和别的设备都不行。
func (c *cat) adoptOps() {
	localMsg := ops.LocalOnlyMsg("接管已有服务器仅支持在本机操作（要读这台电脑上的文件夹）", "接管已有服务器仅支持在经 SSH 转发打开的管理页里操作（要读这台电脑上的文件夹）")
	c.reg.Register(&ops.Op{
		Name: "instance.adopt.scan", Title: "识别已有的服务器文件夹", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, NoLog: true,
		LocalMsg: localMsg,
		Desc:     "只读地看一遍文件夹，认出服务端的类型、版本、启动文件、原来分的内存、目录大小与目标盘剩余空间，给接管的表单预填。",
		Params: ops.Object(map[string]*ops.Schema{
			"dir":  ops.String("服务器所在的文件夹"),
			"root": ops.String("可选，复制接管时的目标存放根目录（用于重算剩余空间）"),
		}, "dir"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Dir  string `json:"dir"`
				Root string `json:"root"`
			}](a)
			if err != nil {
				return nil, err
			}
			dir, root := p.Dir, p.Root
			if !caller.Local {
				if strings.TrimSpace(root) != "" {
					if isLinuxHeadless() {
						return nil, ops.Errorf(403, "远程管理员禁止指定目标存放根文件夹")
					}
					return nil, ops.Errorf(403, "仅支持在本机指定目标存放根文件夹")
				}
				cleanDir, derr := validateRemoteAdoptDir(dir)
				if derr != nil {
					return nil, derr
				}
				if perr := checkServerDirPortsNonLocal(c, caller, cleanDir, true); perr != nil {
					return nil, perr
				}
				dir, root = cleanDir, ""
			}
			sc, err := c.Mgr.ScanAdoptWithRootTrusted(dir, root, caller.Local)
			if err != nil {
				return nil, err
			}
			if !caller.Local {
				if perr := checkInstancePortNonLocal(c, caller, sc.Port); perr != nil {
					return nil, perr
				}
			}
			return sc, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.adopt", Title: "接管已有服务器", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true,
		LocalMsg: localMsg,
		Desc: "把一个已有的服务器文件夹就地登记成实例（或复制到 MineDeck 存放目录；远程管理员仅限接管 imports/ 下的子目录且强制复制模式），返回任务编号。" +
			"没有合适的 Java 时在后台下载便携版。",
		Params: ops.Object(map[string]*ops.Schema{
			"dir":          ops.String("服务器所在的文件夹"),
			"name":         createParams["name"],
			"core":         createParams["core"],
			"mc":           ops.String("Minecraft 版本（代理端填它自己的版本）"),
			"build":        ops.String("构建号或加载器版本，可以不填"),
			"launchTarget": ops.String("启动方式：instance.adopt.scan 给出的候选之一"),
			"xmxMb":        createParams["xmxMb"],
			"javaMajor":    ops.Integer("Java 大版本；0 表示按 Minecraft 版本自动选"),
			"javaPath":     ops.String("用 java.list 里的哪一个 java.exe；空串自动选"),
			"eula":         createParams["eula"],
			"port":         ops.Integer("端口；0 或者和文件夹里 server.properties 写的一样就不改，不一样就把 server-port 改成它（代理端不看）").Range(0, 65535),
			"lanBroadcast": createParams["lanBroadcast"],
			"place":        ops.String("接管放置方式：inplace（默认，留在原位置）或 copy（复制到 MineDeck 存放目录，原文件夹不动）").OneOf("", "inplace", "copy"),
			"root":         ops.String("place=copy 时的目标存放根目录（空=全局默认）"),
			"icon":         createParams["icon"],
		}, "dir", "name", "core", "mc", "launchTarget"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			req, err := bind[inst.AdoptReq](a)
			if err != nil {
				return nil, err
			}
			if !caller.Local {
				if strings.TrimSpace(req.Root) != "" {
					if isLinuxHeadless() {
						return nil, ops.Errorf(403, "远程管理员禁止指定目标存放根文件夹")
					}
					return nil, ops.Errorf(403, "仅支持在本机指定目标存放根文件夹")
				}
				if strings.EqualFold(strings.TrimSpace(req.Place), "inplace") {
					if isLinuxHeadless() {
						return nil, ops.Errorf(403, "远程管理员接管只允许复制到默认服务器存放文件夹（copy）")
					}
					return nil, ops.Errorf(403, "非本机接管只允许复制到默认服务器存放文件夹（copy）")
				}
				cleanDir, derr := validateRemoteAdoptDir(req.Dir)
				if derr != nil {
					return nil, derr
				}
				if perr := checkInstancePortNonLocal(c, caller, req.Port); perr != nil {
					return nil, perr
				}
				if perr := checkServerDirPortsNonLocal(c, caller, cleanDir, req.Port == 0 || mcsrc.KindOf(req.Core) == mcsrc.KindProxy); perr != nil {
					return nil, perr
				}
				req.Dir = cleanDir
				req.Place = "copy"
				req.Root = ""
			}
			xmx, err := c.defaultOrCheckMem(req.XmxMB)
			if err != nil {
				return nil, err
			}
			req.XmxMB = xmx
			if req.JavaPath != "" { // 只认已知的 Java，不能借这里让程序去执行任意一个 exe
				jp, ok := knownJava(req.JavaMajor, req.JavaPath)
				if !ok {
					return nil, ops.Errorf(400, "%s 不是已知的 Java %d（见 java.list）", req.JavaPath, req.JavaMajor)
				}
				req.JavaPath = jp
			}
			trusted := caller.Local
			req.Trusted = &trusted
			id, err := c.Mgr.AdoptAsync(req)
			if err != nil {
				return nil, err
			}
			retryArgs := json.RawMessage(a)
			if !caller.Local {
				var rm map[string]any
				if json.Unmarshal(a, &rm) == nil && rm != nil {
					rm["dir"] = req.Dir
					rm["place"] = "copy"
					delete(rm, "root")
					if b, merr := json.Marshal(rm); merr == nil {
						retryArgs = b
					}
				}
			}
			c.Mgr.Tasks.SetRetry(id, tasks.RetrySpec{
				Op:      "instance.adopt",
				Args:    retryArgs,
				Persist: true,
			})
			return map[string]string{"taskId": id}, nil
		},
	})
}

// setProps 改 server.properties 里的若干项，其余保持原样。instance.props.set 和白名单开关（setWhitelist）共用，
// 非本机和 AI 写入时的核验因此只有这一处。before 不为 nil 时，在同一次读、改、存里先拿到改之前的内容，用来记下原值。
func (c *cat) setProps(ctx context.Context, caller ops.Caller, i *inst.Instance, pairs []serverprops.KV, before func(*serverprops.Props)) error {
	if err := checkPropsUpdateGuard(c, caller, i, pairs); err != nil {
		return err
	}
	// 换地图到一半，世界和设置都可能在动。读、改、存的这段时间登记着：换地图也会改这个文件，不能穿插进来
	release, err := c.Mgr.UseWorldMessage(i, msg.New("start.saving", nil, "保存设置"))
	if err != nil {
		return err
	}
	defer release()
	// 读、改、存和别的保存排队：两个窗口同时改，后存的不会把先存的那几项盖回去
	err = inst.UpdatePropsSavedContext(ctx, i.PropsPath(), func(props *serverprops.Props) error {
		if before != nil {
			before(props)
		}
		for _, kv := range pairs {
			if key, val := cleanProp(kv); key != "" {
				props.Set(key, val)
			}
		}
		if isLinuxHeadless() && (!caller.Local || caller.Source.AI()) {
			guardCaller := caller
			guardCaller.Local = false
			if gerr := checkServerPropsBytesNonLocal(c, guardCaller, props.Bytes(), true, true); gerr != nil {
				return gerr
			}
		}
		return nil
	}, func() {
		// 服务器开着时保存的要等重启才生效，记下来：服务器改写这份文件以后靠这份记录写回去（props_keep.go）。
		// 存成了才记，并且还在文件的锁里。是哪一次运行也在这时才取：等这把锁可能等很久（补装文件时一直占着），
		// 这期间服务器启动了的话，这次保存它没有读到，要算在新的这一次运行名下
		c.rememberProps(i.Name, keptKeyOf(i), pairs)
	})
	if err != nil && ops.CodeOf(err) == 500 {
		return ops.Wrap(500, err)
	}
	return err
}

// checkPropsUpdateGuard 在 Linux 非本机或 AI 写 server.properties 时拦截转义/畸形键名，
// 并将候选写入在内存中合成后交由 serverprops.JavaProps 端口守卫整体核验，堵住 server\-port / server\u002dport / 冒号分隔 / 激活既有 query.port 等绕过。
func checkPropsUpdateGuard(c *cat, caller ops.Caller, i *inst.Instance, pairs []serverprops.KV) error {
	if !isLinuxHeadless() || (caller.Local && !caller.Source.AI()) {
		return nil
	}
	guardCaller := caller
	guardCaller.Local = false
	for _, kv := range pairs {
		rawKey := strings.TrimSpace(kv.Key)
		if rawKey == "" {
			continue
		}
		if hasMalformedPropKey(rawKey) {
			return ops.Errorf(403, "非本机或 AI 请求禁止在 server.properties 键名中使用转义、冒号或空白字符：%q", kv.Key)
		}
		key, val := cleanProp(kv)
		lk := strings.ToLower(key)
		if lk == "server-port" || lk == "query.port" || lk == "rcon.port" {
			port, perr := strconv.Atoi(strings.TrimSpace(val))
			if perr != nil {
				return ops.Errorf(403, "非本机请求禁止将 %s 设为 %q（只允许 1024–65535 且不能占用受保护端口）", key, val)
			}
			if gerr := checkInstancePortNonLocal(c, guardCaller, port); gerr != nil {
				return gerr
			}
		}
	}
	if i == nil {
		return nil
	}
	props, err := serverprops.LoadProps(i.PropsPath())
	if err != nil {
		return ops.Wrap(500, err)
	}
	for _, kv := range pairs {
		if key, val := cleanProp(kv); key != "" {
			props.Set(key, val)
		}
	}
	return checkServerPropsBytesNonLocal(c, guardCaller, props.Bytes(), true, true)
}

func hasMalformedPropKey(key string) bool {
	for _, r := range key {
		if r == '\\' || r == ':' || r == '=' || unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

// cleanProp 规整一项 server.properties 的修改：键名为空或含 = 和换行的丢弃；
// motd 允许两行文本（值内换行由 internal/serverprops/props.go 转成 \n 写盘，B4-17）；其余单行键的值内换行→空格，防拆行注入额外 key=value。
func cleanProp(kv serverprops.KV) (key, val string) {
	key = strings.TrimSpace(kv.Key)
	if key == "" || strings.ContainsAny(key, "=\n\r") {
		return "", ""
	}
	if key == "motd" {
		v := strings.ReplaceAll(kv.Value, "\r\n", "\n")
		v = strings.ReplaceAll(v, "\r", "\n")
		return key, v
	}
	return key, strings.ReplaceAll(strings.ReplaceAll(kv.Value, "\r", " "), "\n", " ")
}

func onOff(b bool) string {
	if b {
		return "开"
	}
	return "关"
}

// 定时任务的类型在确认卡片上的叫法，同定时任务页。
var schedTypeNames = map[string]string{"restart": "重启", "command": "命令", "backup": "备份"}

func schedText(ss []inst.Schedule) string {
	if len(ss) == 0 {
		return "无"
	}
	var parts []string
	for _, s := range ss {
		when := s.At
		if every := s.Interval(); every > 0 { // 按实际怎么跑的写：手改的时刻、间隔都有的按时刻跑，间隔越界的按最短、最长跑
			when = fmt.Sprintf("每隔 %d 分钟", every)
		}
		t := when + " " + cmp.Or(schedTypeNames[s.Type], s.Type)
		if s.Args != "" {
			t += "：" + s.Args
		}
		if s.Group != "" {
			t = "「" + s.Group + "」" + t
		}
		parts = append(parts, t)
	}
	return strings.Join(parts, "；")
}

func restrictedJavaAgentAllowed(caller ops.Caller) bool {
	if caller.Source.AI() || !isLinuxHeadless() || caller.Local || !caller.RemoteAdmin {
		return false
	}
	return app.GetConfig().AllowRemoteJavaAgent
}

func wrapRestrictedJVMError(caller ops.Caller, err error) error {
	if errors.Is(err, inst.ErrRestrictedJavaAgentDisabled) &&
		!caller.Source.AI() && isLinuxHeadless() && !caller.Local && caller.RemoteAdmin && !app.GetConfig().AllowRemoteJavaAgent {
		return ops.Errorf(400, "默认禁止远程挂载 Java 代理；确需使用当前服务器文件夹内的代理包（如外置登录），请在服务器终端执行 sudo minedeck config --allow-remote-javaagent=true 开启")
	}
	return ops.Wrap(400, err)
}
