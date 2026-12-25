package catalog

import "minedeck/internal/ops"

// 阶段 3（新建、导入、任务页）新加的操作的风险等级：TestLevelsFollowDesign 会把这里的并进它的总表。
func init() {
	stageLevels = append(stageLevels, map[ops.Level][]string{
		ops.HumanOnly: {
			"app.memcap", "app.net.interfaces", "instance.lanbroadcast.set",
			"instance.import.scan", "instance.import.convert", "instance.import.discard", "instance.import.create",
			"world.launchers.list", "world.launchers.add", "world.launchers.remove",
		},
	})
	stageLocalOnly = append(stageLocalOnly,
		"instance.import.scan", "instance.import.convert", "instance.import.discard", "instance.import.create",
		"world.launchers.list", "world.launchers.add", "world.launchers.remove",
	)
}
