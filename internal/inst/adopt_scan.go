package inst

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"minedeck/internal/errhint"
	"minedeck/internal/mcdr"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
	"minedeck/internal/zipguard"
)

// 接管已有服务器的第一步：只读地看一遍用户选的文件夹，认出核心、版本、启动文件、原来分的内存。
// 认出来的东西只是给界面预填，用户都能改；这里不联网、不写任何文件。
//
// 各种服务端在文件里留下的记号（Forge / NeoForge、原版、日志三样拿真实的服务器核对过；
// Paper 系和 Fabric 按它们启动器的源码写的，见 docs/日志/2026-11/2026-11-09-接管已有服务器和在界面上换Java.md）：
//   - Forge / NeoForge（1.17 起）：libraries/net/{minecraftforge/forge,neoforged/neoforge}/<版本>/win_args.txt，
//     里面有 --fml.mcVersion、--fml.forgeVersion / --fml.neoForgeVersion
//   - 原版（1.18 起）：jar 的 Main-Class 是 net.minecraft.bundler.Main，根上有 version.json（id、java_version）
//   - Paper 系：Main-Class 带 paperclip（Leaves 是 leavesclip），META-INF/versions.list 一行「哈希 版本 路径」
//   - Fabric：启动器 jar 的 Main-Class 在 net.fabricmc 下，install.properties 里有 game-version、fabric-loader-version
//   - 老 Forge（1.16.5 及以前）：根目录的 forge-<mc>-<forge>.jar
//   - 都认不出时看 logs/latest.log 里的「Starting minecraft server version X」

// AdoptTarget 一个能启动的东西：根目录的某个 jar，或 Forge / NeoForge 的参数文件。
type AdoptTarget struct {
	Target    string `json:"target"`    // "jar:<文件>" 或 "args:<win_args.txt 相对路径>"，同 Settings.LaunchTarget
	Label     string `json:"label"`     // 给人看的说明
	Core      string `json:"core"`      // 认出的核心 id；认不出为空
	MC        string `json:"mc"`        // 认出的 Minecraft 版本（代理端是它自己的版本）
	Build     string `json:"build"`     // 加载器 / 构建版本
	JavaMajor int    `json:"javaMajor"` // 服务端自己写明要的 Java；没写为 0
}

// AdoptWorldItem 接管扫描识别到的世界目录摘要。
type AdoptWorldItem struct {
	Name      string `json:"name"`
	Folder    string `json:"folder"`
	SizeBytes int64  `json:"sizeBytes"`
}

// AdoptScan 识别结果。
type AdoptScan struct {
	Dir          string        `json:"dir"`
	Name         string        `json:"name"` // 建议的名称
	Core         string        `json:"core"`
	MC           string        `json:"mc"`
	Build        string        `json:"build"`
	LaunchTarget string        `json:"launchTarget"` // 选中的启动方式（Targets 里的第一个）
	Targets      []AdoptTarget `json:"targets"`      // 全部候选，最可能的在前
	JavaMajor    int           `json:"javaMajor"`
	XmxMB        int           `json:"xmxMb"`    // 原来的启动脚本里分的最大内存；没找到为 0
	ExtraJVM     []string      `json:"extraJvm"` // 会带过来的 JVM 参数
	Port         int           `json:"port"`
	EULA         bool          `json:"eula"`     // eula.txt 里已经同意过
	HasWorld     bool          `json:"hasWorld"` // 有存档
	Managed      bool          `json:"managed"`  // 目录里有 MineDeck 的 instance.json（或移出列表时留的 .bak）
	Notes        []string      `json:"notes"`    // 要让用户知道的事
	// WhitelistOn server.properties 里的白名单开关（按服务端的读法）；没写这一项、或者是代理端时为 null。
	// 接管沿用原来的值、不改，只在表单上写出来（可用性走查 R02）
	WhitelistOn *bool `json:"whitelistOn"`

	// v3.3.0 阶段 3 扩展（B3-14 / B3-02 / A3）
	Icon          string           `json:"icon,omitempty"`
	Worlds        []AdoptWorldItem `json:"worlds,omitempty"`
	DirBytes      int64            `json:"dirBytes"`
	DiskFreeBytes int64            `json:"diskFreeBytes"`
	DiskDrive     string           `json:"diskDrive,omitempty"`
	CanCopy       bool             `json:"canCopy"`
	MCSMNickname  string           `json:"mcsmNickname,omitempty"`
	// MCDR 这个文件夹（或它的上一级）对得上 MCDReforged 时才有。只读识别，不改变启动方式。
	MCDR *mcdr.Info `json:"mcdr,omitempty"`

	prev    *Settings // Managed 时原来的设置
	key     string    // validateAdopt 登记的源目录占位键（见 dirKey），任务结束时释放
	destDir string    // place == "copy" 时预留的目标目录
	destKey string    // place == "copy" 时目标目录占位键
}

// adoptCand 候选启动方式加上排序用的分数。
type adoptCand struct {
	AdoptTarget
	rank int
	note string
	shim bool // 新版 Forge 放在根目录的 forge-…-shim.jar：同目录有 win_args.txt 时不单列，算作同一种启动方式
}

const (
	rankArgs    = 50 // Forge / NeoForge 的参数文件：有它就不是直接跑 jar
	rankHybrid  = 45 // Mohist / Banner
	rankLoader  = 40 // Fabric 启动器、老 Forge 的 jar（旁边通常还放着原版 server.jar）
	rankServer  = 30 // Paper 系、代理端
	rankUnknown = 20 // 认不出的 jar：旁边还有原版 jar 时，多半它才是真正的服务端（Arclight 这类混合服），原版 jar 是它的依赖
	rankVanilla = 10
	rankScript  = 100 // 原来的启动脚本里点名用的
	rankPrev    = 200 // instance.json 里记着的

	dirLimit = 5000 // 一个文件夹最多看这么多项：选错成下载目录这种有几十万个文件的地方时不至于卡住
)

var (
	// -jar 后面的文件名：带引号的（名字里能有空格）或不带的，前面可以有 %~dp0、.\；只认根目录里的文件
	reScriptJar = regexp.MustCompile(`(?i)-jar\s+(?:"(?:%~dp0\\?)?(?:\.[\\/])?([^"\\/%]+\.jar)"|(?:%~dp0\\?)?(?:\.[\\/])?([^"\s\\/%]+\.jar))`)
	// @libraries/…/win_args.txt（.sh 里是 unix_args.txt）
	reScriptArgs  = regexp.MustCompile(`(?i)@"?(?:%~dp0\\?)?(?:\.[\\/])?(libraries[\\/][^"\s]+?)[\\/](?:win|unix)_args\.txt`)
	reXmx         = regexp.MustCompile(`(?i)-Xmx(\d{1,9})([kmg])`)
	reOtherFlags  = regexp.MustCompile(`(?:^|[\s"])-(?:XX:|D[A-Za-z]|javaagent:|-add-)`)
	reLogMC       = regexp.MustCompile(`Starting minecraft server version (\S+)`)
	reLogFmlMC    = regexp.MustCompile(`--fml\.mcVersion,?\s+([^\s,\]]+)`)
	reLegacyForge = regexp.MustCompile(`(?i)^forge-(\d+(?:\.\d+)+)-(\d+(?:\.\d+)+)`)
	reNameVersion = regexp.MustCompile(`(\d+\.\d+(?:\.\d+)?)`)
	reEULA        = regexp.MustCompile(`(?im)^\s*eula\s*=\s*true\s*$`)
)

// scanServerDir 识别 dir（已经是清理过的绝对路径）。里面找不到能启动的东西时报错。
func scanServerDir(dir string) (*AdoptScan, error) {
	// MCDR 根目录的游戏文件通常在 working_directory 里。选中根目录时不把它当成服务器接管，
	// 免得直接启动根上碰巧留下的 jar，和 MCDR 真正要拉起的服务端不是同一个。
	if err := mcdr.AdoptBlock(dir); err != nil {
		return nil, err
	}
	sc := &AdoptScan{Dir: dir, Targets: []AdoptTarget{}, ExtraJVM: []string{}, Notes: []string{}}

	if s, err := readSettings(dir); err == nil {
		sc.prev, sc.Managed = &s, true
	} else if s, err := readSettingsFile(filepath.Join(dir, settingsBackup)); err == nil {
		sc.prev, sc.Managed = &s, true
	}

	cands := scanArgsTargets(dir)
	jars := scanRootJars(dir)
	hints := scanScripts(dir)

	// 新版 Forge 的 shim.jar 和 win_args.txt 是同一个服务端的两种启动写法：有参数文件就只留参数文件
	// （MineDeck 新建的 Forge 也是这么启动的），脚本点名 shim.jar 算点名了参数文件
	forgeArgs := ""
	for _, c := range cands {
		if c.Core == string(mcsrc.CoreForge) && forgeArgs == "" {
			forgeArgs = strings.ToLower(c.Target)
		}
	}
	vanillaMC, vanillaJava := "", 0
	for _, c := range jars {
		if c.Core == string(mcsrc.CoreVanilla) && c.MC != "" && vanillaMC == "" {
			vanillaMC, vanillaJava = c.MC, c.JavaMajor
		}
		if c.shim && forgeArgs != "" {
			if key := strings.ToLower(c.Target); hints.targets[key] {
				hints.targets[forgeArgs] = true
				if x := hints.xmxByTarget[key]; x > 0 && hints.xmxByTarget[forgeArgs] == 0 {
					hints.xmxByTarget[forgeArgs] = x
				}
			}
			continue
		}
		cands = append(cands, c)
	}
	sawVelocityToml := regularFile(filepath.Join(dir, "velocity.toml"))
	if len(cands) == 0 {
		if sawVelocityToml {
			return nil, fmt.Errorf("这个文件夹里有 velocity.toml，但最外层没有认出可启动的 Velocity 服务端 jar（请确认 jar 在最外层且入口类为 com.velocitypowered）。未改动你的配置")
		}
		return nil, noServerErr(dir)
	}

	// 版本的兜底：最近一次运行的日志（最能说明这台服务器现在是什么版本），同目录的原版 jar，再看目录结构
	fallbackMC := firstNonEmpty(mcFromLogs(dir), vanillaMC, mcFromLayout(dir))
	for i := range cands {
		c := &cands[i]
		if mcsrc.KindOf(mcsrc.Core(c.Core)) != mcsrc.KindProxy {
			if c.MC == "" {
				c.MC = fallbackMC
			}
			if c.JavaMajor == 0 && c.MC != "" && c.MC == vanillaMC {
				c.JavaMajor = vanillaJava
			}
		}
		if hints.targets[strings.ToLower(c.Target)] {
			c.rank += rankScript
		}
		if sc.prev != nil && sameLaunchTarget(c.Target, sc.prev.LaunchTarget) {
			c.rank += rankPrev
		}
		// 有 velocity.toml 时，代理端比未点名的其他服务端优先（30+25=55 > rankArgs=50）；启动脚本点名的加了 rankScript（100），仍更高。
		if sawVelocityToml && c.Core == string(mcsrc.CoreVelocity) {
			c.rank += 25
		}
	}
	// 分数高的在前。同分（比如升级后新旧两个 jar 都留着）时按下面几样依次比，每一样都是全序或严格弱序，
	// 一层层接下去整体仍是严格弱序，中间夹着别的核心、缺版本号都不会漏选新版：
	//  1. 游戏服（含认不出核心的）算一组，每种代理端各算一组，组按首次出现的先后排：代理端的版本号和 Minecraft 版本不能互相比。
	//  2. 组内 Minecraft 版本新的在前（代理端这一栏是它自己的版本），没有版本的排最后；数值相同（1.20 和 1.20.0）的接着往下比。
	//  3. 同一个 Minecraft 版本里按核心首次出现的先后分开：不同核心的构建号不能互相比。
	//  4. 同一种核心里构建号新的在前，没有的排最后。
	groupKey := func(c adoptCand) string {
		if c.Core != "" && mcsrc.KindOf(mcsrc.Core(c.Core)) == mcsrc.KindProxy {
			return "proxy:" + c.Core
		}
		return "game"
	}
	groupFirst := map[string]int{}
	coreFirst := map[string]int{}
	for i, c := range cands {
		if _, ok := groupFirst[groupKey(c)]; !ok {
			groupFirst[groupKey(c)] = i
		}
		if _, ok := coreFirst[c.Core]; !ok {
			coreFirst[c.Core] = i
		}
	}
	// newer x 比 y 新时为 1，旧时为 -1，分不出时为 0。空的算最旧。
	newer := func(x, y string) int {
		switch {
		case x == y:
			return 0
		case y == "":
			return 1
		case x == "":
			return -1
		case versionLess(y, x):
			return 1
		case versionLess(x, y):
			return -1
		}
		return 0
	}
	sort.SliceStable(cands, func(a, b int) bool {
		ca, cb := cands[a], cands[b]
		if ca.rank != cb.rank {
			return ca.rank > cb.rank
		}
		if ga, gb := groupFirst[groupKey(ca)], groupFirst[groupKey(cb)]; ga != gb {
			return ga < gb
		}
		if n := newer(ca.MC, cb.MC); n != 0 {
			return n > 0
		}
		if fa, fb := coreFirst[ca.Core], coreFirst[cb.Core]; fa != fb {
			return fa < fb
		}
		return newer(ca.Build, cb.Build) > 0
	})
	top := cands[0]
	// MineDeck 管过的目录、启动文件也还是原来那个：核心和版本信 instance.json 里记的
	trustPrev := false
	if p := sc.prev; p != nil && sameLaunchTarget(top.Target, p.LaunchTarget) && mcsrc.ValidCore(p.Core) && p.MC != "" {
		trustPrev = true
		cands[0].Core, cands[0].MC, cands[0].Build = string(p.Core), p.MC, p.Build
		top = cands[0]
	}
	for i := range cands {
		cands[i].Label = targetLabel(&cands[i])
		sc.Targets = append(sc.Targets, cands[i].AdoptTarget)
	}
	sc.LaunchTarget, sc.Core, sc.MC, sc.Build, sc.JavaMajor = top.Target, top.Core, top.MC, top.Build, top.JavaMajor
	if !trustPrev {
		if note := mixedServerNote(cands, top, sawVelocityToml, hints.targets[strings.ToLower(top.Target)]); note != "" {
			sc.Notes = append(sc.Notes, note)
		}
	}

	// 内存和 JVM 参数
	isArgs := strings.HasPrefix(sc.LaunchTarget, "args:")
	managedMem := sc.prev != nil && sc.prev.XmxMB >= 512
	if managedMem {
		sc.XmxMB = sc.prev.XmxMB
	} else {
		sc.XmxMB = hints.xmxFor(sc.LaunchTarget)
	}
	if sc.prev != nil {
		sc.ExtraJVM = append(sc.ExtraJVM, sc.prev.ExtraJVM...)
	}
	fromArgsFile, skippedArgs := 0, 0 // user_jvm_args.txt 里会带过来的、带不过来的参数个数
	if isArgs {                       // 这个文件只有 Forge / NeoForge 的启动脚本会读
		xmx, extra, skipped := readUserJVMArgs(filepath.Join(dir, "user_jvm_args.txt"))
		if xmx > 0 && !managedMem {
			sc.XmxMB = xmx
		}
		had := len(sc.ExtraJVM)
		sc.ExtraJVM = mergeArgs(sc.ExtraJVM, extra)
		fromArgsFile, skippedArgs = len(sc.ExtraJVM)-had, skipped
	}

	sc.Icon = ReadDirIconDataURL(dir)
	if mcsrc.KindOf(mcsrc.Core(sc.Core)) != mcsrc.KindProxy {
		level := "world" // 存档目录：server.properties 里没写（或者还没有这个文件）就是默认的 world
		if p, err := LoadProps(filepath.Join(dir, "server.properties")); err == nil {
			if v, ok := p.Get("server-port"); ok {
				sc.Port, _ = strconv.Atoi(strings.TrimSpace(v))
			}
			if v, ok := p.Get("level-name"); ok && strings.TrimSpace(v) != "" {
				level = strings.TrimSpace(v)
			}
		}
		// level-name 可以带子目录（worlds/main）；指到文件夹外面的不看
		if wp := filepath.Join(dir, filepath.FromSlash(level)); wp != dir && within(wp, dir) {
			if st, err := os.Stat(wp); err == nil && st.IsDir() {
				sc.HasWorld = true
			}
		}
		sc.Worlds = scanAdoptWorlds(dir, level)
		if b, err := readCapped(filepath.Join(dir, "eula.txt"), 64<<10); err == nil {
			sc.EULA = reEULA.Match(b)
		}
		sc.WhitelistOn = WhitelistOn(dir)
	}

	sc.Name = suggestName(sc, dir)

	// 提醒
	if top.note != "" && !trustPrev {
		sc.Notes = append(sc.Notes, top.note)
	}
	if sc.Core == "" {
		sc.Notes = append(sc.Notes, "没认出这是哪种服务端，请选一个最接近的：插件服选 Paper，模组服按加载器选 Forge、NeoForge 或 Fabric。")
	}
	if sc.MC == "" {
		sc.Notes = append(sc.Notes, "没认出版本，请手动填写。")
	}
	if len(sc.Targets) > 1 {
		sc.Notes = append(sc.Notes, fmt.Sprintf("这个文件夹里有 %d 个能启动的文件，已经选了最可能的那个，不对可以改。", len(sc.Targets)))
	}
	if fromArgsFile > 0 {
		sc.Notes = append(sc.Notes, fmt.Sprintf("user_jvm_args.txt 里的 %d 个 JVM 参数会带过来。", fromArgsFile))
	}
	if skippedArgs > 0 {
		sc.Notes = append(sc.Notes, fmt.Sprintf("user_jvm_args.txt 里有 %d 个带空格的 JVM 参数带不过来。需要的话，接管后对照 %s 手动补上。", skippedArgs, jvmArgsBackup))
	}
	if hints.otherFlags && sc.prev == nil {
		sc.Notes = append(sc.Notes, "原来的启动脚本里还有别的 JVM 参数，不会自动带过来。需要的话，接管后在「设置 → 启动与内存」里补上。")
	}
	if info := mcdr.Inspect(dir); info != nil {
		sc.MCDR = info
		sc.Notes = append(sc.Notes, info.Note)
		if info.Where == mcdr.WhereParent {
			sc.Notes = append(sc.Notes, "选择「复制到 MineDeck」时只复制这个游戏文件夹，MCDR 的 config.yml、permission.yml 和插件留在原处，不会被复制，也不会被改写。")
		}
		if info.Where == mcdr.WhereParent || info.Where == mcdr.WhereSelf {
			sc.Notes = append(sc.Notes, "选择「在原位置接管」时会改写游戏文件夹里的 "+runScriptName()+"（原有的另存）和 Forge / NeoForge 的 user_jvm_args.txt，若 MCDR 的 start_command 直接运行该脚本会受影响；再用 MCDR 启动时，端口已被占用会拦下。")
		}
	}
	return sc, nil
}

// scanArgsTargets Forge / NeoForge（1.17 起）装好后留下的参数文件。Windows 只认 win_args.txt；非 Windows 同一版本目录下同时存在 win_args.txt 与 unix_args.txt 时去重只留 unix_args.txt，缺失时回退 win_args.txt。
func scanArgsTargets(dir string) []adoptCand {
	return scanArgsTargetsForOS(dir, runtime.GOOS)
}

func scanArgsTargetsForOS(dir, goos string) []adoptCand {
	var out []adoptCand
	primary, fallback := preferredArgsFiles(goos)
	root := os.DirFS(dir)
	for _, g := range []struct {
		base string
		core mcsrc.Core
	}{
		{"libraries/net/neoforged/neoforge/*", mcsrc.CoreNeoForge},
		{"libraries/net/minecraftforge/forge/*", mcsrc.CoreForge},
	} {
		// 模式只用在服务器文件夹里面那一段：整条路径进了模式，文件夹名里的方括号（「[1.20.1]机械动力」）会被当成通配符，一个也找不到。
		// 读不了的文件夹当作没有（照旧落到「找不到能启动的文件」）；报错只会是模式写坏了，这里的是写死的
		byDir := map[string]string{}
		var dirs []string
		for _, argsName := range []string{primary, fallback} {
			if argsName == "" {
				continue
			}
			ms, err := fs.Glob(root, g.base+"/"+argsName)
			if err != nil {
				continue
			}
			for _, rel := range ms {
				parent := path.Dir(rel)
				if _, ok := byDir[parent]; !ok {
					byDir[parent] = rel
					dirs = append(dirs, parent)
				}
			}
		}
		sort.Strings(dirs)
		var group []adoptCand
		for _, parent := range dirs {
			rel := byDir[parent]
			m := filepath.Join(dir, filepath.FromSlash(rel))
			ver := path.Base(parent)
			var c adoptCand
			c.Target = "args:" + rel
			c.Core = string(g.core)
			c.MC, c.Build = argsFileVersions(m)
			if g.core == mcsrc.CoreForge { // 目录名是 <mc>-<forge>
				if mc, build, ok := strings.Cut(ver, "-"); ok {
					if c.MC == "" {
						c.MC = mc
					}
					if c.Build == "" {
						c.Build = build
					}
				}
			} else if c.Build == "" {
				c.Build = ver
			}
			group = append(group, c)
		}
		// 同一种加载器里新版本优先。按加载器自己的版本号比（Forge 的目录名前面带着 Minecraft 版本，不能整个拿来比）
		sort.SliceStable(group, func(a, b int) bool { return versionLess(group[b].Build, group[a].Build) })
		for n := range group {
			group[n].rank = rankArgs - min(n, 4)
		}
		out = append(out, group...)
	}
	return out
}

// argsFileVersions Forge / NeoForge 的参数文件（win_args.txt）里自己写着的 Minecraft 版本和加载器版本
// （--fml.mcVersion、--fml.forgeVersion 或 --fml.neoForgeVersion 后面那一个）。没写的、读不了的是空串。
func argsFileVersions(p string) (mc, build string) {
	b, err := readCapped(p, 1<<20)
	if err != nil {
		return "", ""
	}
	toks := strings.Fields(string(b))
	for i := 0; i+1 < len(toks); i++ {
		switch toks[i] {
		case "--fml.mcVersion":
			mc = toks[i+1]
		case "--fml.forgeVersion", "--fml.neoForgeVersion":
			build = toks[i+1]
		}
	}
	return mc, build
}

// scanRootJars 根目录里的 jar，逐个认。文件名带 installer、BuildTools 的不算；
// 改过名的 Forge / NeoForge 安装器由 inspectJar 按主类排除。读不开的（不是 zip）跳过。
func scanRootJars(dir string) []adoptCand {
	var out []adoptCand
	tried := 0
	for _, e := range listDir(dir, dirLimit) {
		name := e.Name()
		lname := strings.ToLower(name)
		if e.IsDir() || !strings.HasSuffix(lname, ".jar") || strings.Contains(lname, "installer") || strings.Contains(lname, "buildtools") {
			continue
		}
		if tried++; tried > 60 { // 根目录里堆了一大堆 jar 的，只看前面这些
			break
		}
		if c, ok := inspectJar(filepath.Join(dir, name)); ok {
			out = append(out, c)
		}
	}
	return out
}

// jarMainClass 读 jar 清单里的 Main-Class。打不开、不是 zip、或没有这一项时返回空串。
func jarMainClass(p string) string {
	zr, err := zipguard.Open(p, zipguard.Default)
	if err != nil {
		return ""
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != "META-INF/MANIFEST.MF" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return ""
		}
		b, _ := io.ReadAll(io.LimitReader(rc, 1<<20))
		rc.Close()
		return parseManifest(b)["Main-Class"]
	}
	return ""
}

func jarIsLoaderInstaller(p string) bool {
	return modpack.LoaderInstallerMain(jarMainClass(p))
}

// rootHasLoaderInstaller 根目录里有没有 Forge / NeoForge 安装器（不论文件名有没有 installer）。
func rootHasLoaderInstaller(dir string) bool {
	tried := 0
	for _, e := range listDir(dir, dirLimit) {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(name), ".jar") {
			continue
		}
		if tried++; tried > 60 {
			break
		}
		if jarIsLoaderInstaller(filepath.Join(dir, name)) {
			return true
		}
	}
	return false
}

// installerLaunchError 已经登记成用安装器 jar 启动时，启动前拦住。
// 安装器没带 --installServer 会打开图形窗口；MineDeck 启动时隐藏了窗口，状态又要等到 Done 才变成运行中，界面会一直停在「启动中」。
// 登记成 Forge、NeoForge 的，报错指向选择构建，不指向「重新安装核心」：从 forge.jar 认来的服务器没有构建号，ReinstallBlock 会拦下；
// 手动装好服务端也不改 LaunchTarget，再启动仍是安装器。选择构建会重新安装，并更新构建号和启动方式。
// 登记成别的核心的（原版、「其他」等）没有「构建」这一项，只能请人把启动文件换成服务端 jar。
// 这类服务器有两种来历：启动文件后来被换成了安装器；或者接管时就没认出核心。说法要两种都讲得通，所以不说「换回原来的」。
// 原文较长，另给一句短的提示：界面的提示框只放得下一句。
func installerLaunchError(dir, launchTarget string, core mcsrc.Core) error {
	if !strings.HasPrefix(launchTarget, "jar:") {
		return nil
	}
	rel := launchFileInDir(dir, launchTarget)
	p := filepath.Join(dir, rel)
	if !regularFile(p) || !jarIsLoaderInstaller(p) {
		return nil
	}
	if core == mcsrc.CoreForge || core == mcsrc.CoreNeoForge {
		return errhint.Wrap(
			fmt.Errorf("启动文件是 Forge 或 NeoForge 安装器，还没有装成服务端。请到「设置 → 启动与内存」的「构建」里选择一个构建，MineDeck 会重新安装。"),
			"启动文件是安装器，还没有装成服务端。请在「设置 → 启动与内存」的「构建」里选择构建")
	}
	return errhint.Wrap(
		fmt.Errorf("启动文件是 Forge 或 NeoForge 安装器，还没有装成服务端。安装器不能当服务端启动，请把启动文件换成这台服务器的服务端 jar。"),
		"启动文件是 Forge 或 NeoForge 安装器，不是服务端。请换成服务端 jar")
}

// inspectJar 打开一个 jar，从清单和几个固定的文件里认出它是什么。
func inspectJar(p string) (adoptCand, bool) {
	var c adoptCand
	zr, err := zipguard.Open(p, zipguard.Default)
	if err != nil {
		return c, false
	}
	defer zr.Close()
	files := map[string][]byte{}
	for _, f := range zr.File {
		switch f.Name {
		case "META-INF/MANIFEST.MF", "META-INF/versions.list", "version.json", "install.properties", "patch.properties":
			if rc, err := f.Open(); err == nil {
				b, _ := io.ReadAll(io.LimitReader(rc, 1<<20))
				rc.Close()
				files[f.Name] = b
			}
		}
		if len(files) == 5 {
			break
		}
	}
	name := filepath.Base(p)
	lname := strings.ToLower(name)
	stem := strings.TrimSuffix(lname, ".jar")
	mf := parseManifest(files["META-INF/MANIFEST.MF"])
	main := mf["Main-Class"]
	if modpack.LoaderInstallerMain(main) {
		return c, false
	}
	lmain := strings.ToLower(main)
	c.Target = "jar:" + name

	var vj struct {
		ID   string `json:"id"`
		Java int    `json:"java_version"`
	}
	if b := files["version.json"]; b != nil {
		_ = json.Unmarshal(b, &vj)
	}
	c.JavaMajor = vj.Java
	brand, listMC := bundlerVersion(files["META-INF/versions.list"])
	inner := firstNonEmpty(listMC, vj.ID) // jar 自己写明的 Minecraft 版本

	switch {
	case strings.Contains(lmain, "leavesclip"):
		c.Core, c.rank = string(mcsrc.CoreLeaves), rankServer
		c.MC = firstNonEmpty(inner, propOf(files["patch.properties"], "version"))
	case strings.Contains(lmain, "paperclip"):
		c.rank = rankServer
		c.MC = firstNonEmpty(inner, propOf(files["patch.properties"], "version"))
		if brand == "" || brand == "server" { // 老版本的 jar 里没有 versions.list，看文件名
			brand, _, _ = strings.Cut(stem, "-")
		}
		switch brand {
		case "purpur":
			c.Core = string(mcsrc.CorePurpur)
		case "folia":
			c.Core = string(mcsrc.CoreFolia)
		case "leaves":
			c.Core = string(mcsrc.CoreLeaves)
		case "paper", "paperclip", "paperspigot", "server":
			c.Core = string(mcsrc.CorePaper)
		default:
			c.Core = string(mcsrc.CorePaper)
			c.note = "这个服务端是 Paper 的分支（用的是 Paper 的启动器），MineDeck 把它当 Paper 管理：启动、控制台、插件都一样。如果它其实是 Purpur、Folia 或 Leaves，可以在「服务端类型」里改。"
		}
	case main == "net.minecraft.bundler.Main" || strings.HasPrefix(main, "net.minecraft.server."):
		c.Core, c.rank, c.MC = string(mcsrc.CoreVanilla), rankVanilla, inner
	case strings.HasPrefix(main, "net.fabricmc."):
		c.Core, c.rank = string(mcsrc.CoreFabric), rankLoader
		ip := files["install.properties"]
		c.MC, c.Build = propOf(ip, "game-version"), propOf(ip, "fabric-loader-version")
	case strings.HasPrefix(main, "com.velocitypowered."):
		c.Core, c.rank = string(mcsrc.CoreVelocity), rankServer
		c.MC, _, _ = strings.Cut(mf["Implementation-Version"], " ")
	case strings.HasPrefix(main, "net.md_5.bungee.") || strings.Contains(lmain, "waterfall"):
		c.Core, c.rank = string(mcsrc.CoreWaterfall), rankServer
		c.MC = reNameVersion.FindString(mf["Implementation-Version"])
		if !strings.Contains(lname, "waterfall") {
			c.note = "这是 BungeeCord 系的代理端，MineDeck 把它当 Waterfall 管理。"
		}
	case strings.Contains(lmain, "taiyitist"):
		// 2026-11-20：TaiyitistMC/Banner 的 README 指向 TaiyitistMC/Taiyitist，GitHub 再 301 到 Teneted/Taiyitist。
		// 1.21.1 分支的清单主类是 com.taiyitistmc.TaiyitistLauncher。内部 id 仍是 banner，不改下载地址。
		c.Core, c.rank, c.MC = string(mcsrc.CoreBanner), rankHybrid, inner
		c.note = "这是 Taiyitist（原 Banner），未改动你的文件；后续仍按原 Banner 类型管理。"
	case strings.Contains(lmain, "banner"):
		c.Core, c.rank, c.MC = string(mcsrc.CoreBanner), rankHybrid, inner
	case strings.Contains(lmain, "mohist"):
		c.Core, c.rank, c.MC = string(mcsrc.CoreMohist), rankHybrid, inner
	case strings.HasPrefix(main, "net.minecraftforge.") || reLegacyForge.MatchString(name):
		c.Core, c.rank = string(mcsrc.CoreForge), rankLoader
		c.shim = strings.HasSuffix(stem, "-shim")
		if m := reLegacyForge.FindStringSubmatch(name); m != nil {
			c.MC, c.Build = m[1], m[2]
		}
	case strings.HasPrefix(main, "org.bukkit.craftbukkit."):
		c.Core, c.rank, c.MC = string(mcsrc.CorePaper), rankServer, inner
		c.note = "这是 Spigot / CraftBukkit，MineDeck 把它当 Paper 管理（启动、控制台、插件都一样）。"
	default:
		c.rank, c.MC = rankUnknown, inner
	}
	if c.MC == "" && c.Core != string(mcsrc.CoreFabric) { // Fabric 的文件名里是加载器版本，不能当 Minecraft 版本
		c.MC = reNameVersion.FindString(name)
	}
	return c, true
}

// parseManifest 读 jar 清单的主段（到第一个空行为止）；续行（以空格开头）接到上一个值后面。
func parseManifest(b []byte) map[string]string {
	out := map[string]string{}
	last := ""
	for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if line == "" {
			if len(out) > 0 {
				break
			}
			continue
		}
		if strings.HasPrefix(line, " ") && last != "" {
			out[last] += line[1:]
			continue
		}
		if k, v, ok := strings.Cut(line, ":"); ok {
			last = strings.TrimSpace(k)
			out[last] = strings.TrimSpace(v)
		}
	}
	return out
}

// bundlerVersion 读 META-INF/versions.list 的第一行「哈希<TAB>版本<TAB>路径」：
// 版本是 Minecraft 版本，路径的文件名开头是服务端的名字（server、paper、purpur、folia…）。
func bundlerVersion(b []byte) (brand, mc string) {
	line, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	f := strings.Split(strings.TrimSpace(line), "\t")
	if len(f) < 3 {
		return "", ""
	}
	base := strings.TrimSuffix(strings.ToLower(path.Base(strings.ReplaceAll(f[2], "\\", "/"))), ".jar")
	brand, _, _ = strings.Cut(base, "-")
	return brand, strings.TrimSpace(f[1])
}

// propOf 从 .properties 内容里取一个键的值。
func propOf(b []byte, key string) string {
	for _, line := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

// targetLabel 候选启动方式给人看的说明。
func targetLabel(c *adoptCand) string {
	what := "没认出来的服务端"
	for _, ci := range mcsrc.Cores() {
		if string(ci.ID) == c.Core {
			what = ci.Name
		}
	}
	if rest, ok := strings.CutPrefix(c.Target, "jar:"); ok {
		if c.MC != "" {
			what += " " + c.MC
		}
		return rest + "（" + what + "）"
	}
	if c.Build != "" {
		what += " " + c.Build
	}
	if c.MC != "" {
		what += "（Minecraft " + c.MC + "）"
	}
	return what
}

// scriptHints 从原来的启动脚本里看出来的东西。
type scriptHints struct {
	targets     map[string]bool // 脚本点名用的启动方式（小写的 LaunchTarget 写法）
	xmxByTarget map[string]int  // 点名某个启动方式的那一行里分的内存
	xmxAny      int             // 脚本里第一个像样的 -Xmx
	otherFlags  bool            // 还有别的 JVM 参数（-XX:、-D、-javaagent、--add-opens）
}

func newScriptHints() scriptHints {
	return scriptHints{targets: map[string]bool{}, xmxByTarget: map[string]int{}}
}

// xmxFor 原来给这个启动方式分的内存：点名它的那一行里写的优先，否则脚本里随便哪个 -Xmx。
func (h scriptHints) xmxFor(target string) int {
	if x := h.xmxByTarget[strings.ToLower(target)]; x > 0 {
		return x
	}
	return h.xmxAny
}

// scanScripts 看根目录里的启动脚本：用的是哪个 jar 或参数文件、分了多少内存。
// 一行一行看，注释掉的行（rem、::、#）不算。只按 ASCII 找，脚本是 GBK 还是 UTF-8 都一样。MineDeck 自己生成的 run.bat / run.sh 不算。
// Windows 上 .bat / .cmd / .ps1 优先，一个都没有时才看 .sh；非 Windows 上有非自产 .sh 时 .sh 优先，没有 .sh 时回退看 .bat / .cmd / .ps1。
func scanScripts(dir string) scriptHints {
	return scanScriptsForOS(dir, runtime.GOOS)
}

func scanScriptsForOS(dir, goos string) scriptHints {
	win, sh := newScriptHints(), newScriptHints()
	winSeen, shSeen, seen := false, false, 0
	for _, e := range listDir(dir, dirLimit) {
		var h *scriptHints
		switch strings.ToLower(filepath.Ext(e.Name())) {
		case ".bat", ".cmd", ".ps1":
			h = &win
		case ".sh":
			h = &sh
		default:
			continue
		}
		if e.IsDir() || seen >= 30 {
			continue
		}
		seen++
		b, err := readCapped(filepath.Join(dir, e.Name()), 256<<10)
		if err != nil || isOurRunBat(b) || isOurRunSh(b) {
			continue
		}
		if h == &win {
			winSeen = true
		} else {
			shSeen = true
		}
		for _, line := range bytes.Split(b, []byte("\n")) {
			line = bytes.TrimSpace(line)
			if isScriptComment(line) {
				continue
			}
			var hit []string
			for _, m := range reScriptJar.FindAllSubmatch(line, -1) {
				name := m[1]
				if len(name) == 0 {
					name = m[2]
				}
				hit = append(hit, "jar:"+strings.ToLower(string(name)))
			}
			for _, m := range reScriptArgs.FindAllSubmatch(line, -1) {
				base := "args:" + strings.ToLower(strings.ReplaceAll(string(m[1]), "\\", "/"))
				hit = append(hit, base+"/win_args.txt", base+"/unix_args.txt")
			}
			x := xmxOf(line)
			for _, t := range hit {
				h.targets[t] = true
				if x > 0 && h.xmxByTarget[t] == 0 {
					h.xmxByTarget[t] = x
				}
			}
			if x > 0 && h.xmxAny == 0 {
				h.xmxAny = x
			}
			if reOtherFlags.Match(line) {
				h.otherFlags = true
			}
		}
	}
	if goos == "windows" {
		if winSeen {
			return win
		}
		return sh
	}
	if shSeen {
		return sh
	}
	return win
}

// isScriptComment 这一行（已去掉首尾空白）是不是脚本里的注释：bat 的 rem 和 ::，sh / ps1 的 #。
func isScriptComment(line []byte) bool {
	l := bytes.ToLower(line)
	l = bytes.TrimPrefix(l, []byte("@"))
	return bytes.HasPrefix(l, []byte("::")) || bytes.HasPrefix(l, []byte("#")) ||
		bytes.Equal(l, []byte("rem")) || bytes.HasPrefix(l, []byte("rem ")) || bytes.HasPrefix(l, []byte("rem\t"))
}

// xmxOf 从一段文本里找 -Xmx，换算成 MB。写了好几个时取最后一个像样的（Java 也是后面的盖前面的）；
// 没有，或者都不像话（不到 512 MB、超过 1 TB）返回 0。
func xmxOf(b []byte) int {
	out := 0
	for _, m := range reXmx.FindAllSubmatch(b, -1) {
		n, err := strconv.Atoi(string(m[1])) // 正则限了最多 9 位数字，乘 1024 不会溢出
		if err != nil || n <= 0 {
			continue
		}
		switch m[2][0] | 0x20 {
		case 'g':
			n *= 1024
		case 'k':
			n /= 1024
		}
		if n >= 512 && n <= 1<<20 {
			out = n
		}
	}
	return out
}

// readUserJVMArgs 读 Forge / NeoForge 的 user_jvm_args.txt（Java 的参数文件写法）：-Xmx 换成内存，-Xms 不要，
// 其余的当自定义 JVM 参数带过来。带空格的参数带不过来（界面上的 JVM 参数是按空白分开的），只数个数。
func readUserJVMArgs(p string) (xmxMB int, extra []string, skipped int) {
	b, err := readCapped(p, 256<<10)
	if err != nil {
		return 0, nil, 0
	}
	for _, line := range strings.Split(string(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))), "\n") {
		for _, tok := range argfileTokens(line) {
			low := strings.ToLower(tok)
			switch {
			case strings.HasPrefix(low, "-xmx"):
				if n := xmxOf([]byte(tok)); n > 0 {
					xmxMB = n
				}
			case strings.HasPrefix(low, "-xms"):
			case strings.ContainsAny(tok, " \t"):
				skipped++
			case len(extra) < 100:
				extra = append(extra, tok)
			}
		}
	}
	return xmxMB, extra, skipped
}

// argfileTokens 按 Java 参数文件的写法拆一行：空白分隔；引号（单、双）里的空白不拆，引号本身去掉；
// 一个参数开头的 # 起到行尾是注释（参数中间的 # 不算）。
func argfileTokens(line string) []string {
	var out []string
	var cur strings.Builder
	inTok := false
	var quote rune
	flush := func() {
		if inTok {
			out = append(out, cur.String())
			cur.Reset()
			inTok = false
		}
	}
	rs := []rune(strings.TrimRight(line, "\r"))
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote != 0:
			if r == '\\' && i+1 < len(rs) && (rs[i+1] == quote || rs[i+1] == '\\') {
				i++
				cur.WriteRune(rs[i])
			} else if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, inTok = r, true
		case r == ' ' || r == '\t':
			flush()
		case r == '#' && !inTok:
			return out
		default:
			inTok = true
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

// isOurRunBat 这个 run.bat 是不是 MineDeck（或改名前的 AutoMCHUB）生成的：接管时不用备份，也不拿它当「用户原来的脚本」看。
func isOurRunBat(b []byte) bool {
	return bytes.Contains(b, []byte(" - MineDeck\r\ncd /d \"%~dp0\"")) || bytes.Contains(b, []byte(" - AutoMCHUB\r\ncd /d \"%~dp0\""))
}

// isOurRunSh 这个 run.sh 是不是 MineDeck 生成的：接管时不用备份，也不拿它当「用户原来的脚本」看。
func isOurRunSh(b []byte) bool {
	return bytes.Contains(b, []byte("# MineDeck 生成"))
}

// mcFromLogs 从最近一次的日志里找 Minecraft 版本。
func mcFromLogs(dir string) string {
	b, err := readCapped(filepath.Join(dir, "logs", "latest.log"), 512<<10)
	if err != nil {
		return ""
	}
	if m := reLogMC.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	if m := reLogFmlMC.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	return ""
}

// mcFromLayout 从目录结构里猜 Minecraft 版本：Fabric 把原版 jar 放在 .fabric/server/<版本>-server.jar，
// 原版和 Paper 系（1.18 起）第一次启动时把自己解到 versions/<版本>/ 下面。有好几个时取最新的。
func mcFromLayout(dir string) string {
	best := ""
	consider := func(v string) {
		if reNameVersion.MatchString(v) && (best == "" || versionLess(best, v)) {
			best = v
		}
	}
	for _, e := range listDir(filepath.Join(dir, ".fabric", "server"), 200) {
		if v, ok := strings.CutSuffix(e.Name(), "-server.jar"); ok && !e.IsDir() {
			consider(v)
		}
	}
	if best != "" {
		return best
	}
	for _, e := range listDir(filepath.Join(dir, "versions"), 200) {
		if e.IsDir() {
			consider(e.Name())
		}
	}
	return best
}

// readCapped 读文件的前 max 字节。
func readCapped(p string, max int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, max))
}

// listDir 列出文件夹里的东西，最多 max 项，按名字排好（顺序固定，识别结果才稳定）。打不开返回空。
func listDir(dir string, max int) []os.DirEntry {
	f, err := os.Open(dir)
	if err != nil {
		return nil
	}
	defer f.Close()
	ents, _ := f.ReadDir(max)
	sort.Slice(ents, func(a, b int) bool { return ents[a].Name() < ents[b].Name() })
	return ents
}

// versionLess 版本 a 是不是比 b 旧。先比开头用点分开的数字段（1.20 比 1.20.1 旧，47.2.17 比 47.4.20 旧）；
// 数字部分一样时，后面带尾巴的（-beta、-rc1、-pre2）比不带的旧。
func versionLess(a, b string) bool {
	an, as := splitVersion(a)
	bn, bs := splitVersion(b)
	for i := 0; i < len(an) || i < len(bn); i++ {
		x, y := 0, 0
		if i < len(an) {
			x = an[i]
		}
		if i < len(bn) {
			y = bn[i]
		}
		if x != y {
			return x < y
		}
	}
	if (as == "") != (bs == "") {
		return as != ""
	}
	return as < bs
}

// splitVersion 把版本号拆成开头的数字段和后面的尾巴："20.4.190-beta" → [20 4 190]、"-beta"。
func splitVersion(v string) (nums []int, rest string) {
	i := 0
	for i < len(v) {
		j := i
		for j < len(v) && v[j] >= '0' && v[j] <= '9' {
			j++
		}
		if j == i || j-i > 9 {
			break
		}
		n, _ := strconv.Atoi(v[i:j])
		nums = append(nums, n)
		i = j
		if i < len(v) && v[i] == '.' && i+1 < len(v) && v[i+1] >= '0' && v[i+1] <= '9' {
			i++
			continue
		}
		break
	}
	return nums, v[i:]
}

// suggestName 建议的名称：MineDeck 管过的用原来的名字，其次认 MCSManager 旁边的实例配置 nickname（A3），否则用文件夹名。
func suggestName(sc *AdoptScan, dir string) string {
	if sc.prev != nil && validateName(sc.prev.Name) == nil {
		return strings.TrimSpace(sc.prev.Name)
	}
	if nick := detectMCSMNickname(dir); nick != "" {
		clean := sanitizeSuggestedName(nick)
		if clean != "" {
			sc.MCSMNickname = clean
			return clean
		}
	}
	if clean := sanitizeSuggestedName(filepath.Base(dir)); clean != "" {
		return clean
	}
	return "我的服务器"
}

func sanitizeSuggestedName(raw string) string {
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(invalidNameChars, r) || r < 0x20 {
			return -1
		}
		return r
	}, raw)
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	if r := []rune(name); len(r) > 36 { // 留几个字给重名时加的序号
		name = strings.TrimRight(string(r[:36]), ". ")
	}
	if validateName(name) != nil {
		return ""
	}
	return name
}

func regularFile(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.Mode().IsRegular()
}

// mixedServerNote 一个文件夹里认出了不止一种独立服务端时给人看的提示。不改任何文件。
// Fabric、Forge 等加载器与配套的原版 server.jar 并存属于正常结构，不弹混放提示。
// Paper 系旁边多一个原版 jar 也不弹（很多人会顺手留着，A37），只说一句旁边那个原版的没有用。
func mixedServerNote(cands []adoptCand, top adoptCand, sawVelocityToml, scripted bool) string {
	cores := map[string]bool{}
	for _, c := range cands {
		if c.Core != "" {
			cores[c.Core] = true
		}
	}
	if len(cores) == 2 && cores[string(mcsrc.CoreVanilla)] {
		switch mcsrc.Core(top.Core) {
		case mcsrc.CoreFabric, mcsrc.CoreForge, mcsrc.CoreNeoForge, mcsrc.CoreMohist, mcsrc.CoreBanner:
			return ""
		case mcsrc.CorePaper, mcsrc.CorePurpur, mcsrc.CoreFolia, mcsrc.CoreLeaves:
			if note := vanillaBesideNote(cands); note != "" {
				return note
			}
		}
	}
	if len(cores) < 2 {
		return ""
	}
	if top.Core == string(mcsrc.CoreVelocity) && sawVelocityToml && !scripted {
		return "这个文件夹里有不止一种服务端；因存在 velocity.toml，已先按 Velocity 预填。如需更改请在「启动文件」里选择其他项，未改动你的配置。"
	}
	return "这个文件夹里有不止一种服务端，已按启动脚本和文件名预填，请在「启动文件」里确认。未改动你的配置。"
}

// vanillaBesideNote Paper 系旁边只多一个原版 jar 时的说明；原版的不止一个就返回空串（照旧按「不止一种」提示）。
func vanillaBesideNote(cands []adoptCand) string {
	var vanilla []string
	for _, c := range cands {
		if c.Core == string(mcsrc.CoreVanilla) {
			vanilla = append(vanilla, launchFile(c.Target))
		}
	}
	if len(vanilla) != 1 {
		return ""
	}
	return "旁边的 " + vanilla[0] + " 是原版，没有用它。"
}

// serverContentDirs 服务端自己的内容文件夹（小写）：里面有 jar 也不是「下面还有一台服务器」。
var serverContentDirs = map[string]bool{
	"mods": true, "plugins": true, "libraries": true, "config": true, "defaultconfigs": true, "kubejs": true, "scripts": true,
	"resourcepacks": true, "shaderpacks": true, "datapacks": true, "logs": true, "crash-reports": true, "versions": true, "cache": true,
}

// uninstalledPackErr dir 是不是解开的、只带启动脚本的服务端包（ServerPackCreator 这类，要哪个加载器写在 variables.txt 或它自己的
// manifest.json 里，见 modpack.DeclaredCore）：加载器要第一次运行启动脚本才装，所以这里找不到能启动的东西。
// 是的话说明怎么办；接管只登记已有的文件、不替人安装，装加载器的是「导入整合包」。
func uninstalledPackErr(dir string) error {
	vars, _ := readCapped(filepath.Join(dir, "variables.txt"), 256<<10)
	manifest, _ := readCapped(filepath.Join(dir, "manifest.json"), 16<<20)
	d, ok := modpack.DeclaredCore(vars, manifest)
	if !ok || d.Unsupported() != nil {
		return nil
	}
	what := coreNameOf(d.Core) + " " + coreVersionText(d.MC, d.Loader)
	how := "MineDeck 会按包里写明的版本把加载器装好"
	if d.Loader == "" { // 只有 Fabric 可以不写加载器版本（modpack.DeclaredCore）
		how = "MineDeck 会按包里写明的 Minecraft 版本装上推荐版本的 " + coreNameOf(d.Core)
	}
	return fmt.Errorf("这个文件夹是只带启动脚本的服务端包，%s 还没有装进来，所以没有能启动的文件。接管不会替你安装加载器："+
		"请到「新建服务器 → 导入整合包」选这个包原来的压缩包，%s；"+
		"压缩包不在了的话，先运行文件夹里的启动脚本（%s）把加载器装好，再来接管", what, how, packStartScriptForOS(runtime.GOOS))
}

// packStartScriptForOS 服务端包自带的启动脚本在报错里举的例子：Linux 上运行的是 start.sh，别的系统照旧写 start.bat。
func packStartScriptForOS(goos string) string {
	if goos == "linux" || goos == "darwin" {
		return "start.sh"
	}
	return "start.bat"
}

// noServerErr 文件夹里没找到服务端时的报错：下一层有像服务器的文件夹就点出来（常见的是选到了上一层）。
func noServerErr(dir string) error {
	if err := uninstalledPackErr(dir); err != nil {
		return err
	}
	var subs []string
	checked := 0
	for _, e := range listDir(dir, dirLimit) {
		if !e.IsDir() || serverContentDirs[strings.ToLower(e.Name())] {
			continue
		}
		if checked++; checked > 200 || len(subs) >= 5 {
			break
		}
		if looksLikeServer(filepath.Join(dir, e.Name())) {
			subs = append(subs, "「"+e.Name()+"」")
		}
	}
	if len(subs) > 0 {
		return fmt.Errorf("这个文件夹里没找到服务端。它下面的%s像是服务器，请选到具体那一个文件夹", strings.Join(subs, ""))
	}
	if rootHasLoaderInstaller(dir) {
		return fmt.Errorf("这个文件夹里只有 Forge 或 NeoForge 安装器，还没有装成服务端。请先运行安装器把服务端装好，再来接管")
	}
	return fmt.Errorf("这个文件夹里没找到服务端：最外层没有能启动的 jar，也没有 Forge / NeoForge 装好后的 libraries 文件夹。请选服务端 jar 所在的那个文件夹")
}

// looksLikeServer 粗看一个文件夹像不像服务器：有服务端常见的文件，或者根上直接放着 jar（只用来在报错里提示，不当识别结果）。
func looksLikeServer(dir string) bool {
	for _, e := range listDir(dir, dirLimit) {
		name := strings.ToLower(e.Name())
		switch name {
		case "server.properties", "instance.json", "eula.txt", "libraries", "velocity.toml":
			return true
		}
		if !e.IsDir() && strings.HasSuffix(name, ".jar") {
			return true
		}
	}
	return false
}
