package catalog

import (
	"path/filepath"

	"minedeck/internal/bridge"
	"minedeck/internal/companion"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
)

// MineDeck 的配套模组（音乐桥接、AI 伙伴）的配置都在服务器的 config/minedeck 里，token 那一行是 MineDeck 连模组用的令牌。
// 这个文件夹在 instance.config.read / write 能到的 config/ 下面，AI 和局域网、远程登录的人以前读得到令牌。
// 整个文件夹一起挡，不只挡那两份文件：用户在里面另存的副本同样带着令牌；文件管理对局域网设备也是这样挡的（instfiles 的 lanNoRead）。

// modTokenFiles 带令牌的两份配置，相对服务器文件夹。
var modTokenFiles = []string{bridge.ConfigRel, companion.ConfigRel}

// modTokenAllowed 只有坐在本机的人能碰这个文件夹。AI 也在本机上跑（Local 为真），所以两样都要看。
func modTokenAllowed(c ops.Caller) bool { return c.Source.Human() && c.Local }

// modTokenHidden 列上级文件夹时哪些不列：读不了的人那里，这个文件夹里的名字和大小也不出现。
func modTokenHidden(c ops.Caller) func(rel string) bool {
	return func(rel string) bool { return !modTokenAllowed(c) && ops.InModTokenDir(rel) }
}

// refuseModToken 除了坐在本机的人，一律不能经配置读写接口碰 config/minedeck 里的东西。在读文件、对照 find 之前就拒绝，
// 报错不随文件在不在、里面写了什么变化，不能拿来逐字试出令牌。rel、abs 是 configPath 给的。
func refuseModToken(c ops.Caller, i *inst.Instance, rel, abs string) error {
	if modTokenAllowed(c) || !isModToken(i, rel, abs) {
		return nil
	}
	if c.Source.Human() {
		return ops.Errorf(403, "%s", ops.LocalOnlyMsg("config/minedeck 中有 MineDeck 与模组之间的令牌，仅支持在本机查看和修改", "config/minedeck 中有 MineDeck 与模组之间的令牌，仅支持在经 SSH 转发打开的管理页里查看和修改"))
	}
	return ops.Errorf(403, "AI 不能查看或修改 config/minedeck 中的配置：其中有 MineDeck 与模组之间的令牌")
}

// isModToken rel（真实位置是 abs）是不是 config/minedeck 或者在它里面。先看写法（不分大小写，还不存在的也认得出），
// 再看真实位置（别处指进来的目录联接、符号链接），最后按文件身份对那两份配置（硬链接）。查不清真实位置时算是。
func isModToken(i *inst.Instance, rel, abs string) bool {
	if ops.InModTokenDir(rel) {
		return true
	}
	dir, err := inst.RealPathStrict(filepath.Join(i.Dir, filepath.FromSlash(ops.ModTokenDir)))
	if err != nil {
		return true
	}
	real, err := inst.RealPathStrict(abs)
	if err != nil || inst.InsideReal(dir, real) {
		return true
	}
	for _, f := range modTokenFiles {
		if sameFileAs(abs, filepath.Join(i.Dir, filepath.FromSlash(f))) {
			return true
		}
	}
	return false
}
