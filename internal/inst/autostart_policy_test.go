package inst

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/mcsrc"
)

// autoEnv 两台停着的服务器 a、b（端口写在各自的 server.properties 里），存盘写进临时目录。
func autoEnv(t *testing.T, portA, portB int) (*Manager, *Instance, *Instance) {
	t.Helper()
	mk := func(name string, port int, created time.Time) *Instance {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte("server-port="+strconv.Itoa(port)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return &Instance{Settings: Settings{Name: name, Core: "paper", MC: "1.21.4", CreatedAt: created}, Dir: dir, Console: newConsole()}
	}
	now := time.Now()
	a, b := mk("a", portA, now.Add(-time.Hour)), mk("b", portB, now)
	return &Manager{insts: map[string]*Instance{"a": a, "b": b}, creating: map[string]bool{}}, a, b
}

// 只拨「随 MineDeck 启动」：别的（崩溃重启、任务表）一项不动；存进 instance.json，读回来还在；关掉照样只动这一项。
// 两个窗口各拨各的：A 拨崩溃重启、B 拨随 MineDeck 启动，两边的改动都在（只发改了的那一项，#47）。
func TestPolicyPatchAutoStart(t *testing.T) {
	m, i := policyEnv(t)
	i.Policies = Policies{Schedules: []Schedule{schedY}}
	on, off := true, false
	if _, err := m.PatchPolicies("t", PolicyPatch{CrashRestart: &on}); err != nil { // 窗口 A
		t.Fatal(err)
	}
	got, err := m.PatchPolicies("t", PolicyPatch{AutoStart: &on}) // 窗口 B
	if err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]Policies{"返回的": got, "内存里的": i.PoliciesSnapshot(), "盘上的": savedPolicies(t, i)} {
		if !p.AutoStart || !p.CrashRestart || !slices.Equal(p.Schedules, []Schedule{schedY}) {
			t.Errorf("%s应是崩溃重启开、随 MineDeck 启动开、任务表不变：%+v", name, p)
		}
	}
	if _, err := m.PatchPolicies("t", PolicyPatch{AutoStart: &off}); err != nil {
		t.Fatal(err)
	}
	if p := savedPolicies(t, i); p.AutoStart || !p.CrashRestart {
		t.Errorf("关掉随 MineDeck 启动以后应只动这一项：%+v", p)
	}
	// 老写法整张替换（UpdatePolicies，AI 或旧页面发 schedules + crashRestart）不碰这一项
	if _, err := m.PatchPolicies("t", PolicyPatch{AutoStart: &on}); err != nil {
		t.Fatal(err)
	}
	if err := m.UpdatePolicies("t", Policies{CrashRestart: false, Schedules: nil}); err != nil {
		t.Fatal(err)
	}
	if p := savedPolicies(t, i); !p.AutoStart {
		t.Errorf("整张替换任务表不该关掉随 MineDeck 启动：%+v", p)
	}
}

// 两台端口相同：一台开着「随 MineDeck 启动」时，另一台打不开（报错里点名是哪台、哪个端口），盘上不变；
// 已经开着的那台照常能关；端口不同的两台都能开（#47，作者 12-09 定的「保存时拦下」）。
func TestAutoStartClashSamePort(t *testing.T) {
	m, _, b := autoEnv(t, 25565, 25565)
	on, off := true, false
	if _, err := m.PatchPolicies("a", PolicyPatch{AutoStart: &on}); err != nil {
		t.Fatal(err)
	}
	_, err := m.PatchPolicies("b", PolicyPatch{AutoStart: &on})
	if err == nil || !strings.Contains(err.Error(), "「a」也随 MineDeck 启动") || !strings.Contains(err.Error(), "25565") {
		t.Fatalf("同端口的第二台应拦下并点名：%v", err)
	}
	if b.PoliciesSnapshot().AutoStart {
		t.Error("拦下以后内存里不该改")
	}
	if _, err := os.Stat(filepath.Join(b.Dir, "instance.json")); err == nil {
		t.Error("拦下以后不该写盘")
	}
	// 拦下的只是「打开」：b 拨别的照常能存，a 照常能关
	if _, err := m.PatchPolicies("b", PolicyPatch{CrashRestart: &on}); err != nil {
		t.Errorf("b 只拨崩溃重启不该被拦：%v", err)
	}
	if _, err := m.PatchPolicies("a", PolicyPatch{AutoStart: &off}); err != nil {
		t.Errorf("已经开着的照常能关：%v", err)
	}
	if _, err := m.PatchPolicies("b", PolicyPatch{AutoStart: &on}); err != nil {
		t.Errorf("a 关掉以后 b 能开：%v", err)
	}

	m2, _, _ := autoEnv(t, 25565, 25566)
	if _, err := m2.PatchPolicies("a", PolicyPatch{AutoStart: &on}); err != nil {
		t.Fatal(err)
	}
	if _, err := m2.PatchPolicies("b", PolicyPatch{AutoStart: &on}); err != nil {
		t.Errorf("端口不同的两台都能开：%v", err)
	}
}

// 复制一份再接管 MineDeck 管过的文件夹：定时任务、崩溃重启照旧带过来，「随 MineDeck 启动」清掉（复制出来的是另一台，
// 原来那台要是还在列表里，两台一起开会抢端口，#47）。原位接管（TestReleaseThenAdoptBack 那条路）照旧带着。
func TestAdoptCopyClearsAutoStart(t *testing.T) {
	oldBase, oldServers := app.Base, app.ServersDir
	tmp := t.TempDir()
	app.Base = filepath.Join(tmp, "app")
	app.ServersDir = filepath.Join(app.Base, "servers")
	_ = os.MkdirAll(app.ServersDir, 0o755)
	t.Cleanup(func() { app.Base, app.ServersDir = oldBase, oldServers })

	srcDir := filepath.Join(tmp, "old-server")
	_ = os.MkdirAll(filepath.Join(srcDir, "world"), 0o755)
	makePaperJarFile(t, filepath.Join(srcDir, "paper-1.21.4.jar"))
	_ = os.WriteFile(filepath.Join(srcDir, "server.properties"), []byte("server-port=25565\n"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "eula.txt"), []byte("eula=true\n"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "world", "level.dat"), []byte("world-data"), 0o644)
	prev := `{"name":"老服","core":"paper","mc":"1.21.4","launchTarget":"jar:paper-1.21.4.jar",` +
		`"policies":{"crashRestart":true,"autoStart":true,"schedules":[{"type":"restart","at":"04:00"}]}}`
	_ = os.WriteFile(filepath.Join(srcDir, "instance.json"), []byte(prev), 0o644)
	fakeJava := makeFakeJavaExe(t, filepath.Join(tmp, "jdk"))

	m, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	id, err := m.AdoptAsync(AdoptReq{Dir: srcDir, Name: "复制出来的", Core: mcsrc.CorePaper, MC: "1.21.4", LaunchTarget: "jar:paper-1.21.4.jar",
		XmxMB: 2048, JavaMajor: 21, JavaPath: fakeJava, EULA: true, Place: "copy"})
	if err != nil {
		t.Fatalf("AdoptAsync(copy) 失败: %v", err)
	}
	if sn := waitTask(t, m, id); sn.Err != "" {
		t.Fatalf("复制接管任务失败: %+v", sn)
	}
	got, err := m.Get("复制出来的")
	if err != nil {
		t.Fatal(err)
	}
	p := got.PoliciesSnapshot()
	if p.AutoStart {
		t.Error("复制一份再接管：随 MineDeck 启动应清掉")
	}
	if !p.CrashRestart || len(p.Schedules) != 1 {
		t.Errorf("崩溃重启、定时任务应照旧带过来：%+v", p)
	}
}
