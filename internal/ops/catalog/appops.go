package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	"golang.org/x/crypto/bcrypt"

	"minedeck/internal/app"
	"minedeck/internal/autostart"
	"minedeck/internal/errhint"
	"minedeck/internal/hostdlg"
	"minedeck/internal/msg"
	"minedeck/internal/ops"
	"minedeck/internal/procutil"
	"minedeck/internal/tunnel"
	"minedeck/internal/update"
)

// publicConfig 返回可下发的配置副本：抹去访问密码哈希和 CurseForge API Key
// （是否已设置由 app.info 的 lanSet、cfKeySet 告知）；不是本机的调用方（局域网登录的设备），Webhook 地址只给遮掉的。
// 凡是把配置写进响应的地方都必须经由此函数，不得直接下发 app.GetConfig()。
func publicConfig(caller ops.Caller) app.Config {
	cfg := app.GetConfig()
	cfg.AccessPasswordHash = "" // 不下发哈希
	cfg.CFApiKey = ""           // Key 只能写、不能读（迁移没成功时这里还留着明文）
	cfg.FrpsMigrated = false    // 内部标记不下发
	// 云服务器列表不管调用方是谁都不下发：界面读列表只走 cloud.servers.list（仅本机、仅人工）
	cfg.CloudServers = nil
	if !caller.Local {
		cfg.WebhookURL = maskWebhook(cfg.WebhookURL)
		cfg.LauncherDirs = nil
	}
	frpsSet, frpsBroken := app.FrpsTokenState()
	tokenSet := frpsSet && !frpsBroken
	cfg.FrpsTokenSet = &tokenSet
	cfg.FrpsTokenBroken = frpsBroken
	return cfg
}

// publicConfigWithAI 补上 AI 显式停用状态（B5-13），供 app.info 与 app.config.set 返回。
func (c *cat) publicConfig(caller ops.Caller) app.Config {
	cfg := publicConfig(caller)
	if c != nil && c.AI != nil {
		d := c.AI.Disabled()
		cfg.AIDisabled = &d
	}
	return cfg
}

// webhookMask Webhook 地址里遮掉的那部分写成的样子。
const webhookMask = "***"

// maskWebhook 给局域网看的 Webhook 地址：只留协议和主机（含端口），后面的路径、查询串、片段，还有地址里的用户名和密码，
// 都换成 ***（v3.1.0 正式版前检查 B-2：群机器人的令牌常常就写在地址里，局域网登录的人不该看到）。
// 解析不了的整个遮掉；空串还是空串，看得出是关着的。本机照旧看完整的地址。
// 局域网那边保存设置时原样传回这个遮掉的地址，表示没改，见 app.config.set。
func maskWebhook(u string) string {
	if u == "" {
		return ""
	}
	p, err := url.Parse(u)
	if err != nil || p.Scheme == "" || p.Host == "" {
		return webhookMask
	}
	return p.Scheme + "://" + p.Host + "/" + webhookMask
}

// webhookURLOK 存 Webhook 地址之前再查一道：解析得了，而且带主机名。只看开头的话，「https://」「https:///x」这种
// 也存得进去，到推送时才失败；局域网那边看到的也只是整个遮掉的 ***，看不出存的是什么。
func webhookURLOK(u string) bool {
	p, err := url.Parse(u)
	return err == nil && p.Hostname() != ""
}

func localIPs() []string {
	var out []string
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return out
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() && ipn.IP.To4() != nil {
			out = append(out, ipn.IP.String())
		}
	}
	return out
}

// configPatch 修改全局配置的参数：只更新传了的键（指针为 nil 表示没传）。
type configPatch struct {
	Source             *string `json:"source"`
	ModSource          *string `json:"modSource"`    // auto | mirror | official（模组与插件下载线路）
	UpdateSource       *string `json:"updateSource"` // auto | site | github（软件更新线路）
	CFApiKey           *string `json:"cfApiKey"`     // 只写：DPAPI 加密存进 secrets.json；空串清除
	WebhookURL         *string `json:"webhookUrl"`
	UpdateRepo         *string `json:"updateRepo"`
	CheckUpdateOnStart *bool   `json:"checkUpdateOnStart"`
	UpdateChannel      *string `json:"updateChannel"` // stable | latest
	ServersDir         *string `json:"serversDir"`
	BackupsDir         *string `json:"backupsDir"`
	BackupKeep         *int    `json:"backupKeep"`
	Onboarded          *bool   `json:"onboarded"`
	TosAccepted        *bool   `json:"tosAccepted"`
	TosVersion         *int    `json:"tosVersion"`
	DefenderAsk        *string `json:"defenderAsk"` // pending | done：首次引导的排除项那一页还没走 / 走过了（仅本机）
	MinimizeToTray     *bool   `json:"minimizeToTray"`
	AutoStart          *bool   `json:"autoStart"`
	ListenLAN          *bool   `json:"listenLan"`
	LanPassword        *string `json:"lanPassword"`     // 明文仅在本次请求中出现，存储为 bcrypt 哈希
	CurrentPassword    *string `json:"currentPassword"` // 非本机改访问密码、listenLan 或停服务时校验
	ChromeColor        *string `json:"chromeColor"`     // 界面标题栏底色 #rrggbb（下次启动时 WebView2 的默认底色）；空串清除

	// ScheduledBackupKeep 定时备份的保留份数（定时任务做的备份单独计数，不占 backupKeep）
	ScheduledBackupKeep *int `json:"scheduledBackupKeep"`

	// 全局自建 frps 服务端设置（仅本机；frpsToken 空串表示不改，frpsTokenClear=true 清除）
	FrpsAddr       *string `json:"frpsAddr"`
	FrpsPort       *int    `json:"frpsPort"`
	FrpsToken      *string `json:"frpsToken"`
	FrpsTokenClear *bool   `json:"frpsTokenClear"`

	// PublicHost 玩家直连本服务器时使用的公网地址（仅用于显示；空串清除）
	PublicHost *string `json:"publicHost"`
}

// NormPublicHost 规范化并校验「公网地址」设置（publicHost，仅用于显示）：先按自建 frps 服务器地址的规矩
// 去首尾空白与 IPv6 方括号（tunnel.NormServerAddr），非空再交 tunnel.CheckServerAddr 校验。CheckServerAddr
// 已经拦住带协议（http://）、带路径（/）、中间带空白、IPv4 和域名里带端口（:）的写法（域名正则不含这些字符，
// IP 走 ParseIP 分支），这里不再重复检查，只把报错换成公网地址的说法。空串表示清除，返回 "" 且不报错。
// 两处调用方（app.config.set 与命令行 minedeck config --public-host）都走它，校验只有一份。
func NormPublicHost(s string) (string, error) {
	h := tunnel.NormServerAddr(s)
	if h == "" {
		return "", nil
	}
	if err := tunnel.CheckServerAddr(h); err != nil {
		return "", errors.New("公网地址仅可填写域名或 IP（不含端口），如 mc.example.com，不可包含 http://、路径或空白")
	}
	return h, nil
}

// pickFolder 弹选择文件夹的对话框；测试里换成不弹窗的。
var pickFolder = hostdlg.PickFolder

// setAutoStart 管理当前用户的启动项，测试中替换为不修改系统设置的实现。
var setAutoStart = autostart.Set

// mkdirConfigDir 修改 ServersDir / BackupsDir 时建目录；测试里可替换以模拟只读文件系统等场景。
var mkdirConfigDir = os.MkdirAll

// pickDirTitle 选择文件夹对话框的标题：界面传来的（去掉首尾空白和控制字符，最多 maxPickDirTitle 个字），没传或是空的用「选择文件夹」。
func pickDirTitle(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
	if r := []rune(s); len(r) > maxPickDirTitle {
		s = strings.TrimSpace(string(r[:maxPickDirTitle]))
	}
	if s == "" {
		return "选择文件夹"
	}
	return s
}

// maxPickDirTitle 对话框标题最多几个字：界面上最长的不到 30 个字，多出来的截掉（标题栏也放不下），不因为它报错。
const maxPickDirTitle = 60

// checkResult 检查更新的回包：查到的版本、有没有更新，加上按哪个渠道查的、查到的是不是测试版。
// ahead：正在用的版本比查到的还新（稳定渠道上用着测试版时常见），不提示更新，任何渠道都不会「更新」回更旧的版本。
func checkResult(current string, rel *update.Release, has bool) map[string]any {
	return map[string]any{
		"current":           current,
		"latest":            rel,
		"hasUpdate":         has,
		"channel":           rel.Channel,
		"prerelease":        rel.Prerelease,
		"currentPrerelease": update.IsPre(current),
		"ahead":             rel.Tag != "" && update.Newer(current, rel.Tag),
	}
}

// host.openpath 也用于普通文件夹，是否提示尚未备份由发起操作的页面决定。
type openDirMissingError struct{}

func (openDirMissingError) Error() string               { return "文件夹不存在" }
func (openDirMissingError) ErrorFields() map[string]any { return map[string]any{"dirMissing": true} }

func (c *cat) appOps() {
	c.reg.Register(&ops.Op{
		Name: "app.info", Title: "查看程序信息", Level: ops.Read,
		Desc: "MineDeck 的版本、本机内存总量和可用量、实际监听端口、实例和备份的存放目录、全局配置（不含任何密钥）、本机的局域网 IP、局域网访问这次启动是否已生效；这次启动时 config.json 读不出来、照默认设置运行的，另给原文件另存成了哪个文件。",
		Run: func(_ context.Context, caller ops.Caller, _ ops.Args) (any, error) {
			cfSet, cfBroken := app.CFKeyState()
			frpsSet, frpsBroken := app.FrpsTokenState()
			cfg := app.GetConfig()
			out := map[string]any{
				"version":            app.Version,
				"os":                 app.OSVersion(),
				"platform":           runtime.GOOS,
				"headless":           isLinuxHeadless(),
				"musicCapture":       !isLinuxHeadless() && c.Music != nil && c.Music.CanCapture(),
				"base":               app.Base,
				"ramMb":              app.TotalRAMMB(),
				"availRamMb":         app.AvailRAMMB(),
				"port":               c.Port,
				"serversRoot":        app.ServersRoot(),
				"backupsRoot":        app.BackupsRoot(),
				"config":             c.publicConfig(caller),
				"local":              caller.Local, // 请求来自本机；不是本机时 config 里的 Webhook 地址是遮掉的
				"remoteAdmin":        caller.RemoteAdmin,
				"canManage":          caller.Local || caller.RemoteAdmin,
				"remoteSwitchLocked": app.IsRemoteSwitchLocked(cfg),
				"tlsSelfSigned":      app.IsSelfSignedTLS(cfg),
				"hadConfigOnStart":   app.HadConfigOnStart(),
				"tosVersion":         cfg.TosVersion,
				"lanSet":             cfg.AccessPasswordHash != "",
				"lanActive":          app.LANListening, // 局域网访问这次启动是否已生效（listenLan 改了要重启才变）
				"cfKeySet":           cfSet,            // CurseForge API Key 是否已设置（Key 本身从不下发）
				"cfKeyBroken":        cfBroken,         // 已存的 Key 解不开（换了电脑或 Windows 用户），要重填
				// 全局自建 frps 认证令牌状态（令牌本身从不下发）
				"frpsTokenSet":    frpsSet && !frpsBroken,
				"frpsTokenBroken": frpsBroken,
				// 生效的更新渠道：config.updateChannel 为空（没选过）时按正在用的版本定，测试版按 latest、正式版按 stable
				"updateChannel": app.UpdateChannel(),
				"autoStart":     autostart.Enabled(), // 以当前用户的启动项为准
				"ips":           localIPs(),
			}
			ni := collectNetIfaces()
			out["lanIps"] = ni.LanIPs
			out["vlans"] = ni.VLANs
			// 生效的定时备份保留份数：config.scheduledBackupKeep 没设过时没有那一项，份数按 app.ScheduledBackupKeepOf 算
			out["scheduledBackupKeep"] = app.ScheduledBackupKeep()
			if su := update.StartupUpdate(); su != nil {
				out["startupUpdate"] = su
			}
			// 这次启动时 config.json 读不出来、照默认设置运行的：原文件另存成了哪个文件（引导页和首页据此提示一句）
			if cb, ok := app.ConfigBroken(); ok {
				out["configBroken"] = cb
			}
			return out, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "app.config.set", Title: "修改全局设置", Level: ops.HumanOnly,
		Desc: "只更新传了的键。存放目录、备份目录、开机自动启动只能在本机改。",
		Params: ops.Object(map[string]*ops.Schema{
			"source":             ops.String("下载源：auto（下载前先测各线路的速度，从快的开始）、mirror（只用国内镜像）、official（只用官方源）"),
			"modSource":          ops.String("模组与插件下载线路：auto（下载前先测各线路的速度，从快的开始）、mirror（只用 MCIM 镜像）、official（只用 Modrinth 官方）").OneOf("", "auto", "mirror", "official"),
			"updateSource":       ops.String("软件更新线路：auto（官网与 GitHub 均检查）、site（仅官网）、github（仅 GitHub）").OneOf("", "auto", "site", "github"),
			"cfApiKey":           ops.String("CurseForge API Key（只写不读；空串清除）"),
			"webhookUrl":         ops.String("事件推送地址，以 http(s):// 开头；空串关闭"),
			"updateRepo":         ops.String("检查更新用的 GitHub 仓库，如 user/MineDeck"),
			"checkUpdateOnStart": ops.Boolean("启动时在后台检查一次更新"),
			"updateChannel":      ops.String("更新渠道：空串（跟随当前版本）、stable（稳定版，只收正式版）、latest（最新版，包括测试版）").OneOf("", app.UpdateStable, app.UpdateLatest),
			"serversDir":         ops.String("新实例的默认存放目录（仅本机；空串恢复默认）"),
			"backupsDir":         ops.String("备份目录（仅本机；空串恢复默认）"),
			"backupKeep":         ops.Integer("每个实例保留的备份份数（手动备份和「还原前自动」，定时任务做的备份不算在内），1–1000（超出按边界算）"),
			"onboarded":          ops.Boolean("首次运行的引导已完成"),
			"tosAccepted":        ops.Boolean("已同意用户协议与免责声明"),
			"tosVersion":         ops.Integer("已同意的协议版本号"),
			"defenderAsk":        ops.String("首次引导里「加入 Windows 安全中心排除项」那一页：pending（还没走，新用户同意协议时写）、done（走过了）；仅本机").OneOf(app.DefenderAskPending, app.DefenderAskDone),
			"minimizeToTray":     ops.Boolean("关窗时最小化到托盘"),
			"autoStart":          ops.Boolean("开机自动启动 MineDeck（只启动 MineDeck 本身，不启动服务器；仅本机）"),
			"listenLan":          ops.Boolean("允许局域网访问（要先设访问密码，重启生效）"),
			"lanPassword":        ops.String("局域网访问密码（只写不读）"),
			"currentPassword":    ops.String("非本机修改访问密码或 listenLan 时须传入当前访问密码"),
			"chromeColor":        ops.String("界面标题栏底色 #rrggbb；空串清除"),

			"scheduledBackupKeep": ops.Integer("每个实例保留的定时备份份数（只算定时任务做的备份），1–1000（超出按边界算）；没设过时取 24 和 backupKeep 里大的"),
			"frpsAddr":            ops.String("全局自建 frps 服务器地址（域名或 IP，仅本机；空串清除）"),
			"frpsPort":            ops.Integer("全局自建 frps 连接端口（1–65535，仅本机；0 表示清除）"),
			"frpsToken":           ops.String("全局自建 frps 认证令牌（只写不读，仅本机；空串表示不改）"),
			"frpsTokenClear":      ops.Boolean("为 true 时清除已保存的全局自建 frps 认证令牌（仅本机）"),
			"publicHost":          ops.String("玩家直连本服务器时使用的公网地址（域名或 IP，不含端口；仅用于显示；空串清除）"),
		}),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			var rawKeys map[string]json.RawMessage
			if json.Unmarshal(a, &rawKeys) == nil {
				if _, has := rawKeys["allowRemoteJavaAgent"]; has {
					return nil, ops.Errorf(403, "远程挂载 Java 代理开关仅支持在服务器终端执行 minedeck config --allow-remote-javaagent 修改，禁止通过网页修改")
				}
			}
			body, err := bind[configPatch](a)
			if err != nil {
				return nil, err
			}
			// 存放 / 备份目录决定之后实例与备份写到主机何处（下方还会 MkdirAll）：与创建实例的 root 同理仅限本机，
			// 远程 / 局域网请求带这两个键（含置空恢复默认）即整次拒绝，其余键不受影响
			// 这里自己回的「仅本机」也按平台说去哪儿做（同 ops.allow 里的 LocalMsg）：Windows 上原样
			if (body.ServersDir != nil || body.BackupsDir != nil) && !caller.Local {
				return nil, ops.Errorf(403, "%s", ops.LocalOnlyMsg("存放文件夹仅支持在本机修改", "存放文件夹仅支持在经 SSH 转发打开的管理页里修改"))
			}
			touchFrps := body.FrpsAddr != nil || body.FrpsPort != nil || body.FrpsToken != nil || body.FrpsTokenClear != nil
			if touchFrps && !caller.Local && !caller.RemoteAdmin {
				return nil, localOrRemoteAdminModifyErr("自建 frps 设置")
			}
			if body.PublicHost != nil && !caller.Local && !caller.RemoteAdmin {
				return nil, localOrRemoteAdminModifyErr("公网地址设置")
			}
			if body.DefenderAsk != nil && !caller.Local {
				if runtime.GOOS == "linux" {
					return nil, ops.Wrap(403, msg.Errorf("welcome.server.defenderLinux", nil, "Linux 无界面服务端模式不支持「Windows 安全中心排除项」"))
				}
				return nil, ops.Wrap(403, msg.Errorf("welcome.server.security", nil, "安全中心排除项设置仅支持在本机修改"))
			}
			if (body.TosAccepted != nil || body.TosVersion != nil || body.Onboarded != nil) && !caller.Local && !caller.RemoteAdmin {
				if isLinuxHeadless() {
					return nil, ops.Wrap(403, msg.Errorf("welcome.server.agreementAdmin", nil, "协议与首次使用设置仅支持在本机或由远程管理员修改"))
				}
				return nil, ops.Wrap(403, msg.Errorf("welcome.server.agreementLocal", nil, "协议与首次使用设置仅支持在本机修改"))
			}
			if body.UpdateRepo != nil && !caller.Local && isLinuxHeadless() {
				return nil, ops.Errorf(403, "%s", ops.LocalOnlyMsg("自定义更新仓库仅支持在本机修改", "自定义更新仓库仅支持在经 SSH 转发打开的管理页里修改"))
			}
			if (body.LanPassword != nil || body.ListenLAN != nil) && !caller.Local && isLinuxHeadless() {
				if err := verifyRemoteAdminCurrentPassword(caller, body.CurrentPassword, "非本机修改访问密码或局域网访问开关时，请输入当前访问密码", "修改远程访问设置需要管理员登录"); err != nil {
					return nil, err
				}
			}
			if body.ListenLAN != nil && app.IsRemoteSwitchLocked(app.GetConfig()) {
				return nil, ops.Errorf(403, "当前已配置反向代理或公网访问模式，不能在网页中切换远程开关；请在服务器命令行执行 minedeck config --listen-mode 修改并重启服务")
			}
			// 自动启动会修改这台电脑当前用户的启动项，局域网带着这个键整次拒绝。
			// 界面在局域网里本来就灰着这个开关；直接调接口的会收到这句报错
			if body.AutoStart != nil && !caller.Local {
				if runtime.GOOS == "darwin" {
					return nil, ops.Errorf(403, "登录时打开仅支持在本机修改")
				}
				return nil, ops.Errorf(403, "%s", unsupportedOnLinuxMsg("开机自动启动仅支持在本机修改", "开机自动启动"))
			}
			if body.FrpsTokenClear != nil && *body.FrpsTokenClear && body.FrpsToken != nil && strings.TrimSpace(*body.FrpsToken) != "" {
				return nil, ops.Errorf(400, "要清除认证令牌，就不要同时填新的认证令牌")
			}
			if body.FrpsToken != nil && strings.ContainsAny(*body.FrpsToken, "\r\n") {
				return nil, ops.Errorf(400, "frps 认证令牌不能包含换行")
			}
			var frpsAddr string
			if body.FrpsAddr != nil {
				frpsAddr = tunnel.NormServerAddr(*body.FrpsAddr)
				if frpsAddr != "" {
					if err := tunnel.CheckServerAddr(frpsAddr); err != nil {
						return nil, ops.Errorf(400, "%s", err.Error())
					}
				}
			}
			var publicHost string
			if body.PublicHost != nil {
				h, err := NormPublicHost(*body.PublicHost)
				if err != nil {
					return nil, ops.Errorf(400, "%s", err.Error())
				}
				publicHost = h
			}
			if body.FrpsPort != nil && (*body.FrpsPort < 0 || *body.FrpsPort > 65535) {
				return nil, ops.Errorf(400, "frps 端口需在 1–65535 之间")
			}
			// 可失败的校验与 I/O（建目录、算哈希）在锁外先做完，锁内只做字段套用。
			// Webhook 地址例外，在锁里查：局域网那边原样传回遮掉的地址算不算「没改」，要拿当时存着的那个比
			var chromeColor string
			if body.ChromeColor != nil && *body.ChromeColor != "" {
				col, ok := app.ParseHexColor(*body.ChromeColor)
				if !ok {
					return nil, fmt.Errorf("标题栏颜色要写成 #rrggbb")
				}
				chromeColor = col
			}
			if body.ServersDir != nil {
				if d := strings.TrimSpace(*body.ServersDir); d != "" {
					if err := mkdirConfigDir(d, 0o755); err != nil {
						return nil, fmt.Errorf("存放文件夹不可用: %w%s", err, errhint.ReadOnlyFSSandboxNote(err))
					}
				}
			}
			if body.BackupsDir != nil {
				if d := strings.TrimSpace(*body.BackupsDir); d != "" {
					if err := mkdirConfigDir(d, 0o755); err != nil {
						return nil, fmt.Errorf("备份文件夹不可用: %w%s", err, errhint.ReadOnlyFSSandboxNote(err))
					}
				}
			}
			var newPassHash string
			if body.LanPassword != nil && *body.LanPassword != "" {
				if isLinuxHeadless() {
					if err := app.ValidateAccessPassword(*body.LanPassword); err != nil {
						return nil, ops.Errorf(400, "%s", err.Error())
					}
				}
				h, err := bcrypt.GenerateFromPassword([]byte(*body.LanPassword), accessPasswordBcryptCost)
				if err != nil { // 超出 bcrypt 72 字节上限等
					return nil, fmt.Errorf("密码不可用（最长 72 字节）: %w", err)
				}
				newPassHash = string(h)
			}
			// 读、改、写在同一把配置锁内完成，避免并发保存互相丢字段。
			mutate := func(c *app.Config) error {
				if body.Source != nil {
					c.Source = *body.Source
				}
				if body.ModSource != nil {
					c.ModSource = *body.ModSource
				}
				if body.UpdateSource != nil {
					c.UpdateSource = *body.UpdateSource
				}
				if body.WebhookURL != nil {
					u := strings.TrimSpace(*body.WebhookURL)
					switch {
					case !caller.Local && u == maskWebhook(c.WebhookURL):
						// 局域网那边看到的就是遮掉的地址：原样传回来表示没改，不能拿它盖掉真地址
					case !caller.Local && strings.Contains(u, webhookMask):
						// 遮掉的地址改了一半（或者这期间本机换过地址）：存进去就把真地址换成了一个用不了的
						return errors.New("Webhook 地址里的 *** 是藏起来的部分，要改就把整个地址重新填一遍")
					case u != "" && !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://"):
						return fmt.Errorf("Webhook 地址需以 http(s):// 开头")
					case u != "" && !webhookURLOK(u):
						return errors.New("Webhook 地址的格式不对，要写成 https://主机名/路径 这样")
					default:
						c.WebhookURL = u
					}
				}
				if body.UpdateRepo != nil {
					c.UpdateRepo = strings.TrimSpace(*body.UpdateRepo)
				}
				if body.CheckUpdateOnStart != nil {
					c.CheckUpdateOnStart = *body.CheckUpdateOnStart
				}
				if body.UpdateChannel != nil { // 取值在参数说明里限定了只能是 stable / latest；同 updateRepo，局域网也能改
					c.UpdateChannel = *body.UpdateChannel
				}
				if body.ServersDir != nil {
					c.ServersDir = strings.TrimSpace(*body.ServersDir) // 旧值由 UpdateConfig 并入 Roots，旧实例照常扫描
				}
				if body.BackupsDir != nil {
					c.BackupsDir = strings.TrimSpace(*body.BackupsDir) // 旧值由 UpdateConfig 并入 BackupRoots，旧备份照常可用
				}
				if body.BackupKeep != nil {
					// 定时备份的份数没设过时跟着 backupKeep 算（见 app.ScheduledBackupKeepOf）：改 backupKeep 之前先把它
					// 现在的值记下来，免得把手动的份数调小，定时备份也跟着被删
					if c.ScheduledBackupKeep <= 0 && body.ScheduledBackupKeep == nil {
						c.ScheduledBackupKeep = app.ScheduledBackupKeepOf(*c)
					}
					c.BackupKeep = app.ClampBackupKeep(*body.BackupKeep)
				}
				if body.ScheduledBackupKeep != nil {
					c.ScheduledBackupKeep = app.ClampBackupKeep(*body.ScheduledBackupKeep)
				}
				if body.Onboarded != nil {
					c.Onboarded = *body.Onboarded
				}
				if body.TosVersion != nil && *body.TosVersion > 0 {
					c.TosVersion = *body.TosVersion
				}
				if body.TosAccepted != nil {
					c.TosAccepted = *body.TosAccepted
					if *body.TosAccepted {
						c.TosVersion = app.CurrentTosVersion
					}
				}
				if body.DefenderAsk != nil { // 取值在参数说明里限定了只能是 pending / done
					c.DefenderAsk = *body.DefenderAsk
				}
				if body.MinimizeToTray != nil {
					c.MinimizeToTray = *body.MinimizeToTray
				}
				if newPassHash != "" {
					c.AccessPasswordHash = newPassHash
				}
				if body.ChromeColor != nil {
					c.ChromeColor = chromeColor
				}
				if body.ListenLAN != nil {
					if app.IsRemoteSwitchLocked(*c) {
						return ops.Errorf(403, "当前已配置反向代理或公网访问模式，不能在网页中切换远程开关；请在服务器命令行执行 minedeck config --listen-mode 修改并重启服务")
					}
					if *body.ListenLAN && c.AccessPasswordHash == "" {
						return fmt.Errorf("请先设置访问密码") // 界面上接在「无法开启局域网访问：」后面
					}
					c.ListenLAN = *body.ListenLAN
				}
				if body.FrpsAddr != nil || body.FrpsPort != nil {
					if body.FrpsAddr != nil {
						c.FrpsAddr = frpsAddr
						if frpsAddr == "" && body.FrpsPort == nil {
							c.FrpsPort = 0
						}
					}
					if body.FrpsPort != nil {
						c.FrpsPort = *body.FrpsPort
					}
					if c.FrpsAddr != "" && c.FrpsPort == 0 {
						return fmt.Errorf("填写 frps 服务器地址时需一并填写连接端口（1–65535）")
					}
					if c.FrpsAddr == "" && c.FrpsPort != 0 {
						return fmt.Errorf("填写 frps 连接端口时需一并填写服务器地址")
					}
				}
				if touchFrps {
					c.FrpsMigrated = true
				}
				if body.PublicHost != nil {
					c.PublicHost = publicHost
				}
				return nil
			}
			if touchFrps {
				// 空白令牌沿用原值，只有显式清除才写空串。
				var token *string
				if body.FrpsTokenClear != nil && *body.FrpsTokenClear {
					token = new(string)
				} else if body.FrpsToken != nil && strings.TrimSpace(*body.FrpsToken) != "" {
					token = body.FrpsToken
				}
				_, err = app.UpdateConfigWithFrpsToken(mutate, token)
				if errors.Is(err, app.ErrConfigWrite) || errors.Is(err, app.ErrFrpsTokenWrite) {
					return nil, ops.Wrap(500, err)
				}
			} else {
				_, err = app.UpdateConfig(mutate)
			}
			if err != nil {
				return nil, err
			}
			// CurseForge API Key 存在 secrets.json（不落 config.json），和开机自启一样放在配置保存成功之后再写
			if body.CFApiKey != nil {
				if err := app.SetCFKey(*body.CFApiKey); err != nil {
					return nil, ops.Errorf(500, "保存 CurseForge API Key 失败: %w", err)
				}
			}
			// 启动项不写入 config.json，校验与配置保存全部成功后才修改。
			if body.AutoStart != nil {
				if err := setAutoStart(*body.AutoStart); err != nil {
					if runtime.GOOS == "darwin" {
						action := "关闭"
						if *body.AutoStart {
							action = "开启"
						}
						return nil, ops.Errorf(500, "无法%s「登录时打开 MineDeck」：%w", action, err)
					}
					return nil, ops.Errorf(500, "设置开机自启失败: %w", err)
				}
			}
			if body.UpdateChannel != nil || body.UpdateRepo != nil || body.UpdateSource != nil {
				update.ClearStartupUpdate()
				update.ResetDownload()
			}
			return c.publicConfig(caller), nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "app.shutdown", Title: "退出 MineDeck", Level: ops.HumanOnly,
		Desc:   "优雅停止所有运行中的服务器（保存世界）后退出程序。",
		Params: ops.Object(map[string]*ops.Schema{"currentPassword": ops.String("非本机关闭服务时须传入当前访问密码")}),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			if !caller.Local && isLinuxHeadless() {
				var p struct {
					CurrentPassword *string `json:"currentPassword"`
				}
				if len(a) > 0 {
					var err error
					p, err = bind[struct {
						CurrentPassword *string `json:"currentPassword"`
					}](a)
					if err != nil {
						return nil, err
					}
				}
				if err := verifyRemoteAdminCurrentPassword(caller, p.CurrentPassword, "非本机退出服务时，请输入当前访问密码", "退出 MineDeck 需要管理员登录"); err != nil {
					return nil, err
				}
			}
			if c.Shutdown != nil {
				go func() {
					time.Sleep(300 * time.Millisecond) // 先把响应发出去
					c.Shutdown()
				}()
			}
			return "ok", nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "app.update.check", Title: "检查更新", Level: ops.Read,
		Desc: "按设置里的更新渠道到 GitHub 仓库查新版本（要联网）：稳定版只看正式版，最新版连测试版一起看。",
		Run: func(ctx context.Context, _ ops.Caller, _ ops.Args) (any, error) {
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			rel, has, err := update.CheckNotice(ctx, app.GetConfig().UpdateRepo)
			if err != nil {
				return nil, ops.Wrap(502, err)
			}
			if has {
				update.SetStartupUpdate(rel)
			} else {
				update.ClearStartupUpdate()
			}
			return checkResult(app.Version, rel, has), nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "app.update.apply", Title: "更新并重启 MineDeck", Level: ops.HumanOnly,
		Desc: "安装已下载的新版本（若未提前下载则直接下载）、校验后替换程序并重启。传 stopRunning=true 时会先优雅停止运行中的服务器。",
		Params: ops.Object(map[string]*ops.Schema{
			"stopRunning": ops.Boolean("有运行中的服务器时是否先优雅停止后再更新并重启"),
		}),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			var p struct {
				StopRunning bool `json:"stopRunning"`
			}
			if len(a) > 0 {
				var err error
				p, err = bind[struct {
					StopRunning bool `json:"stopRunning"`
				}](a)
				if err != nil {
					return nil, err
				}
			}
			err := c.Mgr.ApplyUpdate(p.StopRunning, 40*time.Second, func() error {
				if err := update.CheckInstallLocation(); err != nil {
					return ops.Wrap(502, err)
				}
				return nil
			}, func() error {
				ctx := context.Background() // 独立于请求生命周期
				if err := update.ApplyReady(ctx, app.GetConfig().UpdateRepo); err != nil {
					if err.Error() == "已是最新版本" {
						return err
					}
					return ops.Wrap(502, err)
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
			if c.Shutdown != nil {
				go func() {
					time.Sleep(500 * time.Millisecond)
					c.Shutdown()
				}()
			}
			return "updating", nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "host.pickdir", Title: "选择文件夹", Level: ops.HumanOnly, LocalOnly: true, NoLog: true,
		LocalMsg: unsupportedOnLinuxMsg("文件夹选择仅支持在本机操作（远程管理时请手动填写路径）", "选择文件夹"),
		Desc:     "在主机桌面上弹出系统的文件夹选择框，返回所选目录（取消为空）。",
		Params:   ops.Object(map[string]*ops.Schema{"title": ops.String("对话框标题，不传或为空时用「选择文件夹」")}),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			if isLinuxHeadless() {
				return nil, headlessUnsupportedErr("选择文件夹")
			}
			p, err := bind[struct {
				Title string `json:"title"`
			}](a)
			if err != nil {
				return nil, err
			}
			// 对话框的实现和后备在 internal/hostdlg：取消返回空路径；打不开时原因进日志，界面上只说「请再试一次」
			path, err := pickFolder(pickDirTitle(p.Title), log.Printf)
			if errors.Is(err, hostdlg.ErrBusy) {
				return nil, ops.Wrap(409, err)
			}
			if err != nil {
				return nil, ops.Wrap(500, err)
			}
			return map[string]string{"path": path}, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "host.openpath", Title: "在资源管理器中打开文件夹", Level: ops.HumanOnly, LocalOnly: true, NoLog: true,
		LocalMsg: unsupportedOnLinuxMsg("打开文件夹仅支持在本机操作", "打开文件夹"),
		Params:   ops.Object(map[string]*ops.Schema{"path": ops.String("要打开的目录")}),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			if isLinuxHeadless() {
				return nil, headlessUnsupportedErr("打开文件夹")
			}
			body, err := bind[struct {
				Path string `json:"path"`
			}](a)
			if err != nil {
				return nil, err
			}
			p := filepath.Clean(strings.TrimSpace(body.Path))
			if st, err := os.Stat(p); err != nil || !st.IsDir() {
				return nil, openDirMissingError{}
			}
			_ = procutil.OpenFolder(p) // Windows 是资源管理器，Mac 是访达
			return "ok", nil
		},
	})
}
