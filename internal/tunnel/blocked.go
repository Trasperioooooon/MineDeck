package tunnel

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"minedeck/internal/dl"
)

// ---------- frpc 被杀毒软件拦下 ----------
//
// frp 这类内网穿透程序常被杀毒软件当成风险软件。2026-11-12 在作者电脑上实测：OpenFrp 的 frpc 解压出来几秒
// 就被 Windows 安全中心隔离了，报的是 PUA:Win32/FRProxy 和 Trojan:Win32/Wacatac.A!ml。原来用户看到的是一句
// 英文的系统报错，再点启动，程序又解压一遍、又被删。这里认出这几种情况，卡片上换成中文说明，系统给的原文记进日志。

// Windows 的两个系统错误码：225 是文件里有病毒或可能不需要的软件、操作没有完成；226 是同样的原因，并且文件已被删除。
// 杀毒软件拦下 frpc 时，写它、打开它、启动它都可能得到这两个。别的系统上没有这两个值。
const (
	errVirusInfected = syscall.Errno(225)
	errVirusDeleted  = syscall.Errno(226)
)

// errFrpcGone frpc 刚才还在，转眼就没了：解压出来以后找不到，刚找到、启动时却说文件不存在，
// 刚下到下载缓存里、放进 frpc 文件夹时却说文件不存在，或者跑着跑着退出、exe 也没了。多半是杀毒软件把它隔离了。
var errFrpcGone = errors.New("frpc 不见了")

// goneIfMissing 刚下好、刚放好的 frpc（或者装着它的包）转眼报「文件不存在」时包成 errFrpcGone，系统原文留在后面；
// 别的错误原样返回。杀毒软件在写完关文件时扫描、隔离，后面再打开拿到的就是「文件不存在」，不是 225、226。
func goneIfMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) && !errors.Is(err, errFrpcGone) {
		return fmt.Errorf("%w（%w）", errFrpcGone, err)
	}
	return err
}

// isVirusErr 系统报「文件里有病毒或可能不需要的软件」。225、226 是 Windows 的通用错误码，
// Windows 安全中心和别的杀毒软件拦文件时都会给，所以说明里不咬定是哪一家。
func isVirusErr(err error) bool {
	return errors.Is(err, errVirusInfected) || errors.Is(err, errVirusDeleted)
}

// frpc 被拦下时卡片上那句话的开头：frpcBlockedHint 拼说明、isFrpcBlockedMsg 认说明都用这几句，改字只改这里
// （字照草图 design-system/redesign/detail-net.js 开头，仿真后端 tools/ui-dev/server.js 的 FRPC_BLOCKED_HEADS 跟着改）。
const (
	blockedHeadVirus = "frpc 被杀毒软件拦截"
	blockedHeadGone  = "frpc 文件已消失，可能已被杀毒软件删除"
	// blockedHeadGoneLinux Linux 和 Mac 上的开头：那里没有杀毒软件隔离文件这回事（225、226 也只有 Windows 有），frpc 不见了多半是被别的程序删了
	blockedHeadGoneLinux = "frpc 文件已消失（可能被其他程序删除）"
)

// frpcBlockedHint 认出 frpc 被杀毒软件拦下或删掉时，返回给人看的说明；认不出时 ok 为 false。dir 是 frpc 所在的文件夹，
// 说明里再带上下载缓存的文件夹（压缩包、樱花的 exe 先下到这里，用别的杀毒软件时只信任前一处，下载时一样会被拦）。
// 下载 frpc 的多个源里，有一个写盘时被拦下、最后一个只是 404 的，也要认出来（dl.AnyFailure 逐个看每个源）。
func frpcBlockedHint(err error, dir string) (hint string, ok bool) {
	return frpcBlockedHintFor(runtime.GOOS, err, dir)
}

// frpcBlockedHintFor 同 frpcBlockedHint，按 goos 给说明。Linux 和 Mac 上不提 Windows 安全中心和杀毒软件：再启动隧道时
// MineDeck 会重新下载 frpc（同下面的排除项那句），说一句就够了。
func frpcBlockedHintFor(goos string, err error, dir string) (hint string, ok bool) {
	var head string
	switch {
	case dl.AnyFailure(err, isVirusErr):
		head = blockedHeadVirus
	case errors.Is(err, errFrpcGone), errors.Is(err, dl.ErrPartGone):
		if goos == "linux" || goos == "darwin" {
			return blockedHeadGoneLinux + "，重新启动隧道会重新下载；frpc 位于：" + dir, true
		}
		head = blockedHeadGone
	default:
		return "", false
	}
	// 加进排除项以后再启动，MineDeck 会重新下载、解压 frpc，不用去「保护历史记录」里还原（窗口版联机页在报错旁边给入口）
	return head + "（frp 等内网穿透程序常被误报为风险软件）。可将其加入 Windows 安全中心排除项后重新启动隧道；" +
		"如使用其他杀毒软件，请在该软件中将 frpc 所在文件夹设为信任。frpc 位于：" + dir + "，下载缓存位于：" + frpcCacheDir(), true
}

// isFrpcBlockedMsg 卡片上记着的失败原因是不是 frpcBlockedHint 给的那种（frpc 被杀毒软件拦下或删掉）。
// 隧道列表据此给 frpcBlocked，窗口版的联机页在报错旁边给「加入排除项」的入口。
// 看「含不含」不看开头：启动时失败的记成「启动失败：」加说明（Start 的 why），跑着退出的直接是说明。
func isFrpcBlockedMsg(msg string) bool {
	return strings.Contains(msg, blockedHeadVirus) || strings.Contains(msg, blockedHeadGone) || strings.Contains(msg, blockedHeadGoneLinux)
}

// frpcGoneHint frpc 意外退出以后 exe 也不在了（跑着被杀毒软件掐掉、隔离），返回说明；exe 还在时返回空串。
func frpcGoneHint(exe string) string {
	if _, err := os.Stat(exe); !errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	hint, _ := frpcBlockedHint(errFrpcGone, filepath.Dir(exe))
	return hint
}

// frpcAfterExtract 解压完以后找 frpc，跳过 skip 里这一轮已经判坏的（见 usableFrpc）。
// 压缩包里有 frpc、解压完却找不到，算 errFrpcGone；包里本来就没有，返回 notFound。
func frpcAfterExtract(dir string, extracted, skip []string, notFound error) (string, error) {
	if exe := findExe(dir, skip...); exe != "" {
		return exe, nil
	}
	for _, n := range extracted {
		if isFrpcExeName(n) {
			return "", fmt.Errorf("解压出来的 %s：%w", n, errFrpcGone)
		}
	}
	return "", notFound
}
