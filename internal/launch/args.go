// Package launch 组装 JVM 启动参数，并生成 run.bat 或 run.sh 启动脚本。
// inst 包在托管进程、预览设置和写入启动脚本时使用本包。
// 本包不查找启动文件，不管理实例、锁或进程，也不备份旧脚本。
package launch

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Spec 包含组装启动参数和生成启动脚本所需的设置。
type Spec struct {
	Name            string   // 实例名称，用于脚本标题或注释。
	Dir             string   // 实例目录，脚本和 user_jvm_args.txt 写入此处。
	JavaPath        string   // Java 可执行文件路径。
	XmsMB           int      // JVM 初始堆大小，单位为 MB。
	XmxMB           int      // JVM 最大堆大小，单位为 MB。
	ConsoleEncoding string   // 控制台编码，指定 "gbk" 时不强制标准输出和标准错误使用 UTF-8。
	ExtraJVM        []string // 额外的 JVM 参数，按原顺序追加。
	Target          string   // "args:" 后接参数文件相对路径，"jar:" 后接服务端 JAR 文件名。调用方须先将参数文件换成本机使用的版本。
}

// consoleUTF8 让服务器的控制台输出（MineDeck 从管道里读）一律是 UTF-8。Java 17 及以前 System.out 跟着 file.encoding 走；
// Java 18 起 file.encoding 本来就是 UTF-8，System.out 却按 stdout.encoding，没设时用系统编码（中文 Windows 上是 GBK，
// 英文 Windows 上是 cp1252：中文全变成「?」）。GBK 的输出有时恰好也是合法的 UTF-8（比如「@小木 停」），MineDeck 按 UTF-8
// 解出来就是乱码，游戏内 AI 认不出聊天里的伙伴名字。旧版 Java 不认 stdout.encoding，原样忽略。
// 实例的控制台编码手动选了 GBK 时不加这两个：用户认定输出是 GBK（v2.6.1 时 Java 18 以上的服务器在中文 Windows 上就是），
// 再强制成 UTF-8，MineDeck 按 GBK 解反而成了乱码。
var consoleUTF8 = []string{"-Dstdout.encoding=UTF-8", "-Dstderr.encoding=UTF-8"}

// FullStackTraceFlag 禁用 JVM 对高频异常的堆栈省略，导入脚本时用于排除这个默认参数。
const FullStackTraceFlag = "-XX:-OmitStackTraceInFastThrow"

func hasFastThrowArg(extra []string) bool {
	for _, a := range extra {
		if strings.Contains(strings.ToLower(a), "omitstacktraceinfastthrow") {
			return true
		}
	}
	return false
}

// Args 构造 JVM 启动参数（进程托管与启动脚本共用同一套逻辑）。
func Args(s Spec) []string {
	args := []string{
		fmt.Sprintf("-Xms%dM", s.XmsMB),
		fmt.Sprintf("-Xmx%dM", s.XmxMB),
		"-Dfile.encoding=UTF-8",
	}
	if s.ConsoleEncoding != "gbk" {
		args = append(args, consoleUTF8...)
	}
	if !hasFastThrowArg(s.ExtraJVM) {
		args = append(args, FullStackTraceFlag)
	}
	args = append(args, s.ExtraJVM...)
	if rest, ok := strings.CutPrefix(s.Target, "args:"); ok {
		args = append(args, "@"+filepath.FromSlash(rest), "nogui")
	} else if rest, ok := strings.CutPrefix(s.Target, "jar:"); ok {
		args = append(args, "-jar", rest, "nogui")
	}
	return args
}
