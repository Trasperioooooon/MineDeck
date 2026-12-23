package inst

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/mcsrc"
)

// 验证实例的 LastStartedAt 与 TotalUptimeSec：
// 1. 从未启动过时 PlayStats 返回空串与 0，且 instance.json 省略这两个字段；
// 2. 启动成功后写入 LastStartedAt，运行期间累计时长随经过时间递增；
// 3. 进程退出后把本次运行秒数累加并落盘，重新 NewManager 加载后仍在，再次启停继续累加。
func TestPlayStatsLifecycleAndPersist(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeServerEnv, "1")
	adoptEnv(t)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	const name = "统计测试服"
	dir := filepath.Join(app.ServersDir, "stats-inst")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte(fmt.Sprintf("server-port=%d\n", port)), 0o644); err != nil {
		t.Fatal(err)
	}

	initInst := &Instance{
		Settings: Settings{
			Name:         name,
			Core:         mcsrc.CoreVanilla,
			MC:           "1.21.4",
			JavaPath:     exe,
			XmxMB:        64,
			XmsMB:        64,
			LaunchTarget: "jar:server.jar",
			CreatedAt:    time.Now(),
		},
		Dir:     dir,
		Console: newConsole(),
	}
	if err := (&Manager{}).saveInstance(initInst); err != nil {
		t.Fatal(err)
	}

	// 1. 未启动过：PlayStats 为空/0，instance.json 中省略 lastStartedAt 与 totalUptimeSec
	if ls, tot := initInst.PlayStats(); ls != "" || tot != 0 {
		t.Fatalf("未启动过时 PlayStats=(%q, %d)，应为 (\"\", 0)", ls, tot)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "instance.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["lastStartedAt"]; ok {
		t.Fatalf("未启动过时 instance.json 不应包含 lastStartedAt：%s", raw)
	}
	if _, ok := fields["totalUptimeSec"]; ok {
		t.Fatalf("未启动过时 instance.json 不应包含 totalUptimeSec：%s", raw)
	}

	// 2. 通过 NewManager 加载并启动
	m, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.ShutdownAll(2 * time.Second) })

	i, err := m.Get(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if i.Status() != "stopped" {
			_ = m.Kill(name)
			waitStatus(t, i, "stopped")
		}
	})
	waitStatus(t, i, "running")

	ls1, u0 := i.PlayStats()
	if ls1 == "" {
		t.Fatal("启动后 PlayStats 的 lastStartedAt 不应为空")
	}
	t1, err := time.Parse(time.RFC3339, ls1)
	if err != nil {
		t.Fatalf("lastStartedAt 应为 RFC3339：%q (%v)", ls1, err)
	}
	// instance.json 在启动成功时已落盘 lastStartedAt
	sStart, err := readSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if sStart.LastStartedAt.IsZero() {
		t.Fatal("启动成功后 instance.json 应写入 lastStartedAt")
	}

	// 等待超过 1 秒，运行期间累计时长应随经过时间递增
	time.Sleep(1150 * time.Millisecond)
	_, u1 := i.PlayStats()
	if u1 <= u0 {
		t.Fatalf("运行期间累计时长应递增：u0=%d u1=%d", u0, u1)
	}

	// 3. 停服后累加并写入 instance.json
	if err := m.Stop(name); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, i, "stopped")

	lsAfter, totAfter := i.PlayStats()
	if lsAfter != ls1 {
		t.Fatalf("停服后 lastStartedAt 不应变化：%q != %q", lsAfter, ls1)
	}
	if totAfter < u1 {
		t.Fatalf("停服后 totalUptimeSec=%d，应不小于运行中观测到的 %d", totAfter, u1)
	}
	sDisk, err := readSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if sDisk.TotalUptimeSec != totAfter || sDisk.LastStartedAt.Format(time.RFC3339) != ls1 {
		t.Fatalf("落盘数据不一致：disk=(%v, %d) want=(%q, %d)", sDisk.LastStartedAt, sDisk.TotalUptimeSec, ls1, totAfter)
	}

	// 4. 模拟程序重启：重新 NewManager 加载，统计保留，且再次启停继续累加
	m2, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m2.ShutdownAll(2 * time.Second) })

	i2, err := m2.Get(name)
	if err != nil {
		t.Fatal(err)
	}
	lsReload, totReload := i2.PlayStats()
	if lsReload != ls1 || totReload != totAfter {
		t.Fatalf("重新加载后 PlayStats=(%q, %d)，应为 (%q, %d)", lsReload, totReload, ls1, totAfter)
	}

	if err := m2.Start(name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if i2.Status() != "stopped" {
			_ = m2.Kill(name)
			waitStatus(t, i2, "stopped")
		}
	})
	waitStatus(t, i2, "running")
	time.Sleep(1150 * time.Millisecond)

	ls2, uRunning2 := i2.PlayStats()
	t2, err := time.Parse(time.RFC3339, ls2)
	if err != nil {
		t.Fatalf("第二次启动的 lastStartedAt 非 RFC3339：%q (%v)", ls2, err)
	}
	if t2.Before(t1) {
		t.Fatalf("第二次启动时间 %v 不应早于第一次 %v", t2, t1)
	}
	if uRunning2 <= totAfter {
		t.Fatalf("第二次运行期间累计值 %d 应在历史累计 %d 之上继续递增", uRunning2, totAfter)
	}

	if err := m2.Stop(name); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, i2, "stopped")

	_, totFinal := i2.PlayStats()
	if totFinal < uRunning2 {
		t.Fatalf("第二次停服后累计值 %d 不应小于运行中观测到的 %d", totFinal, uRunning2)
	}
	sFinal, err := readSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if sFinal.TotalUptimeSec != totFinal {
		t.Fatalf("第二次停服落盘 totalUptimeSec=%d，应为 %d", sFinal.TotalUptimeSec, totFinal)
	}
}

// 非 stopped（starting / stopping）状态下 PlayStats 同样计入本次运行秒数，且时钟回拨时不会倒扣历史累计。
func TestPlayStatsNonStoppedAndClockSkew(t *testing.T) {
	now := time.Now()
	i := &Instance{
		Settings: Settings{
			Name:           "状态测试",
			LastStartedAt:  now.Add(-5 * time.Second),
			TotalUptimeSec: 120,
		},
		state:     "starting",
		startedAt: now.Add(-5 * time.Second),
	}
	ls, tot := i.PlayStats()
	if ls != i.LastStartedAt.Format(time.RFC3339) {
		t.Fatalf("lastStartedAt=%q，应为 %q", ls, i.LastStartedAt.Format(time.RFC3339))
	}
	if tot < 125 {
		t.Fatalf("starting 状态累计秒数=%d，应至少 125", tot)
	}
	i.state = "stopping"
	if _, totStop := i.PlayStats(); totStop < 125 {
		t.Fatalf("stopping 状态累计秒数=%d，应至少 125", totStop)
	}
	// 时钟回拨（startedAt 在未来）：不倒扣已有累计
	i.startedAt = now.Add(10 * time.Second)
	if _, totSkew := i.PlayStats(); totSkew != 120 {
		t.Fatalf("时钟回拨时累计秒数=%d，应保持 120", totSkew)
	}
	i.state = "stopped"
	i.startedAt = now.Add(-10 * time.Second)
	if _, totDone := i.PlayStats(); totDone != 120 {
		t.Fatalf("stopped 状态不应再加 startedAt 经过时间：%d != 120", totDone)
	}
}
