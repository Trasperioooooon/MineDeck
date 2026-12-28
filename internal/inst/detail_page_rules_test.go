package inst

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"minedeck/internal/mcsrc"
	"minedeck/internal/serverprops"
)

func TestProxyRejectsScheduledBackup(t *testing.T) {
	p := PolicyPatch{Add: []Schedule{{Type: "backup", At: "04:00"}}}
	if _, err := p.ApplyForCore(Policies{}, mcsrc.CoreVelocity); err == nil {
		t.Fatal("代理端新增定时备份应被拦截")
	}
	all := []Schedule{{Type: "backup", Every: 60}}
	if _, err := (PolicyPatch{Schedules: &all}).ApplyForCore(Policies{}, mcsrc.CoreWaterfall); err == nil {
		t.Fatal("代理端整表设置定时备份应被拦截")
	}
	// 代理端历史上遗留过备份任务时，仅改崩溃重启、新增重启/命令或删除该遗留任务都不应被拦
	legacy := Policies{Schedules: []Schedule{{Type: "backup", At: "04:00"}}}
	on := true
	if _, err := (PolicyPatch{CrashRestart: &on}).ApplyForCore(legacy, mcsrc.CoreVelocity); err != nil {
		t.Fatalf("代理端仅改崩溃重启不应受历史备份任务阻塞: %v", err)
	}
	if _, err := (PolicyPatch{Add: []Schedule{{Type: "restart", At: "05:00"}}}).ApplyForCore(legacy, mcsrc.CoreVelocity); err != nil {
		t.Fatalf("代理端新增定时重启不应被拦截: %v", err)
	}
	afterDel, err := (PolicyPatch{Remove: []Schedule{{Type: "backup", At: "04:00"}}}).ApplyForCore(legacy, mcsrc.CoreVelocity)
	if err != nil {
		t.Fatalf("代理端删除历史定时备份不应被拦截: %v", err)
	}
	if len(afterDel.Schedules) != 0 {
		t.Fatalf("历史定时备份应已删除: %v", afterDel.Schedules)
	}
	// 非代理端正常允许
	if _, err := p.ApplyForCore(Policies{}, mcsrc.CorePaper); err != nil {
		t.Fatalf("非代理端定时备份应允许: %v", err)
	}

	// 调度器遇到代理端历史备份任务也不执行
	ran := 0
	st := newSchedState(func(_ *Instance, _ Schedule) { ran++ })
	m := &Manager{insts: map[string]*Instance{
		"proxy": {Settings: Settings{Name: "proxy", Core: mcsrc.CoreVelocity, Policies: legacy}},
	}}
	m.schedTick(st, time.Date(2026, 11, 30, 4, 0, 0, 0, time.Local))
	if ran != 0 {
		t.Fatalf("代理端定时备份不应触发执行，实际触发 %d 次", ran)
	}
}

func TestPropsMOTDNewlineRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.properties")

	p := &serverprops.Props{}
	p.Set("motd", "§a第一行\n§b第二行")
	p.Set("level-name", `world\!`)
	if err := p.Save(path); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("物理文件应保持 2 行而非拆行，实际 %d 行:\n%s", len(lines), raw)
	}
	if !strings.Contains(lines[0], `\n`) {
		t.Fatalf("motd 行应含字面量 \\n，实际: %q", lines[0])
	}
	// Java Properties 视角读出真换行
	if got := serverprops.JavaPropsOf(path)["motd"]; got != "§a第一行\n§b第二行" {
		t.Fatalf("Java 视角 motd = %q", got)
	}
	// serverprops.LoadProps 视角同样还原真换行，且 \\n 不被误解为换行
	p2, err := serverprops.LoadProps(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := p2.Get("motd"); got != "§a第一行\n§b第二行" {
		t.Fatalf("LoadProps motd = %q", got)
	}
	if got := serverprops.ParseProps([]byte("motd=a\\\\nb\\nc\n")); func() string { v, _ := got.Get("motd"); return v }() != "a\\\\nb\nc" {
		v, _ := got.Get("motd")
		t.Fatalf("双反斜杠后的 n 不应变成换行，实际 %q", v)
	}
}

func TestRejectMemoryJVMArgsOnChange(t *testing.T) {
	dir := t.TempDir()
	cur := Settings{
		Core:     mcsrc.CorePaper,
		MC:       "1.21.4",
		XmxMB:    4096,
		XmsMB:    1024,
		ExtraJVM: []string{"-Xmx2G", "-XX:+UseG1GC"},
	}
	// 1. 未改动 extraJvm（只改内存），保留历史遗留 -Xmx 不误拦
	same := append([]string(nil), cur.ExtraJVM...)
	next, _, err := computeSettingsUpdate(cur, dir, 6144, 1024, "", &same)
	if err != nil {
		t.Fatalf("未改 extraJvm 只改内存不应报错: %v", err)
	}
	if next.XmxMB != 6144 || !slices.Equal(next.ExtraJVM, cur.ExtraJVM) {
		t.Fatalf("意外结果: xmx=%d extra=%v", next.XmxMB, next.ExtraJVM)
	}
	// 2. 改动 extraJvm 且仍含 -Xmx：拦截
	addFlag := []string{"-Xmx2G", "-XX:+UseG1GC", "-XX:+AlwaysPreTouch"}
	if _, _, err := computeSettingsUpdate(cur, dir, 0, 0, "", &addFlag); err == nil || !strings.Contains(err.Error(), "请在左侧设置内存") {
		t.Fatalf("修改 extraJvm 仍含 -Xmx 应被拦截，实际 err=%v", err)
	}
	// 3. 新加 -Xms / -XX:MaxHeapSize=4G（不区分大小写）：拦截
	cleanCur := Settings{Core: mcsrc.CorePaper, MC: "1.21.4", XmxMB: 4096, XmsMB: 1024}
	for _, bad := range []string{"-Xmx4G", "-xms1G", "-XX:MaxHeapSize=4G", "-xx:initialheapsize=2g", "-XX:MinHeapSize=1G"} {
		args := []string{bad}
		if _, _, err := computeSettingsUpdate(cleanCur, dir, 0, 0, "", &args); err == nil {
			t.Errorf("参数 %s 应被拦截", bad)
		}
	}
	// 4. 去掉旧 -Xmx 后修改 extraJvm：放行
	fixed := []string{"-XX:+UseG1GC", "-XX:+AlwaysPreTouch"}
	if _, _, err := computeSettingsUpdate(cur, dir, 0, 0, "", &fixed); err != nil {
		t.Fatalf("移除内存参数后修改 extraJvm 应放行: %v", err)
	}
}

func TestReadPipeLinesOverOneMiB(t *testing.T) {
	big := strings.Repeat("A", (1<<20)+128*1024)
	src := strings.NewReader(big + "\n第二行正常输出\r\n第三行无换行")
	var got []string
	readPipeLines(src, func(b []byte) {
		got = append(got, strings.TrimRight(string(b), "\r"))
	})
	if len(got) != 3 || len(got[0]) != len(big) || got[1] != "第二行正常输出" || got[2] != "第三行无换行" {
		t.Fatalf("超过 1 MiB 行后应继续完整读完，实际 len=%d", len(got))
	}
}
