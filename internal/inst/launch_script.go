package inst

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"minedeck/internal/atomicfile"
)

// consoleUTF8 让服务器的控制台输出（MineDeck 从管道里读）一律是 UTF-8。Java 17 及以前 System.out 跟着 file.encoding 走；
// Java 18 起 file.encoding 本来就是 UTF-8，System.out 却按 stdout.encoding，没设时用系统编码（中文 Windows 上是 GBK，
// 英文 Windows 上是 cp1252：中文全变成「?」）。GBK 的输出有时恰好也是合法的 UTF-8（比如「@小木 停」），MineDeck 按 UTF-8
// 解出来就是乱码，游戏内 AI 认不出聊天里的伙伴名字。旧版 Java 不认 stdout.encoding，原样忽略。
// 实例的控制台编码手动选了 GBK 时不加这两个：用户认定输出是 GBK（v2.6.1 时 Java 18 以上的服务器在中文 Windows 上就是），
// 再强制成 UTF-8，MineDeck 按 GBK 解反而成了乱码。
var consoleUTF8 = []string{"-Dstdout.encoding=UTF-8", "-Dstderr.encoding=UTF-8"}

const fullStackTraceFlag = "-XX:-OmitStackTraceInFastThrow"

func hasFastThrowArg(extra []string) bool {
	for _, a := range extra {
		if strings.Contains(strings.ToLower(a), "omitstacktraceinfastthrow") {
			return true
		}
	}
	return false
}

// launchArgs 构造 JVM 启动参数（进程托管与启动脚本共用同一套逻辑）。
func launchArgs(i *Instance) []string {
	args := []string{
		fmt.Sprintf("-Xms%dM", i.XmsMB),
		fmt.Sprintf("-Xmx%dM", i.XmxMB),
		"-Dfile.encoding=UTF-8",
	}
	if i.ConsoleEncoding != "gbk" {
		args = append(args, consoleUTF8...)
	}
	if !hasFastThrowArg(i.ExtraJVM) {
		args = append(args, fullStackTraceFlag)
	}
	args = append(args, i.ExtraJVM...)
	if rest, ok := strings.CutPrefix(i.LaunchTarget, "args:"); ok {
		rest = resolveArgsRel(i.Dir, rest)
		args = append(args, "@"+filepath.FromSlash(rest), "nogui")
	} else if rest, ok := strings.CutPrefix(i.LaunchTarget, "jar:"); ok {
		args = append(args, "-jar", rest, "nogui")
	}
	return args
}

// batEscapeTitle 转义 title 行中的 cmd 元字符（title 命令无法用引号包裹，只能逐字符转义）。
// 换行这类控制字符换成空格：换行会让 title 那一行断开，后半截成了另一条命令。新建时名字已经不许带控制字符，
// 这里兜住以前存下的、或者接管来的 instance.json 里的名字（v3.1.0 正式版前检查 B-7）。
func batEscapeTitle(s string) string {
	return strings.NewReplacer(
		"%", "%%", "^", "^^", "&", "^&", "|", "^|",
		"<", "^<", ">", "^>", "(", "^(", ")", "^)",
	).Replace(batNoControl(s))
}

// batQuoteArg 把一个参数写成 run.bat 里的一段：cmd 读这一行时不会多执行命令，java.exe 拆参数时拿回原样的一个参数。
// 两边的规矩不一样，要同时照顾到：
//   - cmd：参数一律加引号，& | < > 这类符号在引号里不起作用；% 写成两个，不然批处理会把它当成变量。
//   - 参数里自带的双引号写成两个：cmd 看到的是「关上、马上又打开」，中间没有露在引号外的字；java.exe 在引号里
//     看到两个双引号，收一个字面的双引号。不能写成 \"：cmd 不认反斜杠，会以为引号到这里就关上了。
//     以前自带的引号原样写进去，会把外面的引号提前关掉，后面的 & echo … 就成了命令（v3.1.0 正式版前检查 B-7）。
//   - java.exe 拆参数的规矩和 VC 运行库一样：反斜杠挨着双引号时才算转义。所以双引号前面的反斜杠、参数结尾的
//     反斜杠都要写成两个，不然收尾的引号被转义掉，后面的参数全都串位（-Ddir=C:\My Server\ 这种就会）。
//     这一条是复审时发现的，以前就有。
//
// 控制字符换成空格。保存设置时 JVM 参数里已经不许有双引号和控制字符，这里兜住以前存下的、接管来的。
func batQuoteArg(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0 // 还没写出去的连续反斜杠：后面跟的是什么，决定写一倍还是两倍
	for _, r := range batNoControl(s) {
		switch r {
		case '\\':
			slashes++
			continue
		case '"':
			b.WriteString(strings.Repeat(`\`, 2*slashes))
			b.WriteString(`""`)
		case '%':
			b.WriteString(strings.Repeat(`\`, slashes))
			b.WriteString("%%")
		default:
			b.WriteString(strings.Repeat(`\`, slashes))
			b.WriteRune(r)
		}
		slashes = 0
	}
	b.WriteString(strings.Repeat(`\`, 2*slashes))
	b.WriteByte('"')
	return b.String()
}

// batNoControl 把换行、制表符这类控制字符换成空格，免得一个值在 run.bat 里断成好几行。
func batNoControl(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// writeRunBat 生成可手动双击的启动脚本（与 GUI 内启动等效）。
// 开头关掉延迟展开：有人在注册表里给 cmd 全局打开了它的话，名字和参数里成对的感叹号之间的字会被当成变量换掉
// （v3.1.0 正式版前检查「可以放到以后的」里那条）。
func writeRunBat(i *Instance) error {
	var sb strings.Builder
	sb.WriteString("@echo off\r\n")
	sb.WriteString("setlocal DisableDelayedExpansion\r\n")
	sb.WriteString("chcp 65001 >nul\r\n")
	sb.WriteString(fmt.Sprintf("title %s - MineDeck\r\n", batEscapeTitle(i.Name)))
	sb.WriteString("cd /d \"%~dp0\"\r\n")
	sb.WriteString(batQuoteArg(i.JavaPath))
	for _, a := range launchArgs(i) {
		sb.WriteString(" " + batQuoteArg(a))
	}
	sb.WriteString("\r\npause\r\n")
	// 现代 Forge/NeoForge 同步维护 user_jvm_args.txt，便于手动使用官方 run.bat 的用户
	if strings.HasPrefix(i.LaunchTarget, "args:") {
		content := fmt.Sprintf("# MineDeck 生成\n-Xms%dM\n-Xmx%dM\n", i.XmsMB, i.XmxMB)
		_ = atomicfile.WriteProtected(filepath.Join(i.Dir, "user_jvm_args.txt"), []byte(content), 0o644)
	}
	// 经临时文件刷盘后再原子替换（保留只读保护，用户设成只读时不强行覆盖）：
	// 写到一半断电不会留下半截脚本；run.bat 若是同别台服共用的符号链接或硬链接，
	// 替换的是这台服务器自己的目录项，不会把链接指向的那份共用文件一起改掉。
	return atomicfile.WriteProtected(filepath.Join(i.Dir, "run.bat"), []byte(sb.String()), 0o644)
}

func runScriptName() string {
	return runScriptNameForOS(runtime.GOOS)
}

func runScriptNameForOS(goos string) string {
	if goos == "linux" || goos == "darwin" {
		return "run.sh"
	}
	return "run.bat"
}

func runScriptBackup() string {
	return runScriptBackupForOS(runtime.GOOS)
}

func runScriptBackupForOS(goos string) string {
	if goos == "linux" || goos == "darwin" {
		return runShBackup
	}
	return runBatBackup
}

// shQuoteArg 把一个参数写成 POSIX sh 单引号字符串，屏蔽全部 shell 元字符（$()、反引号、$VAR、通配符、引号、空格等），
// 并去除 \x00 及替换控制字符，确保 exec 收到一字不差的单个参数。
func shQuoteArg(s string) string {
	clean := batNoControl(strings.ReplaceAll(s, "\x00", ""))
	return "'" + strings.ReplaceAll(clean, "'", `'\''`) + "'"
}

// writeRunSh 生成可在 Linux 和 macOS 上直接执行的启动脚本（纯 LF、0o755 权限，与 GUI 内启动等效）。
func writeRunSh(i *Instance) error {
	var sb strings.Builder
	sb.WriteString("#!/usr/bin/env sh\n")
	sb.WriteString(fmt.Sprintf("# MineDeck 生成 — %s\n", batNoControl(i.Name)))
	sb.WriteString("cd \"$(dirname \"$0\")\" || exit 1\n")
	sb.WriteString("exec ")
	sb.WriteString(shQuoteArg(i.JavaPath))
	for _, a := range launchArgs(i) {
		sb.WriteByte(' ')
		sb.WriteString(shQuoteArg(a))
	}
	sb.WriteByte('\n')
	if strings.HasPrefix(i.LaunchTarget, "args:") {
		content := fmt.Sprintf("# MineDeck 生成\n-Xms%dM\n-Xmx%dM\n", i.XmsMB, i.XmxMB)
		_ = atomicfile.WriteProtected(filepath.Join(i.Dir, "user_jvm_args.txt"), []byte(content), 0o644)
	}
	return atomicfile.WriteProtected(filepath.Join(i.Dir, "run.sh"), []byte(sb.String()), 0o755)
}

// writeRunScript 按当前操作系统生成启动脚本：Linux 和 macOS 写 run.sh，Windows 写 run.bat。
func writeRunScript(i *Instance) error {
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		return writeRunSh(i)
	}
	return writeRunBat(i)
}
