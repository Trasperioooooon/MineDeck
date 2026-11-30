package catalog

import "minedeck/internal/ops"

// 阶段 4（服务器详情页）新加的操作的风险等级：TestLevelsFollowDesign 会把这里的并进它的总表。
func init() {
	stageLevels = append(stageLevels, map[ops.Level][]string{})
}
