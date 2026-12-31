package assistant

import (
	"minedeck/internal/mcsrc"
	"minedeck/internal/ops"
)

// guideBlocked 目标页在这个系统、这台服务器的核心上不存在时返回原因，存在时返回空串。
//
// 界面另有一份（internal/web/ui/js/core/page-access.js），显示引导卡和点「前往」时再各判断一次：
// 是不是窗口版、主机能不能采集声音，以及卡片生成以后的变化，只有那边知道。
// 两边都和 tools/ui-dev/tests/guide-pages.json 对，改条件时三处一起改。
func guideBlocked(target string, core mcsrc.Core, goos string, c ops.Caller) string {
	proxy := mcsrc.KindOf(core) == mcsrc.KindProxy
	switch target {
	case "settings.cloud":
		if goos != "windows" || !c.Local {
			return "云服务器仅在本机的 Windows 窗口中提供"
		}
	case "instance.players", "instance.world.backups", "instance.world.map",
		"instance.settings.common", "instance.settings.raw", "instance.ext.gameai":
		if proxy {
			return "代理端没有此页面"
		}
	case "instance.settings.proxy":
		if !proxy {
			return "仅代理端提供「代理配置」"
		}
	case "instance.addons":
		if core == mcsrc.CoreVanilla {
			return "原版服务器不能安装模组或插件"
		}
	case "instance.ext.companion":
		if core != mcsrc.CoreForge && core != mcsrc.CoreNeoForge {
			return "AI 伙伴仅支持 NeoForge 和 Forge 服务器"
		}
	case "instance.ext.music":
		if core != mcsrc.CoreForge && core != mcsrc.CoreNeoForge && core != mcsrc.CoreMohist {
			return "音乐共享仅支持 NeoForge、Forge 和 Mohist 服务器"
		}
		if goos == "linux" {
			return "当前系统不支持音乐共享"
		}
	}
	return ""
}
