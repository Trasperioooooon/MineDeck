package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/diskguard"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modinfo"
	"minedeck/internal/tasks"
	"minedeck/internal/winname"
)

// 交接包导出：把实例打包成 .mdpack，交给另一台电脑上的 MineDeck 续服。
// 默认「瘦身模式」不带核心 jar（导入时按清单走创建流水线重新下载），不含 logs / crash-reports；
// 「完整模式」（full=true）把启动文件和 libraries 也带上，导入就不用再下载。

var exportSteps = []string{"收集清单", "打包交接包", "收尾"}

// ExportReq 一次导出。
type ExportReq struct {
	Inst           string // 实例名
	Full           bool   // 完整模式：包含核心启动文件
	Mode           string // handover（交接，默认）| distributable（发给朋友）
	Dest           string // 导出目录（用户选的）；空 = MineDeck 的缓存目录。非本机请求的这字段被操作层清空
	RemoteDownload bool   // Linux 远程管理员导出：落 cache/transfer/remote-downloads 并保留 24h 清理策略
}

// RemoteDownloadsDir 返回 Linux 远程管理员导出交接包的专属缓存下载子文件夹。
func RemoteDownloadsDir() string {
	return filepath.Join(app.CacheDir, "transfer", "remote-downloads")
}

// SweepExpiredFiles 清掉指定文件夹内超过 maxAge 的普通文件（不递归清理子文件夹）。
func SweepExpiredFiles(dir string, maxAge time.Duration) {
	if maxAge <= 0 {
		return
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		if st, err := e.Info(); err == nil && st.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// ExportName 生成交接包的文件名。
func ExportName(instance string, at time.Time) string {
	n := fileSafeName(instance)
	if n == "" {
		n = "server"
	}
	return fmt.Sprintf("%s-交接包-%s.mdpack", n, at.Format("20060102-150405"))
}

// ExportAsync 校验请求并在后台打包，返回任务编号。任务成功时 result 是交接包的完整路径。
func ExportAsync(m *inst.Manager, req ExportReq) (string, error) {
	i, err := m.Get(req.Inst)
	if err != nil {
		return "", err
	}
	if i.Status() != "stopped" {
		return "", fmt.Errorf("交接前请先停止服务器（运行中打包会不完整）")
	}
	if i.Core == mcsrc.CoreOther && !req.Full {
		return "", fmt.Errorf("核心为「其他（按原样启动）」的服务器不支持瘦身模式，请勾选完整模式连服务端文件一起打包")
	}
	if name := loaderWithoutBuild(CoreRef{Core: i.Core, Build: i.Build}); name != "" && !req.Full {
		return "", fmt.Errorf("没有记录这台服务器的 %s 构建号，对方导入时无法下载对应的核心，请勾选完整模式连服务端文件一起打包", name)
	}
	dest := strings.TrimSpace(req.Dest)
	if req.RemoteDownload {
		dest = RemoteDownloadsDir()
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return "", fmt.Errorf("导出文件夹不可用: %w", err)
		}
		SweepExpiredFiles(dest, 24*time.Hour)
	} else if dest != "" {
		dest = filepath.Clean(dest)
		if st, err := os.Stat(dest); err != nil || !st.IsDir() {
			// 不在的单独说：界面据此给「新建并导出」（MakeExportDir，只建最后一级）。前半句不变，认它的地方照旧认得
			if err != nil && errors.Is(err, fs.ErrNotExist) {
				return "", fmt.Errorf("%s: %s", ErrExportDirMissing, dest)
			}
			return "", fmt.Errorf("导出文件夹不可用: %s", dest)
		}
		// 目录在本实例的文件夹里的话，下一次导出会把上次的包也打进去
		if rel, err := filepath.Rel(i.Dir, dest); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return "", fmt.Errorf("导出文件夹不能放在这台服务器的文件夹里面，请另选一个位置")
		}
	} else {
		dest = filepath.Join(app.CacheDir, "transfer")
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return "", fmt.Errorf("导出文件夹不可用: %w", err)
		}
	}
	mode := req.Mode
	if mode == "" {
		mode = ModeHandover
	}
	if !ValidMode(mode) {
		return "", fmt.Errorf("打包方式不认识：%s（可用 handover、distributable）", req.Mode)
	}
	// 打包期间这台服务器不能启动、不能删除：打的是停机时的一份，世界边写边压出来的包是坏的
	release, ok := m.BeginPackingInstance(i)
	if !ok {
		return "", fmt.Errorf("这台服务器正在打包、换地图或修改文件，请稍候再试")
	}
	t, ctx := newExportTask(m, i)
	go func() {
		defer release()
		path, err := runExport(ctx, t, i, req.Full, mode, dest)
		release() // 先放掉占位再报结束：任务一显示完成，马上就能启动这台服务器或者再打一个包（放两次没关系）
		if err != nil {
			t.Fail(err)
			return
		}
		t.Logf("交接包已生成: %s", path)
		if req.RemoteDownload {
			t.Logf("远程管理导出的交接包将在服务器下载缓存中保留 24 小时，请及时下载")
		}
		t.Finish(path)
	}()
	return t.ID(), nil
}

// slimFiles 瘦身模式要带上的单文件（存在才带）。代理端没有 server.properties，带上它们自带的配置。
var slimFiles = []string{
	"server.properties", "eula.txt",
	"whitelist.json", "ops.json", "banned-players.json", "banned-ips.json",
	"server-icon.png",
	// Bukkit 一系（Paper / Purpur / Leaves / Folia / Mohist / Banner）放在根目录的配置
	"bukkit.yml", "spigot.yml", "commands.yml", "permissions.yml", "help.yml", "wepif.yml",
	"paper.yml", "purpur.yml", "pufferfish.yml", "leaves.yml",
	// 代理端（Velocity / Waterfall）
	"velocity.toml", "forwarding.secret", "forwarding.toml",
	"config.yml", "waterfall.yml", "modules.yml", "locations.yml",
}

// slimDirs 瘦身模式整目录带上的（存在才带）。世界目录按实例的 level-name 单独找。
// kubejs、scripts（CraftTweaker）、local（FTB 系列的数据）是整合包服务器的一部分，少了配方和任务会变；
// mohist-config 是 Mohist 的配置，modules 是 Waterfall 的模块。
var slimDirs = []string{"mods", "plugins", "config", "defaultconfigs", "kubejs", "scripts", "local", "mohist-config", "modules"}

// regenerable 实例根目录下不用带、也不用提醒的东西：要么会重新生成或重新下载，要么是 MineDeck 自己按本机写的。
// 小写比较。logs、crash-reports、session.lock 在剔除清单里另有说明。
var regenerable = map[string]bool{
	"logs": true, "crash-reports": true, "debug": true, "cache": true, "libraries": true, "versions": true,
	".fabric": true, ".mixin.out": true, ".console_history": true,
	"run.bat": true, "run.sh": true, "instance.json": true, "user_jvm_args.txt": true,
	"usercache.json": true, "version_history.json": true, "session.lock": true,
	"未解析模组清单.txt": true, "导入待决清单.txt": true,
	// MineDeck 自己的文件：接手的人那边按他的电脑重新生成（见 inst/control.go）
	"instance.json.bak": true, "instance.json.tmp": true, "run.before-minedeck.bat": true, "run.before-minedeck.sh": true,
	"log4j2_112-116.xml": true, "log4j2_17-111.xml": true, "gameai.json": true, "gameai-state.json": true, ".minedeck": true,
	"log4j2_112-116_craftbukkit.xml": true, "log4j2_17-111_craftbukkit.xml": true,
	inst.CreatingMarker: true,
}

// leftOut 实例根目录下没进包、也说不上是可以重新生成的东西（目录名后面带 /）。
// 交接包按清单收文件，清单之外的东西不会自己跟过去：列出来写进任务日志和剔除清单，
// 交的人和接的人都看得见，要的话手动拷一份。
func leftOut(dir string, packed []packFile, launchTarget string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	have := map[string]bool{}
	for _, f := range packed {
		have[strings.ToLower(firstSeg(f.rel))] = true
	}
	var out []string
	for _, e := range ents {
		name := e.Name()
		low := strings.ToLower(name)
		if have[low] || regenerable[low] {
			continue
		}
		if !e.IsDir() {
			// 安装器日志这类不提；核心的 jar 瘦身模式不带（导入时重新下载）也不提。
			// 别的 jar 要提：比如外置登录用的 authlib-injector，交接包不带它，启动参数里对它的引用也不带，
			// 不说一声的话对方导入以后玩家登不进来，两边都不知道为什么。
			ext := filepath.Ext(low)
			if ext == ".log" || ext == ".lck" || (ext == ".jar" && coreJar(low, launchTarget)) {
				continue
			}
		} else {
			// 空文件夹不提：Forge 一装好就有空的 defaultconfigs，没装模组的服 mods 也是空的，里面没有东西可带，
			// 提了只会让人以为丢了什么。
			if !hasRegularFile(filepath.Join(dir, name)) {
				continue
			}
			name += "/"
		}
		out = append(out, name)
	}
	return out
}

// hasRegularFile 这个文件夹里（含子文件夹）有没有至少一个普通文件。读不了的当作有：宁可多提一句，不漏提。
func hasRegularFile(dir string) bool {
	found := false
	err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found || err != nil
}

// coreJar 根目录下的这个 jar（小写文件名）是不是服务端核心自己的：启动用的那个、原版服务端、Fabric 的启动器、安装器。
func coreJar(low, launchTarget string) bool {
	if rest, ok := strings.CutPrefix(launchTarget, "jar:"); ok && strings.EqualFold(rest, low) {
		return true
	}
	return low == "server.jar" || strings.HasPrefix(low, "minecraft_server") || strings.HasPrefix(low, "fabric-server-launch") ||
		strings.HasSuffix(low, "-installer.jar") || strings.HasPrefix(low, "forge-") || strings.HasPrefix(low, "neoforge-")
}

// runExport 收集清单、打包、落到目标目录，返回交接包的最终路径。
func runExport(ctx context.Context, t *tasks.Task, i *inst.Instance, full bool, mode, destDir string) (string, error) {
	// 交接包要完整一致：打包期间服务器又开起来的话，世界边写边压会不完整
	if i.Status() != "stopped" {
		return "", fmt.Errorf("交接前请先停止服务器（运行中打包会不完整）")
	}
	mf := &Manifest{
		FormatVersion:   FormatVersion,
		Mode:            mode,
		MineDeckVersion: app.Version,
		ExportedAt:      time.Now(),
		Instance:        i.SettingsSnapshot(),
		Core:            CoreRef{Core: i.Core, MC: i.MC, Build: i.Build, Kind: string(mcsrc.KindOf(i.Core))},
		Full:            full,
	}
	// java.exe 的完整路径不进清单：那是这台电脑上的位置（常带着 Windows 用户名），对接手的人没用，
	// 导入时按 javaMajor 在对方电脑上重新找或下载。
	mf.Instance.JavaPath = ""
	// 核心是不是 MineDeck 装的，按这台算好了写进清单（复核 R1-1）：MineDeck 自己新建的服务器没记过这一项，原样写的话，
	// 完整模式导入那边会把没记的当成「不是这台 MineDeck 装的」（那条规矩是给老版本导出的包留的）
	foreign := inst.CoreForeignOf(mf.Instance)
	mf.Instance.CoreForeign = &foreign

	// ---- 步骤 0：收集清单 ----
	t.StartStep(0)
	t.Logf("含世界、配置、模组与名单（logs、崩溃报告与锁定文件不进包）")
	if full {
		t.Logf("完整模式：核心启动文件一并带走")
	}
	var files []packFile
	var worldBytes int64
	added := map[string]os.FileInfo{} // 已经看过的路径（winname.Fold：不分大小写）→ 第一次看到的那个文件
	var badNames []string             // 名字在别的 Windows 上写不出原样、没打进包的
	var caseDups []string             // 和看过的只差大小写、却是另一个文件的，没打进包
	add := func(rel, abs string, st os.FileInfo, mod *modinfo.Mod) {
		// 同一个文件不重复打（完整模式 LaunchTarget 与 server.jar 常是同一个）。按 Windows 的规矩不分大小写：
		// 启动 jar 叫 Server.jar 时，它和 server.jar 是同一个文件，以前会打进去两份。
		// 只差大小写、却真是两个文件的（开了「区分大小写」的文件夹里才有），在别的 Windows 上放不到一起，
		// 只带先看到的那个，另一个写进剔除清单和日志，不悄悄丢掉
		k := winname.Fold(rel)
		if prev, ok := added[k]; ok {
			if !os.SameFile(prev, st) {
				caseDups = append(caseDups, filepath.ToSlash(rel))
			}
			return
		}
		added[k] = st // 名字不能用的也记下：同一个文件再碰到时不再记一遍
		// 名字在别的 Windows 上写不出原样的（CON.txt 这类：Windows 11 上能建，老一些的 Windows 上是设备）不打进包，
		// 导入那边会把它当可疑路径、整包拒绝（v3.1.0 正式版前检查 C-2e）
		if !winname.PathOK(filepath.ToSlash(rel)) {
			badNames = append(badNames, filepath.ToSlash(rel))
			return
		}
		files = append(files, packFile{rel: rel, abs: abs, size: st.Size(), mod: mod})
		mf.Counts.Files++
		mf.Counts.Bytes += st.Size()
	}
	walk := func(rootRel string, into *int64, meta map[string]modinfo.Mod) error {
		root := filepath.Join(i.Dir, rootRel)
		return filepath.Walk(root, func(p string, st os.FileInfo, err error) error {
			if err != nil {
				if os.IsNotExist(err) && p == root {
					return nil // 这个目录本来就没有
				}
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			// 只打普通文件：Walk 不跟符号链接，这里再把目录、链接和特殊文件一并排掉，
			// 免得实例目录里植根链接把别的位置吃进包
			if st.IsDir() || !st.Mode().IsRegular() || st.Name() == "session.lock" {
				return nil
			}
			rel, err := filepath.Rel(i.Dir, p)
			if err != nil {
				return err
			}
			if inst.IsControlFile(rel) {
				return nil // MineDeck 自己的文件（和自家模组之间的令牌等）不出这台电脑，导入那边也不认
			}
			var mod *modinfo.Mod
			if meta != nil {
				if mm, ok := meta[st.Name()]; ok {
					mod = &mm
				}
			}
			if into != nil {
				*into += st.Size()
			}
			add(rel, p, st, mod)
			return nil
		})
	}
	worlds, err := i.WorldDirsStrict()
	if err != nil {
		return "", err
	}
	for _, w := range worlds {
		if err := walk(w, &worldBytes, nil); err != nil {
			return "", fmt.Errorf("清点世界文件夹失败: %w", err)
		}
	}
	// level-name 之外的世界（Multiverse 这类多世界插件建的大厅、资源世界）：根目录下带 level.dat 的文件夹都是世界
	if ents, err := os.ReadDir(i.Dir); err == nil {
		known := map[string]bool{}
		for _, w := range worlds {
			known[strings.ToLower(filepath.Clean(w))] = true
		}
		for _, e := range ents {
			if !e.IsDir() || known[strings.ToLower(e.Name())] {
				continue
			}
			if _, err := os.Stat(filepath.Join(i.Dir, e.Name(), "level.dat")); err != nil {
				continue
			}
			if err := walk(e.Name(), &worldBytes, nil); err != nil {
				return "", fmt.Errorf("清点世界文件夹失败: %w", err)
			}
			t.Logf("另一个世界 %s 也一起带上", e.Name())
		}
	}
	mf.WorldBytes = worldBytes

	// mods / plugins 的 modinfo 元数据（清单的 id / 名称 / 版本 / 加载器）
	modMeta := map[string]map[string]modinfo.Mod{}
	for _, d := range []string{"mods", "plugins"} {
		mods, err := modinfo.ReadDir(filepath.Join(i.Dir, d))
		if err != nil {
			continue
		}
		if len(mods) == 0 {
			continue
		}
		m := map[string]modinfo.Mod{}
		for _, mm := range mods {
			m[mm.File] = mm
		}
		modMeta[d] = m
		if d == "mods" {
			t.Logf("模组 %d 个", len(mods))
		} else {
			t.Logf("插件 %d 个", len(mods))
		}
	}
	for _, d := range slimDirs {
		if err := walk(d, nil, modMeta[d]); err != nil {
			return "", err
		}
	}
	for _, f := range slimFiles {
		p := filepath.Join(i.Dir, f)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			add(f, p, st, nil)
		}
	}
	if full {
		// 启动目标 jar（jar:xxx 这类根目录文件）以及老 Forge 的预置原版 jar
		var carried []string
		if rest, ok := strings.CutPrefix(i.LaunchTarget, "jar:"); ok {
			carried = append(carried, rest)
		}
		carried = append(carried, "server.jar")
		for _, rel := range carried {
			p := filepath.Join(i.Dir, filepath.FromSlash(rel))
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				add(filepath.ToSlash(rel), p, st, nil)
			}
		}
		// 模式只用在服务器文件夹里面：整条路径进了模式，文件夹名里的方括号（「[1.20.1]机械动力」）会被当成通配符，一个也找不到。
		// 读不了的当作没有（同上面这几个文件）；报错只会是模式写坏了
		ms, err := fs.Glob(os.DirFS(i.Dir), "minecraft_server*.jar")
		if err != nil {
			return "", err
		}
		for _, r := range ms {
			p := filepath.Join(i.Dir, r)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				add(r, p, st, nil)
			}
		}
		if err := walk("libraries", nil, nil); err != nil {
			return "", err
		}
		if st, err := os.Stat(filepath.Join(i.Dir, "fabric-server-launcher.properties")); err == nil && !st.IsDir() {
			add("fabric-server-launcher.properties", filepath.Join(i.Dir, "fabric-server-launcher.properties"), st, nil)
		}
	}
	// 剔除清单（导入向导给接手的人看）
	mf.Excluded = []string{
		"logs（日志可能含玩家 IP，不进包）",
		"crash-reports（崩溃报告）",
		"session.lock（世界锁定文件）",
	}
	if len(badNames) > 0 {
		list := shortList(badNames, 12)
		mf.Excluded = append(mf.Excluded, "名字在别的 Windows 上不能用的文件（设备名这类），没有进包："+list)
		t.Logf("这些文件的名字在别的 Windows 上不能用（设备名这类），没有打进包，要的话改个名字再导出：%s", list)
	}
	if len(caseDups) > 0 {
		list := shortList(caseDups, 12)
		mf.Excluded = append(mf.Excluded, "和别的文件只差大小写的文件（Windows 上放不到一起），没有进包："+list)
		t.Logf("这些文件和包里别的文件只差大小写，在 Windows 上放不到一起，没有打进包，要的话改个名字再导出：%s", list)
	}
	if !full {
		mf.Excluded = append(mf.Excluded, "服务端核心（导入时自动重新下载）")
	}
	if left := leftOut(i.Dir, files, i.LaunchTarget); len(left) > 0 {
		shown := left
		if len(shown) > 30 {
			shown = append(append([]string{}, left[:30]...), fmt.Sprintf("…等 %d 项", len(left)))
		}
		list := strings.Join(shown, "、")
		mf.Excluded = append(mf.Excluded, "服务器文件夹里的这些不在交接范围内，没有进包："+list)
		t.Logf("⚠ 这些没有进包（交接包只带世界、配置、模组和名单），对方需要的话请另外拷给他：%s", list)
	}
	// 整合包导入时没装上的文件：清单（.minedeck/import-pending.json 和那份 txt）是这台电脑上的记录、是控制文件，不进包——
	// 对方导入时控制文件本来就不收，读回来也只是一份不可信的文字。缺的文件本来就不在这台服务器上、包里也没有，
	// 所以说一声：交的人可以先在详情页处理完再导出，接手的人在剔除清单里看得到少了哪几个
	if v, err := i.ImportPendingFiles(); err == nil && len(v.Pending)+len(v.Skipped) > 0 {
		var names []string
		for _, it := range append(append([]tasks.PendingItem{}, v.Pending...), v.Skipped...) {
			names = append(names, it.Path)
		}
		list := shortList(names, 12)
		mf.Excluded = append(mf.Excluded, fmt.Sprintf("导入整合包时没装上的 %d 个文件（原来这台服务器上就没有）：%s", len(names), list))
		t.Logf("⚠ 这台服务器导入整合包时有 %d 个文件没装上，交接包里也没有它们：%s。要的话先在这台服务器的详情页处理完再导出，或者告诉接手的人自己补", len(names), list)
	}
	t.Logf("待打包 %d 个文件、%s", mf.Counts.Files, fmtBytes(mf.Counts.Bytes))

	// ---- 步骤 1：打包（先写缓存目录的 .part，成功再挪到目标目录；失败了清掉，随时可以重来） ----
	t.StartStep(1)
	name := ExportName(i.Name, time.Now())
	// .part 带任务号：同一秒里并发导出同名的两个实例也不会写进同一个文件
	part := filepath.Join(app.CacheDir, "transfer", fmt.Sprintf("%s-%s.part", name, t.ID()))
	if err := os.MkdirAll(filepath.Dir(part), 0o755); err != nil {
		return "", err
	}
	defer os.Remove(part)
	// 进度两维：字节为主（progress 每个文件都报），文件数隔一批换一次 label
	if err := writePack(ctx, part, files, mf, t.ProgressWith("打包交接包", tasks.Progress{Kind: "other", ItemID: "packFiles", HideLabel: true}),
		func(n int, done, total int64) {
			detail := fmt.Sprintf("已 %d 个文件", n)
			t.ProgressWith("打包交接包（"+detail+"）", tasks.Progress{Kind: "other", ItemID: "packFiles", Detail: detail})(done, total)
		}); err != nil {
		return "", err
	}

	// ---- 步骤 2：收尾，落到目标目录（目标已有同名就不覆盖，换一个名字） ----
	t.StartStep(2)
	final := filepath.Join(destDir, name)
	if err := placeFile(ctx, part, final); err != nil {
		if !os.IsExist(err) {
			return "", err
		}
		final = filepath.Join(destDir, fmt.Sprintf("%s-%d.mdpack", strings.TrimSuffix(name, ".mdpack"), time.Now().UnixNano()))
		if err := placeFile(ctx, part, final); err != nil {
			return "", err
		}
	}
	st, err := os.Stat(final)
	if err != nil {
		return "", err
	}
	t.Logf("交接包大小：%s（含世界 %s）", fmtBytes(st.Size()), fmtBytes(mf.WorldBytes))
	t.Logf("把整个文件发给接手的人，对方在「新建服务器」页选「交接包」导入即可")
	return final, nil
}

// placeFile 把打包好的 .part 挪到 final（不覆盖已有文件）：同目录改名；跨盘退回
// 独占创建的流式拷贝（目标已存在报 os.IsExist，由调用方换名重试）。
func placeFile(ctx context.Context, part, final string) error {
	if err := os.Rename(part, final); err == nil {
		return nil
	}
	in, err := os.Open(part)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	lease, err := diskguard.Acquire(ctx, final, diskguard.Options{Need: st.Size(), AllowUnknown: true})
	if err != nil {
		return err
	}
	defer lease.Close()
	out, err := os.OpenFile(final, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, cerr := io.Copy(lease.Writer(out), in)
	if werr := out.Close(); cerr == nil {
		cerr = werr
	}
	if cerr != nil {
		os.Remove(final) // 拷一半的不能留
		return cerr
	}
	return nil
}

// firstSeg 相对路径的第一段目录名（斜杠或反斜杠）。
func firstSeg(rel string) string {
	s := strings.ReplaceAll(rel, "\\", "/")
	if i := strings.Index(s, "/"); i >= 0 {
		return s[:i]
	}
	return s
}

// fmtBytes 人类可读的文件大小（任务日志用，和前端 fmtBytes 一套口径）。
func fmtBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func newExportTask(m *inst.Manager, i *inst.Instance) (*tasks.Task, context.Context) {
	return m.Tasks.NewWithInfo(fmt.Sprintf("导出交接包 %s（%s %s）", i.Name, i.Core, i.MC), exportSteps, tasks.Info{
		Kind: "transfer-out", Inst: i.Name, Core: string(i.Core), MC: i.MC,
		StepIDs: []string{"collectFiles", "packFiles", "finish"},
	})
}
