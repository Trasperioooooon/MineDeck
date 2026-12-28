package inst

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"minedeck/internal/forgeinstaller"
	"minedeck/internal/mcsrc"
)

func preferredArgsFiles(goos string) (primary, fallback string) {
	if goos == "windows" {
		return "win_args.txt", ""
	}
	return "unix_args.txt", "win_args.txt"
}

// locateLaunchTarget 在安装完成的目录中定位启动方式。build 是这一次装的构建号。
// 服务器文件夹里可能并排放着几个版本：换构建是在原地跑安装器，旧版本的文件夹（老 Forge 是根目录的旧 jar）都还留着。
// 要认这一次装的那个，不能见到第一个就用——以前就是取第一个，按字面排旧的在前时（47.4.20 换 47.4.29），
// 换完构建启动的还是旧版本，界面上却显示换好了。
// 没有对得上的：只有一个候选时用它（新建、重新安装核心都是在空文件夹里装，只会有一个）；有好几个就报错，不猜。
// build 为空（调用方不知道装的是哪个构建）时同以前，取第一个。
func locateLaunchTarget(dir string, core mcsrc.Core, ctx context.Context, mc, build string) (string, error) {
	return locateLaunchTargetForOS(dir, core, ctx, mc, build, runtime.GOOS)
}

func locateLaunchTargetForOS(dir string, core mcsrc.Core, ctx context.Context, mc, build, goos string) (string, error) {
	// 模式只用在 dir 里面那一段（fs.Glob 返回斜杠分隔的相对路径）：整条路径进了模式，存放位置或服务器文件夹名里的方括号
	// （「[1.20.1]机械动力」）会被当成通配符，装好了也一个都找不到。读不了的文件夹当作没有，照旧落到下面「未生成可识别的启动文件」。
	// 构建号不放进模式：找出来以后再按名字比（launchTargetIsBuild）
	root := os.DirFS(dir)
	primary, fallback := preferredArgsFiles(goos)
	// 现代 Forge / NeoForge：@参数文件（Windows 只认 win_args.txt；非 Windows 按版本目录挑 unix_args.txt，缺失时回退 win_args.txt，汇总后再按构建号挑）
	// 当前核心的先找：以前装过另一种加载器的服务器，那一种的文件夹还留在旁边，不能先拿它们比
	baseDirs := []string{forgeArgsRoot + "*", neoArgsRoot + "*"}
	if core == mcsrc.CoreNeoForge {
		slices.Reverse(baseDirs)
	}
	for _, baseDir := range baseDirs {
		primaryMatches, err := fs.Glob(root, baseDir+"/"+primary)
		if err != nil {
			return "", err
		}
		var cands []string
		seenDir := make(map[string]bool, len(primaryMatches))
		for _, rel := range primaryMatches {
			seenDir[path.Dir(rel)] = true
			cands = append(cands, rel)
		}
		if fallback != "" {
			fbMatches, err := fs.Glob(root, baseDir+"/"+fallback)
			if err != nil {
				return "", err
			}
			for _, rel := range fbMatches {
				if !seenDir[path.Dir(rel)] {
					cands = append(cands, rel)
				}
			}
		}
		if len(cands) > 0 {
			return pickLaunchTarget("args:", cands, mc, build)
		}
	}
	// 传统 Forge（<=1.16.5）：直接生成的 forge-*.jar
	ms, err := fs.Glob(root, "forge-*.jar")
	if err != nil {
		return "", err
	}
	ms = slices.DeleteFunc(ms, func(base string) bool { return strings.Contains(base, "installer") })
	if len(ms) > 0 {
		return pickLaunchTarget("jar:", ms, mc, build)
	}
	if savedLog := forgeinstaller.PreserveLog(dir, ""); savedLog != "" {
		return "", fmt.Errorf("安装器未生成可识别的服务端启动文件，安装日志已保存到 %s", savedLog)
	}
	return "", fmt.Errorf("安装器未生成可识别的服务端启动文件，请展开任务日志查看安装器输出")
}

// pickLaunchTarget 从并排的几个启动文件里（cands 是服务器文件夹里的相对路径，kind 是 "args:" 或 "jar:"）挑出构建 build 的那个。
// 规则见 locateLaunchTarget。
func pickLaunchTarget(kind string, cands []string, mc, build string) (string, error) {
	if build != "" {
		for _, c := range cands {
			if launchTargetIsBuild(kind+c, mc, build) {
				return kind + c, nil
			}
		}
		if len(cands) > 1 {
			return "", fmt.Errorf("没有找到构建 %s 的启动文件：服务器文件夹里有 %d 个别的版本（%s 等），不确定该用哪一个", build, len(cands), cands[0])
		}
	}
	return kind + cands[0], nil
}

// launchTargetIsBuild 启动方式 target 指的是不是 Minecraft mc 下构建 build 装出来的文件，按安装器起的名字认：
//   - 参数文件所在的文件夹：Forge 是「<mc>-<构建>」（1.20.1-47.4.29），NeoForge 就是构建号（21.1.77）；
//   - 老 Forge 根目录的 jar：forge-<mc>-<构建>.jar，更老的后面还带一段（-universal.jar）。
//     只比前缀不行：构建 36.2.3 会对上 forge-1.16.5-36.2.34.jar。
func launchTargetIsBuild(target, mc, build string) bool {
	if build == "" {
		return false
	}
	if rel, ok := strings.CutPrefix(target, "args:"); ok {
		ver := path.Base(path.Dir(rel))
		return ver == build || ver == mc+"-"+build
	}
	if jar, ok := strings.CutPrefix(target, "jar:"); ok {
		rest, ok := strings.CutPrefix(jar, "forge-"+mc+"-"+build)
		return ok && (rest == ".jar" || strings.HasPrefix(rest, "-"))
	}
	return false
}

// resolveArgsRel 根据当前系统将 args: 相对路径在 win_args.txt 与 unix_args.txt 之间自适应切换：
// 非 Windows 上同目录存在 unix_args.txt 时改用之，Windows 上同目录存在 win_args.txt 时改用之；仅单文件存在时原样保留。
func resolveArgsRel(dir, rel string) string {
	return resolveArgsRelForOS(dir, rel, runtime.GOOS)
}

func resolveArgsRelForOS(dir, rel, goos string) string {
	if dir == "" || rel == "" {
		return rel
	}
	slash := strings.ReplaceAll(rel, `\`, "/")
	idx := strings.LastIndexByte(slash, '/')
	if idx < 0 {
		return rel
	}
	dirPart, filePart := slash[:idx+1], slash[idx+1:]
	var targetFile string
	if goos == "windows" {
		if strings.EqualFold(filePart, "unix_args.txt") {
			targetFile = "win_args.txt"
		}
	} else {
		if strings.EqualFold(filePart, "win_args.txt") {
			targetFile = "unix_args.txt"
		}
	}
	if targetFile == "" {
		return rel
	}
	sibling := dirPart + targetFile
	local := filepath.FromSlash(sibling)
	if !filepath.IsLocal(local) {
		return rel
	}
	if regularFile(filepath.Join(dir, local)) {
		return sibling
	}
	return rel
}

func resolveLaunchTarget(dir, target string) string {
	if rest, ok := strings.CutPrefix(target, "args:"); ok {
		return "args:" + resolveArgsRel(dir, rest)
	}
	return target
}

func argsTargetDir(target string) (string, bool) {
	rest, ok := strings.CutPrefix(target, "args:")
	if !ok {
		return "", false
	}
	norm := strings.ReplaceAll(strings.TrimSpace(rest), `\`, "/")
	idx := strings.LastIndexByte(norm, '/')
	if idx <= 0 {
		return "", false
	}
	base := norm[idx+1:]
	if !strings.EqualFold(base, "win_args.txt") && !strings.EqualFold(base, "unix_args.txt") {
		return "", false
	}
	return strings.ToLower(norm[:idx]), true
}

// sameLaunchTarget 判断两个 LaunchTarget 是否指向同一启动目标；
// 同一版本目录下的 win_args.txt 与 unix_args.txt 视为等价的跨系统姊妹目标。
func sameLaunchTarget(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if strings.EqualFold(a, b) {
		return true
	}
	da, okA := argsTargetDir(a)
	db, okB := argsTargetDir(b)
	return okA && okB && da == db
}
