package inst

import (
	"errors"
	"os"
	"testing"
	"time"

	"minedeck/internal/fakeserver"
	"minedeck/internal/mcsrc"
)

// exitServers 几台能开能停的假服务器（测试程序自己扮演服务端），用例结束时还开着的一律结束掉。
func exitServers(t *testing.T, names ...string) (*Manager, []*Instance) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(fakeserver.Env, "1")
	var list []*Instance
	for _, n := range names {
		list = append(list, autoInst(t, n, mcsrc.CoreVanilla, exe, false))
	}
	m := autoManager(list...)
	t.Cleanup(func() {
		for _, i := range list {
			if i.Status() != "stopped" {
				_ = m.Kill(i.Name)
				waitStatus(t, i, "stopped")
			}
		}
	})
	return m, list
}

func startAndWait(t *testing.T, m *Manager, i *Instance) {
	t.Helper()
	if err := m.Start(i.Name); err != nil {
		t.Fatalf("%s 启动失败：%v", i.Name, err)
	}
	waitStatus(t, i, "running")
}

// awaitExit 等 c 里来东西，30 秒等不到就算失败。
func awaitExit[T any](t *testing.T, what string, c <-chan T) (v T) {
	t.Helper()
	select {
	case v = <-c:
	case <-time.After(30 * time.Second):
		t.Fatalf("%s：一直没有等到", what)
	}
	return v
}

// 退出时停哪几台一开始就定下来。B 的启动请求在那以前就收下了、还卡在开服前的检查里：名单定了以后再放开它，也不能起来，
// 不然没人去停它，程序一退出就被强行结束。
func TestShutdownForExitRefusesPendingStart(t *testing.T) {
	m, l := exitServers(t, "退出-A", "退出-B")
	a, b := l[0], l[1]
	startAndWait(t, m, a)
	checking, release := make(chan struct{}), make(chan struct{})
	m.SetStartHook(func(name string) {
		if name == b.Name {
			close(checking)
			<-release
		}
	})
	started := make(chan error, 1)
	go func() { started <- m.Start(b.Name) }()
	awaitExit(t, "B 走到开服前的检查", checking)

	stopped := make(chan struct{})
	go func() { defer close(stopped); m.ShutdownForExit(30 * time.Second) }()
	for end := time.Now().Add(30 * time.Second); a.Status() == "running"; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("A 一直没有开始停")
		}
	}
	close(release) // A 已经在停：名单早就定了
	if err := awaitExit(t, "B 的启动结果", started); !errors.Is(err, errExiting) {
		t.Errorf("B 应启动不了、并说明正在退出，得到 %v", err)
	}
	awaitExit(t, "停服", stopped)
	if sa, sb := a.Status(), b.Status(); sa != "stopped" || sb != "stopped" {
		t.Errorf("A 应已停下、B 不该起来，现在是 %s、%s", sa, sb)
	}
	if b.LastStartError() != "" {
		t.Errorf("不是 B 起不来，不该留下「上次没能启动」：%q", b.LastStartError())
	}
}

// 正在重启的服务器停下以后不再起来。
func TestShutdownForExitEndsRestart(t *testing.T) {
	m, l := exitServers(t, "退出-重启")
	a := l[0]
	startAndWait(t, m, a)
	restarting, release := make(chan struct{}), make(chan struct{})
	m.SetStartHook(func(string) { close(restarting); <-release }) // 停下来了，正要再启动
	done := make(chan error, 1)
	go func() { done <- m.Restart(a.Name) }()
	awaitExit(t, "重启走到再启动那一步", restarting)
	m.ShutdownForExit(30 * time.Second)
	close(release)
	if err := awaitExit(t, "重启的结果", done); !errors.Is(err, errExiting) {
		t.Errorf("退出途中的重启应报正在退出，得到 %v", err)
	}
	if st := a.Status(); st != "stopped" {
		t.Errorf("不该再起来，现在是 %s", st)
	}
}

// 停服途中才登记好的服务器（新建、接管正好这时做完）、中途解除了换地图封锁的服务器，一样不能再启动。
func TestShutdownForExitCoversLateInstances(t *testing.T) {
	m, l := exitServers(t, "退出-原有的")
	m.ShutdownForExit(30 * time.Second)
	late := autoInst(t, "退出-后登记的", mcsrc.CoreVanilla, l[0].JavaPath, false)
	m.mu.Lock()
	m.insts[late.Name] = late
	m.mu.Unlock()
	m.SetWorldBlock(l[0].Name, "")
	for _, i := range []*Instance{l[0], late} {
		if err := m.Start(i.Name); !errors.Is(err, errExiting) {
			t.Errorf("%s 应启动不了，得到 %v", i.Name, err)
		}
	}
}

// 更新以前也会停掉全部服务器（ShutdownAll）。更新没成时程序接着用，服务器要能照常再启动。
func TestShutdownAllAllowsLaterStart(t *testing.T) {
	m, l := exitServers(t, "更新前停服")
	startAndWait(t, m, l[0])
	m.ShutdownAll(30 * time.Second)
	if st := l[0].Status(); st != "stopped" {
		t.Fatalf("应已停下，还是 %s", st)
	}
	startAndWait(t, m, l[0])
}

// 「随 MineDeck 启动」正开到一半就退出程序：不算这台起不来，不留「上次没能启动」，也不提醒。
func TestAutoStartInterruptedByExit(t *testing.T) {
	shortAutoPoll(t)
	m, l := exitServers(t, "自动-退出打断")
	i := l[0]
	i.Policies.AutoStart = true
	checking, release := make(chan struct{}), make(chan struct{})
	m.SetStartHook(func(string) { close(checking); <-release })
	result := make(chan []AutoStartFailure, 1)
	go func() {
		result <- m.AutoStartAll(AutoStartOptions{Delay: time.Millisecond, NetReady: func() bool { return true }, StepWait: 20 * time.Second,
			Notify: func(f []AutoStartFailure) { t.Errorf("不该提醒：%+v", f) }})
	}()
	awaitExit(t, "走到开服前的检查", checking)
	m.ShutdownForExit(30 * time.Second)
	close(release)
	if fails := awaitExit(t, "自动开服的结果", result); len(fails) != 0 {
		t.Errorf("不该算没成：%+v", fails)
	}
	if msg, _ := loadStartFail(i.Dir); msg != "" || i.LastStartError() != "" {
		t.Errorf("不该留下「上次没能启动」：%q / %q", msg, i.LastStartError())
	}
}
