package inst

import (
	"testing"
	"time"
)

// 首页「启动中」那张卡：秒数从进程起来那一刻算（启动中、停止中也算，以前只有运行中才算、启动中一直是 0），
// 「加载存档」只在控制台出现 Preparing level 以后才算走到（StartStep）。
func TestUptimeAndStartStepByState(t *testing.T) {
	i := &Instance{}
	if got := i.UptimeSec(); got != 0 {
		t.Fatalf("没启动过的秒数应是 0：%d", got)
	}
	i.startedAt = time.Now().Add(-5 * time.Second)
	for _, st := range []string{"starting", "running", "stopping"} {
		i.state = st
		if got := i.UptimeSec(); got < 5 || got > 60 { // 下界一定到；上界放宽，机器忙时调度慢也不误报
			t.Errorf("%s 时秒数应从进程起来那一刻算（约 5）：%d", st, got)
		}
	}
	i.state = "stopped"
	if got := i.UptimeSec(); got != 0 {
		t.Errorf("停着的秒数应是 0：%d", got)
	}

	i.state = "starting"
	if got := i.StartStep(); got != "" {
		t.Errorf("还没看到 Preparing level 时不该说在加载存档：%q", got)
	}
	i.worldLoading = true
	if got := i.StartStep(); got != "world" {
		t.Errorf("看到 Preparing level 以后应是 world：%q", got)
	}
	for _, st := range []string{"running", "stopping", "stopped"} {
		i.state = st
		if got := i.StartStep(); got != "" {
			t.Errorf("%s 时不在启动中，StartStep 应为空：%q", st, got)
		}
	}
}

func TestPreparingLevelFormats(t *testing.T) {
	for _, line := range []string{
		`[20:14:58] [Server thread/INFO]: Preparing level "world"`,
		`[20:14:58 INFO]: Preparing level "world"`,
		`[20:15:01] [Server thread/INFO] [minecraft/DedicatedServer]: Preparing level "world"`,
		`[02Nov2026 12:34:01.123] [Server thread/INFO] [net.minecraft.server.dedicated.DedicatedServer/]: Preparing level "my world"` + "\r",
		"\x1b[32m[20:14:58 INFO]: Preparing level \"world\"\x1b[0m",
	} {
		if !preparingLevel(line) {
			t.Errorf("应认出开始加载存档：%q", line)
		}
	}
	for _, line := range []string{
		`> say Preparing level "world"`,
		`[MineDeck] Preparing level "world"`,
		`[20:14:58] [Server thread/INFO]: Preparing start region for dimension minecraft:overworld`,
		`[20:14:58] [Server thread/INFO]: Starting minecraft server version 1.21.4`,
	} {
		if preparingLevel(line) {
			t.Errorf("不该当成开始加载存档：%q", line)
		}
	}
}
