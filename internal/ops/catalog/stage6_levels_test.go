package catalog

import "minedeck/internal/ops"

// 阶段 6（AI 助手面板、工具箱）新加的操作的风险等级：TestLevelsFollowDesign 会把这里的并进它的总表。
func init() {
	stageLevels = append(stageLevels, map[ops.Level][]string{})
}
