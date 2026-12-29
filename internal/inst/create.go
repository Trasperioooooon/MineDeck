package inst

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/linkmode"
	"minedeck/internal/mcsrc"
	"minedeck/internal/msg"
	"minedeck/internal/serverprops"
	"minedeck/internal/tasks"
)

type CreateReq struct {
	Name        string     `json:"name"`
	Core        mcsrc.Core `json:"core"`
	MC          string     `json:"mc"`
	Build       string     `json:"build"`
	XmxMB       int        `json:"xmxMb"`
	Port        int        `json:"port"`
	EULA        bool       `json:"eula"`
	OnlineMode  bool       `json:"onlineMode"`
	AllowFlight bool       `json:"allowFlight"`
	MOTD        string     `json:"motd"`
	Difficulty  string     `json:"difficulty"` // 创建时写入 server.properties（空=不设，用服务端默认）
	Gamemode    string     `json:"gamemode"`
	// Whitelist 只允许白名单里的玩家进入：新建、导入整合包、用已有地图开服都按它把 white-list 明确写进 server.properties，
	// 不论游戏版本（26.3 起服务端自己的默认值是开）。不传就是关，MineDeck 的默认，表单上写明（可用性走查 R02）
	Whitelist bool `json:"whitelist"`
	// LocalSource 整合包导入的「本地来源目录」：用户手里还留着的老服务器目录（如 D:\old-server）。
	// 待决（无法自动下载）的文件凡在这个目录里有对应的，按原样复制进实例（不校验、要求线上匹配），
	// 用户的魔改模组因此直接保留；目录里没有的留在待决清单交给用户处置。
	// 读的是主机上的任意路径，和 root 一样：仅本机请求有效，远程 / 局域网 / AI 一律忽略。
	LocalSource string `json:"localSource,omitempty"`
	Root        string `json:"root"` // 自定义存放根目录（空=全局默认），仅创建时使用
	// WorldPlan 用已有地图开服：地图导入的计划编号（internal/worldimport）。地图在登记实例之前放好，放不进去整台不建。
	WorldPlan        string           `json:"worldPlan,omitempty"`
	WorldAck         bool             `json:"worldAck,omitempty"`         // 预览里要确认的项（版本、模组）用户已确认
	WorldOwner       string           `json:"-"`                          // 发起的人（操作层填），计划只认发起检测的那个人
	LanBroadcast     *bool            `json:"lanBroadcast,omitempty"`     // 服务器运行时是否在局域网列表中显示（nil 默认开）
	Icon             string           `json:"icon,omitempty"`             // 64×64 PNG 服务器图标（data URL 或 base64，B3-02）
	WhitelistPlayers []string         `json:"whitelistPlayers,omitempty"` // 初始白名单玩家名列表（B3-04）
	Tunnel           *CreateTunnelReq `json:"tunnel,omitempty"`           // 创建完成后顺手配置的穿透隧道（B3-05 / B3-06 / C10）
	// CoreOnly 只装核心（重新安装核心用，接口填不进来）：installCoreSteps 装完第四步「安装服务端」就返回，
	// 不写 eula.txt、server.properties，不做 log4j 防护，也不标第五步（见 runReinstall）
	CoreOnly bool `json:"-"`
	// HaveJavaMajor、HaveJavaPath 这台服务器现在用的 Java，同样只有重新安装核心填：代理端够用就接着用，不另外准备（见 reinstallProxyJava）
	HaveJavaMajor int    `json:"-"`
	HaveJavaPath  string `json:"-"`
	// neoPaths 自动选 NeoForge 构建时查到的安装器地址（见 mcsrc.DefaultLoaderBuild），下安装器时直接用；nil 是还没查过
	neoPaths map[string]string
	// 重装旧代理端时按原 jar 匹配的构建，沿用同一次查询的地址和校验值。
	proxyArtifact *mcsrc.Artifact
}

// createSteps 创建流水线的步骤名（整合包导入在其后追加额外步骤）。
var createStepMessages = map[string]*msg.Message{
	"resolveVersion": msg.New("install.resolve", nil, "解析版本信息"),
	"prepareJava":    msg.New("install.prepare", nil, "准备 Java 运行时"),
	"downloadCore":   msg.New("install.download", nil, "下载服务端核心"),
	"installCore":    msg.New("install.install", nil, "安装服务端"),
	"writeConfig":    msg.New("install.configure", nil, "写入配置文件"),
	"writeScripts":   msg.New("install.scripts", nil, "生成启动脚本"),
	"setupTunnel":    msg.New("install.extra.tunnel", nil, "配置内网穿透隧道"),
}
var createSteps = func() []string {
	var names []string
	for _, id := range createStepIDs() {
		names = append(names, createStepMessages[id].Text)
	}
	return names
}()

// 与 installCoreSteps 的下标对应。额外的步骤只会追加在末尾。
func createStepIDs(extra ...string) []string {
	return append([]string{"resolveVersion", "prepareJava", "downloadCore", "installCore", "writeConfig", "writeScripts"}, extra...)
}

// validateCreate 校验创建请求并返回目标目录（供普通创建与整合包导入共用）。
func (m *Manager) validateCreate(req *CreateReq) (string, error) {
	if err := checkInstanceReq(req, true); err != nil {
		return "", err
	}
	if err := m.validateCreateExtras(req); err != nil {
		return "", err
	}
	return m.reserveInstanceDir(req)
}

// checkInstanceReq 查名字、要不要已经知道核心、EULA。
// needCore 为 false 是现成服务端压缩包：核心要等解压之后，用接管已有服务器那套识别才知道。
func checkInstanceReq(req *CreateReq, needCore bool) error {
	req.Name = strings.TrimSpace(req.Name)
	if err := validateName(req.Name); err != nil {
		return err
	}
	if needCore {
		if !mcsrc.ValidCore(req.Core) {
			return msg.Errorf("install.unsupported", msg.Args{"core": msg.ID(req.Core)}, "未知核心类型: %s", req.Core)
		}
		if req.MC == "" {
			return msg.Errorf("install.noVersion", nil, "请选择版本")
		}
	}
	// 代理端不运行 Minecraft 本体，无需 Mojang EULA。核心还没认出来时按普通服务器算，仍然要同意。
	if !req.EULA && mcsrc.KindOf(req.Core) != mcsrc.KindProxy {
		return msg.Errorf("install.eula", nil, "需要同意 Minecraft EULA 才能开服")
	}
	return nil
}

// reserveInstanceDir 分配实例目录并占上「创建中」。调用方的 goroutine 结束时要 releaseCreating。
func (m *Manager) reserveInstanceDir(req *CreateReq) (string, error) {
	m.mu.Lock()
	_, exists := m.insts[req.Name]
	m.mu.Unlock()
	if exists {
		return "", msg.Errorf("install.duplicate", msg.Args{"name": req.Name}, "已有同名的服务器「%s」", req.Name)
	}
	if req.Port <= 0 || req.Port > 65535 {
		req.Port = 25565
	}
	if req.XmxMB < 512 {
		req.XmxMB = 2048
	}
	// 目标根目录：请求指定 > 全局默认
	root := strings.TrimSpace(req.Root)
	if root == "" {
		root = app.ServersRoot()
	}
	root = filepath.Clean(root)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", withReadOnlyFSSandboxDetail(msg.Errorf("install.path", msg.Args{"error": msg.Cause(err)}, "存放文件夹不可用: %w", err))
	}
	// 目录名用 slug（与中文显示名解耦）；同名自动追加序号
	slug := slugify(req.Name)
	dir := filepath.Join(root, slug)
	for n := 2; ; n++ {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			break
		}
		if n > 999 {
			return "", msg.Errorf("install.folderCollision", nil, "无法为新服务器分配文件夹（同名文件夹过多）")
		}
		dir = filepath.Join(root, fmt.Sprintf("%s-%d", slug, n))
	}
	// Mohist/Banner 的 javaagent 自举对非 ASCII 路径不兼容——校验最终路径而非实例名，
	// 因此中文实例名在纯英文路径下也可正常使用。
	if (req.Core == mcsrc.CoreMohist || req.Core == mcsrc.CoreBanner) && !isASCII(dir) {
		return "", fmt.Errorf("Mohist / Taiyitist（原 Banner）与非英文路径不兼容，请把存放文件夹设为纯英文路径（当前将创建于：%s）", dir)
	}
	// 所有校验通过后，原子性登记「创建中」占位。实例要到流水线末尾（Finish）才写入 m.insts，
	// 期间同名请求（一键部署双击 / 重复 POST）此前都能各自通过校验并建目录，完成时相互覆盖 map
	// 造成孤儿实例。此处在返回目录前占位，重复请求会被拒；调用方 goroutine 负责最终 releaseCreating。
	m.mu.Lock()
	_, taken := m.insts[req.Name]
	inflight := m.creating[req.Name]
	dirInflight := m.creating[dirKey(dir)]
	if !taken && !inflight && !dirInflight {
		m.creating[req.Name] = true
		m.creating[dirKey(dir)] = true // 目录也占上：建到一半的目录不能同时被「接管已有服务器」拿走（见 adopt.go）
	}
	m.mu.Unlock()
	if taken {
		return "", msg.Errorf("install.nameTaken", msg.Args{"name": req.Name}, "已有同名的服务器「%s」", req.Name)
	}
	if inflight {
		return "", msg.Errorf("install.creating", msg.Args{"name": req.Name}, "「%s」正在创建中，请稍候", req.Name)
	}
	if dirInflight {
		return "", msg.Errorf("install.folderBusy", nil, "另一个服务器正在创建同名文件夹，请稍后再试")
	}
	return dir, nil
}

// releaseCreating 释放「创建中」占位（实例名，或 dirKey 给出的目录键）；由创建 / 导入 / 接管的 goroutine 在任务结束时（无论成败）调用。
func (m *Manager) releaseCreating(name string) {
	m.mu.Lock()
	delete(m.creating, name)
	m.mu.Unlock()
}

// slugify 把实例显示名转为 ASCII 安全的目录名；全非 ASCII 时回退带时间戳。
func slugify(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == '-' || r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			b.WriteRune(r)
		case r == ' ' || r == '.':
			b.WriteRune('-')
		}
	}
	s := strings.Trim(b.String(), "-_")
	if s == "" {
		s = "server-" + time.Now().Format("20060102-150405")
	}
	return s
}

// CreateAsync 校验请求并启动后台创建任务，返回任务 ID。
func (m *Manager) CreateAsync(req CreateReq) (string, error) {
	if req.Core == mcsrc.CoreOther {
		return "", fmt.Errorf("核心「其他（按原样启动）」仅用于接管已有服务器或导入现成服务端，不能从零新建")
	}
	dir, err := m.validateCreate(&req)
	if err != nil {
		return "", err
	}
	t, ctx := m.newCreateTask(req)
	t.EnableCancel()
	go func() {
		defer m.releaseCreating(req.Name)
		defer m.releaseCreating(dirKey(dir))
		if req.WorldPlan != "" {
			defer m.releaseWorldPlan(req.WorldOwner, req.WorldPlan)
		}
		if err := m.runCreate(ctx, t, req, dir); err != nil {
			failCreate(t, err, m.discardFailed(err, req.Name, dir))
			return
		}
		t.Finish(req.Name)
	}()
	return t.ID(), nil
}

func (m *Manager) runCreate(ctx context.Context, t *tasks.Task, req CreateReq, dir string) error {
	return m.runCreateWith(ctx, t, req, dir, nil)
}

// runCreateWith 在 beforePublish 完成前不写 instance.json、不把实例开放给其他请求。
func (m *Manager) runCreateWith(ctx context.Context, t *tasks.Task, req CreateReq, dir string, beforePublish func(*Instance) error) error {
	// 90 分钟的时限只管建服务器本体这几步。发布边界（completeCreate）用调用方给的 ctx：
	// 它前面要跑完 beforePublish（整合包的文件下载、覆盖），那一段一直没有总时限，
	// 不能在几百个文件都下完以后被这里的时限判成超时、整台清掉
	parent := ctx
	ctx, cancel := context.WithTimeout(parent, 90*time.Minute)
	defer cancel()

	inst, err := installCoreSteps(ctx, t, req, dir, func() error { return MkdirCreating(dir, req.Name) })
	if err != nil {
		return err
	}

	// ---- 放地图（用已有地图开服）：在登记实例之前，失败就整台不建 ----
	if req.WorldPlan != "" {
		if m.worldPlacer == nil {
			return fmt.Errorf("地图导入功能没有准备好")
		}
		if err := m.worldPlacer(ctx, t, req.WorldOwner, req.WorldPlan, req.Name, dir); err != nil {
			return fmt.Errorf("没能把地图放进新服务器：%w", err)
		}
	}

	// ---- 步骤 5：完成初始化后才发布实例 ----
	t.StartStep(5)
	if err := m.completeCreate(parent, t, inst, withCreateWhitelistCtx(parent, t, req, beforePublish)); err != nil {
		return err
	}
	if req.Tunnel != nil {
		steps := t.Snapshot().Steps
		if len(steps) > 0 {
			m.runCreateTunnelStep(parent, t, len(steps)-1, inst, *req.Tunnel)
		}
	}
	return nil
}

// withCreateWhitelist 发布之前最后一步：把图标、白名单开关与初始白名单玩家写进目录。保持 3 参签名兼容既有测试。
func withCreateWhitelist(t *tasks.Task, req CreateReq, beforePublish func(*Instance) error) func(*Instance) error {
	return withCreateWhitelistCtx(context.Background(), t, req, beforePublish)
}

// 先后不能换：beforePublish（整合包覆盖、服务端包解压）会带来别人的 server.properties、server-icon.png、whitelist.json，
// 白名单开关、图标和初始白名单玩家要按它们落盘以后的样子写（玩家的 UUID 按那时的正版验证设置算）。
func withCreateWhitelistCtx(ctx context.Context, t *tasks.Task, req CreateReq, beforePublish func(*Instance) error) func(*Instance) error {
	return func(i *Instance) error {
		if beforePublish != nil {
			if err := beforePublish(i); err != nil {
				return err
			}
		}
		if mcsrc.KindOf(req.Core) != mcsrc.KindProxy {
			if err := writeCreateWhitelist(t, i.Dir, req.Whitelist); err != nil {
				return err
			}
		}
		return writeCreateExtras(ctx, t, i.Dir, req)
	}
}

// writeCreateWhitelist 把白名单开关明确写进 server.properties，不论游戏版本。26.3 起服务端自己生成配置时默认开白名单，
// 名单又是空的：按默认值开出来的服务器，朋友连进来会被挡住，界面上却一切正常（可用性走查 U02）。
// MineDeck 的默认是关，新建表单上写明「关着时任何知道地址的人都能进」。
// 按服务端的读法写（serverprops.ForceProp）：同一项写了几行时服务端认最后一行，整合包自带的文件里可能就有。
func writeCreateWhitelist(t *tasks.Task, dir string, on bool) error {
	path := filepath.Join(dir, "server.properties")
	want := strconv.FormatBool(on)
	before, had := serverprops.JavaPropsOf(path)["white-list"]
	if err := serverprops.ForceProp(path, "white-list", want); err != nil {
		return msg.Errorf("install.allowlist", msg.Args{"error": msg.Cause(err)}, "没能把白名单开关写进 server.properties：%w", err)
	}
	if had && !strings.EqualFold(strings.TrimSpace(before), want) {
		t.Logf("整合包自带的 server.properties 里白名单是「%s」，按导入页上的开关改成了「%s」", onOff(before, false), onOff(want, false))
	} else if on {
		t.LogWeb("白名单：开（只有名单里的玩家能进，开服后到「玩家」里加名字）", msg.New("install.allowOnly", nil, "白名单：开（按服务端默认规则，仅名单内的玩家和管理员可进入，正版验证、封禁等其他限制仍按设置生效；可在「玩家」中添加）"))
	} else {
		t.LogWeb("白名单：关（任何知道地址的人都能进）", msg.New("install.allowAll", nil, "白名单：关（按服务端默认规则，不通过白名单限制加入，正版验证、封禁等其他限制仍按设置生效）"))
	}
	return nil
}

// completeCreate 是新建与整合包导入共用的发布边界；失败前始终没有可操作的实例。
func (m *Manager) completeCreate(ctx context.Context, t *tasks.Task, i *Instance, beforePublish func(*Instance) error) error {
	if beforePublish != nil {
		if err := beforePublish(i); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !t.BeginCommit() {
		return context.Canceled
	}
	// 覆盖目录可能使用文件别名：最终控制文件必须来自这份初始化好的内存设置。
	if err := writeRunScript(i); err != nil {
		return err
	}
	if err := m.saveInstance(i); err != nil {
		return err
	}
	// 服务器已经登记：先记扫描根、再去记号（先后的理由见 markCreated）。记号删不掉也不失败。
	if err := markCreated(i.Dir); err != nil {
		t.LogMessage(msg.Sprintf("install.marker", msg.Args{"error": msg.Cause(err)}, "服务器已创建。创建记号没能去掉（%v），不影响使用", err))
	}
	if !i.hasPendingCache() {
		i.initPendingCount()
	}
	m.mu.Lock()
	m.insts[i.Name] = i
	m.mu.Unlock()
	if t.Snapshot().Kind == "modpack" {
		t.Logf("整合包导入完成 ✔")
	} else {
		t.LogMessage(msg.New("install.completed", nil, "服务器创建完成 ✔"))
	}
	return nil
}

// cancelledOr 任务是用户点了取消才停下的：报「已取消」，不把流水线里冒出来的那句 context canceled 当成失败原因给人看。
func cancelledOr(t *tasks.Task, err error) error {
	if t.Cancelled() {
		switch t.Snapshot().Kind {
		case "modpack":
			return fmt.Errorf("已取消，未导入整合包")
		case "adopt":
			return fmt.Errorf("已取消，未接管服务器")
		}
		return msg.Errorf("install.cancelled", nil, "已取消，没有创建服务器")
	}
	return err
}

// failCreate 新建、导入整合包、导入服务端这几种后台任务出错收尾（半成品已经按 cleanupErr 的结果清过）。
// 用户点了取消、半成品也清干净了：任务按「已取消」结束（tasks.EndCancelled），界面显示中性的「已取消」，不是失败；
// 取消以后没清干净的仍是失败，原因里带上清理失败的那句——文件夹里留了东西，要人去看（2026-11-14 复审发现 9，见 FailLeftover）。
// 没有建出服务器，初始白名单那条告警（whitelist-uuid，说开服后去白名单里改）指着的服务器不存在，不留；
// 新建、导入整合包、导入现成服务端、导入服务端包都经这里收尾，别的告警各个入口自己去掉。
func failCreate(t *tasks.Task, err, cleanupErr error) {
	removeWarnings(t, "whitelist-uuid")
	err = cancelledOr(t, err)
	if cleanupErr != nil {
		FailLeftover(t, err, cleanupErr)
		return
	}
	if t.Cancelled() {
		t.EndCancelled(err)
		return
	}
	t.Fail(err)
}

// discardCreating 只清理由当前创建任务独占、尚未发布的目录；文件夹里有没有这次放的创建记号决定怎么清（见 discardCreatingDir）。
// 新建、导入整合包、导入现成服务端、交接包失败时都经 discardFailed 到这里。
func (m *Manager) discardCreating(name, dir string) error {
	m.mu.Lock()
	owned := m.creating[name] && m.creating[dirKey(dir)] && m.insts[name] == nil
	m.mu.Unlock()
	if !owned {
		return msg.Errorf("install.ownership", nil, "服务器目录不再由这次创建任务独占，已保留文件")
	}
	// 创建占位由调用方在清理以后释放；不拿着管理器全局锁等待磁盘删除。
	abs, err := filepath.Abs(dir)
	if err != nil || abs == filepath.Dir(abs) || strings.EqualFold(abs, filepath.Clean(app.Base)) {
		return msg.Errorf("install.directory", nil, "创建目录异常，已保留文件")
	}
	if st, err := os.Lstat(abs); err == nil && linkmode.IsLink(st.Mode()) {
		return msg.Errorf("install.symlink", nil, "创建目录已变成链接，已保留文件")
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	return discardCreatingDir(abs, name)
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}

func (m *Manager) newCreateTask(req CreateReq) (*tasks.Task, context.Context) {
	steps := append([]string{}, createSteps...)
	if req.Tunnel != nil {
		steps = append(steps, createTunnelStepName)
	}
	title := msg.Sprintf("install.title", msg.Args{"name": req.Name, "core": string(req.Core), "version": req.MC}, "创建服务器 %s（%s %s）", req.Name, req.Core, req.MC)
	return m.Tasks.NewWithInfo(title.Text, steps, tasks.Info{
		TitleMsg: title, StepMessages: createStepMessages,
		Inst: req.Name, Core: string(req.Core), MC: req.MC, StepIDs: createStepIDs("setupTunnel"),
	})
}
