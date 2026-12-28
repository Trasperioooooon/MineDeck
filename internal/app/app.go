// Package app 管理应用基础目录与全局配置。
package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"minedeck/internal/atomicfile"
	"minedeck/internal/msg"
	"minedeck/internal/secret"
)

const (
	ListenModeLocal  = "local"
	ListenModeLAN    = "lan"
	ListenModePublic = "public"
	DefaultWebPort   = 27333
	DefaultLocalPort = 27334
)

const Version = "3.5.2"

// CurrentTosVersion 当前《用户服务协议与免责声明》版本号（v3.3.0 升级到新版协议，老用户仅补签协议）。
const CurrentTosVersion = 2

var (
	Base        string // 程序所在目录（数据自包含于此，不写注册表、不动环境变量）
	RuntimesDir string // 便携式 Java 运行时
	CacheDir    string // 下载缓存
	ServersDir  string // 服务器实例
	BackupsDir  string // 世界备份（独立于实例目录，删实例后仍保留）
)

// LANListening 这次启动时网页服务是否监听在所有网卡上（局域网能访问）。main 绑定端口后、开始服务前设好；
// 监听地址只在启动时绑定，「允许局域网访问」改了要重启才生效，界面拿它和配置比，提示「重启后生效」。
var (
	LANListening             bool
	RuntimeListenMode        = ListenModeLocal
	RuntimeLocalPort         int
	RuntimeTLS               bool
	RuntimeTrustLoopbackProx bool
)

type Config struct {
	Source             string `json:"source"`                       // auto | mirror | official
	ModSource          string `json:"modSource,omitempty"`          // auto | mirror | official（模组与插件下载线路，默认 auto）
	UpdateSource       string `json:"updateSource,omitempty"`       // auto | site | github（软件更新线路，默认 auto）
	CFApiKey           string `json:"cfApiKey,omitempty"`           // 旧版明文 CurseForge API Key：启动时加密挪进 secrets.json 后清空，只有迁移失败时才留着（读写走 CFKey / SetCFKey）
	WebhookURL         string `json:"webhookUrl,omitempty"`         // 事件推送地址（选填）
	UpdateRepo         string `json:"updateRepo,omitempty"`         // GitHub 更新仓库，如 user/MineDeck
	CheckUpdateOnStart bool   `json:"checkUpdateOnStart,omitempty"` // 启动时后台静默检查更新
	// UpdateChannel 用户选的更新渠道：stable（只收正式版）或 latest（正式版和测试版都收）。空 = 没选过，
	// 生效的渠道每次读的时候按正在用的版本算（见 UpdateChannelFor），不回填进配置：测试版用户以后装回正式版，默认跟着变
	UpdateChannel        string   `json:"updateChannel,omitempty"`
	ListenLAN            bool     `json:"listenLan,omitempty"`            // 允许局域网访问（需设置密码，重启生效；兼容旧配置）
	ListenMode           string   `json:"listenMode,omitempty"`           // local | lan | public（空时按 listenLan 推导）
	LocalPort            int      `json:"localPort,omitempty"`            // trustedProxies 含回环时另绑定的仅本机端口（0=默认 27334）
	TLSCertFile          string   `json:"tlsCertFile,omitempty"`          // 自有 HTTPS 证书路径（PEM）
	TLSKeyFile           string   `json:"tlsKeyFile,omitempty"`           // 自有 HTTPS 私钥路径（PEM）
	TrustedProxies       []string `json:"trustedProxies,omitempty"`       // 受信任反向代理 IP / CIDR（默认空）
	AllowedHosts         []string `json:"allowedHosts,omitempty"`         // 允许的 Host / X-Forwarded-Host 列表
	AccessPasswordHash   string   `json:"accessPasswordHash,omitempty"`   // 远程访问密码哈希（bcrypt；兼容旧版 SHA-256 hex，登录成功自动升级）
	AllowLocalAIURL      bool     `json:"allowLocalAiUrl,omitempty"`      // Linux 服务模式下是否允许 AI 接口访问本机回环与 ollama 预设（仅命令行可改）
	AllowLocalWebhookURL bool     `json:"allowLocalWebhookUrl,omitempty"` // Linux 服务模式下是否允许事件推送访问本机回环与内网私网地址（仅命令行可改）
	AllowRemoteJavaAgent bool     `json:"allowRemoteJavaAgent,omitempty"` // Linux 服务模式下是否允许远程管理员设置服务器文件夹内的 -javaagent 代理（仅命令行可改）
	// LANFilesRead / LANFilesWrite 局域网登录的设备能不能在详情页「文件」里浏览和下载 / 上传、修改和删除（2026-12-16，默认都关）。
	// 只由 SetLANFiles 写（操作 files.lan.set，仅本机），PUT /api/config 不收这两个键。能写一定能读（见 LANFiles）
	LANFilesRead   bool `json:"lanFilesRead,omitempty"`
	LANFilesWrite  bool `json:"lanFilesWrite,omitempty"`
	MinimizeToTray bool `json:"minimizeToTray,omitempty"` // 关闭窗口时最小化到托盘（服务器不停），默认关
	// TrayHinted 第一次点关闭按钮把窗口缩到托盘时，已经用系统通知提醒过一次（可用性走查 R17）。只由 TrayHintOnce 写，
	// PUT /api/config 不收这个键
	TrayHinted bool `json:"trayHinted,omitempty"`

	ServersDir  string   `json:"serversDir,omitempty"`  // 自定义实例存放根目录（空=内置 servers/），仅对新建生效
	BackupsDir  string   `json:"backupsDir,omitempty"`  // 自定义备份根目录（空=内置 backups/）
	Roots       []string `json:"roots,omitempty"`       // 曾放置实例或曾设为默认的根目录（多根扫描用，内置根除外）
	BackupKeep  int      `json:"backupKeep,omitempty"`  // 每实例保留的备份份数，不含定时备份（0=默认 10）
	BackupRoots []string `json:"backupRoots,omitempty"` // 曾设为备份根的目录（旧备份照常列出、还原，内置根除外）
	Onboarded   bool     `json:"onboarded,omitempty"`   // 首次运行引导卡是否已完成
	TosAccepted bool     `json:"tosAccepted,omitempty"` // 用户协议与免责声明是否已同意（未同意则每次启动重新弹引导卡）
	TosVersion  int      `json:"tosVersion,omitempty"`  // 已同意的协议版本（< CurrentTosVersion 时老用户仅补签新版协议）

	// ScheduledBackupKeep 每实例保留的定时备份份数（定时任务做的备份单独计数，不占 BackupKeep）。0 = 没设过，
	// 生效的份数见 ScheduledBackupKeepOf（读配置时不回填）；app.config.set 改 BackupKeep 时会把当时生效的值记进来。
	ScheduledBackupKeep int `json:"scheduledBackupKeep,omitempty"`

	// InstanceDirs 单独登记的服务器文件夹（接管进来的）。启动时直接读它里面的 instance.json，不扫它的上一层：
	// 上一层是用户自己的目录，里面别的文件夹没经用户点头不该出现在列表里。
	InstanceDirs []string `json:"instanceDirs,omitempty"`

	// CloudServers 「云服务器」列表：Windows 版窗口里登记的、要直接管理的装了 Linux 无界面版 MineDeck 的机器（VPS），
	// 见 docs/计划/2026-12-15-云服务器连接-草图说明.md。只由 cloudservers.go 里的 AddCloudServer / UpdateCloudServer /
	// DeleteCloudServer 写（读用 ListCloudServers），PUT /api/config（app.config.set）不收 cloudServers 这个键；
	// 对外下发的配置副本里一律抹掉（publicConfig），界面读列表只走 cloud.servers.list。
	// 访问密码、SSH 密码这些凭据不存在这里，以后按台加密进 secrets.json，键名用 CloudServer.ID。
	CloudServers []CloudServer `json:"cloudServers,omitempty"`

	// LauncherDirs 导入地图「从启动器中查找」额外添加的启动器根目录（如 HMCL / PCL 的 .minecraft 或 saves 目录，B3-11）。
	// 仅本机生效，对外下发给非本机请求时抹去。
	LauncherDirs []string `json:"launcherDirs,omitempty"`

	// CreatingRoots 正在往里面建服务器、还没记进 Roots 的存放位置（A38）。放创建记号之前记上，建到一半程序没了，
	// 下次启动找没建完的文件夹时多扫这几个位置。启动时扫服务器不扫它们：建不成的话，这个位置里别的带 instance.json 的
	// 文件夹不该因此进列表。建成了由登记处记进 Roots；启动时去掉已经进了 Roots 的、底下没有带创建记号的文件夹的。
	CreatingRoots []string `json:"creatingRoots,omitempty"`

	// ChromeColor 界面标题栏的底色（#rrggbb，小写），由原生窗口里的前端在外观变化时上报；
	// 下次启动时作为 WebView2 画出页面之前的默认底色，避免冷启动白闪。空 = 按系统浅 / 深色取默认值。
	ChromeColor string `json:"chromeColor,omitempty"`

	// TrustedHosts 用户逐个确认过「可以下载」的自定义站点（整合包里白名单外的魔改模组直链）。
	// 只由处置流程在用户确认后写入（host 校验过 https、公网），PUT /api/config 不收这个键。
	TrustedHosts []TrustedHost `json:"trustedHosts,omitempty"`

	// 全局自建 frps 服务端设置（v3.3.0 B5-02）：认证令牌加密存在 secrets.json（frps.token），不落 config.json。
	FrpsAddr        string `json:"frpsAddr"`
	FrpsPort        int    `json:"frpsPort"`
	FrpsTokenSet    *bool  `json:"frpsTokenSet,omitempty"`    // 仅在对外下发的配置副本里填充，不落 config.json
	FrpsTokenBroken bool   `json:"frpsTokenBroken,omitempty"` // 仅在对外下发的配置副本里填充，不落 config.json
	FrpsMigrated    bool   `json:"frpsMigrated,omitempty"`    // 老自建隧道的服务端迁移是否已执行

	// PublicHost 玩家直连这台服务器时使用的公网地址（域名或 IP，不含端口；云服务器配合，见
	// docs/计划/2026-12-19-云服务器-Linux配合-做法.md 第二节）。只用来在联机页等处显示，绝不参与鉴权、
	// 允许的访问地址和证书 SAN。空 = 没填，界面按连接管理页时的地址取。
	PublicHost string `json:"publicHost,omitempty"`

	// AIDisabled 仅在对外下发的配置副本里填充（来自 ai.Service.Disabled），不落 config.json（供底栏胶囊显隐 AI 助手）。
	AIDisabled *bool `json:"aiDisabled,omitempty"`

	// DefenderExclusion MineDeck 替用户加进 Windows 安全中心（Microsoft Defender）排除项的几处位置和时间，
	// 窗口版首次引导的排除项那一页、「设置 → 存储位置」里点的（见 cmd/minedeck/defender_windows.go）。只记 MineDeck 自己做成的结果：
	// 不提权读不到系统里真实的排除项，用户在 Windows 安全中心里手动删了，这里也看不出来。撤销成功后清空。
	// 只由窗口宿主写，PUT /api/config 不收这个键（AI 助手和 MCP 也就改不了它）。
	DefenderExclusion *DefenderExclusion `json:"defenderExclusion,omitempty"`

	// DefenderAsk 首次引导里「建议将 MineDeck 加入 Windows 安全中心排除项」那一页走过没有：DefenderAskPending 是还没走
	// （新用户同意协议的那一次写上，搬家时跟着写进新位置的配置），DefenderAskDone 是走过了（跳过、加好以后点「开始使用」；
	// 加入排除项成功时也会记上，加好以后直接关窗口的不再出这一页）。
	// 空 = 当走过：升级上来、早就同意过协议的老用户没有这一项，不出这一页（作者 12-06 定）。
	// 出不出由窗口版的页面判断（还没走、能加排除项、配置里没有 DefenderExclusion），只在本机改得了。
	DefenderAsk string `json:"defenderAsk,omitempty"`
}

// DefenderAsk 的两种取值。
const (
	DefenderAskPending = "pending"
	DefenderAskDone    = "done"
)

// DefenderExclusion 加进 Windows 安全中心排除项的几处位置（frpc 的文件夹，和 MineDeck 程序本身这一个文件）。
// Paths 是加的时候的写法（程序数据文件夹搬走以后和现在要加的对不上，撤销时删的是这几个旧路径；只加过其中一部分时，
// 之后再加是在这上面补、合起来记），At 是最近一次加成功的时间。
type DefenderExclusion struct {
	Paths []string  `json:"paths"`
	At    time.Time `json:"at"`
}

// TrustedHost 一条已确认的自定义下载站点。Host 是小写主机名（不带协议和端口：协议永远 https，不进配置放松；
// 端口跟着文件给的地址走）。Scope 是作用域：作用域不同互不影响，以后别的下载场景另用别的 Scope。
// At 是用户确认的时间。
type TrustedHost struct {
	Host  string    `json:"host"`
	Scope string    `json:"scope"`
	At    time.Time `json:"at"`
}

// TrustScopeModpack 整合包文件下载的作用域。
const TrustScopeModpack = "modpack"

// ParseHexColor 校验并规范化 #rrggbb 形式的颜色，返回小写形式；其它写法（#rgb、颜色名、rgb() 等）一律不认。
func ParseHexColor(s string) (string, bool) {
	if len(s) != 7 || s[0] != '#' {
		return "", false
	}
	for _, c := range s[1:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return "", false
		}
	}
	return strings.ToLower(s), true
}

// DefaultBackupKeep 未配置时每实例保留的备份份数（不含定时备份）。
const DefaultBackupKeep = 10

// DefaultScheduledBackupKeep 未配置时每实例保留的定时备份份数：每小时一份正好留一天。
const DefaultScheduledBackupKeep = 24

// MaxBackupKeep 两种保留份数的上限（下限是 1）。
const MaxBackupKeep = 1000

// ClampBackupKeep 把保留份数限制在 1~MaxBackupKeep 之间（app.config.set，即 PUT /api/config，收到的超出范围的值按边界算）。
func ClampBackupKeep(k int) int {
	return min(max(k, 1), MaxBackupKeep)
}

// DefaultUpdateRepo 内置自动更新源：用户未在「设置 → 更新」另填时使用，
// 让 GitHub 自动更新开箱即用（仍需用户手动点检查或开启启动时检查，不主动联网）。
const DefaultUpdateRepo = "Trasperioooooon/MineDeck"

// 更新渠道（Config.UpdateChannel）。
const (
	UpdateStable = "stable" // 稳定版：只查 GitHub 的 releases/latest，只收正式版
	UpdateLatest = "latest" // 最新版：正式版和测试版（预发布）里取版本号最大的
)

// UpdateChannelFor 生效的更新渠道：用户选过（choice 是 stable 或 latest）就以他选的为准；
// 没选过时看 version：带「-」后缀的测试版按最新版（装测试版的人多半想继续收测试版），正式版按稳定版。
func UpdateChannelFor(choice, version string) string {
	switch choice {
	case UpdateStable, UpdateLatest:
		return choice
	}
	if strings.Contains(strings.TrimSpace(version), "-") {
		return UpdateLatest
	}
	return UpdateStable
}

// UpdateChannel 这次运行生效的更新渠道（按配置和正在用的版本 Version）。
func UpdateChannel() string { return UpdateChannelFor(GetConfig().UpdateChannel, Version) }

var (
	cfgMu            sync.RWMutex
	cfg              = Config{Source: "auto", UpdateRepo: DefaultUpdateRepo}
	storageReady     atomic.Bool
	hadConfigOnStart atomic.Bool
)

func init() {
	// 单元测试通常不经过 app.Init()，默认允许落盘；真实进程启动时在 app.Init() 中按是否已有 config.json 或已同意协议重算。
	storageReady.Store(true)
}

// StorageReady 报告当前是否允许在程序目录落盘建文件夹、写配置与日志（首次运行同意协议前为 false，做到零落盘）。
func StorageReady() bool { return storageReady.Load() }

// HadConfigOnStart 报告本次进程启动时程序目录下是否已存在 config.json（用于区分老目录与全新首次运行）。
func HadConfigOnStart() bool { return hadConfigOnStart.Load() }

// SetStorageReady 显式切换零落盘保护状态（供测试或同意协议后启用落盘）。
func SetStorageReady(ready bool) { storageReady.Store(ready) }

// EnsureDirs 创建程序运行所需的四个标准子目录（runtimes/cache/servers/backups）。
func EnsureDirs() error {
	for _, d := range []string{RuntimesDir, CacheDir, ServersDir, BackupsDir} {
		if d == "" {
			continue
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// IsDevBinary 判断可执行文件是否来自 go run / go test 构建的临时二进制。
// 仅对开发/测试二进制回退到工作目录，绝不对从压缩包临时目录直接双击运行的 MineDeck.exe 回退（B5-20）。
func IsDevBinary(exe, base string) bool {
	low := strings.ToLower(exe)
	return strings.Contains(base, "go-build") || strings.HasSuffix(low, ".test.exe") || strings.HasSuffix(low, ".test")
}

// EnvDataDir 指定数据目录的环境变量名；命令行参数 -datadir 优先于它，均未设置时使用平台默认目录。
const EnvDataDir = "MINEDECK_DATA_DIR"

var (
	dataDirMu     sync.RWMutex
	customDataDir string
)

// SetDataDir 设置通过命令行参数 -datadir 指定的数据目录（传空串清除）。
func SetDataDir(dir string) {
	dataDirMu.Lock()
	customDataDir = strings.TrimSpace(dir)
	dataDirMu.Unlock()
}

// ResolveDataDir 统一解析本次运行的数据目录：
// 优先取 -datadir（SetDataDir），其次环境变量 MINEDECK_DATA_DIR，均未设置时按应用包和平台选择默认位置。
func ResolveDataDir() (string, error) {
	dir, _, err := resolveDataDir()
	return dir, err
}

func resolveDataDir() (string, string, error) {
	dataDirMu.RLock()
	flagDir := customDataDir
	dataDirMu.RUnlock()
	return platformDataDir(flagDir, strings.TrimSpace(os.Getenv(EnvDataDir)))
}

func Init() error {
	base, source, err := resolveDataDir()
	if err != nil {
		return err
	}
	if st, serr := os.Stat(base); serr == nil {
		if !st.IsDir() {
			return fmt.Errorf("数据目录位置不是文件夹: %s", base)
		}
	} else if !errors.Is(serr, fs.ErrNotExist) {
		return serr
	}
	if runtime.GOOS == "darwin" {
		log.Printf("数据目录（%s）：%s", source, base)
	}
	Base = base
	secret.SetKeyDir(base)
	if problem := secret.KeyFileProblem(); problem != "" {
		log.Printf("%s。修复前，已保存的密钥无法读取。请检查数据目录下的 secret.key，将权限改回 0600，属主改回运行 MineDeck 的用户，然后重启 MineDeck。", problem)
	}
	RuntimesDir = filepath.Join(base, "runtimes")
	CacheDir = filepath.Join(base, "cache")
	ServersDir = filepath.Join(base, "servers")
	BackupsDir = filepath.Join(base, "backups")

	cfgMu.Lock()
	cfg = Config{Source: "auto", UpdateRepo: DefaultUpdateRepo}
	cfgMu.Unlock()

	_, statErr := os.Stat(ConfigFile())
	had := statErr == nil
	hadConfigOnStart.Store(had)
	loadConfig()

	c := GetConfig()
	ready := had || c.TosAccepted || c.Onboarded
	storageReady.Store(ready)
	if ready {
		if err := EnsureDirs(); err != nil {
			return err
		}
		migrateCFKey()
	}
	return nil
}

// NormalizeListenMode 规范化监听模式（local | lan | public）；无法识别返回空串。
func NormalizeListenMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ListenModeLocal:
		return ListenModeLocal
	case ListenModeLAN:
		return ListenModeLAN
	case ListenModePublic:
		return ListenModePublic
	default:
		return ""
	}
}

// EffectiveListenMode 返回实际生效的监听模式，兼容旧版仅存 ListenLAN 的配置。
func (c Config) EffectiveListenMode() string {
	if m := NormalizeListenMode(c.ListenMode); m != "" {
		return m
	}
	if c.ListenLAN {
		return ListenModeLAN
	}
	return ListenModeLocal
}

// EffectiveLocalPort 返回回环反代分流时专供本机访问的端口（未设置或越界时回退 27334）。
func (c Config) EffectiveLocalPort() int {
	if c.LocalPort >= 1 && c.LocalPort <= 65535 {
		return c.LocalPort
	}
	return DefaultLocalPort
}

// HasTLS 判断是否同时配置了证书与私钥路径。
func (c Config) HasTLS() bool {
	return strings.TrimSpace(c.TLSCertFile) != "" && strings.TrimSpace(c.TLSKeyFile) != ""
}

// DataDir 返回运行敏感数据目录（<Base>/data）。
func DataDir() string { return filepath.Join(Base, "data") }

// EnsureDataDir 确保敏感数据目录存在，并在 Unix 下收紧为 0750。
func EnsureDataDir() (string, error) {
	d := DataDir()
	if d == "" || d == "data" {
		return "", errors.New("数据目录尚未初始化")
	}
	if err := os.MkdirAll(d, 0o750); err != nil {
		return "", err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(d, 0o750)
	}
	return d, nil
}

// ConfigFile 程序目录下的 config.json（全局设置，里面有访问密码的哈希、事件推送地址）。
func ConfigFile() string { return filepath.Join(Base, "config.json") }

// loadConfig 读 config.json。文件不在（新装）时照默认设置跑；文件在却读不出来时也照默认设置跑，
// 但先把原文件另存一份（见 keepBrokenConfig），不然这次运行一保存设置就把它整份盖掉了。
// 记事本存的 UTF-8 可能带 BOM：去掉再读，不算读不出来。
func loadConfig() {
	configBroken.Store(nil) // 只有下面两处 keepBrokenConfig 会记上
	b, err := os.ReadFile(ConfigFile())
	if errors.Is(err, fs.ErrNotExist) {
		backupKeepUnknown.Store(false)
		return
	}
	// 文件存在却未完整读入时，不根据回退的默认值删除备份。本次运行保存设置也不解除。
	backupKeepUnknown.Store(true)
	if err != nil {
		log.Printf("config.json 读不出来（%v），这次先按默认设置运行", err)
		return
	}
	body := bytes.TrimPrefix(b, utf8BOM)
	if len(bytes.TrimSpace(body)) == 0 {
		// 只有空白（保存到一半断了电之类）：里面没有能丢的设置，不另存
		log.Printf("config.json 是空的，这次按默认设置运行")
		return
	}
	var c Config
	if err := json.Unmarshal(body, &c); err != nil {
		keepBrokenConfig(b, err)
		return
	}
	if c.Source == "" {
		keepBrokenConfig(b, errors.New(`里面没有 "source" 这一项，不像是 MineDeck 的设置`))
		return
	}
	if c.UpdateRepo == "" {
		c.UpdateRepo = DefaultUpdateRepo // 老配置未填过更新仓库时补上内置源
	}
	cfgMu.Lock()
	cfg = c
	cfgMu.Unlock()
	backupKeepUnknown.Store(false)
}

func GetConfig() Config {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return cfg
}

// ErrConfigWrite 标识 config.json 落盘失败（例如磁盘空间不足或目录只读），
// 供 UpdateConfigStrict 调用方区分参数校验失败（400）与写盘错误（500）。
var ErrConfigWrite = msg.Errorf("welcome.server.saveConfig", nil, "写入 config.json 失败")

func configWriteMessage(err error) *msg.Message {
	return msg.Sprintf("welcome.server.saveFailure", msg.Args{"message": msg.Cause(ErrConfigWrite), "detail": msg.Cause(err)}, "%s：%s", ErrConfigWrite, err)
}

// UpdateConfig 在同一把锁内完成配置的读-改-写并持久化，避免并发处理器各自
// GetConfig→改→整体覆盖时互相丢更新。mutate 返回错误则放弃本次修改（配置不变、不落盘）。
func UpdateConfig(mutate func(*Config) error) (Config, error) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	c, err := applyConfigMutationLocked(mutate)
	if err != nil {
		return cfg, err
	}
	// 建目录失败原样返回（和拆出 applyConfigMutationLocked 之前一样，窗口版走的是这里）
	if err := enableStorageIfAcceptedLocked(c); err != nil {
		return cfg, err
	}
	cfg = c
	saveLocked()
	return c, nil
}

// UpdateConfigStrict 与 UpdateConfig 逻辑一致，但在落盘失败时保持原内存配置不变并返回错误，
// 供 CLI 子命令（setup / passwd / config）与本机管理套接字接口准确报告磁盘满或权限故障。
func UpdateConfigStrict(mutate func(*Config) error) (Config, error) {
	return UpdateConfigWithFrpsToken(mutate, nil)
}

// ErrFrpsTokenWrite 标识全局 frps 令牌保存或清除失败。
var ErrFrpsTokenWrite = errors.New("保存 frps 认证令牌失败")

// UpdateConfigWithFrpsToken 按 UpdateConfigStrict 保存设置，同时更新全局 frps 令牌。
// token 为 nil 表示不改，指向空串表示清除。两份文件写完才对启动中的隧道公开新配置。
func UpdateConfigWithFrpsToken(mutate func(*Config) error, token *string) (Config, error) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	prev := cfg
	c, err := applyConfigMutationLocked(mutate)
	if err != nil {
		return prev, err
	}
	if err := enableStorageIfAcceptedLocked(c); err != nil {
		return prev, msg.Wrapf(configWriteMessage(err), "%w：%w", ErrConfigWrite, err)
	}
	if err := saveConfigLocked(c); err != nil {
		return prev, err
	}
	if token != nil {
		if err := SetFrpsToken(*token); err != nil {
			// secrets.json 写失败时原令牌仍在。持锁恢复 config.json，避免覆盖并发保存的其他设置。
			writeErr := fmt.Errorf("%w：%w", ErrFrpsTokenWrite, err)
			if rollbackErr := saveConfigLocked(prev); rollbackErr != nil {
				return prev, fmt.Errorf("%w。恢复原配置失败，请在重启前重新保存：%w", writeErr, rollbackErr)
			}
			return prev, writeErr
		}
	}
	cfg = c
	return c, nil
}

func applyConfigMutationLocked(mutate func(*Config) error) (Config, error) {
	c := cfg
	if err := mutate(&c); err != nil {
		return cfg, err
	}
	if c.Source != "mirror" && c.Source != "official" {
		c.Source = "auto"
	}
	if c.ModSource != "" && c.ModSource != "auto" && c.ModSource != "mirror" && c.ModSource != "official" {
		c.ModSource = "auto"
	}
	if c.UpdateSource != "" && c.UpdateSource != "auto" && c.UpdateSource != "site" && c.UpdateSource != "github" {
		c.UpdateSource = "auto"
	}
	if c.ListenMode != cfg.ListenMode {
		c.ListenMode = NormalizeListenMode(c.ListenMode)
		if c.ListenMode != "" {
			c.ListenLAN = c.ListenMode != ListenModeLocal
		}
	} else if c.ListenLAN != cfg.ListenLAN {
		if c.ListenLAN {
			if NormalizeListenMode(c.ListenMode) != ListenModePublic {
				c.ListenMode = ListenModeLAN
			}
		} else {
			c.ListenMode = ListenModeLocal
		}
	}
	// 默认存放根被改掉（含恢复默认）时旧根并入 Roots：其中的实例重启后仍被扫描，原地可用
	if c.ServersDir != cfg.ServersDir {
		addRoot(&c, cfg.ServersDir)
	}
	// 备份根同理并入 BackupRoots：其中的备份照常列出、可还原，并计入保留份数
	if c.BackupsDir != cfg.BackupsDir {
		addBackupRoot(&c, cfg.BackupsDir)
	}
	if _, err := ParseAndValidateTrustedProxies(c.TrustedProxies); err != nil {
		return cfg, err
	}
	return c, nil
}

// enableStorageIfAcceptedLocked 首次运行同意协议后才放开落盘并创建四个标准目录（B5-18）。
// 建目录的错误原样返回：UpdateConfig 直接交给调用方，UpdateConfigStrict 再包上 ErrConfigWrite。调用方须已持有 cfgMu。
func enableStorageIfAcceptedLocked(c Config) error {
	if !storageReady.Load() && (c.TosAccepted || c.Onboarded) {
		if err := EnsureDirs(); err != nil {
			return err
		}
		storageReady.Store(true)
	}
	return nil
}

// TrayHintOnce 第一次把窗口缩到托盘时提醒一次「MineDeck 还在运行」（可用性走查 R17：以前点了 × 窗口就没了，
// 窗口里、系统里都没有任何说法，不知道程序还开着）。提醒过就记进配置，以后不再提醒，重启也不再提醒。
// show 真正弹出提醒（托盘的系统通知），返回弹没弹出来：没弹出来（托盘图标不在、系统不让）不记，下次缩到托盘时再试。
// 返回这次有没有提醒。只在窗口线程上调用。
func TrayHintOnce(show func() bool) bool {
	if GetConfig().TrayHinted || !show() {
		return false
	}
	_, _ = UpdateConfig(func(c *Config) error { c.TrayHinted = true; return nil })
	return true
}

// saveLocked 持久化当前配置，调用方须已持有 cfgMu。
func saveLocked() {
	if err := saveConfigLocked(cfg); err != nil {
		log.Printf("%v", err)
	}
}

func saveConfigLocked(c Config) error {
	if !storageReady.Load() {
		return nil
	}
	out := c
	out.FrpsTokenSet = nil
	out.FrpsTokenBroken = false
	out.AIDisabled = nil
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return msg.Wrapf(configWriteMessage(err), "%w：%v", ErrConfigWrite, err)
	}
	perm := fs.FileMode(0o600)
	if err := atomicfile.Write(ConfigFile(), b, perm); err != nil {
		return msg.Wrapf(configWriteMessage(err), "%w：%v", ErrConfigWrite, err)
	}
	return nil
}

// TrustedHostFunc 返回「某个主机是否在作用域 scope 里被用户确认过」的查询函数。
// 给 modpack.IsAllowedHost 当口子用：解析和下载时各自调用，配置一变就生效。
func TrustedHostFunc(scope string) func(host string) bool {
	return func(host string) bool {
		cfgMu.RLock()
		defer cfgMu.RUnlock()
		for _, th := range cfg.TrustedHosts {
			if th.Host == host && th.Scope == scope {
				return true
			}
		}
		return false
	}
}

// TrustHost 记下用户确认过的自定义站点（同作用域重复记不重复写盘）。host 存储前规范化成小写、去掉尾部点。
func TrustHost(host, scope string) {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" {
		return
	}
	_, _ = UpdateConfig(func(c *Config) error {
		for _, th := range c.TrustedHosts {
			if th.Host == host && th.Scope == scope {
				return nil
			}
		}
		c.TrustedHosts = append(c.TrustedHosts, TrustedHost{Host: host, Scope: scope, At: time.Now()})
		return nil
	})
}

// ---------- 密钥（secrets.json，Windows 用 DPAPI、Linux 用 secret.key AES-256-GCM 加密） ----------

const (
	cfKeyName     = "cf.key"     // secrets.json 里 CurseForge API Key 的键名（AI 的 Key 叫 ai.key，见 internal/ai）
	frpsTokenName = "frps.token" // secrets.json 里全局自建 frps 认证令牌的键名
)

// Secrets 程序目录下的 secrets.json（加密后的密钥都放这里）。
func Secrets() *secret.Store { return secret.NewStore(SecretsFile()) }

// SecretsFile secrets.json 的完整路径（见 Secrets）。
func SecretsFile() string { return filepath.Join(Base, "secrets.json") }

// SecretKeyFile 数据目录下的 secret.key（Linux 上存放主密钥的文件）。
func SecretKeyFile() string { return filepath.Join(Base, secret.KeyFileName) }

// FrpsToken 返回全局自建 frps 的认证令牌明文；没设置或解不开时返回空串。
func FrpsToken() string {
	k, _ := ReadFrpsToken()
	return k
}

// ReadFrpsToken 启动隧道时现读全局令牌，区分没有设置、主密钥文件不可用和令牌解不开。
func ReadFrpsToken() (string, error) {
	return Secrets().Get(frpsTokenName)
}

// ReadFrpsSettings 在同一把读锁下取得启动参数，避免保存操作插在取服务端和取令牌之间。
func ReadFrpsSettings() (addr string, port int, token string, err error) {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	token, err = ReadFrpsToken()
	return cfg.FrpsAddr, cfg.FrpsPort, token, err
}

// FrpsTokenState 返回全局自建 frps 的认证令牌是否已设置，以及是否解不开（换了电脑或 Windows 用户）。
func FrpsTokenState() (set, unreadable bool) {
	return Secrets().State(frpsTokenName)
}

// SetFrpsToken 加密保存全局自建 frps 的认证令牌（空串表示清除）。
func SetFrpsToken(plain string) error {
	return Secrets().Set(frpsTokenName, strings.TrimSpace(plain))
}

// CFKey 返回 CurseForge API Key 的明文；没设置或解不开时返回空串。
// config.json 里的旧明文只在迁移没成功时才会还在，这时照旧用它。
func CFKey() string {
	if k := GetConfig().CFApiKey; k != "" {
		return k
	}
	k, _ := Secrets().Get(cfKeyName)
	return k
}

// CFKeyState 返回 CurseForge API Key 是否已设置，以及是否解不开（换了电脑或 Windows 用户，需要重填）。
func CFKeyState() (set, unreadable bool) {
	if GetConfig().CFApiKey != "" {
		return true, false
	}
	return Secrets().State(cfKeyName)
}

// SetCFKey 加密保存 CurseForge API Key（空串表示清除），并清掉 config.json 里可能残留的旧明文。
func SetCFKey(k string) error {
	if err := Secrets().Set(cfKeyName, strings.TrimSpace(k)); err != nil {
		return err
	}
	if GetConfig().CFApiKey != "" {
		_, err := UpdateConfig(func(c *Config) error { c.CFApiKey = ""; return nil })
		return err
	}
	return nil
}

// migrateCFKey 启动时把 config.json 里的明文 cfApiKey 加密挪进 secrets.json，再从 config.json 里删掉。
// 加密失败就保持原样（CFKey 照旧读明文），只记日志。
func migrateCFKey() {
	k := GetConfig().CFApiKey
	if k == "" {
		return
	}
	if err := Secrets().Set(cfKeyName, k); err != nil {
		log.Println("CurseForge API Key 加密失败，暂时保留 config.json 里的明文:", err)
		return
	}
	_, _ = UpdateConfig(func(c *Config) error { c.CFApiKey = ""; return nil })
	log.Println("已把 config.json 里的 CurseForge API Key 加密挪进 secrets.json")
}

func MirrorFirst() bool  { return GetConfig().Source != "official" }
func OfficialOnly() bool { return GetConfig().Source == "official" }
func MirrorOnly() bool   { return GetConfig().Source == "mirror" }

// ServersRoot 返回新实例的默认存放根目录（配置优先，否则程序内置 servers/）。
func ServersRoot() string {
	if d := GetConfig().ServersDir; d != "" {
		return filepath.Clean(d)
	}
	return ServersDir
}

// BackupKeep 返回每实例保留的备份份数，定时备份不算在内（配置优先，缺省 DefaultBackupKeep，范围 1~1000）。
func BackupKeep() int {
	return backupKeepOf(GetConfig())
}

func backupKeepOf(c Config) int {
	if c.BackupKeep <= 0 {
		return DefaultBackupKeep
	}
	return min(c.BackupKeep, MaxBackupKeep)
}

// ScheduledBackupKeep 返回每实例保留的定时备份份数（配置优先，范围 1~1000）。
func ScheduledBackupKeep() int {
	return ScheduledBackupKeepOf(GetConfig())
}

// ScheduledBackupKeepOf 同 ScheduledBackupKeep，按给的配置算。没设过时取 DefaultScheduledBackupKeep 和 BackupKeep 里大的：
// 以前定时备份和别的备份合起来按 BackupKeep 留，把它调到 24 以上的人，定时备份本来能留那么多份，
// 升级以后第一次备份不该因为缺省的 24 删掉其中几份。改 BackupKeep 时 app.config.set 会把这个值记进配置，
// 以后两项互不牵连（不然把手动的份数调小，定时备份也会跟着被删）。
func ScheduledBackupKeepOf(c Config) int {
	if c.ScheduledBackupKeep <= 0 {
		return max(DefaultScheduledBackupKeep, backupKeepOf(c))
	}
	return min(c.ScheduledBackupKeep, MaxBackupKeep)
}

// BackupsRoot 返回备份根目录（配置优先，否则程序内置 backups/），新备份都写在这里。
func BackupsRoot() string {
	if d := GetConfig().BackupsDir; d != "" {
		return filepath.Clean(d)
	}
	return BackupsDir
}

// AllBackupRoots 返回查找已有备份的全部根目录（去重、保持顺序）：当前备份根在前，
// 其后是内置根与改目录前用过的旧根。
func AllBackupRoots() []string {
	seen := map[string]bool{}
	var out []string
	add := func(d string) {
		if d == "" {
			return
		}
		c := filepath.Clean(d)
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	c := GetConfig()
	add(c.BackupsDir) // 配置的备份根（空则下一行的内置根就是当前根）
	add(BackupsDir)   // 内置默认根
	for _, r := range c.BackupRoots {
		add(r) // 改目录前用过的旧根
	}
	return out
}

// addBackupRoot 把 dir 并入 c.BackupRoots（filepath.Clean 后去重，空串与内置备份根跳过：
// 内置根总在 AllBackupRoots 里）。调用方须已持有 cfgMu。
func addBackupRoot(c *Config, dir string) {
	if dir == "" {
		return
	}
	dir = filepath.Clean(dir)
	if dir == filepath.Clean(BackupsDir) {
		return
	}
	for _, r := range c.BackupRoots {
		if filepath.Clean(r) == dir {
			return
		}
	}
	c.BackupRoots = append(c.BackupRoots, dir)
}

// InstanceRoots 返回所有需要扫描实例的根目录（去重、保持顺序）。
func InstanceRoots() []string { return instanceRootsOf(GetConfig()) }

// instanceRootsOf 按配置 c 算 InstanceRoots。拿着 cfgMu 时用它，不能再调 GetConfig。
func instanceRootsOf(c Config) []string {
	seen := map[string]bool{}
	var out []string
	add := func(d string) {
		if d == "" {
			return
		}
		p := filepath.Clean(d)
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	add(ServersDir)   // 内置默认根
	add(c.ServersDir) // 配置的默认根
	for _, r := range c.Roots {
		add(r) // 历史自定义根
	}
	return out
}

// RememberRoot 把一个存放位置记成扫描根，以后每次启动都扫它下面带 instance.json 的文件夹。
// 只在服务器的 instance.json 写好以后调（新建、导入、交接包登记的收尾，和启动时补记上次没来得及记的）：
// 建到一半时记的是 RememberCreatingRoot，建不成的位置不该成为扫描根。
// 只有内置默认根始终被扫描、无需记录；当前配置根也要记，之后改目录或恢复默认时它就不再被扫描。
func RememberRoot(dir string) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if addRoot(&cfg, dir) {
		saveLocked()
	}
}

// addRoot 把 dir 并入 c.Roots（filepath.Clean 后去重，空串与内置默认根跳过），返回是否新增。
// 调用方须已持有 cfgMu。
func addRoot(c *Config, dir string) bool {
	if dir == "" {
		return false
	}
	dir = filepath.Clean(dir)
	if dir == filepath.Clean(ServersDir) {
		return false
	}
	for _, r := range c.Roots {
		if filepath.Clean(r) == dir {
			return false
		}
	}
	c.Roots = append(c.Roots, dir)
	return true
}

// InstanceDirs 返回单独登记的服务器文件夹（接管进来的）。启动时除了扫 InstanceRoots 里的各个根，还逐个读这些文件夹。
func InstanceDirs() []string {
	return append([]string{}, GetConfig().InstanceDirs...)
}

// RememberInstanceDir 单独登记一个服务器文件夹，下次启动直接认它。
// 接管用这个，不用 RememberRoot：把上一层记成扫描根的话，上一层里别的带 instance.json 的文件夹
// 下次启动会不声不响地出现在列表里。
func RememberInstanceDir(dir string) {
	if dir == "" {
		return
	}
	dir = filepath.Clean(dir)
	cfgMu.Lock()
	defer cfgMu.Unlock()
	for _, d := range cfg.InstanceDirs {
		if SamePath(d, dir) {
			return
		}
	}
	// 另起一个切片再接：GetConfig 给出去的副本和 cfg 共用同一块底层数组，原地 append 会写到别人手里那块数组的空位上
	cfg.InstanceDirs = append(append([]string{}, cfg.InstanceDirs...), dir)
	saveLocked()
}

// ForgetInstanceDir 去掉一条单独登记（这台服务器移出了列表，或者连文件夹一起删了）。没登记过就什么都不做。
func ForgetInstanceDir(dir string) {
	if dir == "" {
		return
	}
	cfgMu.Lock()
	defer cfgMu.Unlock()
	// 另起一个切片，不在原来的上面挪：GetConfig 给出去的副本和 cfg 共用同一块底层数组
	var kept []string
	for _, d := range cfg.InstanceDirs {
		if !SamePath(d, dir) {
			kept = append(kept, d)
		}
	}
	if len(kept) == len(cfg.InstanceDirs) {
		return
	}
	cfg.InstanceDirs = kept
	saveLocked()
}

// CreatingRoots 返回正在建服务器、还没记成扫描根的存放位置（见 Config.CreatingRoots）。
func CreatingRoots() []string {
	return append([]string{}, GetConfig().CreatingRoots...)
}

// RememberCreatingRoot 放创建记号之前记下所在的存放位置（A38）。已经是扫描根的不记：找没建完的文件夹时那里本来就扫。
func RememberCreatingRoot(dir string) {
	if dir == "" {
		return
	}
	dir = filepath.Clean(dir)
	cfgMu.Lock()
	defer cfgMu.Unlock()
	for _, d := range append(instanceRootsOf(cfg), cfg.CreatingRoots...) {
		if SamePath(d, dir) {
			return
		}
	}
	// 另起一个切片再接，理由同 RememberInstanceDir
	cfg.CreatingRoots = append(append([]string{}, cfg.CreatingRoots...), dir)
	saveLocked()
}

// ForgetCreatingRoots 从「正在建的位置」里去掉 dirs。只在启动时整理用（那时没有正在建的任务），没记过的不管。
func ForgetCreatingRoots(dirs ...string) {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	var kept []string // 另起一个切片，理由同 ForgetInstanceDir
	for _, d := range cfg.CreatingRoots {
		if !slices.ContainsFunc(dirs, func(x string) bool { return SamePath(x, d) }) {
			kept = append(kept, d)
		}
	}
	if len(kept) == len(cfg.CreatingRoots) {
		return
	}
	cfg.CreatingRoots = kept
	saveLocked()
}
