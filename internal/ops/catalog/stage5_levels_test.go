package catalog

import "minedeck/internal/ops"

// 阶段 5（全局设置、引导页、下载与更新）新加的操作的风险等级：TestLevelsFollowDesign 会把这里的并进它的总表。
func init() {
	stageLevels = append(stageLevels, map[ops.Level][]string{
		ops.HumanOnly: {
			"task.retry",
			"java.check",
			"java.redownload",
			"java.download",
			"ai.readfiles.set",
			"app.trustedhost.remove",
			"app.cache.get",
			"app.cache.clean",
			"app.update.status",
			"app.update.download",
			"app.relocate.check",
			"app.relocate.execute",
		},
	})
	stageLocalOnly = append(stageLocalOnly,
		"java.check", "java.redownload", "java.download",
		"ai.readfiles.set", "app.trustedhost.remove", "app.cache.clean", "app.relocate.execute",
	)
}
