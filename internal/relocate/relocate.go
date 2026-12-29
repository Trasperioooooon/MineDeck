// Package relocate 实现首次运行引导页的「建议将 MineDeck 移至专门的文件夹」（v3.3.0 B5-20）：
// 检测当前 exe 是否放在桌面、下载、文档、盘根目录、临时目录或 OneDrive 同步目录中，
// 给出默认搬家目标（D:\MineDeck 或因无 D 盘 / 非本机硬盘 / 余量不足 10 GB 回退到 C:\MineDeck），
// 并在用户确认后复制程序、写入初始配置、创建桌面快捷方式、从新位置重新打开并清理旧 exe。
package relocate

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/msg"
)

const minRecommendedFreeBytes int64 = 10 << 30 // 10 GiB

// CheckResult 返回给引导页的位置检查结果。
type CheckResult struct {
	ShouldSuggest  bool   `json:"shouldSuggest"`
	Loc            string `json:"loc,omitempty"` // desktop | downloads | documents | root | temp | onedrive
	CurrentDir     string `json:"currentDir"`
	DestDir        string `json:"destDir"`
	FallbackReason string `json:"dd,omitempty"` // "" | none | usb | low
	DFreeBytes     int64  `json:"dFreeBytes,omitempty"`
}

// Request 执行搬家的参数。
type Request struct {
	DestDir      string `json:"destDir"`
	Source       string `json:"source"`
	ModSource    string `json:"modSource"`
	UpdateSource string `json:"updateSource"`
}

// ExecuteResult 执行搬家的返回值。
type ExecuteResult struct {
	DestDir         string `json:"destDir"`
	ShortcutCreated bool   `json:"shortcutCreated"`
}

type driveKind int

const (
	driveMissing driveKind = iota
	driveFixed
	driveOther
)

type envProbe struct {
	currentDir       string
	hadConfigOnStart bool
	tempDir          string
	desktopDir       string
	downloadsDir     string
	documentsDir     string
	oneDriveDirs     []string
	dDriveKind       driveKind
	dDriveFree       int64
}

// Check 检查当前程序位置是否需要建议搬家以及推荐目标路径。
func Check() CheckResult {
	if runtime.GOOS != "windows" {
		return CheckResult{ShouldSuggest: false, CurrentDir: app.Base}
	}
	kd := platformKnownDirs()
	dk, dfree := platformDriveInfo(`D:\`)
	var od []string
	for _, key := range []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			od = append(od, v)
		}
	}
	return checkWithEnv(envProbe{
		currentDir:       app.Base,
		hadConfigOnStart: hadConfigOnStart(),
		tempDir:          os.TempDir(),
		desktopDir:       kd.Desktop,
		downloadsDir:     kd.Downloads,
		documentsDir:     kd.Documents,
		oneDriveDirs:     od,
		dDriveKind:       dk,
		dDriveFree:       dfree,
	})
}

func normPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = filepath.Clean(p)
	// Windows 路径按小写比对；盘根保留尾部反斜杠（如 "e:\\"），其余去尾部反斜杠
	low := strings.ToLower(strings.ReplaceAll(p, "/", `\`))
	if len(low) == 2 && low[1] == ':' {
		return low + `\`
	}
	if len(low) > 3 {
		low = strings.TrimRight(low, `\`)
	}
	return low
}

func sameDir(a, b string) bool {
	na, nb := normPath(a), normPath(b)
	return na != "" && nb != "" && na == nb
}

func isSameOrUnder(cur, parent string) bool {
	nc, np := normPath(cur), normPath(parent)
	if nc == "" || np == "" {
		return false
	}
	if nc == np {
		return true
	}
	if !strings.HasSuffix(np, `\`) {
		np += `\`
	}
	return strings.HasPrefix(nc, np)
}

func isDriveRoot(p string) bool {
	np := normPath(p)
	return len(np) == 3 && np[1] == ':' && np[2] == '\\'
}

func checkWithEnv(e envProbe) CheckResult {
	res := CheckResult{CurrentDir: e.currentDir}
	switch e.dDriveKind {
	case driveMissing:
		res.DestDir = `C:\MineDeck`
		res.FallbackReason = "none"
	case driveOther:
		res.DestDir = `C:\MineDeck`
		res.FallbackReason = "usb"
	default:
		if e.dDriveFree < minRecommendedFreeBytes {
			res.DestDir = `C:\MineDeck`
			res.FallbackReason = "low"
			res.DFreeBytes = e.dDriveFree
		} else {
			res.DestDir = `D:\MineDeck`
			res.DFreeBytes = e.dDriveFree
		}
	}

	// 程序目录里已经有 config.json 的老目录不再提示搬家（B5-20）
	if e.hadConfigOnStart || strings.TrimSpace(e.currentDir) == "" {
		return res
	}

	switch {
	case isSameOrUnder(e.currentDir, e.tempDir):
		res.Loc = "temp"
	case isSameOrUnder(e.currentDir, e.downloadsDir):
		res.Loc = "downloads"
	case anySameOrUnder(e.currentDir, e.oneDriveDirs):
		res.Loc = "onedrive"
	case sameDir(e.currentDir, e.desktopDir):
		// 仅直接放在桌面时提示，桌面下的自建子文件夹不提示（B5-20）
		res.Loc = "desktop"
	case sameDir(e.currentDir, e.documentsDir):
		// 仅直接放在文档根目录时提示，文档下的自建子文件夹不提示（B5-20）
		res.Loc = "documents"
	case isDriveRoot(e.currentDir):
		res.Loc = "root"
	}
	res.ShouldSuggest = res.Loc != ""
	return res
}

func anySameOrUnder(cur string, parents []string) bool {
	for _, p := range parents {
		if isSameOrUnder(cur, p) {
			return true
		}
	}
	return false
}

// errNotSupported 非 Windows 平台不支持程序自搬家。
var errNotSupported = errors.New("当前平台不支持自动移动程序文件夹")

// ErrDestHasCopy 目标文件夹里已经有一份 MineDeck（存在 config.json 或 MineDeck.exe），拒绝覆盖。
var ErrDestHasCopy = msg.Errorf("welcome.move.exists", nil, "这个文件夹里已经有一份 MineDeck，请换一个文件夹，或者直接打开那一份")

var (
	hadConfigOnStart = app.HadConfigOnStart
	createShortcut   = createDesktopShortcut
	startScript      = startRelocateScript
)

// Execute 将当前 MineDeck.exe 复制到目标目录、写入同意协议后的初始配置、创建桌面快捷方式，
// 并启动在旧进程退出后删除旧 exe 并从新位置打开的脚本。调用方随后触发退出。
func Execute(req Request) (ExecuteResult, error) {
	if runtime.GOOS != "windows" {
		return ExecuteResult{}, errNotSupported
	}
	if hadConfigOnStart() {
		return ExecuteResult{}, msg.Errorf("welcome.move.unavailable", nil, "当前文件夹里已经有 MineDeck 的设置，不用移动")
	}
	destDir := filepath.Clean(strings.TrimSpace(req.DestDir))
	if destDir == "" || !filepath.IsAbs(destDir) || isDriveRoot(destDir) {
		return ExecuteResult{}, msg.Errorf("welcome.move.target", nil, "请选择一个具体的目标文件夹（不要直接放在盘根目录）")
	}
	exe, err := os.Executable()
	if err != nil {
		return ExecuteResult{}, err
	}
	if sameDir(filepath.Dir(exe), destDir) {
		return ExecuteResult{}, msg.Errorf("welcome.move.same", nil, "目标位置与当前位置相同")
	}
	for _, marker := range []string{"config.json", "MineDeck.exe"} {
		_, lerr := os.Lstat(filepath.Join(destDir, marker))
		if lerr == nil {
			return ExecuteResult{}, ErrDestHasCopy
		}
		if !errors.Is(lerr, fs.ErrNotExist) {
			return ExecuteResult{}, msg.Errorf("welcome.move.inspect", msg.Args{"error": msg.Cause(lerr)}, "无法检查目标文件夹：%w", lerr)
		}
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return ExecuteResult{}, msg.Errorf("welcome.move.mkdir", msg.Args{"error": msg.Cause(err)}, "无法创建目标文件夹：%w", err)
	}
	newExe := filepath.Join(destDir, "MineDeck.exe")
	if err := copyBinary(exe, newExe); err != nil {
		return ExecuteResult{}, msg.Errorf("welcome.move.copy", msg.Args{"error": msg.Cause(err)}, "复制程序到新位置失败：%w", err)
	}

	// 将引导页确认好的配置写入新目录（原位置不留任何文件）
	cfg := app.GetConfig()
	if req.Source == "auto" || req.Source == "mirror" || req.Source == "official" {
		cfg.Source = req.Source
	}
	if req.ModSource == "auto" || req.ModSource == "mirror" || req.ModSource == "official" {
		cfg.ModSource = req.ModSource
	}
	if req.UpdateSource == "auto" || req.UpdateSource == "site" || req.UpdateSource == "github" {
		cfg.UpdateSource = req.UpdateSource
	}
	if cfg.Source == "" {
		cfg.Source = "auto"
	}
	if cfg.UpdateRepo == "" {
		cfg.UpdateRepo = app.DefaultUpdateRepo
	}
	cfg.Onboarded = true
	cfg.TosAccepted = true
	cfg.TosVersion = app.CurrentTosVersion
	// 同意协议的这一下就是在这里写进新位置的（旧位置什么都不写）：首次引导的排除项那一页跟着记成「还没走」，
	// 新位置上的程序打开以后照它先出那一页（同不用搬、点「留在这里」时那次 PUT /api/config 带的 defenderAsk）
	cfg.DefenderAsk = app.DefenderAskPending
	cfg.FrpsTokenSet = nil
	cfg.FrpsTokenBroken = false
	cfg.AIDisabled = nil
	cfgBytes, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return ExecuteResult{}, err
	}
	// 原子写：写到一半断电、被结束时不能留下半份 config.json，新位置上的程序打开时会当成配置坏了
	if err := atomicfile.Write(filepath.Join(destDir, "config.json"), cfgBytes, 0o644); err != nil {
		return ExecuteResult{}, msg.Errorf("welcome.move.config", msg.Args{"error": msg.Cause(err)}, "写入新位置配置失败：%w", err)
	}
	for _, sub := range []string{"runtimes", "cache", "servers", "backups"} {
		_ = os.MkdirAll(filepath.Join(destDir, sub), 0o755)
	}

	shortcutOK := createShortcut(newExe, destDir) == nil
	if err := startScript(exe, newExe, destDir, os.Getpid()); err != nil {
		return ExecuteResult{}, msg.Errorf("welcome.move.start", msg.Args{"error": msg.Cause(err)}, "启动新位置程序失败：%w", err)
	}
	return ExecuteResult{DestDir: destDir, ShortcutCreated: shortcutOK}, nil
}

func copyBinary(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, cerr := io.Copy(out, in)
	if werr := out.Close(); cerr == nil {
		cerr = werr
	}
	if cerr != nil {
		_ = os.Remove(tmp)
		return cerr
	}
	return os.Rename(tmp, dst)
}
