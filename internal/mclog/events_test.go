package mclog

import "testing"

func TestEventLines(t *testing.T) {
	for _, tc := range []struct {
		event        Event
		detail, line string
	}{
		{Start, "java -Xmx4G", "[MineDeck] 启动: java -Xmx4G"},
		{Stop, "", "[MineDeck] 正在保存存档并停止服务器…"},
		{WorldStop, "", "[MineDeck] 换地图：正在保存世界并停止服务器（不会强制结束）..."},
		{ForceStop, "", "[MineDeck] 强制结束进程"},
		{TimeoutStop, "", "[MineDeck] 停止超时，强制结束进程"},
		{CommandStop, "", "[MineDeck] 服务器正在关闭（有人执行了 stop）"},
		{CleanExit, "", "[MineDeck] 服务器已正常关闭"},
		{ProcessExit, "exit status 1", "[MineDeck] 服务器进程已退出（exit status 1）"},
	} {
		if got := tc.event.Line(tc.detail); got != tc.line {
			t.Errorf("事件 %d：%q，应为 %q", tc.event, got, tc.line)
		}
		if Events(nil).At(0, tc.line) != tc.event || Events(nil).At(0, "> "+tc.line) != NoEvent {
			t.Errorf("纯文本日志识别错误：%q", tc.line)
		}
	}
}

func TestEventsSinceStart(t *testing.T) {
	lines := []string{"[MineDeck] 启动: java", "old", "start", "log", "exit"}
	events := Events{1: ProcessExit, 2: Start, 4: CleanExit}
	got, tail := events.SinceStart(lines)
	if len(got) != 3 || got[0] != "start" || len(tail) != 2 || tail[0] != Start || tail[2] != CleanExit {
		t.Fatalf("最近一次启动的事件：%q %v", got, tail)
	}
}
