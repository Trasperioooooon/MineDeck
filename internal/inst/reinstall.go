package inst

import (
	"archive/zip"
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/forgeinstaller"
	"minedeck/internal/java"
	"minedeck/internal/launch"
	"minedeck/internal/linkmode"
	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
	"minedeck/internal/winname"
)

// 重新安装核心（B5-34）：核心装坏了（安装器以 0 退出却没装完、核心文件被删或损坏）时，只重新下载核心、重跑安装器，
// 存档、模组、插件、配置和启动设置不动（只有一处例外：代理端配的 Java 低于这个版本的要求、起不来时一起换上，见 reinstallProxyJava）。
// 作者 12-05 定的做法：
//
//   - 先在服务器文件夹里的 .minedeck/reinstall/new 另装一份，走新建服务器那条流水线（installCoreSteps：官方元数据、镜像、校验值、
//     Forge / NeoForge 跑官方安装器）。Forge / NeoForge 先把服务器原有的、校验值对得上的依赖库放进去，安装器只补缺的和坏的。
//   - 装好、核对过启动要用的文件都在，才把装出来的核心文件一个一个换进服务器文件夹：目标原来有文件的先挪到 .minedeck/reinstall/old
//     （同样的相对路径），再把新的挪过去；有一步没做成就倒着恢复。临时文件夹和服务器在同一个盘上，只是改目录项。
//   - 换好以后按这台服务器现在的设置重新生成 run.bat、user_jvm_args.txt（内存、JVM 参数不变）；安装器自带的 run.bat、run.sh 不用。
//     libraries 里多出来的旧文件不删（别的模组可能放了东西），安装器写的 eula.txt、server.properties 也不换进去。
//   - 失败、取消都不改服务器文件夹，原有核心照旧能用。换的那一下程序退出了：下次加载这台服务器（或下次重装）时，
//     old 里挪开了、服务器里又没有的挪回去（新旧是同一个版本，留在服务器里的新文件不用挪回），再删掉临时文件夹（见 recoverReinstall）。
//
// 装的时候占着维护的位（BeginWorldChangeInstance，同换地图、更换构建）：不能启动、删除、还原备份、定时备份、打包交接包。

// reinstallHold 占位的原因：别的操作被拦时说「这台服务器正在重新安装核心，请等它完成」。
const reinstallHold = "重新安装核心"

// ReinstallDir 重新安装核心的临时文件夹在实例目录里的位置（.minedeck 是控制目录，交接包不带、别人的包里带了也不收，见 control.go）。
const ReinstallDir = ".minedeck/reinstall"

// ReinstallSteps 重新安装核心的任务步骤。前四步由 installCoreSteps 按下标标记（只装核心，它的第五步「写入配置文件」不做、不标），
// 核对过装出来的文件、不再接受取消以后，runReinstall 自己标最后一步「替换核心文件」。
var ReinstallSteps = []string{"解析版本信息", "准备 Java 运行时", "下载服务端核心", "安装服务端", "替换核心文件"}

// reinstallInstall 在临时文件夹里装核心用的流水线（是变量：测试里换成不联网、按需失败的）。
var reinstallInstall = installCoreSteps

// ErrReinstallBlocked 这台服务器的核心不能重新安装（核心是「其他」、没记下版本或构建号），接口回 400；原因在错误的说明里。
var ErrReinstallBlocked = errors.New("不能重新安装核心")

// ErrReinstallRunning 服务器还开着（接口回 409）。
var ErrReinstallRunning = errors.New("请先停止服务器再重新安装核心")

// MissingBuild 没有可用于原样重装的具体构建号。
func MissingBuild(build string) bool {
	build = strings.TrimSpace(build)
	return build == "" || strings.EqualFold(build, "latest")
}

// ReinstallBlock 这台服务器的核心为什么不能重新安装（不管开没开）；能装返回空串。
// 按原样装回去要知道核心、版本和构建号：没有构建号时下载的是最新构建，等于悄悄换了构建（Forge / NeoForge 干脆装不了）。
func ReinstallBlock(s Settings) string {
	switch {
	case s.Core == mcsrc.CoreOther:
		return "核心为「其他」，MineDeck 无法得知从何处下载，不能重新安装"
	case !mcsrc.ValidCore(s.Core):
		return fmt.Sprintf("不认识这台服务器的核心（%s），不能重新安装", s.Core)
	case strings.TrimSpace(s.MC) == "":
		return "未记录该服务器的 Minecraft 版本，无法重新安装"
	case s.Core != mcsrc.CoreVanilla && MissingBuild(s.Build):
		if mcsrc.KindOf(s.Core) == mcsrc.KindProxy && rootLaunchJar(s.LaunchTarget) != "" {
			return "" // 在重装任务中按原文件找回构建，找不到就停止。
		}
		return "未记录该服务器的构建号，无法按原样重新安装"
	}
	return ""
}

// CoreForeignOf 这台服务器的核心是不是 MineDeck 装的以外的（接管来的、导入现成服务端用包里的核心；交接包完整模式照抄原服的，
// 见 Settings.CoreForeign）。
// 记过的照记的（重新安装以后记成 false）；以前的接管没记，按接管算。
func CoreForeignOf(s Settings) bool {
	if s.CoreForeign != nil {
		return *s.CoreForeign
	}
	return s.Adopted
}

// prevCoreForeign 以前管过的目录再接管（文件夹里还有 instance.json，见 AdoptScan.prev）：核心和启动方式都还是原来记的那个时，
// 核心是不是 MineDeck 装的照原来算（CoreForeignOf）；换了的不照抄，返回 nil，由调用方按自己的默认记。
func prevCoreForeign(prev *Settings, core mcsrc.Core, launchTarget string) *bool {
	if prev == nil || prev.Core != core || !sameLaunchTarget(prev.LaunchTarget, launchTarget) {
		return nil
	}
	v := CoreForeignOf(*prev)
	return &v
}

// ReinstallCoreAsync 校验以后开始后台重新安装 name 的核心，返回任务编号。服务器要停着（否则 ErrReinstallRunning）；
// 核心不能装时返回包着 ErrReinstallBlocked 的错误；正在换地图、打包这类时返回占位的原因。
func (m *Manager) ReinstallCoreAsync(name string) (string, error) {
	i, err := m.Get(name)
	if err != nil {
		return "", err
	}
	s := i.SettingsSnapshot()
	if why := ReinstallBlock(s); why != "" {
		return "", fmt.Errorf("%w：%s", ErrReinstallBlocked, why)
	}
	if i.Status() != "stopped" {
		return "", ErrReinstallRunning
	}
	release, err := m.BeginWorldChangeInstance(i, reinstallHold)
	if err != nil {
		return "", err
	}
	t, ctx := m.newReinstallTask(s)
	t.EnableCancel()
	go func() {
		defer release() // 中途 panic 也放掉（release 只放一次）
		err := m.runReinstall(ctx, t, i)
		release() // 先放掉占位再报结束：任务一显示结束，马上就能启动或者重试（同 transfer.Export）
		switch {
		case err == nil:
			t.Finish(s.Name)
		case t.Cancelled():
			t.EndCancelled(errors.New("已取消，原有核心保持不变"))
		default:
			t.Fail(err)
		}
	}()
	return t.ID(), nil
}

func matchProxyBuild(ctx context.Context, dir string, s Settings) (mcsrc.Artifact, error) {
	jar := rootLaunchJar(s.LaunchTarget)
	p := filepath.Join(dir, jar)
	if jar == "" || !regularFile(p) {
		return mcsrc.Artifact{}, errors.New("未记录该服务器的构建号，无法按原样重新安装")
	}
	f, err := os.Open(p)
	if err != nil {
		return mcsrc.Artifact{}, err
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	f.Close()
	if err != nil {
		return mcsrc.Artifact{}, err
	}
	return mcsrc.MatchProxyArtifact(ctx, s.Core, s.MC, hex.EncodeToString(h.Sum(nil)))
}

// runReinstall 重新安装的过程，出错时服务器文件夹保持原样（换文件那一步出错会先恢复）。
func (m *Manager) runReinstall(parent context.Context, t *tasks.Task, i *Instance) error {
	ctx, cancel := context.WithTimeout(parent, 90*time.Minute)
	defer cancel()
	s := i.SettingsSnapshot()
	dir := i.Dir
	root := filepath.Join(dir, filepath.FromSlash(ReinstallDir))
	newDir, oldDir := filepath.Join(root, "new"), filepath.Join(root, "old")
	if err := checkReinstallRoot(dir); err != nil {
		return err
	}
	if n, err := recoverReinstall(dir); err != nil {
		return fmt.Errorf("上次重新安装核心留下的临时文件夹清理不掉（%v），请关掉占用服务器文件夹的程序后重试", err)
	} else if n > 0 {
		t.Logf("上次重新安装核心没有走完，已把挪开的 %d 个原有文件放回原处", n)
	}
	installer := s.Core == mcsrc.CoreForge || s.Core == mcsrc.CoreNeoForge
	if installer { // libraries 是指到别处的链接时换不了（会改到别的服务器的文件）：装之前就说，不白下载
		if err := checkSwapTarget(dir, "libraries/-"); err != nil {
			return err
		}
	}
	t.Logf("先在临时文件夹中安装，装好之前不改动服务器文件夹")

	// 只装核心：不写 eula.txt、server.properties，不做 log4j 防护（服务器原有的都不动，老版本也不白下一份 log4j 配置），
	// 也不标第五步「写入配置文件」；最后一步「替换核心文件」在下面 BeginCommit 以后自己标
	req := CreateReq{Name: s.Name, Core: s.Core, MC: s.MC, Build: s.Build, XmxMB: max(s.XmxMB, 512), CoreOnly: true,
		HaveJavaMajor: s.JavaMajor, HaveJavaPath: s.JavaPath}
	if mcsrc.KindOf(s.Core) == mcsrc.KindProxy && MissingBuild(s.Build) {
		t.StartStep(0)
		art, err := matchProxyBuild(ctx, dir, s)
		if err != nil {
			return err
		}
		s.Build, req.Build, req.proxyArtifact = art.Build, art.Build, &art
		t.Logf("按原启动文件的 SHA-256 确认构建 %s", art.Build)
	}
	staged, err := reinstallInstall(ctx, t, req, newDir, func() error {
		if err := os.MkdirAll(newDir, 0o755); err != nil {
			return err
		}
		if installer {
			t.StartStep(2) // 先下安装器、放服务器原有的依赖库，算在「下载服务端核心」这一步（installCoreSteps 接着下的也算这一步，不再重标）
			return seedInstallerLibraries(ctx, t, s, dir, newDir)
		}
		return nil
	})
	discard := func() {
		if err := atomicfile.RetryRemove(func() error { return os.RemoveAll(root) }); err != nil {
			t.Logf("临时文件夹没删干净（%v），下次重新安装或重开程序时会再清理", err)
		}
	}
	if err != nil {
		discard()
		return err
	}
	plan, err := planCoreSwap(newDir, s, staged.LaunchTarget)
	checked := 0
	if err == nil {
		checked, err = verifyStagedLaunch(newDir, plan.stagedTarget, installer, launchTailReinstall)
	}
	if err != nil {
		discard()
		return err
	}
	if checked > 0 {
		t.Logf("已核对启动要用的 %d 个文件，都在", checked)
	}
	if !t.BeginCommit() {
		discard()
		return context.Canceled
	}
	// 从这里起不再接受取消：要么换好、要么恢复原样
	t.StartStep(4)
	n, err := swapCoreFiles(dir, newDir, oldDir, plan.files)
	if err != nil {
		if errors.Is(err, errSwapRollbackFailed) {
			// 有原有文件没能挪回去：留着临时文件夹，下次加载这台服务器或下次重装时再挪（见 recoverReinstall）
			return err
		}
		discard()
		return err
	}
	if n == 1 {
		t.Logf("已替换 %s", filepath.FromSlash(plan.files[0].to))
	} else {
		t.Logf("已替换核心文件 %d 个（被换下的先挪到 %s，全部换好后删除）", n, filepath.FromSlash(ReinstallDir+"/old"))
	}

	i.procMu.Lock()
	if plan.launchTarget != "" {
		i.LaunchTarget = plan.launchTarget
	}
	if req.proxyArtifact != nil {
		i.Build = s.Build
	}
	mine := false
	i.CoreForeign = &mine // 现在的核心是 MineDeck 装的了
	saveErr := m.saveInstance(i)
	args := strings.HasPrefix(i.LaunchTarget, "args:")
	i.procMu.Unlock()
	discard()
	if saveErr != nil {
		return fmt.Errorf("核心文件已经换好，但没能写入启动设置（%w）", saveErr)
	}
	// 新 Java 存上时已经按新路径生成了脚本。没有切换或没存上时再按最终配置写一次。
	if !m.raiseProxyJava(t, i, staged) {
		i.procMu.Lock()
		saveErr = writeRunScript(i)
		i.procMu.Unlock()
		if warning := ScriptWarning(saveErr); warning != "" {
			t.AddWarning(tasks.Warning{Kind: "launch-script", Title: warning, Note: saveErr.Error()})
			t.Logf("%s", warning)
		}
	}
	if saveErr == nil && args { // Forge / NeoForge 1.17 起：user_jvm_args.txt 也跟着重新生成（同草图，别的核心不说这一句）
		t.Logf("已按这台服务器的设置重新生成 %s、user_jvm_args.txt", launch.ScriptName(runtime.GOOS))
	}
	t.Logf("核心已重新安装 ✔ %s均未改动，下次启动生效", keptLabel(s.Core))
	if i.Console != nil {
		i.Console.Append(fmt.Sprintf("[MineDeck] 已重新安装核心（%s），下次启动生效", coreLabel(s)))
	}
	return nil
}

// proxyJavaChange 代理端现有的 Java（配置里记的 major、path）够不够 need 这个要求：不够时 to 是要换成的大版本（同新建时替用户挑的），
// 够用时 to 是 0。have 是它实际的大版本：同一个路径上的 Java 可能被升级过，扫描结果里查得到就以它为准，查不到才用记的。
// 重装的任务和确认框共用这一份，两边说的才一样。
func proxyJavaChange(core mcsrc.Core, need, major int, path string) (have, to int) {
	have = major
	if n := java.MajorAt(path); n > 0 {
		have = n
	}
	if have >= need {
		return have, 0
	}
	return have, max(mcsrc.FixedJavaOf(core), need)
}

// reinstallProxyJava 重新安装代理端的核心时用哪个 Java。服务器现在用的够这个版本真的要求（mcsrc.ProxyNeedJava）就接着用它，
// path 就是它的路径：不换，也不为此准备、下载另一份（代理端装核心用不着运行 Java）。不够时返回要换上的大版本，
// path 为空，由安装流水线去准备，装好以后 raiseProxyJava 换上。
func reinstallProxyJava(ctx context.Context, t *tasks.Task, req CreateReq) (major int, path string, err error) {
	need, err := mcsrc.ProxyNeedJava(ctx, req.Core, req.MC, t.Logf)
	if err != nil {
		return 0, "", err
	}
	have, to := proxyJavaChange(req.Core, need, req.HaveJavaMajor, req.HaveJavaPath)
	if to > 0 {
		t.Logf("这台服务器现在的 Java %d 不够，装好核心以后换成 Java %d", have, to)
		return to, "", nil
	}
	if st, serr := os.Stat(req.HaveJavaPath); (serr != nil || st.IsDir()) && java.PortableAt(req.HaveJavaPath) == 0 {
		// 用户自己的 Java 不替他换，只说清楚；便携的由 refillPortableJava 补回来
		t.Logf("找不到这台服务器使用的 Java %d（%s），核心装好以后也无法启动，请在「设置 → 启动与内存」中更换 Java", have, req.HaveJavaPath)
	} else {
		t.Logf("继续使用这台服务器现在的 Java %d", have)
	}
	return req.HaveJavaMajor, req.HaveJavaPath, nil
}

// ensurePortable 装好某个大版本的便携 Java（是变量：测试里换成不联网的）。
var ensurePortable = java.Ensure

// refillPortableJava 接着用现有的 Java 时，它要是 MineDeck 的便携 Java、文件却没了（或者没装完整），照原来的大版本补回原来的位置，
// 服务器的设置不用动。已经在的、用户自己的都不管。
func refillPortableJava(ctx context.Context, t *tasks.Task, path string) error {
	major := java.PortableAt(path)
	if major == 0 || java.IsInstalled(major) {
		return nil
	}
	t.Logf("MineDeck 下载的 Java %d 已不在原来的位置或不完整，重新下载", major)
	p, err := ensurePortable(ctx, major, t.Logf, t.JavaDownloadProgress(major), t.NetSwitch)
	if err != nil {
		return err
	}
	t.Logf("Java 就绪: %s", p)
	return nil
}

// ReinstallJava 重新安装这台服务器的核心时会连 Java 一起换的话，从哪个大版本换成哪个；不换时都是 0。给确认框、预览用，不联网
// （规则同 reinstallProxyJava，只是用本次运行里问到过的、或者按版本号推的要求）。
func ReinstallJava(s Settings) (from, to int) {
	need := mcsrc.ProxyNeedJavaCached(s.Core, s.MC)
	if need == 0 {
		return 0, 0
	}
	if from, to = proxyJavaChange(s.Core, need, s.JavaMajor, s.JavaPath); to == 0 {
		return 0, 0
	}
	return from, to
}

// raiseProxyJava 代理端原来的 Java 不够时（见 reinstallProxyJava），核心换好以后把 Java 换成流水线准备好的 staged 那个：
// 以前的 MineDeck 给 Velocity 4.0 起的版本配了 Java 21，起不来。够用的、别的核心都不动。
// 没换成只记日志，不算重装失败：核心已经换好了，Java 可以到设置里换。
// 返回是否已经保存了新 Java 并尝试生成脚本。
func (m *Manager) raiseProxyJava(t *tasks.Task, i *Instance, staged *Instance) bool {
	oldMajor, oldPath := i.JavaSnapshot()
	if mcsrc.KindOf(i.Core) != mcsrc.KindProxy || staged.JavaPath == "" || staged.JavaPath == oldPath { // 路径没变 = 流水线认为够用
		return false
	}
	need := mcsrc.ProxyNeedJavaCached(i.Core, i.MC) // 刚问过，问到的已经记下了
	have, _ := proxyJavaChange(i.Core, need, oldMajor, oldPath)
	saved := false // 新的 Java 存进 instance.json 了
	set := func() error {
		i.procMu.Lock()
		defer i.procMu.Unlock()
		i.JavaMajor, i.JavaPath = staged.JavaMajor, staged.JavaPath
		if err := m.saveInstance(i); err != nil {
			i.JavaMajor, i.JavaPath = oldMajor, oldPath // 没存上：内存里也放回去，免得现在是新的、重开又变回旧的
			return err
		}
		saved = true
		return writeRunScript(i)
	}
	var err error
	if JavaPathInside(staged.JavaPath, java.Dir(staged.JavaMajor)) { // 便携 Java 和卸载互斥，同设置里换 Java
		err = java.UsePortable(staged.JavaMajor, set)
	} else {
		err = set()
	}
	switch {
	case err == nil:
		t.Logf("这个版本需要 Java %d 或更高，已从 Java %d 换成 Java %d", need, have, staged.JavaMajor)
	case saved:
		t.AddWarning(tasks.Warning{Kind: "launch-script", Title: ScriptWarning(err), Note: err.Error()})
		t.Logf("这个版本需要 Java %d 或更高，已从 Java %d 换成 Java %d，在 MineDeck 中启动时生效；但没能更新 %s（%v），请先通过 MineDeck 启动服务器，暂勿直接运行该脚本",
			need, have, staged.JavaMajor, launch.ScriptName(runtime.GOOS), err)
	default:
		t.Logf("核心已经换好，但没能把 Java %d 换成 Java %d（%v），设置里仍是原来的。这个版本需要 Java %d 或更高，请在「设置 → 启动与内存」中更换以后再启动",
			have, staged.JavaMajor, err, need)
	}
	return saved
}

// keptLabel 重装时没动的是哪几样（同界面确认框里那句）：代理端没有存档，原版没有插件、模组。
func keptLabel(core mcsrc.Core) string {
	switch {
	case mcsrc.KindOf(core) == mcsrc.KindProxy:
		return "插件与配置"
	case core == mcsrc.CoreVanilla:
		return "存档与配置"
	case core == mcsrc.CoreForge, core == mcsrc.CoreNeoForge, core == mcsrc.CoreFabric:
		return "存档、模组与配置"
	case core == mcsrc.CoreMohist, core == mcsrc.CoreBanner:
		return "存档、插件、模组与配置"
	}
	return "存档、插件与配置"
}

// coreLabel 日志里说装的是哪个核心：Forge 1.20.1-47.3.0、NeoForge 21.1.77、原版 1.21.4、Paper 1.21.4 构建 232。
func coreLabel(s Settings) string {
	switch s.Core {
	case mcsrc.CoreVanilla:
		return "原版 " + s.MC
	case mcsrc.CoreForge:
		return fmt.Sprintf("Forge %s-%s", s.MC, s.Build)
	case mcsrc.CoreNeoForge:
		return "NeoForge " + s.Build
	}
	name := string(s.Core)
	for _, c := range mcsrc.Cores() {
		if c.ID == s.Core {
			name, _, _ = strings.Cut(c.Name, "（") // 「Taiyitist（原 Banner）」拼进「已重新安装核心（…）」不再套一层括号
			break
		}
	}
	return fmt.Sprintf("%s %s 构建 %s", name, s.MC, s.Build)
}

// checkReinstallRoot 临时文件夹放在 .minedeck 下面，换文件靠改目录项：.minedeck 是链接（指到别处、别的盘）时不做。
func checkReinstallRoot(dir string) error {
	st, err := os.Lstat(filepath.Join(dir, ".minedeck"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if linkmode.IsLink(st.Mode()) || !st.IsDir() {
		return fmt.Errorf("服务器文件夹里的 .minedeck 不是普通文件夹（可能是链接），为免改到别处的文件，没有重新安装")
	}
	return nil
}

// seedInstallerLibraries Forge / NeoForge：把服务器原有的、校验值对得上的依赖库先放进临时文件夹，安装器就只下缺的和坏的。
// 要先拿到安装器（里面的 install_profile.json、version.json 写着每个库的路径和 SHA-1），见 fetchSeedInstaller。
// 安装器没下下来（断网、各个源都超时、用户取消）时返回那个错误：installCoreSteps 接着下的是同一个文件、同一套多源重试，
// 再跑一遍只是让等待和重试的日志翻倍。复用依赖库没做成只是不复用，不影响重装（安装器自己会下）。
func seedInstallerLibraries(ctx context.Context, t *tasks.Task, s Settings, instDir, newDir string) error {
	installer, err := fetchSeedInstaller(ctx, t, s, newDir)
	if err != nil || installer == "" {
		return err
	}
	if n := forgeinstaller.CopyListedLibraries(ctx, filepath.Join(instDir, "libraries"), newDir, installer, copyFileContext); n > 0 {
		t.Logf("已从服务器原有的依赖库中复用 %d 个（校验通过）", n)
	}
	return nil
}

// fetchSeedInstaller 照新建服务器的做法（fetchInstaller，同一个下载缓存位置）先把 Forge / NeoForge 安装器下好、放进临时文件夹，
// 返回它在临时文件夹里的路径。installCoreSteps 接着看到它已经在了就直接用（见 startCoreDownload），不再解析、不再下。
// 没有下载缓存的位置时不先下，返回空串（installCoreSteps 照常下）。是变量：测试里换成不联网的。
var fetchSeedInstaller = func(ctx context.Context, t *tasks.Task, s Settings, newDir string) (string, error) {
	if app.CacheDir == "" {
		return "", nil
	}
	name, err := fetchInstaller(ctx, t, CreateReq{Core: s.Core, MC: s.MC, Build: s.Build}, newDir)
	if err != nil {
		return "", err
	}
	return filepath.Join(newDir, name), nil
}

// coreFile 要换进服务器的一个文件：from 是临时文件夹里的相对路径，to 是服务器文件夹里的相对路径（都用斜杠）。
type coreFile struct{ from, to string }

// corePlan 换哪些文件，以及换好以后的启动方式。
type corePlan struct {
	files        []coreFile
	stagedTarget string // 临时文件夹里装出来的启动方式（核对用）
	launchTarget string // 换好以后写进设置的启动方式；空串是不用改
}

// planCoreSwap 列出要换进服务器的核心文件：libraries 下面的全部文件、根目录的 jar、Fabric 的 fabric-server-launcher.properties。
// 别的（eula.txt、server.properties、run.bat、run.sh、user_jvm_args.txt、安装器日志、log4j 配置）都是临时文件夹里的，不换。
// 只有一个 jar 的核心（原版、Paper 一类、代理端）装出来的是 server.jar，换进这台服务器现在启动的那个 jar（接管来的服务器可能不叫 server.jar），
// 启动方式不变；现在的启动方式不是根目录下的一个 jar 时，放成 server.jar 并改用它。
func planCoreSwap(newDir string, s Settings, stagedTarget string) (corePlan, error) {
	plan := corePlan{stagedTarget: stagedTarget}
	var files []string
	err := filepath.WalkDir(newDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(newDir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		top, _, nested := strings.Cut(rel, "/")
		switch {
		case nested && top == "libraries":
		case nested:
			return nil
		case strings.HasSuffix(strings.ToLower(rel), "installer.jar"): // 安装器本身（装好以后一般已经删了）
			return nil
		case strings.EqualFold(path.Ext(rel), ".jar"), s.Core == mcsrc.CoreFabric && rel == "fabric-server-launcher.properties":
		default:
			return nil
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return plan, fmt.Errorf("读不了临时文件夹里装好的文件：%w", err)
	}
	sort.Strings(files)
	single := s.Core != mcsrc.CoreForge && s.Core != mcsrc.CoreNeoForge && s.Core != mcsrc.CoreFabric
	for _, rel := range files {
		to := rel
		if single && rel == "server.jar" {
			if cur := rootLaunchJar(s.LaunchTarget); cur != "" {
				to = cur
			} else {
				plan.launchTarget = "jar:server.jar"
			}
		}
		plan.files = append(plan.files, coreFile{from: rel, to: to})
	}
	if len(plan.files) == 0 {
		return plan, errors.New("临时文件夹里没有装出核心文件")
	}
	if !single && stagedTarget != s.LaunchTarget {
		plan.launchTarget = stagedTarget
	}
	return plan, nil
}

// rootLaunchJar 启动方式「jar:名字」写的是不是服务器文件夹根目录下的一个能换的 jar（只有一个 jar 的核心换进这里）：
// 不带子目录、名字在 Windows 上能原样落下、.jar 结尾，不是 MineDeck 自己的控制文件，也不是安装器。是就返回名字，不是返回空串。
// 交接包清单、手改坏的 instance.json 里可能写着 jar:world/level.dat 这种，不能把核心换到它上面、再把原文件删掉。
func rootLaunchJar(launchTarget string) string {
	cur, ok := strings.CutPrefix(launchTarget, "jar:")
	if !ok {
		return ""
	}
	c := cleanRelFile(cur)
	if c == "" || strings.Contains(c, "/") || !winname.OK(c) || !strings.EqualFold(path.Ext(c), ".jar") ||
		IsControlFile(c) || strings.HasSuffix(strings.ToLower(c), "installer.jar") {
		return ""
	}
	return c
}

// cleanRelFile 启动方式里写的文件能不能当成服务器文件夹里的一个相对路径：不能出服务器文件夹、不能是绝对路径。不行返回空串。
func cleanRelFile(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, `\`, "/")) // 不用 filepath.ToSlash：Mac 上它不换反斜杠
	if p == "" || strings.Contains(p, ":") || strings.HasPrefix(p, "/") {
		return ""
	}
	c := path.Clean(p)
	if c == "." || c == ".." || strings.HasPrefix(c, "../") {
		return ""
	}
	return c
}

// argsLibRe @ 参数文件里写到的 libraries 下的 jar（模块路径 -p、-DlegacyClassPath 里用分号或冒号隔开的那些）。
var argsLibRe = regexp.MustCompile(`libraries[\\/][^\s;"'=:]+?\.jar`)

// argsJarRe 参数文件里的「-jar 某个.jar」：新版 Forge（1.20.4 的 49.2.13 起到 26.3 的 66.1.13 都核过）参数文件里只有这一句，
// 启动的是服务器根目录的 forge-…-shim.jar，依赖库列在那个 jar 里面（见 shimLibraries）。
var argsJarRe = regexp.MustCompile(`(?:^|\s)-jar\s+"?([^\s"]+\.jar)`)

const (
	launchTailReinstall = "，没有替换服务器的核心" // 重新安装核心：没过就不替换，原有核心不动
	launchTailInstall   = "，安装没有完成"     // 新建服务器、整合包导入、交接包导入、工具箱开服验证：任务失败
)

// verifyStagedLaunch 核对装出来的启动文件都在：@ 参数文件和它写到的每个 jar（写的是「-jar 某个.jar」时，还有那个 jar 里列的依赖库）；
// 直接启动的 jar 要打得开，安装器装的（老 Forge，1.16.5 以前）还要看它清单里 Class-Path 列的文件都在。
// 别的核心的 jar 不看 Class-Path：有的启动器 jar 列的是第一次开服时才下载的库。
// 安装器以 0 退出却没装完（老 Forge 连不上证书服务器那种）就在这里拦下：重新安装核心时传 launchTailReinstall（不替换原有核心），
// 新建服务器与导入传 launchTailInstall（任务失败）。返回核对了几个文件（任务日志里说一句）。
// 参数文件里的路径在 Windows 上可能写成反斜杠：一律换成斜杠再认（filepath.ToSlash 在 Mac 上不换反斜杠）。
func verifyStagedLaunch(newDir, target string, byInstaller bool, tail string) (int, error) {
	checked := 0
	if rest, ok := strings.CutPrefix(target, "args:"); ok {
		argsPath := filepath.Join(newDir, filepath.FromSlash(rest))
		b, err := os.ReadFile(argsPath)
		if err != nil {
			return 0, fmt.Errorf("安装器没有装出启动参数文件 %s%s", rest, tail)
		}
		libs := argsLibRe.FindAllString(string(b), -1)
		if m := argsJarRe.FindStringSubmatch(string(b)); m != nil {
			jar := cleanRelFile(m[1])
			zr, err := zip.OpenReader(filepath.Join(newDir, filepath.FromSlash(jar)))
			if jar == "" || err != nil {
				return 0, fmt.Errorf("安装器装出的文件不全，启动用的 %s 打不开（%v）%s", m[1], err, tail)
			}
			defer zr.Close()
			libs = append(append(libs, jar), shimLibraries(zr, jar)...)
		}
		var missing, seen []string
		for _, m := range libs {
			rel := strings.ReplaceAll(m, `\`, "/")
			if slices.Contains(seen, rel) {
				continue
			}
			seen = append(seen, rel)
			if _, err := os.Stat(filepath.Join(newDir, filepath.FromSlash(rel))); err != nil {
				missing = append(missing, rel)
			}
		}
		if len(missing) > 0 {
			return 0, fmt.Errorf("安装器装出的文件不全，缺少 %s 等 %d 个启动要用的文件%s", missing[0], len(missing), tail)
		}
		if !slices.ContainsFunc(seen, func(p string) bool { return strings.HasPrefix(p, "libraries/") }) { // 空的、半截的参数文件（正常的至少列着几十个依赖库）
			return 0, fmt.Errorf("安装器装出的启动参数文件 %s 里一个依赖库都没有列出（没有装完整）%s", rest, tail)
		}
		return len(seen) + 1, nil // 加上参数文件自己
	}
	jar, ok := strings.CutPrefix(target, "jar:")
	if !ok || cleanRelFile(jar) == "" {
		return 0, fmt.Errorf("认不出装好的核心怎么启动（%s）%s", target, tail)
	}
	jarPath := filepath.Join(newDir, filepath.FromSlash(cleanRelFile(jar)))
	zr, err := zip.OpenReader(jarPath)
	if err != nil {
		return 0, fmt.Errorf("装好的核心文件 %s 打不开（%v）%s", jar, err, tail)
	}
	defer zr.Close()
	if !byInstaller {
		return 0, nil // 只有一个 jar 的核心不说「核对了几个」（同草图）
	}
	checked = 1
	for _, cp := range manifestClassPath(zr) {
		rel := cleanRelFile(path.Join(path.Dir(cleanRelFile(jar)), cp))
		if rel == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(newDir, filepath.FromSlash(rel))); err != nil {
			return 0, fmt.Errorf("安装器装出的文件不全，缺少 %s%s", rel, tail)
		}
		checked++
	}
	return checked, nil
}

// shimLibraries 新版 Forge 根目录的 forge-…-shim.jar 启动时要用的依赖库：清单的 Class-Path，加上 bootstrap-shim.list 里列的
// （一行一个，制表符分开的三段：SHA-256、坐标、libraries 下的路径）。jar 是它在服务器文件夹里的相对路径。
func shimLibraries(zr *zip.ReadCloser, jar string) []string {
	var out []string
	for _, cp := range manifestClassPath(zr) {
		if rel := cleanRelFile(path.Join(path.Dir(jar), cp)); rel != "" {
			out = append(out, rel)
		}
	}
	rc, err := zr.Open("bootstrap-shim.list")
	if err != nil {
		return out
	}
	defer rc.Close()
	sc := bufio.NewScanner(rc)
	for sc.Scan() {
		if f := strings.Split(strings.TrimSpace(sc.Text()), "\t"); len(f) == 3 {
			if rel := cleanRelFile("libraries/" + f[2]); rel != "" {
				out = append(out, rel)
			}
		}
	}
	return out
}

// manifestClassPath jar 的 META-INF/MANIFEST.MF 里 Class-Path 列的条目（相对 jar 所在的文件夹）。没有就是空的。
func manifestClassPath(zr *zip.ReadCloser) []string {
	for _, f := range zr.File {
		if !strings.EqualFold(f.Name, "META-INF/MANIFEST.MF") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil
		}
		defer rc.Close()
		// 清单的续行以一个空格开头；Class-Path 可能折成好几行
		var cur strings.Builder
		var lines []string
		sc := bufio.NewScanner(rc)
		sc.Buffer(make([]byte, 0, 64*1024), 4<<20)
		for sc.Scan() {
			l := strings.TrimRight(sc.Text(), "\r")
			if strings.HasPrefix(l, " ") {
				cur.WriteString(l[1:])
				continue
			}
			if cur.Len() > 0 {
				lines = append(lines, cur.String())
			}
			cur.Reset()
			cur.WriteString(l)
		}
		if cur.Len() > 0 {
			lines = append(lines, cur.String())
		}
		for _, l := range lines {
			if k, v, ok := strings.Cut(l, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "Class-Path") {
				return strings.Fields(v)
			}
		}
		return nil
	}
	return nil
}

// errSwapRollbackFailed 换文件出错以后，有原有文件没能挪回去（还在 .minedeck/reinstall/old 里）。
var errSwapRollbackFailed = errors.New("没能把原有文件全部放回")

// swapRename 换文件用的改名（测试里换成会在第几次失败的）。碰上杀毒、索引一眨眼的占用时隔一会儿再试。
var swapRename = func(from, to string) error {
	return atomicfile.RetryRemove(func() error { return os.Rename(from, to) })
}

// swapCoreFiles 把 files 从 newDir 挪进 instDir：目标原来有文件的先挪到 oldDir（同样的相对路径），再把新的挪过去。
// 有一步没做成就倒着恢复（挪进去的拿掉、挪开的挪回来），返回的错误说清楚是哪个文件。动手以前先查一遍：
// 目标路径上的文件夹不能是链接（libraries 指到别处时会改到别的服务器的文件），目标不能是文件夹。
func swapCoreFiles(instDir, newDir, oldDir string, files []coreFile) (int, error) {
	for _, f := range files {
		if err := checkSwapTarget(instDir, f.to); err != nil {
			return 0, err
		}
	}
	type done struct {
		f      coreFile
		hadOld bool
		placed bool
	}
	var log []done
	rollback := func() error {
		var failed []string
		for k := len(log) - 1; k >= 0; k-- {
			d := log[k]
			dst := filepath.Join(instDir, filepath.FromSlash(d.f.to))
			if d.placed {
				if err := swapRename(dst, filepath.Join(newDir, filepath.FromSlash(d.f.from))); err != nil && !errors.Is(err, fs.ErrNotExist) {
					if rerr := atomicfile.RetryRemove(func() error { return os.Remove(dst) }); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
						failed = append(failed, d.f.to)
						continue
					}
				}
			}
			if d.hadOld {
				if err := swapRename(filepath.Join(oldDir, filepath.FromSlash(d.f.to)), dst); err != nil {
					failed = append(failed, d.f.to)
				}
			}
		}
		if len(failed) > 0 {
			return fmt.Errorf("%w：%s 等 %d 个还在 %s 里，重开 MineDeck 或再次重新安装时会放回", errSwapRollbackFailed, failed[0], len(failed), filepath.FromSlash(ReinstallDir+"/old"))
		}
		return nil
	}
	fail := func(what string, err error) (int, error) {
		if rerr := rollback(); rerr != nil {
			return 0, fmt.Errorf("替换核心文件时出错（%s：%v）；%w", what, err, rerr)
		}
		return 0, fmt.Errorf("替换核心文件时出错（%s：%v），已恢复原有文件，服务器文件夹保持原样", what, err)
	}
	for _, f := range files {
		src := filepath.Join(newDir, filepath.FromSlash(f.from))
		dst := filepath.Join(instDir, filepath.FromSlash(f.to))
		d := done{f: f}
		if _, err := os.Lstat(dst); err == nil {
			bak := filepath.Join(oldDir, filepath.FromSlash(f.to))
			if err := os.MkdirAll(filepath.Dir(bak), 0o755); err != nil {
				return fail(f.to, err)
			}
			if err := swapRename(dst, bak); err != nil {
				return fail(f.to, err)
			}
			d.hadOld = true
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fail(f.to, err)
		}
		log = append(log, d)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return fail(f.to, err)
		}
		if err := swapRename(src, dst); err != nil {
			return fail(f.to, err)
		}
		log[len(log)-1].placed = true
	}
	return len(files), nil
}

// checkSwapTarget 换进 rel 以前查：从服务器文件夹往下每一层文件夹都不是链接，目标本身不是文件夹。
// 目标本身是链接（符号链接的 jar）可以：挪开的是链接本身，指向的文件不动。
func checkSwapTarget(instDir, rel string) error {
	parts := strings.Split(rel, "/")
	cur := instDir
	for k, p := range parts {
		cur = filepath.Join(cur, p)
		st, err := os.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("读不了 %s：%w", strings.Join(parts[:k+1], "/"), err)
		}
		last := k == len(parts)-1
		if !last && (linkmode.IsLink(st.Mode()) || !st.IsDir()) {
			return fmt.Errorf("服务器文件夹里的 %s 不是普通文件夹（可能是指向别处的链接），为免改到别处的文件，没有替换核心", strings.Join(parts[:k+1], "/"))
		}
		if last && st.IsDir() && !linkmode.IsLink(st.Mode()) {
			return fmt.Errorf("服务器文件夹里的 %s 是一个文件夹，和要换进来的核心文件重名，没有替换核心", rel)
		}
	}
	return nil
}

// recoverReinstall 上次重新安装核心留下的临时文件夹：old 里挪开了、服务器里又没有的挪回去（换到一半程序退出了），再删掉临时文件夹。
// 返回挪回去几个。加载实例时（见 NewManager）和每次重新安装开始时调。没有临时文件夹时什么都不做；
// .minedeck 不是普通文件夹（指到别处的链接）时也什么都不做：Lstat 只不跟最后一级，顺着它进去会把别处的文件挪进来、再把别处的 reinstall 删掉
// （点重新安装时由 checkReinstallRoot 报出来）。
func recoverReinstall(dir string) (int, error) {
	if checkReinstallRoot(dir) != nil {
		return 0, nil
	}
	root := filepath.Join(dir, filepath.FromSlash(ReinstallDir))
	st, err := os.Lstat(root)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if linkmode.IsLink(st.Mode()) || !st.IsDir() { // 不是 MineDeck 建的样子：只拿掉这一项，不顺着链接进去
		return 0, atomicfile.RetryRemove(func() error { return os.Remove(root) })
	}
	restored, kept := 0, 0
	old := filepath.Join(root, "old")
	walkErr := filepath.WalkDir(old, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(old, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, rel)
		if _, err := os.Lstat(dst); !errors.Is(err, fs.ErrNotExist) {
			return nil // 服务器里有（换进去的新文件，或者没挪动过）：不用放回
		}
		if checkSwapTarget(dir, filepath.ToSlash(rel)) != nil {
			kept++ // 路上的文件夹变成了链接：不往别处放，留在 old 里，也不删
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := swapRename(p, dst); err != nil {
			return err
		}
		restored++
		return nil
	})
	if walkErr != nil {
		return restored, walkErr
	}
	if kept > 0 {
		return restored, fmt.Errorf("有 %d 个原有文件放不回去（路上的文件夹不是普通文件夹），留在 %s 里", kept, filepath.FromSlash(ReinstallDir+"/old"))
	}
	return restored, atomicfile.RetryRemove(func() error { return os.RemoveAll(root) })
}

func (m *Manager) newReinstallTask(s Settings) (*tasks.Task, context.Context) {
	return m.Tasks.NewWithInfo(fmt.Sprintf("重新安装核心 %s（%s %s）", s.Name, s.Core, s.MC), ReinstallSteps, tasks.Info{
		StepMessages: createStepMessages,
		Kind:         "core", Inst: s.Name, Core: string(s.Core), MC: s.MC,
		StepIDs: []string{"resolveVersion", "prepareJava", "downloadCore", "installCore", "replaceCore"},
	})
}
