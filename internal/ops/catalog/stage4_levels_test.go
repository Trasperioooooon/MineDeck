package catalog

import "minedeck/internal/ops"

// 阶段 4（服务器详情页）新加的操作的风险等级与仅本机标记：TestLevelsFollowDesign 会把这里的并进它的总表。
func init() {
	stageLevels = append(stageLevels, map[ops.Level][]string{
		ops.Read: {
			"instance.addons.list",
		},
		ops.Write: {
			"instance.mods.update",
			"instance.build.set",
			"tunnel.autostart.set",
		},
		ops.HumanOnly: {
			"instance.backup.saveas",
			"tunnel.move",
		},
	})
	stageLocalOnly = append(stageLocalOnly, "instance.backup.saveas", "tunnel.move")
}
