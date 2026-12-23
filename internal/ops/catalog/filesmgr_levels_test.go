package catalog

import "minedeck/internal/ops"

// 详情页「文件」（文件管理，2026-12-16）新加的操作的风险等级：全部仅人工（AI 助手、MCP、游戏内 AI、定时任务都调不了），
// 另存为和局域网开关只在本机。TestLevelsFollowDesign 会把这里的并进它的总表。
func init() {
	stageLevels = append(stageLevels, map[ops.Level][]string{
		ops.HumanOnly: {
			"instance.files.list", "instance.files.read", "instance.files.write", "instance.files.undo",
			"instance.files.mkdir", "instance.files.create", "instance.files.rename", "instance.files.move",
			"instance.files.copy", "instance.files.delete", "instance.files.zip", "instance.files.unzip.check",
			"instance.files.unzip", "instance.files.upload.check", "instance.files.upload", "instance.files.download",
			"instance.files.saveas", "instance.files.trash.list", "instance.files.trash.restore", "instance.files.trash.purge",
			"files.lan.set",
		},
	})
	stageLocalOnly = append(stageLocalOnly, "instance.files.saveas", "files.lan.set")
}
