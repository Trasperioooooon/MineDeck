package inst

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"

	"minedeck/internal/atomicfile"
	"minedeck/internal/tasks"
)

// CraftBukkit 系（Spigot、1.11.2 及以前的 Paper）用的 log4shell 防护配置（A02，按 C01 的改法，2026-12-05 作者定）。
//
// Mojang 给 1.7 ~ 1.16.5 的两份日志配置是照原版服务端写的。CraftBukkit 系起来以后会把 Console 类型的输出端摘掉，
// 改从名叫 TerminalConsole 的队列里取日志往控制台写（见 log4j_bundled.go 开头）；官方那两份里没有这个队列，套上以后
// 控制台没有输出，MineDeck 认不出启动完成，状态一直停在「启动中」，手动备份、定时备份、定时命令都跟着做不成。
// Spigot 自带的配置本来防得住，可老构建的 Paper 自带的防不住，拿到手的 jar 又看不出是哪一年构建的，所以照旧要套，
// 只是这类服务端改套下面两份 MineDeck 自带的：
//
//   - 内容就是 Mojang 给这段版本的那份官方配置，多一个 TerminalConsole 队列；112-116 那份另加 packages="com.mojang.util"
//     （队列这种输出端在这个包里，官方那份没写，1.12 起的服务端找不到它，启动时报两行 ERROR）。防护的写法和官方的一样：
//     17-111 按正则丢掉带 ${ 的消息，112-116 用 %msg{nolookups}。测试里核对过，去掉这几处以后和官方那份一字不差。
//   - 2026-12-05 在真服务端上试过：Spigot 1.8.8、1.12.2、1.16.5，Paper 1.8.8-443、1.11.2-1104（log4j 没修过的老构建，
//     用自己的配置时 ${jndi:…} 会连出去），Paper 1.8.8-445、1.11.2-1106 套上以后控制台照常有输出，${jndi:…} 不会连出去；
//     原版和带 TerminalConsoleAppender 的 Paper 1.12.2 套上也照常（用不着给它们套，只是确认套错了也没有坏处）。
//   - 不用下载，写进服务器文件夹就能用：已经建好的服务器开服时当场换上，这一次启动就生效。
//   - 文件名是 MineDeck 自己起的，内容也由 MineDeck 定：不在、内容不一样（被改过，或者以后的版本改了内容）就整份重写，
//     不走官方配置「同名不同内容不覆盖、不引用」那条路（见 log4jXMLOnDisk）。
//
// 哪台服务器套哪一份由 log4jWantXML 定，新建、接管、导入、交接包（addLog4jFlags）、保存参数（log4jFlagsFor）和
// 已经建好的服务器的整理（log4j_migrate.go）都按它。
const (
	log4jXMLCB      = "log4j2_112-116_craftbukkit.xml" // 1.12 ~ 1.16.5 的 CraftBukkit 系用
	log4jConfigCB   = log4jConfigKey + log4jXMLCB
	log4jXML17CB    = "log4j2_17-111_craftbukkit.xml" // 1.7 ~ 1.11.2 的 CraftBukkit 系用
	log4jConfig17CB = log4jConfigKey + log4jXML17CB
)

// craftBukkitLog4jBody 两份自带配置的内容（换行是 LF，和官方的一样；写在代码里，不随检出时的换行设置变）。
var craftBukkitLog4jBody = map[string]string{
	log4jXML17CB: `<?xml version="1.0" encoding="UTF-8"?>
<!-- MineDeck 写的 log4shell 防护配置，给 1.7 ~ 1.11.2 的 Spigot、老构建的 Paper 这类 CraftBukkit 系服务端用。
     内容是 Mojang 给这段版本的官方配置 log4j2_17-111.xml，只多了一个名叫 TerminalConsole 的队列：
     这类服务端起来以后会摘掉 Console 输出，改从这个队列取日志写到控制台，官方那份里没有它，套上就看不到输出。
     MineDeck 每次启动这台服务器之前会核对这份文件，内容不一样就换回原样。 -->
<Configuration status="WARN" packages="com.mojang.util">
    <Appenders>
        <Console name="SysOut" target="SYSTEM_OUT">
            <PatternLayout pattern="[%d{HH:mm:ss}] [%t/%level]: %msg%n" />
        </Console>
        <Queue name="ServerGuiConsole">
            <PatternLayout pattern="[%d{HH:mm:ss} %level]: %msg%n" />
        </Queue>
        <Queue name="TerminalConsole">
            <PatternLayout pattern="[%d{HH:mm:ss} %level]: %msg%n" />
        </Queue>
        <RollingRandomAccessFile name="File" fileName="logs/latest.log" filePattern="logs/%d{yyyy-MM-dd}-%i.log.gz">
            <PatternLayout pattern="[%d{HH:mm:ss}] [%t/%level]: %msg%n" />
            <Policies>
                <TimeBasedTriggeringPolicy />
                <OnStartupTriggeringPolicy />
            </Policies>
        </RollingRandomAccessFile>
    </Appenders>
    <Loggers>
        <Root level="info">
            <filters>
                <MarkerFilter marker="NETWORK_PACKETS" onMatch="DENY" onMismatch="NEUTRAL" />
                <RegexFilter regex="(?s).*\$\{[^}]*\}.*" onMatch="DENY" onMismatch="NEUTRAL"/>
            </filters>
            <AppenderRef ref="SysOut"/>
            <AppenderRef ref="File"/>
            <AppenderRef ref="ServerGuiConsole"/>
            <AppenderRef ref="TerminalConsole"/>
        </Root>
    </Loggers>
</Configuration>`,
	log4jXMLCB: `<?xml version="1.0" encoding="UTF-8"?>
<!-- MineDeck 写的 log4shell 防护配置，给 1.12 ~ 1.16.5 的 Spigot 这类 CraftBukkit 系服务端用。
     内容是 Mojang 给这段版本的官方配置 log4j2_112-116.xml，多了两处：一个名叫 TerminalConsole 的队列
     （这类服务端起来以后会摘掉 Console 输出，改从这个队列取日志写到控制台，官方那份里没有它，套上就看不到输出），
     和 packages="com.mojang.util"（队列这种输出端在这个包里，官方那份没写，1.12 起就找不到它）。
     MineDeck 每次启动这台服务器之前会核对这份文件，内容不一样就换回原样。 -->
<Configuration status="WARN" packages="com.mojang.util">
    <Appenders>
        <Console name="SysOut" target="SYSTEM_OUT">
            <PatternLayout pattern="[%d{HH:mm:ss}] [%t/%level]: %msg{nolookups}%n" />
        </Console>
        <Queue name="ServerGuiConsole">
            <PatternLayout pattern="[%d{HH:mm:ss} %level]: %msg{nolookups}%n" />
        </Queue>
        <Queue name="TerminalConsole">
            <PatternLayout pattern="[%d{HH:mm:ss} %level]: %msg{nolookups}%n" />
        </Queue>
        <RollingRandomAccessFile name="File" fileName="logs/latest.log" filePattern="logs/%d{yyyy-MM-dd}-%i.log.gz">
            <PatternLayout pattern="[%d{HH:mm:ss}] [%t/%level]: %msg{nolookups}%n" />
            <Policies>
                <TimeBasedTriggeringPolicy />
                <OnStartupTriggeringPolicy />
            </Policies>
        </RollingRandomAccessFile>
    </Appenders>
    <Loggers>
        <Root level="info">
            <filters>
                <MarkerFilter marker="NETWORK_PACKETS" onMatch="DENY" onMismatch="NEUTRAL" />
            </filters>
            <AppenderRef ref="SysOut"/>
            <AppenderRef ref="File"/>
            <AppenderRef ref="ServerGuiConsole"/>
            <AppenderRef ref="TerminalConsole"/>
        </Root>
    </Loggers>
</Configuration>
`,
}

// craftBukkitLog4jSHA1 两份自带配置的 SHA-1，按上面的内容算：核对服务器文件夹里那份是不是原样（log4jXMLOnDisk）。
var craftBukkitLog4jSHA1 = func() map[string]string {
	out := make(map[string]string, len(craftBukkitLog4jBody))
	for name, body := range craftBukkitLog4jBody {
		sum := sha1.Sum([]byte(body))
		out[name] = hex.EncodeToString(sum[:])
	}
	return out
}()

// ourLog4jConfigs MineDeck 自己加的四条日志配置引用：官方两份、自带两份。
var ourLog4jConfigs = []string{log4jConfig, log4jConfig17, log4jConfigCB, log4jConfig17CB}

// isOurLog4jConfig 这条 JVM 参数是不是 MineDeck 自己加的日志配置引用。
func isOurLog4jConfig(arg string) bool { return slices.Contains(ourLog4jConfigs, arg) }

// isCraftBukkitXML name 是不是自带的那两份之一。
func isCraftBukkitXML(name string) bool {
	_, ok := craftBukkitLog4jBody[name]
	return ok
}

// craftBukkitXML 按版本该用的官方配置（log4jXML、log4jXML17）对应的那份自带配置；别的回空串。
func craftBukkitXML(mojang string) string {
	switch mojang {
	case log4jXML:
		return log4jXMLCB
	case log4jXML17:
		return log4jXML17CB
	}
	return ""
}

// log4jKnownSHA1 MineDeck 认得的一份日志配置应有的 SHA-1：官方的两份见 log4jXMLSHA1，自带的两份按内容算。
func log4jKnownSHA1(name string) (string, bool) {
	if sum, ok := craftBukkitLog4jSHA1[name]; ok {
		return sum, true
	}
	sum, ok := log4jXMLSHA1[name]
	return sum, ok
}

// log4jWantXML 1.7 ~ 1.16.5 的服务器该引用哪份日志配置。mojang 是按版本该用的那份官方配置（log4jPlan 给的，"" 是这个版本用不着）。
//   - 服务端自带的 log4j 看得出修过了：哪份都不要（""）；
//   - CraftBukkit 系、不带 TerminalConsoleAppender（jar.quiet）：自带的那份；
//   - 启动的是 paperclip、它生成的服务端还核对不了，版本又在 1.12 以前：也是自带的那份。这段版本的 Paper 都是上一条那一类
//     （2026-12-05 看过最新构建 1.8.8-445、1.11.2-1106 生成的服务端，都没带 TerminalConsoleAppender），新建的老 Paper
//     第一次开服时 paperclip 还没生成过服务端，套官方那份的话这第一次就没有输出；
//   - 别的（原版、Forge、带 TerminalConsoleAppender 的 Paper、看不出来的）：照旧官方那份。
func log4jWantXML(mojang string, jar log4jJarView) string {
	switch {
	case mojang == "" || jar.fixed:
		return ""
	case jar.quiet || (jar.clipPending && mojang == log4jXML17):
		return craftBukkitXML(mojang)
	}
	return mojang
}

// writeCraftBukkitLog4jXML 把自带的那份放进服务器文件夹：已经是原样的不动；不在、内容不一样的整份重写
// （先写临时文件再一步换上去，任何时候都不会是半份；文件是 MineDeck 自己的，见本文件开头）。
func writeCraftBukkitLog4jXML(dir, name string) error {
	body, ok := craftBukkitLog4jBody[name]
	if !ok {
		return fmt.Errorf("没有 %s 这份自带的日志配置", name)
	}
	dest := filepath.Join(dir, name)
	unlock := atomicfile.LockPath(dest)
	defer unlock()
	if _, same := log4jXMLOnDisk(dir, name); same {
		return nil
	}
	return atomicfile.Write(dest, []byte(body), 0o644)
}

// addCraftBukkitLog4j 新建、接管、导入、交接包给 CraftBukkit 系的服务器套上自带的那份（addLog4jFlags 里分出来的一支）：
// 先把文件写好，写成了才加引用（引用一个不存在的配置文件，log4j 会退回只输出 ERROR 的默认配置）。
func addCraftBukkitLog4j(t *tasks.Task, i *Instance, name string) {
	if err := writeCraftBukkitLog4jXML(i.Dir, name); err != nil {
		t.Logf("log4j 防护配置没写进服务器文件夹（%v）。服务器照样能开，但 %s 只靠这份配置防 log4shell，现在等于没防，先别让不认识的人进服", err, i.MC)
		return
	}
	i.ExtraJVM = append(i.ExtraJVM, log4jConfigKey+name)
	t.Logf("已启用 log4shell 漏洞缓解（%s：Mojang 官方方案，另带着 Spigot 这类服务端往控制台写日志用的队列）", name)
}

// craftBukkitFixNote 已经建好的服务器换上、补上自带的那份以后说的那一句（不带 [MineDeck] 前缀）。when 是什么时候生效。
func craftBukkitFixNote(mc string, fix log4jFix, xml, when string) string {
	if fix == log4jFixAdd {
		return fmt.Sprintf("log4shell 防护补上了 MineDeck 自带的日志配置（%s）：这台 %s 的服务器原来的启动参数里没有日志配置，等于没防。"+
			"这份和 Mojang 给这段版本的官方配置防护一样，另带着 Spigot 这类服务端往控制台写日志用的队列，套上以后控制台照常有输出。%s", xml, mc, when)
	}
	return fmt.Sprintf("log4shell 防护换成了 MineDeck 自带的日志配置（%s）：这台服务器是 Spigot 这类服务端，原来套的 Mojang 那份里"+
		"没有它往控制台写日志用的队列，套着的时候控制台没有输出、MineDeck 一直显示启动中。自带的这份防护和 Mojang 的一样，只多了这个队列。%s", xml, when)
}

// craftBukkitFixNowLocked 开服前当场换上、补上自带的那份（不用下载），这一次启动就生效。调用方拿着 procMu。
// 先写文件、再改参数：文件写不成什么都不动，照旧启动，控制台说清楚。
func (m *Manager) craftBukkitFixNowLocked(i *Instance, fix log4jFix, xml string, jar log4jJarView) {
	if err := writeCraftBukkitLog4jXML(i.Dir, xml); err != nil {
		i.Console.Append(fmt.Sprintf("[MineDeck] ⚠ log4shell 防护：MineDeck 自带的日志配置（%s）没能写进服务器文件夹（%v），启动参数没有改。"+
			"这次照旧启动；看看服务器文件夹是不是设成了只读、被别的程序占着，下次启动时会再试", xml, err))
		return
	}
	changed, err := m.applyLog4jFixLocked(i, fix, xml, jar)
	switch {
	case changed:
		i.Console.Append("[MineDeck] " + craftBukkitFixNote(i.MC, fix, xml, "这次启动就生效") + runBatNote(err))
	case err != nil && fix == log4jFixAdd: // 参数改回了原样：这一次启动不带任何日志配置
		i.Console.Append(fmt.Sprintf("[MineDeck] ⚠ log4shell 防护：要补上 MineDeck 自带的日志配置（%s），可这台服务器的设置文件（instance.json）写不进去（%v）。"+
			"这次照旧启动，补上之前先别让不认识的人进服；看看服务器文件夹是不是设成了只读、被别的程序占着，下次启动时会再试", xml, err))
	case err != nil:
		i.Console.Append(fmt.Sprintf("[MineDeck] ⚠ log4shell 防护：要换成 MineDeck 自带的日志配置（%s），可这台服务器的设置文件（instance.json）写不进去（%v）。"+
			"这次照旧启动；看看服务器文件夹是不是设成了只读、被别的程序占着，下次启动时会再试", xml, err))
	}
}

// ensureCraftBukkitLog4jLocked 开服前：启动参数引用着自带的那份的，确认服务器文件夹里那份还是原样（不在、被改过就重写）。
// 引用一个不存在的配置文件，log4j 会退回只输出 ERROR 的默认配置，控制台又没输出了。调用方拿着 procMu。
func ensureCraftBukkitLog4jLocked(i *Instance) {
	for _, name := range []string{log4jXMLCB, log4jXML17CB} {
		if !slices.Contains(i.ExtraJVM, log4jConfigKey+name) {
			continue
		}
		if _, same := log4jXMLOnDisk(i.Dir, name); same {
			continue
		}
		if err := writeCraftBukkitLog4jXML(i.Dir, name); err != nil {
			i.Console.Append(fmt.Sprintf("[MineDeck] ⚠ log4shell 防护：启动参数引用着 MineDeck 自带的日志配置（%s），可服务器文件夹里的那份不在了或者被改过，"+
				"又没能重写（%v）。这次照旧启动，控制台可能没有输出；看看服务器文件夹是不是设成了只读、被别的程序占着", name, err))
			continue
		}
		i.Console.Append(fmt.Sprintf("[MineDeck] log4shell 防护：服务器文件夹里 MineDeck 自带的日志配置（%s）不在了或者被改过，已经换回原样", name))
	}
}

// restoreCraftBukkitLog4j 整合包导入收尾（restoreLog4jXML）：引用着自带的那份的，确认文件还是原样。
func restoreCraftBukkitLog4j(t *tasks.Task, i *Instance) {
	args := i.ExtraJVMSnapshot()
	for _, name := range []string{log4jXMLCB, log4jXML17CB} {
		if !slices.Contains(args, log4jConfigKey+name) {
			continue
		}
		if err := writeCraftBukkitLog4jXML(i.Dir, name); err != nil {
			t.Logf("⚠ 没能确认 log4j 防护配置是 MineDeck 自带的那一份（%v）。可以删掉服务器文件夹里的 %s 再启动一次，开服前会重写", err, name)
		}
	}
}
