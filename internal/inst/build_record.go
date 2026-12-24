package inst

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"minedeck/internal/mcsrc"
)

// 记下的构建和启动方式对不上的 Forge / NeoForge 服务器：加载时把记录改成实际在启动的那个（作者 2026-12-14 定）。
// 「实际在启动的那个」说的是启动方式现在指着的构建：程序只看得到这一点，不知道这台服务器以前启动过什么、启动过没有。
//
// 来历：v3.3.0、v3.3.1 在「设置 → 启动与内存」里换构建，装完找启动文件时取的是按名字排的第一个（见 locateLaunchTarget），
// 旧的排在前时（47.4.20 换 47.4.29）启动方式仍指着旧构建，记下的构建却成了新选的那个。界面上「当前使用」显示的是
// 没生效的那个，用户想再选一次也选不了：设置页只在构建变了的时候才提交。
//
// 做法：只改记录，不改行为。启动方式、run.bat、JVM 参数都不动，正在用的版本不会在用户不知情的时候被换掉；
// 记录改对以后，用户到设置里再选一次想要的构建，这回会生效。
//
// 这是程序自己改用户的设置，所以认得很严，认不准的一律不动：只认官方安装器起名的三种写法（launchTargetBuild），
// 启动文件得真在磁盘上，参数文件里自己写着版本号的还要和文件夹名说的一致。接管来的服务器同样处理，理由见 recordedBuildFix。
//
// 只在加载时做（NewManager）。程序开着的时候不会从磁盘把设置重读进已有的服务器，新建、重新安装核心、换构建记下的两样是一致的。
// 不重启就能把对不上带进来的只有两条少见的路（完整交接包里记的构建和带着的几个版本都对不上，照原来的启动方式导入的，
// 见 transfer 的 fullLaunchTarget；把以前管过又移出列表的文件夹重新接管，见 adopt_scan.go 的 trustPrev），
// 它们留下的到下次加载时改过来。

const (
	forgeArgsRoot = "libraries/net/minecraftforge/forge/"
	neoArgsRoot   = "libraries/net/neoforged/neoforge/"
)

var argsFileNames = [...]string{"/win_args.txt", "/unix_args.txt"}

// reLegacyForgeBuild 老 Forge 的构建号：只由数字和点组成（14.23.5.2860、36.2.34）。
var reLegacyForgeBuild = regexp.MustCompile(`^\d+(?:\.\d+)+$`)

// launchTargetBuild 从启动方式里按官方安装器起名的规矩认出它是哪个构建的，同时给出启动文件在服务器文件夹里的相对路径。
// 只认下面三种写法，别的都不认（用户自己起名的 jar、放在别处的参数文件、新版 Forge 根目录的 -shim.jar……）：
//   - Forge 1.17 起：args:libraries/net/minecraftforge/forge/<mc>-<构建>/win_args.txt（或 unix_args.txt），<mc> 必须是记下的 Minecraft 版本；
//   - NeoForge：args:libraries/net/neoforged/neoforge/<构建>/win_args.txt（或 unix_args.txt）；
//   - 老 Forge（1.16.5 及以前）：jar:forge-<mc>-<构建>.jar 或 jar:forge-<mc>-<构建>-universal.jar，<构建> 只由数字和点组成。
//     更老的版本构建号后面还带一段分支名（forge-1.7.10-10.13.4.1614-1.7.10-universal.jar），分不清构建号到哪里为止，不认。
//
// 认出来的构建号一定过得了 launchTargetIsBuild（换构建、装核心时认启动文件用的那个判断）；两边的规矩要一起改，有用例钉着。
func launchTargetBuild(core mcsrc.Core, mc, target string) (build, rel string, ok bool) {
	if mc == "" {
		return "", "", false
	}
	if rest, isArgs := strings.CutPrefix(target, "args:"); isArgs {
		var root string
		switch core {
		case mcsrc.CoreForge:
			root = forgeArgsRoot
		case mcsrc.CoreNeoForge:
			root = neoArgsRoot
		default:
			return "", "", false
		}
		ver, found := strings.CutPrefix(rest, root)
		if !found {
			return "", "", false
		}
		trimmed := ""
		for _, suffix := range argsFileNames {
			if v, ok := strings.CutSuffix(ver, suffix); ok {
				trimmed = v
				break
			}
		}
		if trimmed == "" || strings.ContainsAny(trimmed, `/\`) {
			return "", "", false
		}
		ver = trimmed
		if core == mcsrc.CoreForge { // 文件夹名是「<mc>-<构建>」
			if ver, found = strings.CutPrefix(ver, mc+"-"); !found || ver == "" {
				return "", "", false
			}
		}
		return ver, rest, true
	}
	if jar, isJar := strings.CutPrefix(target, "jar:"); isJar && core == mcsrc.CoreForge {
		b, found := strings.CutPrefix(jar, "forge-"+mc+"-")
		if !found {
			return "", "", false
		}
		if b, found = strings.CutSuffix(b, ".jar"); !found {
			return "", "", false
		}
		b = strings.TrimSuffix(b, "-universal")
		if !reLegacyForgeBuild.MatchString(b) {
			return "", "", false
		}
		return b, jar, true
	}
	return "", "", false
}

// recordedBuildFix 这台服务器记下的构建要不要改：记下的和启动方式对不上、启动方式又认得准时，返回它实际指着的那个构建。
// 下面任何一条不满足都不动：
//   - 记下的构建不为空、不是 latest，启动方式认得出是哪个构建的（launchTargetBuild，只有 Forge / NeoForge 认得出）；
//   - 记下的构建按 launchTargetIsBuild 确实对不上启动方式，认出来的那个对得上；
//   - 启动文件按相对路径算在服务器文件夹里面，本身是一个普通文件（不是链接、不是文件夹）。libraries 或中间哪一层是
//     目录联接时不拦：会顺着读到文件夹外面的那个文件，只读不写；
//   - 参数文件自己写着版本号的（--fml.forgeVersion、--fml.neoForgeVersion、--fml.mcVersion），要和文件夹名、记下的
//     Minecraft 版本一致。没写的只按文件夹名认。
//
// 接管来的服务器不另外对待：接管时构建号和启动方式是从同一个候选里认出来的（参数文件看它自己写的版本号，
// 老 Forge 的 jar 看文件名，见 scanArgsTargets、inspectJar），本来是一致的，对不上只会是后来在 MineDeck 里换过构建。
// 文件夹被手动改过名、和参数文件里写的不一样的那种，接管记的是文件里写的，上面最后一条会把它挡下。
func recordedBuildFix(s Settings, dir string) (actual string, ok bool) {
	if s.Build == "" || strings.EqualFold(s.Build, "latest") {
		return "", false
	}
	actual, rel, found := launchTargetBuild(s.Core, s.MC, s.LaunchTarget)
	if !found || actual == s.Build {
		return "", false
	}
	if launchTargetIsBuild(s.LaunchTarget, s.MC, s.Build) || !launchTargetIsBuild(s.LaunchTarget, s.MC, actual) {
		return "", false
	}
	if cleanRelFile(rel) != rel { // 手改过的 instance.json 里 Minecraft 版本带着路径时，拼出来的名字可能指到服务器文件夹外面
		return "", false
	}
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if st, err := os.Lstat(p); err != nil || !st.Mode().IsRegular() {
		return "", false
	}
	if strings.HasPrefix(s.LaunchTarget, "args:") {
		fileMC, fileBuild := argsFileVersions(p)
		if (fileBuild != "" && fileBuild != actual) || (fileMC != "" && fileMC != s.MC) {
			return "", false
		}
	}
	return actual, true
}

// recordedBuildNote 记录改过以后，在这台服务器的控制台里说的那一句（不带 [MineDeck] 前缀）。
func recordedBuildNote(recorded, actual string) string {
	return fmt.Sprintf("已更正构建记录：此前记录的构建为 %s，而启动方式指向的是 %s。现已将记录改为 %s，启动方式未作改动；"+
		"如需使用 %s，请在「设置 → 启动与内存」中重新选择构建。", recorded, actual, actual, recorded)
}

// fixRecordedBuild 加载一台服务器时调（NewManager）：记下的构建和启动方式对不上、又认得准的（recordedBuildFix），
// 把记录改成实际在启动的那个，存 instance.json。只改构建这一项。返回改没改。
// 存不进去（只读、被别的程序占着）时内存里也改回原样，和文件保持一致，记一行程序日志，下次加载再试；不影响加载。
func (m *Manager) fixRecordedBuild(i *Instance) bool {
	i.procMu.Lock()
	defer i.procMu.Unlock()
	actual, ok := recordedBuildFix(i.Settings, i.Dir)
	if !ok {
		return false
	}
	recorded := i.Build
	i.Build = actual
	if err := m.saveInstance(i); err != nil {
		i.Build = recorded
		log.Printf("「%s」记录的构建（%s）和启动方式对不上，启动方式指向的是 %s；这次没能把记录改过来（%v），下次打开 MineDeck 时再试", i.Name, recorded, actual, err)
		return false
	}
	note := recordedBuildNote(recorded, actual)
	log.Printf("「%s」%s", i.Name, note)
	if i.Console != nil {
		i.Console.Append("[MineDeck] " + note) // 给用户看的只有这一处：不要这句提示时删掉这一行
	}
	return true
}
