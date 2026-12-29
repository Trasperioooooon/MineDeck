package catalog

import "minedeck/internal/ops"

// 阶段 4（服务器详情页）新加的操作的风险等级与仅本机标记：TestLevelsFollowDesign 会把这里的并进它的总表。
func init() {
	stageLevels = append(stageLevels, map[ops.Level][]string{
		ops.HumanOnly: {
			"instance.addons.list",
			"instance.mods.update",
			"instance.build.set",
			"instance.core.reinstall",
			"tunnel.autostart.set",
			"instance.backup.saveas",
			"tunnel.move", "tunnel.switch",
		},
	})
	stageLocalOnly = append(stageLocalOnly, "instance.backup.saveas", "tunnel.move", "tunnel.switch")
}
