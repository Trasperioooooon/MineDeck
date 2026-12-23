package catalog

import (
	"slices"
	"testing"

	"minedeck/internal/inst"
	"minedeck/internal/procutil"
)

// 资源页装模组、插件不在后台任务里：下载中换了线路（B5-40）往这台服务器的控制台写一行，说法同任务日志（dl.SwitchLine）。
// 这里看的是回调落到哪里；dl.Fetch 慢了会不会调 OnSwitch 由 dl 的 TestSlowSwitch* 管。
func TestConsoleSwitchLog(t *testing.T) {
	i := &inst.Instance{Console: procutil.NewConsole()}
	consoleSwitchLog(i, "Chunky-Bukkit-1.4.28.jar")("mod.mcimirror.top", "cdn.modrinth.com", 1536<<10)
	want := "[MineDeck] 从 mod.mcimirror.top 下载 Chunky-Bukkit-1.4.28.jar 速度过慢（约 1.5 MB/秒），已切换至 cdn.modrinth.com"
	if !slices.Contains(i.Console.Lines(), want) {
		t.Fatalf("控制台里应有「%s」：%q", want, i.Console.Lines())
	}
	consoleSwitchLog(&inst.Instance{}, "a.jar")("a.example", "b.example", 1) // 没有控制台时什么也不写，不崩
}
