package inst

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/events"
	"minedeck/internal/fakeserver"
	"minedeck/internal/mcsrc"
)

// autoInst 一台停着的服务器：端口取一个空着的写进 server.properties；java 是要用的 java.exe（测试程序本身就扮演服务端）。
func autoInst(t *testing.T, name string, core mcsrc.Core, java string, auto bool) *Instance {
	t.Helper()
	dir := t.TempDir()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte(fmt.Sprintf("server-port=%d\n", port)), 0o644); err != nil {
		t.Fatal(err)
	}
	return &Instance{Settings: Settings{Name: name, Core: core, MC: "1.21.4", JavaPath: java, XmxMB: 64, XmsMB: 64,
		LaunchTarget: "jar:server.jar", Policies: Policies{AutoStart: auto}}, Dir: dir, Console: newConsole()}
}

func autoManager(list ...*Instance) *Manager {
	m := &Manager{insts: map[string]*Instance{}, creating: map[string]bool{}}
	for _, i := range list {
		m.insts[i.Name] = i
	}
	return m
}

// 收事件：只收这几台服务器的 instance.startfail
func collectStartFail(t *testing.T, prefix string) func() []map[string]any {
	var mu sync.Mutex
	var got []map[string]any
	events.Subscribe(func(e events.Event) {
		if n, _ := e.Data["instance"].(string); e.Type == "instance.startfail" && strings.HasPrefix(n, prefix) {
			mu.Lock()
			got = append(got, e.Data)
			mu.Unlock()
		}
	})
	return func() []map[string]any {
		deadline := time.Now().Add(3 * time.Second)
		for {
			mu.Lock()
			out := slices.Clone(got)
			mu.Unlock()
			if len(out) > 0 || time.Now().After(deadline) {
				time.Sleep(50 * time.Millisecond) // 后面要是还有，等它到齐
				mu.Lock()
				out = slices.Clone(got)
				mu.Unlock()
				return out
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func shortAutoPoll(t *testing.T) {
	old := autoStartPoll
	autoStartPoll = 50 * time.Millisecond
	t.Cleanup(func() { autoStartPoll = old })
}

// 开了「随 MineDeck 启动」的依次开（#47）：游戏服在前、代理端在后，同类按名字；没开这一项的、已经开着的不碰。
func TestAutoStartListOrder(t *testing.T) {
	m := autoManager(
		autoInst(t, "代理", mcsrc.CoreVelocity, "java", true),
		autoInst(t, "b 生存", mcsrc.CorePaper, "java", true),
		autoInst(t, "a 整合包", mcsrc.CoreForge, "java", true),
		autoInst(t, "c 没开", mcsrc.CorePaper, "java", false),
	)
	var names []string
	for _, i := range m.autoStartList() {
		names = append(names, i.Name)
	}
	if want := []string{"a 整合包", "b 生存", "代理"}; !slices.Equal(names, want) {
		t.Fatalf("顺序：%v，应为 %v", names, want)
	}
}

// 一遍走下来：开得起来的进入运行中；找不到 Java 的记成「上次没能启动」（落盘，重开 MineDeck 还在）；没开这一项的、已经开着的不碰。
// 每台试过的各记一条操作记录（instance.start，操作者「随 MineDeck 启动」），没成的发 instance.startfail（auto 为真），最后 Notify 一次。
func TestAutoStartAll(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeserver.Env, "1")
	shortAutoPoll(t)
	ok := autoInst(t, "自动-能开", mcsrc.CoreVanilla, exe, true)
	nojava := autoInst(t, "自动-没Java", mcsrc.CoreVanilla, filepath.Join(t.TempDir(), "java.exe"), true)
	off := autoInst(t, "自动-没开", mcsrc.CoreVanilla, exe, false)
	busy := autoInst(t, "自动-开着", mcsrc.CoreVanilla, exe, true)
	busy.state = "running" // 用户已经点了启动（没有进程，只看状态）
	m := autoManager(ok, nojava, off, busy)
	var mu sync.Mutex
	var acts []AutoAction
	m.SetAutoHook(func(a AutoAction) { mu.Lock(); acts = append(acts, a); mu.Unlock() })
	gotEvents := collectStartFail(t, "自动-")
	var notified [][]AutoStartFailure
	t.Cleanup(func() { _ = m.Kill(ok.Name); waitStatus(t, ok, "stopped") })

	fails := m.AutoStartAll(AutoStartOptions{Delay: time.Millisecond, NetReady: func() bool { return true }, StepWait: 20 * time.Second,
		Notify: func(f []AutoStartFailure) { notified = append(notified, f) }})

	if st := ok.Status(); st != "running" {
		t.Errorf("能开的那台应在运行中：%s", st)
	}
	if len(fails) != 1 || fails[0].Name != nojava.Name || !strings.Contains(fails[0].Err, "找不到这台服务器用的 Java") {
		t.Fatalf("没成的应只有找不到 Java 的那台：%+v", fails)
	}
	if len(notified) != 1 || !slices.Equal(notified[0], fails) {
		t.Errorf("Notify 应调一次、带着没成的：%+v", notified)
	}
	if msg, _ := loadStartFail(nojava.Dir); !strings.Contains(msg, "找不到这台服务器用的 Java") || nojava.LastStartError() == "" {
		t.Errorf("找不到 Java 应记成「上次没能启动」并落盘：%q / %q", msg, nojava.LastStartError())
	}
	if off.Status() != "stopped" || slices.ContainsFunc(off.Console.Lines(), func(l string) bool { return strings.Contains(l, AutoStartActor) }) {
		t.Error("没开这一项的不该碰")
	}
	mu.Lock()
	defer mu.Unlock()
	var tried []string
	for _, a := range acts {
		if a.Op != "instance.start" || a.Actor != AutoStartActor {
			t.Errorf("操作记录：%+v", a)
		}
		tried = append(tried, a.Args["inst"].(string))
		if (a.Err != nil) != (a.Args["inst"] == nojava.Name) {
			t.Errorf("%s 的操作记录成败不对：%v", a.Args["inst"], a.Err)
		}
	}
	slices.Sort(tried)
	if want := []string{nojava.Name, ok.Name}; !slices.Equal(tried, want) {
		t.Errorf("应只试了这两台：%v", tried)
	}
	evs := gotEvents()
	if len(evs) != 1 || evs[0]["instance"] != nojava.Name || evs[0]["auto"] != true || evs[0]["error"] != fails[0].Err {
		t.Errorf("instance.startfail 事件：%+v", evs)
	}
}

// 进程起来了、却在启动完成前退出（没同意 EULA 那种）：也算没成，记成「上次没能启动」；不重试（#47「不会无限重试」）。
func TestAutoStartEarlyExit(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeserver.Env, "1")
	t.Setenv(fakeserver.EarlyExitEnv, "1")
	shortAutoPoll(t)
	i := autoInst(t, "提前退出", mcsrc.CoreVanilla, exe, true)
	m := autoManager(i)
	fails := m.AutoStartAll(AutoStartOptions{Delay: time.Millisecond, NetReady: func() bool { return true }, StepWait: 20 * time.Second})
	if len(fails) != 1 || fails[0].Err != startEarlyExitMsg {
		t.Fatalf("启动完成前退出应算没成：%+v（控制台 %q）", fails, i.Console.Lines())
	}
	if i.LastStartError() != startEarlyExitMsg {
		t.Errorf("应记成「上次没能启动」：%q", i.LastStartError())
	}
	time.Sleep(300 * time.Millisecond)
	n := 0
	for _, l := range i.Console.Lines() {
		if strings.HasPrefix(l, "[MineDeck] 启动: ") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("只该启动一次（不重试）：%d 次", n)
	}
}

// 没同意协议（还没落盘）时不开；程序正在退出时等的那一下就停，不再往下开。
func TestAutoStartSkips(t *testing.T) {
	i := autoInst(t, "不该开", mcsrc.CoreVanilla, filepath.Join(t.TempDir(), "java.exe"), true)
	m := autoManager(i)
	app.SetStorageReady(false)
	got := m.AutoStartAll(AutoStartOptions{Delay: time.Millisecond, NetReady: func() bool { return true }})
	app.SetStorageReady(true)
	if got != nil || i.LastStartError() != "" {
		t.Errorf("没同意协议时不该开：%+v %q", got, i.LastStartError())
	}
	m.closing.Store(true)
	if got := m.AutoStartAll(AutoStartOptions{Delay: time.Hour, NetReady: func() bool { return true }}); got != nil || i.LastStartError() != "" {
		t.Errorf("程序正在退出时不该开：%+v %q", got, i.LastStartError())
	}
}

// 名单是一开始定的，轮到某一台之前有人把它的「随 MineDeck 启动」关了：不再开它（等网络、等前面几台加起来可能有几分钟）。
func TestAutoStartSkipsTurnedOffWhileWaiting(t *testing.T) {
	shortAutoPoll(t)
	i := autoInst(t, "等的时候关了", mcsrc.CoreVanilla, filepath.Join(t.TempDir(), "java.exe"), true)
	m := autoManager(i)
	turnOff := func() bool { // 等网络的那一步里关掉（这时名单已经定了）
		i.procMu.Lock()
		i.Policies.AutoStart = false
		i.procMu.Unlock()
		return true
	}
	fails := m.AutoStartAll(AutoStartOptions{Delay: time.Millisecond, NetReady: turnOff})
	if fails != nil || i.LastStartError() != "" ||
		slices.ContainsFunc(i.Console.Lines(), func(l string) bool { return strings.Contains(l, AutoStartActor) }) {
		t.Fatalf("等的时候关掉的不该再开：%+v %q %q", fails, i.LastStartError(), i.Console.Lines())
	}
}
