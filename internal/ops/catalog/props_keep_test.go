package catalog

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"minedeck/internal/atomicfile"
	"minedeck/internal/ops"
	"minedeck/internal/serverprops"
)

// 服务器执行 whitelist on / off 时按内存里的值改写整份 server.properties，
// 这一次运行里保存、等重启生效的项被改回。MineDeck 记着这些项，服务器改写完再写回去。
// 假服务器在 MINEDECK_FAKE_REWRITE=1 时照这样改写（见 gamechat_test.go 的 fakeServer）。

// saveProps 像设置页那样保存几项 server.properties。
func (e *wlEnv) saveProps(kv ...string) {
	e.t.Helper()
	var pairs []map[string]string
	for k := 0; k+1 < len(kv); k += 2 {
		pairs = append(pairs, map[string]string{"key": kv[k], "value": kv[k+1]})
	}
	if _, err := e.reg.Do(context.Background(), localUI, "instance.props.set", ops.ArgsOf(map[string]any{"inst": wlInst, "pairs": pairs})); err != nil {
		e.t.Fatal(err)
	}
}

// propsNow 文件现在的样子：按服务端的读法取到的各项，以及假服务器改写过没有。
func (e *wlEnv) propsNow() (props map[string]string, rewritten bool) {
	b, _ := os.ReadFile(e.props)
	return serverprops.JavaProps(b), strings.HasPrefix(string(b), fakeRewriteMark)
}

// waitProps 等文件被假服务器改写过，并且各项是 want 给的值。
func (e *wlEnv) waitProps(what string, want ...string) {
	e.t.Helper()
	ok := func() bool {
		props, rewritten := e.propsNow()
		for k := 0; k+1 < len(want); k += 2 {
			if props[want[k]] != want[k+1] {
				return false
			}
		}
		return rewritten
	}
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			props, rewritten := e.propsNow()
			if i, err := e.mgr.Get(wlInst); err == nil {
				e.t.Logf("服务器状态 %s，控制台：\n%s\n收到的标准输入：%v", i.Status(), strings.Join(i.Console.Lines(), "\n"), e.stdinLines())
			}
			e.t.Fatalf("%s：等了 10 秒，文件里是 %v（服务器改写过：%v），应有 %v", what, props, rewritten, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// switched 假服务器到现在说了几次「白名单开关变了」。
func (e *wlEnv) switched() int {
	i, err := e.mgr.Get(wlInst)
	if err != nil {
		return 0
	}
	n := 0
	for _, l := range i.Console.Lines() {
		if whitelistChangedRe.MatchString(l) {
			n++
		}
	}
	return n
}

// 服务器说完那句话以后，MineDeck 等一小会儿才写回（propsRestoreDelay）。测试里缩短，免得每条都多等。
func init() { propsRestoreDelay = 30 * time.Millisecond }

// settle 再等一会儿：写回是服务器说完那句话、过了 propsRestoreDelay 以后做的，多写的那一次如果有，这时也该写完了。
func settle() { time.Sleep(300 * time.Millisecond) }

// restoreAfter 这条用例里把写回的时刻改成服务器说完那句话 d 以后。要在启动服务器以前调用：
// 改回原值排在停掉服务器之后（Cleanup 后登记的先执行），读这个值的协程那时已经结束。
func restoreAfter(t *testing.T, d time.Duration) {
	t.Helper()
	old := propsRestoreDelay
	propsRestoreDelay = d
	t.Cleanup(func() { propsRestoreDelay = old })
}

// 运行中：设置页保存了简介和人数（等重启生效），再拨白名单开关。服务器按内存里的旧值改写文件，这两项应当被写回去。
// 控制台直接执行 whitelist off 的同样。
func TestSavedPropsSurviveWhitelistRewriteWhileRunning(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_REWRITE", "1")
	e.start("running")
	e.saveProps("motd", "new motd", "max-players", "30")
	if _, err := e.set(localUI, true); err != nil {
		t.Fatal(err)
	}
	e.waitProps("拨开关以后", "white-list", "true", "motd", "new motd", "max-players", "30")

	// 再保存一项，这次由控制台执行命令触发改写
	e.saveProps("view-distance", "6")
	if _, err := e.do(t, localUI, "instance.command", map[string]any{"inst": wlInst, "cmd": "whitelist off"}); err != nil {
		t.Fatal(err)
	}
	e.waitProps("控制台执行命令以后", "white-list", "false", "motd", "new motd", "max-players", "30", "view-distance", "6")
	settle()
	if props, _ := e.propsNow(); props["online-mode"] != "false" || props["white-list"] != "false" {
		t.Errorf("没保存过的项照服务器写的，白名单照服务器现在的状态：%v", props)
	}
}

// 两类真服务器的样子：Paper、Purpur、Folia 改写完不关句柄，一直占着文件；Mohist 在中文系统上用中文回话。
// 写回、再拨开关都要照常。原来前者在 Windows 上写不进去，后者认不出来、不写回。
func TestSavedPropsSurviveOnServersThatHoldTheFileOrSpeakChinese(t *testing.T) {
	for _, env := range []string{"MINEDECK_FAKE_HOLD", "MINEDECK_FAKE_ZH"} {
		t.Run(env, func(t *testing.T) {
			e := newWLEnv(t)
			t.Setenv("MINEDECK_FAKE_REWRITE", "1")
			t.Setenv(env, "1")
			answerWithin(t, 20*time.Second)
			e.start("running")
			e.saveProps("motd", "new motd", "max-players", "30")
			for round, on := range []bool{true, false, true} {
				began := time.Now()
				if _, err := e.set(localUI, on); err != nil {
					t.Fatalf("第 %d 次拨开关：%v", round+1, err)
				}
				if d := time.Since(began); d > 10*time.Second {
					t.Errorf("第 %d 次没认出回话，等满了时限：%v", round+1, d)
				}
				e.waitProps(fmt.Sprintf("第 %d 次拨开关以后", round+1), "white-list", onOffProp(on), "motd", "new motd", "max-players", "30")
				settle()
			}
		})
	}
}

// 连着开、关：服务器连着改写两次。最后文件里的开关是它第二次写的值，保存过的项也在。
//
// 每次操作等服务器回话以后才返回（sendWhitelist），所以下一条命令发出以前，文件里已经是它的新值。
// 原来不等：两条命令可以都先于服务器执行第一条到达，服务器执行两条之间隔得比 propsRestoreDelay 久时，为第一条做的写回
// 撞上它为第二条的改写，文件里的 white-list 停在第一条的值。这条用例在 Windows 的 CI 上因此失败过。
func TestSavedPropsSurviveTwoRewritesInARow(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_REWRITE", "1")
	answerWithin(t, 20*time.Second)
	e.start("running")
	e.saveProps("motd", "new motd")
	for round := 0; round < 5; round++ {
		if _, err := e.set(localUI, true); err != nil {
			t.Fatal(err)
		}
		if _, err := e.set(localUI, false); err != nil {
			t.Fatal(err)
		}
	}
	// 先等十条命令都执行完：只看文件的话，中间某一轮关着、又刚好写回过，也会被当成最后的结果
	waitFor(t, "假服务器执行完十次开关", 10*time.Second, func() bool { return e.switched() >= 10 })
	e.waitProps("连着开关五轮以后", "white-list", "false", "motd", "new motd")
	settle()
	if props, _ := e.propsNow(); props["white-list"] != "false" || props["motd"] != "new motd" {
		t.Errorf("最后应是关着，保存的简介还在：%v", props)
	}
}

// 服务器改写完文件、说完那句话，进程随即没了（这里是强制结束；崩溃、接着点停止或重启也一样）：
// 保存过的设置照样写回，否则下次启动读到的是被改回去的值，再也回不来。
// 这里不用假服务器自己退出的那种模式：那算作崩溃，故障案例在后台处理它的时候用例已经结束，
// 清理函数改回 internal/app 的包级变量，带 -race 运行时会报这两处的数据竞争。
func TestSavedPropsAreWrittenBackEvenIfServerExitsRightAfterRewrite(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_REWRITE", "1")
	restoreAfter(t, time.Second) // 写回排在进程结束以后：下面等它改写完就强制结束，用不了这么久
	i := e.start("running")
	e.saveProps("max-players", "30")
	if _, err := e.do(t, localUI, "instance.command", map[string]any{"inst": wlInst, "cmd": "whitelist on"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "服务器改写完、说了那句话", 10*time.Second, func() bool { return e.switched() >= 1 })
	if err := e.mgr.Kill(wlInst); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "进程结束", 10*time.Second, func() bool { return i.Status() == "stopped" })
	if props, _ := e.propsNow(); props["max-players"] == "30" {
		t.Log("机器太慢，进程结束以前已经写回，这一遍没有摆出「结束以后才写回」的顺序")
	}
	e.waitProps("进程结束以后", "white-list", "true", "max-players", "30")
}

// 保存的请求等文件的锁等了很久（补装文件时那把锁一直占着），这期间服务器启动了：这次保存它没有读到，
// 要算在新的一次运行名下，之后服务器改写时照样写回。
func TestPropsSavedAfterWaitingForFileLockAcrossStartAreWrittenBack(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_REWRITE", "1")
	unlock, err := atomicfile.LockPathContext(context.Background(), e.props)
	if err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	defer once.Do(unlock)
	saved := make(chan error, 1)
	go func() {
		_, err := e.reg.Do(context.Background(), localUI, "instance.props.set", ops.ArgsOf(map[string]any{
			"inst": wlInst, "pairs": []map[string]string{{"key": "max-players", "value": "30"}}}))
		saved <- err
	}()
	// 保存登记上「保存设置」以后就去等文件的锁；再留一点时间，让它确实停在那里
	waitFor(t, "保存登记上", 10*time.Second, func() bool { return e.mgr.WorldUsers(wlInst) != "" })
	time.Sleep(50 * time.Millisecond)

	i := e.start("running")
	waitFor(t, "假服务器读完配置", 10*time.Second, func() bool {
		return strings.Contains(strings.Join(i.Console.Lines(), "\n"), fakeLoadedLine)
	})
	select {
	case err := <-saved:
		t.Fatalf("测试自己没摆对：文件的锁还占着，保存不该结束：%v", err)
	default:
	}
	once.Do(unlock)
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	if _, err := e.do(t, localUI, "instance.command", map[string]any{"inst": wlInst, "cmd": "whitelist on"}); err != nil {
		t.Fatal(err)
	}
	e.waitProps("服务器改写以后", "white-list", "true", "max-players", "30")
}

// retryEvery 这条用例里把没写成以后再试的间隔改成 d，规矩同 restoreAfter。
func retryEvery(t *testing.T, d time.Duration) {
	t.Helper()
	old := propsRestoreRetry
	propsRestoreRetry = d
	t.Cleanup(func() { propsRestoreRetry = old })
}

// lockedBuffer 几个协程同时写的缓冲区。
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// failedAttempts 把程序日志接过来，返回「第 n 次写回没成的那一行出现了没有」。
// 写回是后台做的，没成只记一行日志；用例靠这一行确定某一次确实试过、确实没成，不靠估时间。
// 只认提到 path（这条用例自己的 server.properties）的行：别的用例留下的后台尝试也可能往这里记。
func failedAttempts(t *testing.T, path string) func(n int) bool {
	t.Helper()
	buf := &lockedBuffer{}
	old := log.Writer()
	log.SetOutput(buf)
	t.Cleanup(func() { log.SetOutput(old) })
	return func(n int) bool {
		mark := fmt.Sprintf("「%s」这次运行里保存的设置写回去（第 %d 次）", wlInst, n)
		for _, line := range strings.Split(buf.String(), "\n") {
			if strings.Contains(line, mark) && strings.Contains(line, path) {
				return true
			}
		}
		return false
	}
}

// failNextWriteBack 让接下来的写回碰上一份读不到的文件，返回把文件挪回来的函数。
// 先占住 server.properties 的路径锁再发命令：假服务器改写、说完那句话、退出，写回到了时刻就停在等这把锁的地方。
// 这时把文件挪走再放开锁，写回读不到文件，没写成。先后靠这把锁定下来，不靠估时间。
func (e *wlEnv) failNextWriteBack(cmd string) (back func()) {
	e.t.Helper()
	unlock, err := atomicfile.LockPathContext(context.Background(), e.props)
	if err != nil {
		e.t.Fatal(err)
	}
	var once sync.Once
	defer once.Do(unlock)
	i, _ := e.mgr.Get(wlInst)
	if _, err := e.do(e.t, localUI, "instance.command", map[string]any{"inst": wlInst, "cmd": cmd}); err != nil {
		e.t.Fatal(err)
	}
	waitFor(e.t, "服务器改写以后退出", 10*time.Second, func() bool { return i.Status() == "stopped" })
	if props, rewritten := e.propsNow(); !rewritten || props["max-players"] == "30" {
		e.t.Fatalf("测试自己没摆对：路径锁占着，这时文件应是服务器改写的那一份（改写过：%v）：%v", rewritten, props)
	}
	away := e.props + ".away"
	if err := os.Rename(e.props, away); err != nil {
		e.t.Fatal(err)
	}
	once.Do(unlock)
	return func() {
		e.t.Helper()
		if err := os.Rename(away, e.props); err != nil {
			e.t.Fatal(err)
		}
	}
}

// 到了时刻却没写成（这里是文件一时读不到）：过一会儿再试，文件回来以后写回。
func TestFailedWriteBackIsRetried(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_REWRITE", "1")
	t.Setenv("MINEDECK_FAKE_EXIT_AFTER_REWRITE", "1")
	failed := failedAttempts(t, e.props)
	retryEvery(t, time.Second) // 留出第一次没成以后把文件挪回来的时间
	e.start("running")
	e.saveProps("max-players", "30")
	back := e.failNextWriteBack("whitelist on")
	waitFor(t, "第一次写回没成", 10*time.Second, func() bool { return failed(1) })
	back()
	e.waitProps("再试的那一次以后", "white-list", "true", "max-players", "30")
}

// 试够次数还没写成就不再试，也不留到下一次启动：隔了很久再补的话，
// 可能盖掉服务器停着的这段时间里换地图或者直接改文件留下的值。
func TestWriteBackGivesUpAfterBoundedRetries(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_REWRITE", "1")
	t.Setenv("MINEDECK_FAKE_EXIT_AFTER_REWRITE", "1")
	failed := failedAttempts(t, e.props)
	retryEvery(t, 50*time.Millisecond)
	e.start("running")
	e.saveProps("max-players", "30")
	back := e.failNextWriteBack("whitelist on")
	waitFor(t, "最后一次写回也没成", 10*time.Second, func() bool { return failed(propsRestoreTries) })
	back()
	time.Sleep(400 * time.Millisecond) // 还在试的话（间隔 50 毫秒），这期间会写成
	if props, rewritten := e.propsNow(); !rewritten || props["max-players"] == "30" {
		t.Fatalf("试够次数以后不该再试（改写过：%v）：%v", rewritten, props)
	}
	if failed(propsRestoreTries + 1) {
		t.Error("不该有超出次数的尝试")
	}
	// 也不留到下一次启动
	t.Setenv("MINEDECK_FAKE_EXIT_AFTER_REWRITE", "0")
	e.start("running")
	if props, _ := e.propsNow(); props["max-players"] == "30" {
		t.Errorf("放弃了的不该在起进程以前补上：%v", props)
	}
}

// 写回还没成、等着再试的时候，服务器被占了位，文件里的这一项被有意改成了别的值（换地图就是这样做的）：
// 早先记下的随之作废，起进程以前的那一步不把它盖回去。
// 再试的间隔在这条用例里设得很长：等着的那一次一直留到启动，由起进程以前的那一步来碰它，这一步是同步的，不用估时间。
// 定时再试的那一次走的是同一段判断（restoreKeptProps 里现取 keptKey）。
func TestKeptPropsAreDroppedOnceServerIsTakenOver(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_REWRITE", "1")
	t.Setenv("MINEDECK_FAKE_EXIT_AFTER_REWRITE", "1")
	failed := failedAttempts(t, e.props)
	retryEvery(t, time.Hour)
	i := e.start("running")
	e.saveProps("max-players", "30")
	back := e.failNextWriteBack("whitelist on")
	waitFor(t, "第一次写回没成", 10*time.Second, func() bool { return failed(1) })
	back()
	release, err := e.mgr.BeginWorldChangeInstance(i, "换地图")
	if err != nil {
		t.Fatal(err)
	}
	if err := serverprops.ForceProp(e.props, "max-players", "50"); err != nil {
		t.Fatal(err)
	}
	release()
	t.Setenv("MINEDECK_FAKE_EXIT_AFTER_REWRITE", "0")
	e.start("running")
	if props, _ := e.propsNow(); props["max-players"] != "50" {
		t.Errorf("占过位以后，起进程以前的那一步不该把早先记下的值写回去：%v", props)
	}
}

// 起进程以前插进来的那一次没写成时，把这一次让回给定时的那条线：那条线上的下一次还轮得到，并且能写成。
// 这里直接调这两步来看，不经过定时器。
func TestWriteBackBeforeStartHandsFailedTurnBackToTheTimer(t *testing.T) {
	e := newWLEnv(t)
	i, err := e.mgr.Get(wlInst)
	if err != nil {
		t.Fatal(err)
	}
	c := &cat{Env: Env{Mgr: e.mgr}}
	c.kept.said = map[string]uint64{wlInst: 1}
	c.rememberProps(wlInst, keptKeyOf(i), []serverprops.KV{{Key: "max-players", Value: "30"}})
	rewritten := []byte("white-list=true\nmax-players=20\n") // 服务器改写出来的样子：保存过的一项被改回去了

	// 文件一时读不到：起进程以前的那一次没写成
	away := e.props + ".away"
	if err := os.Rename(e.props, away); err != nil {
		t.Fatal(err)
	}
	c.restoreAttempt(wlInst, 1, 0)
	if got := c.kept.done[wlInst]; got != 0 {
		t.Errorf("没写成的这一次应当让出来：%d", got)
	}
	if err := os.Remove(away); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.props, rewritten, 0o644); err != nil {
		t.Fatal(err)
	}

	// 定时那条线上的下一次
	c.restoreAttempt(wlInst, 1, 2)
	if props := serverprops.JavaPropsOf(e.props); props["max-players"] != "30" || props["white-list"] != "true" {
		t.Errorf("让回去以后，定时那条线上的下一次应当写成：%v", props)
	}
	if got := c.kept.done[wlInst]; got != 1 {
		t.Errorf("写成以后这一次算作写过：%d", got)
	}
}

// 服务器说完那句话就退出，写回的时刻还没到又启动了（用户接着点了重启，或者崩溃以后自动重启）：
// 起新进程以前先把没写回的补上，新进程读到的是保存过的值。
func TestSavedPropsAreWrittenBackBeforeNextStartIfStillPending(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_REWRITE", "1")
	t.Setenv("MINEDECK_FAKE_EXIT_AFTER_REWRITE", "1")
	restoreAfter(t, time.Hour) // 定时的那一次在这条用例里等不到：只看起进程以前补的那一次
	command := func(cmd string) {
		t.Helper()
		if _, err := e.do(t, localUI, "instance.command", map[string]any{"inst": wlInst, "cmd": cmd}); err != nil {
			t.Fatal(err)
		}
	}
	i := e.start("running")
	e.saveProps("max-players", "30")
	command("whitelist on")
	waitFor(t, "服务器改写以后退出", 10*time.Second, func() bool { return i.Status() == "stopped" })
	if props, rewritten := e.propsNow(); !rewritten || props["max-players"] == "30" {
		t.Fatalf("测试自己没摆对：这时文件应是服务器改写的那一份，还没有写回（改写过：%v）：%v", rewritten, props)
	}

	t.Setenv("MINEDECK_FAKE_EXIT_AFTER_REWRITE", "0")
	e.start("running")
	if props, _ := e.propsNow(); props["max-players"] != "30" || props["white-list"] != "true" {
		t.Fatalf("起进程以前应已写回，白名单照服务器改写的：%v", props)
	}
	// 新进程读到的是写回以后的值：它再改写一次，这一项仍是保存的值。上一次运行的记录这时已经作废，不是谁又替它写回的
	command("whitelist off")
	e.waitProps("第二次运行里关白名单以后", "white-list", "false", "max-players", "30")
}

// 服务器说完那句话就退出，写回的时刻还没到，用户又保存了同一项（这时服务器停着）：
// 晚到的那一次写回以后保存的为准，不把它盖回早先保存的值；别的项照常写回。
func TestLateWriteBackKeepsValueSavedAfterServerExited(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_REWRITE", "1")
	t.Setenv("MINEDECK_FAKE_EXIT_AFTER_REWRITE", "1")
	restoreAfter(t, 1500*time.Millisecond) // 留出退出以后再保存一次的时间
	i := e.start("running")
	e.saveProps("max-players", "30", "motd", "new motd")
	if _, err := e.do(t, localUI, "instance.command", map[string]any{"inst": wlInst, "cmd": "whitelist on"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "服务器改写以后退出", 10*time.Second, func() bool { return i.Status() == "stopped" })
	e.saveProps("max-players", "40")
	// 简介要等晚到的那一次写回才回来；那时人数应当还是后保存的 40
	e.waitProps("晚到的写回以后", "white-list", "true", "motd", "new motd", "max-players", "40")
}

// 启动中：拨开关的命令留到启动完成时执行。启动期间保存的设置，无论在拨开关之前还是之后，启动完成以后都还在。
func TestSavedPropsSurviveWhitelistRewriteQueuedWhileStarting(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_STARTING", "1")
	t.Setenv("MINEDECK_FAKE_REWRITE", "1")
	i := e.start("starting")
	// 等服务器把配置读进内存：这以前保存的它会读到，命令执行时就没有可改写的了
	waitFor(t, "假服务器读完配置", 10*time.Second, func() bool {
		return strings.Contains(strings.Join(i.Console.Lines(), "\n"), fakeLoadedLine)
	})
	e.saveProps("motd", "saved before the switch")
	if _, err := e.set(localUI, true); err != nil {
		t.Fatal(err)
	}
	e.saveProps("max-players", "30")
	if _, rewritten := e.propsNow(); rewritten || i.Status() != "starting" {
		t.Fatalf("测试自己没摆对：启动完成以前服务器不该执行命令（改写过：%v，状态 %s）", rewritten, i.Status())
	}
	if err := e.mgr.Command(wlInst, "fake-done"); err != nil {
		t.Fatal(err)
	}
	e.waitProps("启动完成以后", "white-list", "true", "motd", "saved before the switch", "max-players", "30")
}

// 上一次运行里保存的项已经随重启生效，不再写回：重启以后文件被直接改过的，以服务器这一次读到的为准。
// 「换了一次运行就作废」在写回和记下两处各判一次，分两次重启各看一处。
func TestSavedPropsFromEarlierRunAreNotWrittenBack(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_REWRITE", "1")
	command := func(cmd string) {
		t.Helper()
		if _, err := e.do(t, localUI, "instance.command", map[string]any{"inst": wlInst, "cmd": cmd}); err != nil {
			t.Fatal(err)
		}
	}
	// 停服，再把文件里的一项直接改掉（不经 MineDeck）
	stopAndEdit := func(from, to string) {
		t.Helper()
		i, _ := e.mgr.Get(wlInst)
		if err := e.mgr.Stop(wlInst); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "服务器停下", 10*time.Second, func() bool { return i.Status() == "stopped" })
		b, _ := os.ReadFile(e.props)
		if !strings.Contains(string(b), from) {
			t.Fatalf("测试自己没摆对：停服以后文件里应有 %q：\n%s", from, b)
		}
		if err := os.WriteFile(e.props, []byte(strings.Replace(string(b), from, to, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	e.start("running")
	e.saveProps("motd", "saved in the first run")
	stopAndEdit("motd=saved in the first run", "motd=edited by hand")

	// 第二次运行里还没有保存过任何项：开白名单，上一次记的不该写回来
	e.start("running")
	command("whitelist on")
	e.waitProps("第二次运行里开白名单以后", "white-list", "true", "motd", "edited by hand")
	settle()
	if props, _ := e.propsNow(); props["motd"] != "edited by hand" {
		t.Errorf("上一次运行里保存的值不该写回来：%v", props)
	}
	e.saveProps("max-players", "30")
	stopAndEdit("max-players=30", "max-players=25")

	// 第三次运行里先保存一项，再关白名单：这一次保存的写回，上一次保存的那一项仍是服务器读到的值
	e.start("running")
	e.saveProps("view-distance", "6")
	command("whitelist off")
	e.waitProps("第三次运行里保存以后关白名单", "white-list", "false", "view-distance", "6", "max-players", "25", "motd", "edited by hand")
	settle()
	if props, _ := e.propsNow(); props["view-distance"] != "6" || props["max-players"] != "25" {
		t.Errorf("这一次保存的应写回，上一次保存的不该：%v", props)
	}
}

// 设置页保存的 white-list 不在记录里：这一项以服务器改写的为准，写回去的话文件就和运行中的服务器相反了。
// 用控制台的命令来开和关：这时 MineDeck 自己不写这一项，文件里是什么全看服务器怎么改写、MineDeck 怎么写回。
func TestSavedWhitelistValueIsNotWrittenBack(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_REWRITE", "1")
	e.start("running")
	e.saveProps("white-list", "true", "motd", "new motd")
	command := func(cmd string) {
		t.Helper()
		if _, err := e.do(t, localUI, "instance.command", map[string]any{"inst": wlInst, "cmd": cmd}); err != nil {
			t.Fatal(err)
		}
	}
	command("whitelist on")
	e.waitProps("开启以后", "white-list", "true", "motd", "new motd")
	command("whitelist off")
	e.waitProps("关闭以后", "white-list", "false", "motd", "new motd")
	settle()
	if props, _ := e.propsNow(); props["white-list"] != "false" || props["motd"] != "new motd" {
		t.Errorf("白名单应是服务器现在的状态，别的项照保存的：%v", props)
	}
}

// 没有要写回的项时，拨开关以后不多写一次文件：停着时保存的，服务器启动时自己读到了，
// 记在上一次运行名下的那份记录启动以后就作废。
func TestNothingIsWrittenBackWhenNothingWasSavedWhileRunning(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_REWRITE", "1")
	e.saveProps("motd", "saved while stopped")
	e.start("running")
	if _, err := e.set(localUI, true); err != nil {
		t.Fatal(err)
	}
	e.waitProps("拨开关以后", "white-list", "true", "motd", "saved while stopped")
	settle()
	b, _ := os.ReadFile(e.props)
	st, _ := os.Stat(e.props)
	settle()
	again, _ := os.ReadFile(e.props)
	if st2, _ := os.Stat(e.props); string(again) != string(b) || !st2.ModTime().Equal(st.ModTime()) {
		t.Errorf("没有要写回的项，文件不该再被写一次：\n%s\n%s", b, again)
	}
	// 服务器写的那一份原样留着：第一行是它的标记，后面是它内存里的各项
	if !strings.HasPrefix(string(b), fakeRewriteMark+"\nmotd=saved while stopped\n") {
		t.Errorf("文件应当就是服务器改写的那一份：\n%s", b)
	}
}

// 服务器连着说了几次白名单开关变了：只有最近的一次轮到写回，并且只轮到一次。
// 前面几次各自到了时刻也不写：那时读到的可能是它两次改写之间的那一份。
func TestOnlyLatestWhitelistLineGetsToWriteBackAndOnlyOnce(t *testing.T) {
	c := &cat{}
	c.kept.said = map[string]uint64{"s": 3}
	if c.takeRestore("s", 1) || c.takeRestore("s", 2) {
		t.Error("后面又说过了，前面的几次不该轮到")
	}
	if !c.takeRestore("s", 3) {
		t.Error("最近的一次应当轮到")
	}
	if c.takeRestore("s", 3) {
		t.Error("同一次不该轮到两遍：起进程以前补过了，定时的那一次就不再写")
	}
	c.untakeRestore("s", 2)
	if c.takeRestore("s", 3) {
		t.Error("让出来的不是领走的那一次，不该有变化")
	}
	c.untakeRestore("s", 3)
	if !c.takeRestore("s", 3) {
		t.Error("没写成、让出来以后，应当能再轮到一次")
	}
	if c.takeRestore("other", 0) {
		t.Error("一次也没说过的服务器没有可写回的")
	}
}

// 起进程以前补写回的那一步，要等正在进行的一次写回做完才返回：
// 否则新进程可能在写回做到一半时起来，读到的还是被改回去的值。
func TestRestoreBeforeStartWaitsForOneInProgress(t *testing.T) {
	c := &cat{}
	c.kept.said = map[string]uint64{"s": 1}
	c.kept.done = map[string]uint64{"s": 1} // 定时的那一次已经领走，正在写
	inProgress := &sync.Mutex{}
	c.kept.work = map[string]*sync.Mutex{"s": inProgress}
	inProgress.Lock()
	returned := make(chan struct{})
	go func() {
		c.restorePendingProps("s")
		close(returned)
	}()
	select {
	case <-returned:
		t.Fatal("写回还在进行，起进程以前的那一步不该先返回")
	case <-time.After(150 * time.Millisecond):
	}
	inProgress.Unlock()
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Fatal("写回做完以后，起进程以前的那一步应当返回")
	}
}

// 认服务器说白名单开关变了的那一行：各版本、各核心的写法，以及不该认的几种。
func TestWhitelistChangedLine(t *testing.T) {
	yes := []string{
		`[20:30:42] [Server thread/INFO]: System chat: Whitelist is now turned on`,
		`[20:30:50] [Server thread/INFO]: System chat: Whitelist is now turned off`,
		`[20:39:25] [Server thread/INFO]: Whitelist is now turned on`,
		`[30Dec2026 20:38:10.754] [Server thread/INFO] [net.minecraft.server.MinecraftServer/]: Whitelist is now turned on`,
		`[12:00:01] [Server thread/INFO]: [Steve: Whitelist is now turned off]`,
		`[12:00:01] [Server thread/INFO]: Turned on the whitelist`,
		`[12:00:01] [Server thread/INFO]: [Steve: Turned off the whitelist]`,
		// 游戏的官方中文译文（Mohist 照它说）：简体、繁体、香港，1.13 起和更早
		`[13:16:51 INFO]: 白名单已开启`, `[13:16:51 INFO]: [Steve: 白名单已关闭]`, `[13:16:51 INFO]: 白名单验证已启用`, `[13:16:51 INFO]: 白名单验证已关闭`,
		`[13:16:51 INFO]: 已啟用白名單`, `[13:16:51 INFO]: 已關閉白名單`, `[13:16:51 INFO]: 啟用白名單`, `[13:16:51 INFO]: 開啟白名單`, `[13:16:51 INFO]: 關閉白名單`,
		`[13:16:51 INFO]: 白名單已啟用`, `[13:16:51 INFO]: 白名單已關閉`,
	}
	already := []string{
		`[20:30:42] [Server thread/INFO]: System chat: Whitelist is already turned on`,
		`[13:16:51 INFO]: 白名单原已开启`, `[13:16:51 INFO]: 白名单原已关闭`, `[13:16:51 INFO]: 白名單已經啟用`, `[13:16:51 INFO]: 白名單已經關閉`,
		`[13:16:51 INFO]: 白名單原本已啟用`, `[13:16:51 INFO]: 白名單原本已關閉`,
	}
	no := []string{
		`[20:30:42] [Server thread/INFO]: Reloaded the whitelist`,
		`[13:16:51 INFO]: 已重新读取白名单`, `[13:16:51 INFO]: 白名单中共有2名玩家：Steve354, Alex354`, `[13:16:51 INFO]: 已將 Steve 加入白名單`,
		`[20:30:42] [Server thread/INFO]: There are 2 whitelisted player(s): Steve, Alex`,
		`[20:30:42] [Server thread/INFO]: Added Steve to the whitelist`,
		`[20:30:42] [Server thread/INFO]: Done (1.0s)! For help, type "help"`,
	}
	check := func(lines []string, changed, answered bool) {
		for _, l := range lines {
			if got := whitelistChangedRe.MatchString(l); got != changed {
				t.Errorf("开关变了没有：认成 %v：%s", got, l)
			}
			if got := whitelistAnswerRe.MatchString(l); got != answered {
				t.Errorf("回话了没有：认成 %v：%s", got, l)
			}
		}
	}
	check(yes, true, true)
	check(already, false, true)
	check(no, false, false)
}
