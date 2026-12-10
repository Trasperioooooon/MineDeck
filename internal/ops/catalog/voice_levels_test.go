package catalog

import "minedeck/internal/ops"

// 开启远程语音（#48）新加的操作的风险等级与仅本机标记：TestLevelsFollowDesign 会把这里的并进它的总表。
// 看状态是读操作；开启要建平台隧道、占账户的隧道名额，同 tunnel.move「仅人工、仅本机」；记「不需要」仅人工。
func init() {
	stageLevels = append(stageLevels, map[ops.Level][]string{
		ops.Read:      {"instance.voice.get"},
		ops.HumanOnly: {"instance.voice.setup", "instance.voice.ask.set"},
	})
	stageLocalOnly = append(stageLocalOnly, "instance.voice.setup")
}
