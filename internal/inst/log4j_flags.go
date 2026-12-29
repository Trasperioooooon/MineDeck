package inst

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"minedeck/internal/dl"
	"minedeck/internal/mcsrc"
	"minedeck/internal/msg"
	"minedeck/internal/tasks"
)

// log4shell 缓解参数（Mojang 官方方案，见 minecraft.net 2021-12-10 的公告）：
//   - 1.18.1 起不用加；1.17 ~ 1.18 加 noLookups；
//   - 1.12 ~ 1.16.5 自带的 log4j 是 2.8.1，认不得 noLookups，靠 log4j2_112-116.xml（%msg{nolookups}）；
//   - 1.7 ~ 1.11.2 自带的是 2.0-beta9，%msg{nolookups} 也认不得，要另一份 log4j2_17-111.xml（按正则丢掉带 ${ 的消息）。
//     v3.2.0 以前这段也套 112-116 那份，等于没防（2026-11-17 用 1.8.9 原版服务端实测：照样连到 jndi 地址），换法见 log4j_migrate.go；
//   - 1.7 以前还没用 log4j，什么都不加。
//
// noLookups 对 1.7 ~ 1.16.5 不起作用，没有坏处，和以前一样带着：已经建好的服务器里都有它。
//
// 上面是按 Minecraft 版本分的。要套官方配置的那两段，再看一眼服务端 jar 自带的 log4j：看得出是修过的版本就不套
// （2021 年 12 月以后的 Paper 构建），判断不了的照旧套，见 log4j_bundled.go；CraftBukkit 系（Spigot、老构建的 Paper）套上
// Mojang 的配置控制台没有输出，改套 MineDeck 自带的那份（见 log4j_craftbukkit.go 的 log4jWantXML）。
// 新建、接管、导入、交接包（addLog4jFlags）、保存与预览参数（log4jFlagsFor）、程序启动后和启动服务器时的整理（log4j_migrate.go）都按这一条。
const (
	log4jNoLookups = "-Dlog4j2.formatMsgNoLookups=true"
	log4jXML       = "log4j2_112-116.xml" // 1.12 ~ 1.16.5 的官方配置，下载到实例目录
	log4jConfig    = "-Dlog4j.configurationFile=" + log4jXML
	log4jXML17     = "log4j2_17-111.xml" // 1.7 ~ 1.11.2 的官方配置
	log4jConfig17  = "-Dlog4j.configurationFile=" + log4jXML17
	log4jConfigKey = "-Dlog4j.configurationFile="
)

// log4jXMLSHA1 两份官方配置的 SHA-1，就是 Mojang 下载地址里的那一串。2026-11-17 照 minecraft.net 公告里的链接下载核对过。
var log4jXMLSHA1 = map[string]string{
	log4jXML:   "02937d122c86ce73319ef9975b58896fc1b491d1",
	log4jXML17: "4bb89a97a66f350bc9f73b3ca8509632682aea2e",
}

// log4jEras 各段版本要的防护，新的在前：不老于 from 的落在这一段。from 都是官方清单里有的版本号（清单里有「1.7」这一条）。
var log4jEras = []struct {
	from      string
	noLookups bool
	xml       string // 要哪份官方配置，"" 是不要
}{
	{"1.18.1", false, ""},
	{"1.17", true, ""},
	{"1.12", true, log4jXML},
	{"1.7", true, log4jXML17},
}

// log4jPlan 按 Mojang 的公告给出一个版本要的防护：加不加 noLookups、要哪份官方配置（"" 是不要）。
// newer(b) 回答这个版本是否不老于 b，它出错（判断不了）时原样返回。比 1.7 还老的什么都不要。
func log4jPlan(newer func(b string) (bool, error)) (noLookups bool, xml string, err error) {
	for _, e := range log4jEras {
		ge, err := newer(e.from)
		if err != nil {
			return false, "", err
		}
		if ge {
			return e.noLookups, e.xml, nil
		}
	}
	return false, "", nil
}

// log4jPlanCached 同 log4jPlan，只看本地清单、不联网（mcsrc.NewerOrEqualCached）。本地没有清单、或者清单里没有这个版本时 ok=false。
func log4jPlanCached(mc string) (noLookups bool, xml string, ok bool) {
	noLookups, xml, err := log4jPlan(func(b string) (bool, error) {
		if ge, ok := mcsrc.NewerOrEqualCached(mc, b); ok {
			return ge, nil
		}
		return false, errors.New("本地版本清单判断不了")
	})
	return noLookups, xml, err == nil
}

// applyLog4jMitigation 依据 Mojang 官方公告为老版本添加 log4shell 缓解。
// 官方清单里没有这个版本时和以前一样，按 1.12 ~ 1.16.5 加（接管、导入、交接包都先确认清单里有才调它）。
// 先看本地清单，分得出版本先后就不联网（各版本的先后不会变，见 mcsrc.NewerOrEqualCached）；分不出才去问官方的。
func applyLog4jMitigation(ctx context.Context, t *tasks.Task, i *Instance) error {
	if noLookups, xml, ok := log4jPlanCached(i.MC); ok {
		addLog4jFlags(ctx, t, i, noLookups, xml)
		return nil
	}
	known, err := mcsrc.KnownVersion(ctx, i.MC)
	if err != nil {
		return err
	}
	noLookups, xml := true, log4jXML
	if known {
		if noLookups, xml, err = log4jPlan(func(b string) (bool, error) { return mcsrc.NewerOrEqual(ctx, i.MC, b) }); err != nil {
			return err
		}
	}
	addLog4jFlags(ctx, t, i, noLookups, xml)
	return nil
}

// customLog4jConflictParts 文件夹里已有同名但内容不是官方的日志配置、MineDeck 没有套上官方配置也没替它加引用时的说明
// （接管 A26 与保存/预览启动设置 A25 共用）。
func customLog4jConflictParts(mc, xml string) (title, detail string) {
	title, body := log4jXMLConflictParts(mc, xml, log4jFixAdd)
	return title, body + fmt.Sprintf("；要用自己的，在「设置 → 启动与内存」里加上 %s%s", log4jConfigKey, xml)
}

// addLog4jFlags 往 i.ExtraJVM 里加上该有的参数。要官方配置的先下载，下载不成不加引用：引用一个不存在的配置文件，
// log4j 会退回只输出 ERROR 的默认配置，控制台和「启动完成」的判断都会失效。
// 服务端自带的 log4j 看得出是修过的（见 log4j_bundled.go），不套配置：用不着。CraftBukkit 系套 MineDeck 自带的那份（log4jWantXML），不用下载。
// 接管已有服务器时，如果文件夹里已经有同名但不是官方那份的日志配置，不替换、不加引用；旧记录里还没有这条引用时在接管结果和控制台说明（A26）。
func addLog4jFlags(ctx context.Context, t *tasks.Task, i *Instance, noLookups bool, xml string) {
	if noLookups {
		i.ExtraJVM = append(i.ExtraJVM, log4jNoLookups)
	}
	if xml == "" {
		return
	}
	jar := viewLog4jJar(i.Dir, i.LaunchTarget)
	if jar.fixed {
		t.LogMessage(msg.Sprintf("install.bundled", msg.Args{"log4jVersion": msg.ID(jar.ver), "configFile": xml}, "这个服务端自带的 log4j 是 %s，已经修过 log4shell，不用再套 Mojang 的日志配置（%s）", jar.ver, xml))
		return
	}
	if cb := log4jWantXML(xml, jar); cb != xml {
		addCraftBukkitLog4j(t, i, cb)
		return
	}
	if i.Adopted {
		if exists, official := log4jXMLOnDisk(i.Dir, xml); exists && !official {
			warnAdoptedCustomLog4j(t, i, xml)
			return
		}
	}
	if err := fetchLog4jXML(ctx, i.Dir, xml, dl.SwitchLogger(t, xml)); err != nil {
		t.LogMessage(msg.Sprintf("install.mitigationFailed", msg.Args{"error": msg.Cause(err), "version": msg.ID(i.MC)}, "log4j 防护配置没下载成（%v）。服务器照样能开，但 %s 只靠这份配置防 log4shell，现在等于没防，先别让不认识的人进服", err, i.MC))
		return
	}
	i.ExtraJVM = append(i.ExtraJVM, log4jConfigKey+xml)
	t.LogMessage(msg.Sprintf("install.mitigated", msg.Args{"configFile": xml}, "已启用 log4shell 漏洞缓解（Mojang 官方方案，%s）", xml))
}

// warnAdoptedCustomLog4j 接管服务器时目录里已有同名但非官方的日志配置，不覆盖、不强加引用，仅记录告警（A26）。
func warnAdoptedCustomLog4j(t *tasks.Task, i *Instance, xml string) {
	if slices.Contains(i.ExtraJVM, log4jConfigKey+xml) {
		return
	}
	title, detail := customLog4jConflictParts(i.MC, xml)
	full := title + "。" + detail
	t.Logf("⚠ %s", full)
	t.AddWarning(tasks.Warning{
		Kind:  "custom-log4j",
		Title: title,
		Note:  detail,
	})
	if i.Console != nil {
		i.Console.Append("[MineDeck] ⚠ " + full)
	}
}

// log4jObjects 两份官方配置的下载地址前缀，后面接 SHA-1 和文件名（是变量：测试里换成本机的假服务器）。
var log4jObjects = "https://launcher.mojang.com/v1/objects/"

type log4jSwitch = func(string, string, int64)

// fetchLog4jXML 把 Mojang 的一份日志配置（log4jXML 或 log4jXML17）放进实例目录。已经在、内容也对得上的不重新下载；
// 内容对不上的（被别的文件顶掉了）会重新下载。这份文件可能经镜像下载，按官方的 SHA-1 校验。
var fetchLog4jXML = func(ctx context.Context, dir, name string, onSwitch log4jSwitch) error { // 是变量：测试里换成不联网的
	sum, ok := log4jXMLSHA1[name]
	if !ok {
		return msg.Errorf("install.unknownConfig", msg.Args{"configFile": name}, "没有 %s 这份官方日志配置", name)
	}
	xmlURL := log4jObjects + sum + "/" + name
	return dl.Fetch(ctx, dl.Request{URLs: mcsrc.URLPair(xmlURL), Dest: filepath.Join(dir, name), MinSize: 100, SHA1: sum, OnSwitch: onSwitch}, nil)
}

// restoreLog4jXML 启动参数里引用着官方日志配置的实例，确认那份文件还是官方的（不是就重新下载）；引用着自带那份的确认是原样（restoreCraftBukkitLog4j）。
// 整合包导入收尾时调：覆盖目录和清单里的文件是在它下载好以后才写进来的。
func restoreLog4jXML(ctx context.Context, t *tasks.Task, i *Instance) {
	args := i.ExtraJVMSnapshot()
	for _, name := range []string{log4jXML, log4jXML17} {
		if !slices.Contains(args, log4jConfigKey+name) {
			continue
		}
		if err := fetchLog4jXML(ctx, i.Dir, name, dl.SwitchLogger(t, name)); err != nil {
			t.Logf("⚠ 没能确认 log4j 防护配置是官方的那一份（%v）。联网以后可以删掉服务器文件夹里的 %s 再重新导入", err, name)
		}
	}
	restoreCraftBukkitLog4j(t, i)
}

// checkLog4jJar 看服务端 jar 自带的 log4j 修没修过、是不是 CraftBukkit 系（同包测试里可换慢替身验证锁粒度）。
var checkLog4jJar = viewLog4jJar

// log4jFlagsFor 按设置副本与实例目录计算保存/预览 JVM 参数时须强制保留的 log4shell 缓解参数（不依赖 Instance 锁），
// 判定与 applyLog4jMitigation 一致；只读本地清单不联网（mcsrc.NewerOrEqualCached），判定不了版本时保守沿用已有参数，
// 服务端自带 log4j 修过或文件夹里放着同名但非官方的文件时不把引用放进强制保留列表，并后一种情况返回被跳过的配置文件名（A25 保存参数校验）。
func log4jFlagsFor(s Settings, dir string) (flags []string, skippedXML string) {
	if mcsrc.KindOf(s.Core) == mcsrc.KindProxy {
		return nil, "" // 代理端不运行 Minecraft 本体，创建时也不加
	}
	if noLookups, xml, ok := log4jPlanCached(s.MC); !ok {
		for _, a := range s.ExtraJVM {
			if IsLog4jFlag(a) {
				flags = append(flags, a)
			}
		}
	} else {
		if noLookups {
			flags = append(flags, log4jNoLookups)
		}
		if xml != "" {
			if want := log4jWantXML(xml, checkLog4jJar(dir, s.LaunchTarget)); want != "" {
				flags = append(flags, log4jConfigKey+want)
			}
		}
	}
	// 官方 xml 只在创建、接管、导入和换配置（log4j_migrate.go）时下载，自带的那份在这几处和开服前写：
	// 文件不在（当初下载失败 / 被删）就不强加引用——引用不存在的配置文件会令 log4j 退回只输出 ERROR 的默认配置；
	// 文件在但内容不是官方那份（A25 保存参数校验）也绝不强加引用，并记下文件名供结果说明（自带的那份开服前会整份重写，不用说明）。
	flags = slices.DeleteFunc(flags, func(a string) bool {
		name, ok := strings.CutPrefix(a, log4jConfigKey)
		if !ok {
			return false
		}
		exists, official := log4jXMLOnDisk(dir, name)
		if !official {
			if exists && !isCraftBukkitXML(name) {
				skippedXML = name
			}
			return true
		}
		return false
	})
	return flags, skippedXML
}

// completeExtraJVM 统一补齐保存、AI 确认卡片和界面预览要用的自定义 JVM 参数（A28，A25 保存参数校验）。
// 只读设置值副本与磁盘文件，不需要持 procMu。
func completeExtraJVM(s Settings, dir string, args []string) (effective []string, note string) {
	flags, skippedXML := log4jFlagsFor(s, dir)
	effective = withJVMFlags(args, flags)
	if skippedXML != "" && !slices.Contains(effective, log4jConfigKey+skippedXML) {
		title, detail := customLog4jConflictParts(s.MC, skippedXML)
		note = title + "。" + detail
	}
	return effective, note
}

// withJVMFlags 返回 args 的副本，并令 flags 中每个参数恰好出现一次且即为生效值：同名系统属性的其他取值与重复项
// 一律剔除（JVM 对重复的 -D 取最后一个，残留的其他取值可能覆盖缓解），缺失的追加到末尾；其余参数原样保留。
func withJVMFlags(args, flags []string) []string {
	want := make(map[string]string, len(flags)) // 属性名（"=" 之前）→ 须保留的完整参数
	for _, f := range flags {
		k, _, _ := strings.Cut(f, "=")
		want[k] = f
	}
	out := make([]string, 0, len(args)+len(flags))
	kept := make(map[string]bool, len(flags))
	for _, a := range args {
		k, _, _ := strings.Cut(a, "=")
		if f, ok := want[k]; ok {
			if a != f || kept[f] {
				continue
			}
			kept[f] = true
		}
		out = append(out, a)
	}
	for _, f := range flags {
		if !kept[f] {
			out = append(out, f)
			kept[f] = true
		}
	}
	return out
}
