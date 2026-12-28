package dl_test

import (
	"slices"
	"testing"

	"minedeck/internal/dl"
	"minedeck/internal/tasks"
)

// dl.SwitchLogger（dl.Request.OnSwitch 用，安装、整合包、预下依赖库、待装清单、已装模组的在线更新都接它）：
// 任务日志记一行「从 A 下载 X 速度过慢（约 N/秒），已切换至 B」，快照里有 netSwitch，任务页据此出「已切换至 B（原线路速度过慢）」。
func TestSwitchLogger(t *testing.T) {
	tk, _ := tasks.NewManager().New("安装待装清单 测试服", []string{"下载"})
	tk.StartStep(0)
	dl.SwitchLogger(tk, "sodium-0.5.8.jar")("mod.mcimirror.top", "cdn.modrinth.com", 38<<10)
	s := tk.Snapshot()
	if want := "从 mod.mcimirror.top 下载 sodium-0.5.8.jar 速度过慢（约 38 KB/秒），已切换至 cdn.modrinth.com"; !slices.Contains(s.Log, want) {
		t.Errorf("任务日志里应有「%s」：%v", want, s.Log)
	}
	if s.NetSwitch == nil || s.NetSwitch.Host != "cdn.modrinth.com" || s.NetSwitch.From != "mod.mcimirror.top" {
		t.Errorf("快照里应有 netSwitch：%+v", s.NetSwitch)
	}
}
