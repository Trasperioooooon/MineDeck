package catalog

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
	"minedeck/internal/serverprops"
)

// 白名单开关（instance.whitelist.set）：写 server.properties 和通知服务器进程由一次操作完成。

const wlInst = "生存服"

// wlEnv 在游戏内 AI 的测试环境上加几样看结果用的函数：文件里的开关、假服务器收到的白名单命令。
type wlEnv struct {
	*gameEnv
	t     *testing.T
	props string
}

func newWLEnv(t *testing.T) *wlEnv {
	t.Helper()
	e := newGameEnv(t)
	return &wlEnv{gameEnv: e, t: t, props: filepath.Join(e.dir, "server.properties")}
}

// fileOn server.properties 里的 white-list，按服务端的读法；set 为假表示没有这一项。
func (e *wlEnv) fileOn() (on, set bool) {
	v, ok := serverprops.JavaPropsOf(e.props)["white-list"]
	return v == "true", ok
}

// sent 假服务器的控制台依次收到的白名单命令。
func (e *wlEnv) sent() []string {
	var out []string
	for _, l := range e.stdinLines() {
		if strings.HasPrefix(l, "whitelist ") {
			out = append(out, l)
		}
	}
	return out
}

func (e *wlEnv) set(c ops.Caller, on bool) (whitelistResult, error) {
	e.t.Helper()
	return e.setCtx(context.Background(), c, on)
}

func (e *wlEnv) setCtx(ctx context.Context, c ops.Caller, on bool) (whitelistResult, error) {
	e.t.Helper()
	v, err := e.reg.Do(ctx, c, "instance.whitelist.set", ops.ArgsOf(map[string]any{"inst": wlInst, "on": on}))
	if err != nil {
		return whitelistResult{}, err
	}
	res, ok := v.(whitelistResult)
	if !ok {
		e.t.Fatalf("结果的类型不对：%T", v)
	}
	return res, nil
}

// start 启动假服务器并等到 want 这个状态；测试结束时停掉，停不下来的强制结束。
func (e *wlEnv) start(want string) *inst.Instance {
	e.t.Helper()
	if err := e.mgr.Start(wlInst); err != nil {
		e.t.Fatal(err)
	}
	i, _ := e.mgr.Get(wlInst)
	e.t.Cleanup(func() {
		if i.Status() == "stopped" {
			return
		}
		_ = e.mgr.Stop(wlInst)
		deadline := time.Now().Add(5 * time.Second)
		for i.Status() != "stopped" && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if i.Status() != "stopped" {
			_ = e.mgr.Kill(wlInst)
			for i.Status() != "stopped" {
				time.Sleep(20 * time.Millisecond)
			}
		}
	})
	waitFor(e.t, "服务器进入"+want, 20*time.Second, func() bool { return i.Status() == want })
	return i
}

// 命令写进控制台以后，运行中的服务器要等它回话（sendWhitelist）。不带 MINEDECK_FAKE_REWRITE 的假服务器收到白名单命令不说话，
// 每次都会等满，所以测试里默认只等一小会儿；要靠这一步定先后的用例用 answerWithin 放长。
func init() { whitelistAnswerWait = 50 * time.Millisecond }

// answerWithin 这条用例里最多等服务器 d 这么久回话。要在启动服务器以前调用，理由同 restoreAfter。
func answerWithin(t *testing.T, d time.Duration) {
	t.Helper()
	old := whitelistAnswerWait
	whitelistAnswerWait = d
	t.Cleanup(func() { whitelistAnswerWait = old })
}

// answers 假服务器到现在对白名单开关的命令回了几次话（变了的和「already」的都算）。
func (e *wlEnv) answers() int {
	i, err := e.mgr.Get(wlInst)
	if err != nil {
		return 0
	}
	n := 0
	for _, l := range i.Console.Lines() {
		if whitelistAnswerRe.MatchString(l) {
			n++
		}
	}
	return n
}

// waitSent 等假服务器记下 n 条白名单命令（它读到一行才往文件里记一行，比操作返回晚一点）。
func (e *wlEnv) waitSent(n int) []string {
	e.t.Helper()
	waitFor(e.t, "服务器收到白名单命令", 10*time.Second, func() bool { return len(e.sent()) >= n })
	return e.sent()
}

// 服务器停着：只写文件，没有进程可以通知。原来没有这一项时写进去。
func TestWhitelistSetStoppedWritesFileOnly(t *testing.T) {
	e := newWLEnv(t)
	if _, set := e.fileOn(); set {
		t.Fatal("测试自己没摆对：一开始不该有 white-list")
	}
	res, err := e.set(localUI, true)
	if err != nil {
		t.Fatal(err)
	}
	if on, set := e.fileOn(); res != (whitelistResult{On: true, Sent: false}) || !on || !set {
		t.Errorf("开：结果 %+v，文件 %v %v", res, on, set)
	}
	res, err = e.set(localUI, false)
	if err != nil {
		t.Fatal(err)
	}
	if on, set := e.fileOn(); res != (whitelistResult{On: false, Sent: false}) || on || !set {
		t.Errorf("关：结果 %+v，文件 %v %v", res, on, set)
	}
	if got := e.sent(); len(got) != 0 {
		t.Errorf("停着时不该有命令：%v", got)
	}
	if who := e.mgr.WorldUsers(wlInst); who != "" {
		t.Errorf("做完以后登记应当撤掉：%q", who)
	}
	if _, err := e.reg.Do(context.Background(), localUI, "instance.whitelist.set", ops.Args(`{"inst":"生存服"}`)); ops.CodeOf(err) != 400 {
		t.Errorf("没给 on 应 400，不能当成关：%v", err)
	}
	if _, err := e.reg.Do(context.Background(), localUI, "instance.whitelist.set", ops.Args(`{"inst":"没有这个服","on":true}`)); ops.CodeOf(err) != 404 {
		t.Errorf("服务器不存在应 404：%v", err)
	}
}

// 运行中：文件和服务器一起改，开和关都发命令，控制台里有回显。开启以前先让服务器重读名单。
func TestWhitelistSetRunningWritesFileAndSendsCommand(t *testing.T) {
	e := newWLEnv(t)
	i := e.start("running")
	res, err := e.set(localUI, true)
	if err != nil {
		t.Fatal(err)
	}
	if on, _ := e.fileOn(); res != (whitelistResult{On: true, Sent: true}) || !on {
		t.Errorf("开：结果 %+v，文件 %v", res, on)
	}
	res, err = e.set(localUI, false)
	if err != nil {
		t.Fatal(err)
	}
	if on, set := e.fileOn(); res != (whitelistResult{On: false, Sent: true}) || on || !set {
		t.Errorf("关：结果 %+v，文件 %v %v", res, on, set)
	}
	if got := strings.Join(e.waitSent(3), "|"); got != "whitelist reload|whitelist on|whitelist off" {
		t.Errorf("服务器收到的命令：%s", got)
	}
	if con := strings.Join(i.Console.Lines(), "\n"); !strings.Contains(con, "> whitelist on") || !strings.Contains(con, "> whitelist off") {
		t.Errorf("控制台里应有两条回显：\n%s", con)
	}
}

// 启动中：进程已经在收命令，而配置可能已经读过，只写文件这一次运行就不生效。照发，命令和运行中一样。
func TestWhitelistSetWhileStartingSendsCommand(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_STARTING", "1")
	answerWithin(t, time.Minute) // 启动中不等回话：等的话这两次操作各要一分钟
	i := e.start("starting")
	began := time.Now()
	if res, err := e.set(localUI, false); err != nil || res != (whitelistResult{On: false, Sent: true}) {
		t.Fatalf("启动中关：%+v %v", res, err)
	}
	res, err := e.set(localUI, true)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(began); d > 30*time.Second {
		t.Errorf("启动中的命令要到启动完成才执行，不该等它回话：两次操作用了 %v", d)
	}
	if on, _ := e.fileOn(); res != (whitelistResult{On: true, Sent: true}) || !on {
		t.Errorf("启动中开：结果 %+v，文件 %v", res, on)
	}
	if got := strings.Join(e.waitSent(3), "|"); got != "whitelist off|whitelist reload|whitelist on" {
		t.Errorf("启动中服务器应依次收到关、重读名单、开：%s", got)
	}
	if st := i.Status(); st != "starting" {
		t.Fatalf("测试自己没摆对：发命令时应当还在启动中，现在是 %s", st)
	}
	if err := e.mgr.Command(wlInst, "fake-done"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "启动完成", 10*time.Second, func() bool { return i.Status() == "running" })
}

// Paper 有些版本执行启动中排着的命令时抛异常、不执行。启动完成以后照最后拨的值补发一次，只补一次；
// 期间保存过的设置照样写回。没有报异常的不补发。
func TestWhitelistQueuedWhileStartingIsResentWhenServerCrashesOnIt(t *testing.T) {
	for _, crash := range []string{"1", "0"} {
		t.Run("crash="+crash, func(t *testing.T) {
			e := newWLEnv(t)
			t.Setenv("MINEDECK_FAKE_STARTING", "1")
			t.Setenv("MINEDECK_FAKE_REWRITE", "1")
			t.Setenv("MINEDECK_FAKE_QUEUED_CRASH", crash)
			answerWithin(t, 20*time.Second)
			i := e.start("starting")
			waitFor(t, "假服务器读完配置", 10*time.Second, func() bool {
				return strings.Contains(strings.Join(i.Console.Lines(), "\n"), fakeLoadedLine)
			})
			for _, on := range []bool{true, false, true} {
				if _, err := e.set(localUI, on); err != nil {
					t.Fatal(err)
				}
			}
			e.saveProps("motd", "new motd")
			if err := e.mgr.Command(wlInst, "fake-done"); err != nil {
				t.Fatal(err)
			}
			e.waitProps("启动完成以后", "white-list", "true", "motd", "new motd")
			settle()
			want := "whitelist reload|whitelist on|whitelist off|whitelist reload|whitelist on"
			if crash == "1" {
				want += "|whitelist reload|whitelist on"
			}
			if got := strings.Join(e.sent(), "|"); got != want {
				t.Errorf("服务器收到的命令：%s\n应当是：%s", got, want)
			}
		})
	}
}

// 运行中：命令写进控制台以后，等服务器回话才返回。接着发的下一条白名单命令因此不会和这一条同时排在服务器里（见 sendWhitelist）。
// 假服务器收到命令先停 150 毫秒再执行：不等的话，操作返回时它还没有说那句话。
// 第三次开关没有变，它回的是「already turned off」，同样算回话。
func TestWhitelistSetWaitsForServerAnswerWhileRunning(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_REWRITE", "1")
	t.Setenv("MINEDECK_FAKE_WHITELIST_SLOW_MS", "150")
	answerWithin(t, 20*time.Second)
	e.start("running")
	for k, on := range []bool{true, false, false} {
		res, err := e.set(localUI, on)
		if err != nil || res != (whitelistResult{On: on, Sent: true}) {
			t.Fatalf("第 %d 次：%+v %v", k+1, res, err)
		}
		if got := e.answers(); got != k+1 {
			t.Fatalf("第 %d 次操作返回时，服务器应当已经回了 %d 次话，实际 %d 次", k+1, k+1, got)
		}
	}
	if props, _ := e.propsNow(); props["white-list"] != "false" {
		t.Errorf("最后应是关着：%v", props)
	}
}

// 「游戏内 AI」页的一键开启白名单在运行中同样等服务器回话，和开关共用 sendWhitelist。
func TestGameAIWhitelistWaitsForServerAnswerWhileRunning(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_REWRITE", "1")
	t.Setenv("MINEDECK_FAKE_WHITELIST_SLOW_MS", "150")
	answerWithin(t, 20*time.Second)
	e.start("running")
	if _, err := e.do(t, localUI, "gameai.whitelist", map[string]any{"inst": wlInst, "players": []string{"Steve"}}); err != nil {
		t.Fatal(err)
	}
	if got := e.answers(); got != 1 {
		t.Fatalf("一键开启返回时，服务器应当已经回了话，实际 %d 次", got)
	}
}

// 服务器不回话（卡住了，或者插件改了这条命令的输出）：等到时限照常返回，文件已经改好，命令已经发出。
// 这里的假服务器不带 MINEDECK_FAKE_REWRITE，收到白名单命令不说话。
func TestWhitelistSetGivesUpWaitingWhenServerDoesNotAnswer(t *testing.T) {
	e := newWLEnv(t)
	const limit = 300 * time.Millisecond
	answerWithin(t, limit)
	e.start("running")
	began := time.Now()
	res, err := e.set(localUI, true)
	if err != nil || res != (whitelistResult{On: true, Sent: true}) {
		t.Fatalf("没等到回话也应成功：%+v %v", res, err)
	}
	if d := time.Since(began); d < limit {
		t.Errorf("服务器没有回话，应当等满 %v 才返回，只用了 %v", limit, d)
	}
	if on, _ := e.fileOn(); !on {
		t.Error("文件里应是开")
	}
	if got := strings.Join(e.waitSent(2), "|"); got != "whitelist reload|whitelist on" {
		t.Errorf("命令应已发出：%s", got)
	}
}

// 进程在、命令却写不进去：服务器还按原来的开关运行，文件改回原值并报错。
// 原来没有这一项的，改回以后仍然没有；原来有的，还是原来的值。
func TestWhitelistSetRestoresFileWhenCommandCannotBeSent(t *testing.T) {
	e := newWLEnv(t)
	before, _ := os.ReadFile(e.props)
	t.Setenv("MINEDECK_FAKE_DEAF", "1")
	i := e.start("running")
	waitFor(t, "假服务器关掉标准输入", 10*time.Second, func() bool {
		return strings.Contains(strings.Join(i.Console.Lines(), "\n"), fakeDeafLine)
	})
	res, err := e.set(localUI, true)
	if err == nil || isNotRunning(err) {
		t.Fatalf("命令写不进去应当报错，且不是「没有在运行」：%+v %v", res, err)
	}
	if after, _ := os.ReadFile(e.props); string(after) != string(before) {
		t.Errorf("原来没有 white-list：应改回原样。\n原来：%q\n现在：%q", before, after)
	}
	if err := os.WriteFile(e.props, append(append([]byte(nil), before...), "white-list=true\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.set(localUI, false); err == nil {
		t.Fatal("命令写不进去应当报错")
	}
	if on, set := e.fileOn(); !on || !set {
		t.Errorf("原来是开着的：应改回开着。文件 %v %v", on, set)
	}
	if st := i.Status(); st != "running" {
		t.Errorf("测试自己没摆对：进程应当还在，现在是 %s", st)
	}
	if who := e.mgr.WorldUsers(wlInst); who != "" {
		t.Errorf("报错以后登记也要撤掉：%q", who)
	}
	_ = e.mgr.Kill(wlInst)
}

// 同一台服务器的开关一次只让一个操作改。等锁时请求断开就放弃，什么都不改；
// 拿到锁以后请求断开也做到底：写了文件、还没发命令就停下，正是这个操作要避免的结果。
func TestWhitelistSetSerializesAndFinishesAfterCancel(t *testing.T) {
	e := newWLEnv(t)
	bg := context.Background()
	before, _ := os.ReadFile(e.props)

	unlock, err := inst.LockKeyContext(bg, "whitelist|"+wlInst)
	if err != nil {
		t.Fatal(err)
	}
	short, cancelShort := context.WithTimeout(bg, 200*time.Millisecond)
	_, err = e.setCtx(short, localUI, true)
	cancelShort()
	unlock()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("别的操作占着时应当等着，等不到就放弃：%v", err)
	}
	if after, _ := os.ReadFile(e.props); string(after) != string(before) {
		t.Errorf("放弃的操作不该动文件：%q", after)
	}

	// 占住文件的锁，让操作停在「拿到了白名单的锁、还没写文件」的地方，再断开请求
	unlockFile := atomicfile.LockPath(e.props)
	ctx, cancel := context.WithCancel(bg)
	type out struct {
		res whitelistResult
		err error
	}
	done := make(chan out, 1)
	go func() {
		res, err := e.setCtx(ctx, localUI, true)
		done <- out{res, err}
	}()
	// 操作拿到白名单的锁以后才登记「保存设置」：看到登记，它就已经越过了还会响应取消的那一步
	waitFor(t, "操作拿到白名单的锁并登记", 5*time.Second, func() bool { return e.mgr.WorldUsers(wlInst) != "" })
	cancel()
	select {
	case o := <-done:
		unlockFile()
		t.Fatalf("请求断开以后操作不该停下：%+v %v", o.res, o.err)
	case <-time.After(150 * time.Millisecond):
	}
	unlockFile()
	select {
	case o := <-done:
		if on, _ := e.fileOn(); o.err != nil || !o.res.On || !on {
			t.Errorf("请求断开以后应照常做完：结果 %+v %v，文件 %v", o.res, o.err, on)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("放开文件的锁以后操作没有做完")
	}
}

// 设置页保存 server.properties 时带着 white-list 的，和开关排在同一把锁后面：
// 开关写完文件、命令没发成要把文件改回原值，中间插进来的保存会被盖掉。不带这一项的保存不受影响。
func TestPropsSetWithWhitelistQueuesWithSwitch(t *testing.T) {
	e := newWLEnv(t)
	bg := context.Background()
	unlock, err := inst.LockKeyContext(bg, "whitelist|"+wlInst)
	if err != nil {
		t.Fatal(err)
	}
	save := func(ctx context.Context, key, value string) error {
		_, err := e.reg.Do(ctx, localUI, "instance.props.set", ops.ArgsOf(map[string]any{"inst": wlInst, "pairs": []map[string]string{{"key": key, "value": value}}}))
		return err
	}
	if err := save(bg, "motd", "别的项照常保存"); err != nil {
		unlock()
		t.Fatalf("不带 white-list 的保存不该等开关的锁：%v", err)
	}
	short, cancel := context.WithTimeout(bg, 200*time.Millisecond)
	err = save(short, "white-list", "true")
	cancel()
	unlock()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("带着 white-list 的保存应当等开关的锁：%v", err)
	}
	if _, set := e.fileOn(); set {
		t.Error("没等到锁的保存不该写文件")
	}
	if err := save(bg, "white-list", "true"); err != nil {
		t.Fatal(err)
	}
	if on, _ := e.fileOn(); !on {
		t.Error("放开以后照常保存")
	}
}

// 运行中同时来很多次开和关：每一次的写文件和发命令不与别的交错，最后文件里的值就是服务器收到的最后一条命令。
func TestWhitelistSetConcurrentEndsConsistent(t *testing.T) {
	e := newWLEnv(t)
	e.start("running")
	const n = 24
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for k := 0; k < n; k++ {
		wg.Add(1)
		go func(on bool) {
			defer wg.Done()
			if _, err := e.set(localUI, on); err != nil {
				errs <- err
			}
		}(k%2 == 0)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("并发开关：%v", err)
	}
	// 开启的每次两条（先重读名单），关闭的一条
	want := n/2*2 + n/2
	got := e.waitSent(want)
	on, _ := e.fileOn()
	if last := got[len(got)-1]; len(got) != want || (last == "whitelist on") != on {
		t.Errorf("文件里是 %v，服务器收到的最后一条是 %q（共 %d 条，应为 %d 条）", on, last, len(got), want)
	}
	// 重读名单和开启是同一次操作发的，中间不夹别的操作的命令
	for k, line := range got {
		if line == "whitelist reload" && (k+1 >= len(got) || got[k+1] != "whitelist on") {
			t.Errorf("第 %d 条 whitelist reload 后面应紧跟 whitelist on：%v", k, got)
			break
		}
	}
}

// 「游戏内 AI」页的一键开启白名单也是先写文件再发命令，和开关用同一把锁，两边不交错。
func TestGameAIWhitelistQueuesWithSwitch(t *testing.T) {
	e := newWLEnv(t)
	unlock, err := inst.LockKeyContext(context.Background(), "whitelist|"+wlInst)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.do(t, localUI, "gameai.whitelist", map[string]any{"inst": wlInst, "players": []string{"Steve"}})
		done <- err
	}()
	select {
	case err := <-done:
		unlock()
		t.Fatalf("开关的锁被占着时，一键开启白名单不该做完：%v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if on, _ := e.fileOn(); on {
		t.Error("锁被占着时不该已经写了 white-list=true")
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if on, _ := e.fileOn(); !on {
		t.Error("放开以后应写成开")
	}
}

// 启动中：玩家页先关白名单，命令留到启动完成时执行；这时在「游戏内 AI」页一键开启，
// 也要把命令排在后面，否则启动完成时先前那条 whitelist off 会把刚开的关掉。
// 这时加的人只进了名单文件，所以先让服务器重读名单再打开。
func TestGameAIWhitelistWhileStartingReloadsThenEnables(t *testing.T) {
	e := newWLEnv(t)
	t.Setenv("MINEDECK_FAKE_STARTING", "1")
	i := e.start("starting")
	if _, err := e.set(localUI, false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.do(t, localUI, "gameai.whitelist", map[string]any{"inst": wlInst, "players": []string{"Alex"}}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(e.waitSent(3), "|"); got != "whitelist off|whitelist reload|whitelist on" {
		t.Errorf("启动中服务器依次收到：%s", got)
	}
	if on, _ := e.fileOn(); !on {
		t.Error("文件里应是开")
	}
	if b, _ := os.ReadFile(filepath.Join(e.dir, "whitelist.json")); !strings.Contains(string(b), `"Alex"`) {
		t.Errorf("启动中加的人写进名单文件：%s", b)
	}
	if st := i.Status(); st != "starting" {
		t.Fatalf("测试自己没摆对：这时应当还在启动中，现在是 %s", st)
	}
}

// 谁能调：局域网设备和本机一样直接执行；AI 只能提出，人确认以后才改；游戏内不能调。
// 换地图占着位时拒绝，文件不动。
func TestWhitelistSetPermissions(t *testing.T) {
	e := newWLEnv(t)
	ctx := context.Background()
	before, _ := os.ReadFile(e.props)
	unchanged := func(what string) {
		t.Helper()
		if after, _ := os.ReadFile(e.props); string(after) != string(before) {
			t.Errorf("%s：文件不该变：%q", what, after)
		}
	}

	if _, err := e.set(ops.Caller{Source: ops.SrcGameChat, Actor: "Steve"}, true); ops.CodeOf(err) != 403 {
		t.Errorf("游戏内应 403：%v", err)
	}
	unchanged("游戏内")

	release, err := e.mgr.BeginWorldChange(wlInst, "换地图")
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.set(localUI, true)
	release()
	if err == nil || !strings.Contains(err.Error(), "换地图") {
		t.Errorf("换地图时应拒绝：%v", err)
	}
	unchanged("换地图时")

	ai := ops.Caller{Source: ops.SrcAssistant, Actor: "本机", Session: "s1", Local: true}
	v, err := e.reg.Do(ctx, ai, "instance.whitelist.set", ops.ArgsOf(map[string]any{"inst": wlInst, "on": true}))
	if err != nil {
		t.Fatal(err)
	}
	p, ok := v.(*ops.Proposal)
	if !ok {
		t.Fatalf("AI 发起应当只生成提案：%T", v)
	}
	if p.Level != ops.Write || len(p.Plan.Changes) != 1 || p.Plan.Changes[0] != (ops.Change{What: "white-list", Before: "", After: "true"}) {
		t.Errorf("提案：等级 %v，改动 %+v", p.Level, p.Plan.Changes)
	}
	unchanged("AI 提出、还没确认")
	// 预览以后有人把开关拨过：卡片上的改前改后已经不对，旧提案作废，不执行
	if _, err := e.set(localUI, false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.reg.Confirm(ctx, localUI, p.ID, false); ops.CodeOf(err) != 409 {
		t.Errorf("开关在预览以后变了，提案应作废：%v", err)
	}
	if on, set := e.fileOn(); on || !set {
		t.Errorf("作废的提案不该改文件：%v %v", on, set)
	}
	v, err = e.reg.Do(ctx, ai, "instance.whitelist.set", ops.ArgsOf(map[string]any{"inst": wlInst, "on": true}))
	if err != nil {
		t.Fatal(err)
	}
	p = v.(*ops.Proposal)
	if len(p.Plan.Changes) != 1 || p.Plan.Changes[0] != (ops.Change{What: "white-list", Before: "false", After: "true"}) {
		t.Errorf("重新提出的提案：%+v", p.Plan.Changes)
	}
	res, err := e.reg.Confirm(ctx, localUI, p.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if on, _ := e.fileOn(); res != (whitelistResult{On: true}) || !on {
		t.Errorf("确认以后：结果 %+v，文件 %v", res, on)
	}

	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.23"}
	if res, err := e.set(lan, false); err != nil || res != (whitelistResult{On: false}) {
		t.Errorf("局域网设备应能直接关：%+v %v", res, err)
	}
	if on, _ := e.fileOn(); on {
		t.Error("局域网设备关了以后文件应是关")
	}
	recs, _ := e.reg.Log.Query(ops.Query{Op: "instance.whitelist.set"})
	if len(recs) < 2 {
		t.Errorf("写操作应进操作记录：%d 条", len(recs))
	}
}

// Linux 无界面版上非本机的请求写 server.properties 要过端口核验（见 checkPropsUpdateGuard）。
// 开关写的也是这个文件，走同一处核验：修改 server.properties 被拒绝的，开关同样被拒绝，文件不动、命令不发。
func TestWhitelistSetUsesSamePropsGuardAsPropsSet(t *testing.T) {
	e := newWLEnv(t)
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	// 文件里的端口是非本机请求不许用的：这时非本机改任何一项都被拒绝
	if err := os.WriteFile(e.props, []byte("motd=hello\nserver-port=22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(e.props)
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.23"}
	_, propsErr := e.do(t, lan, "instance.props.set", map[string]any{"inst": wlInst, "pairs": []map[string]string{{"key": "white-list", "value": "true"}}})
	if propsErr == nil {
		t.Fatal("测试自己没摆对：这份文件应当让非本机的修改被拒绝")
	}
	_, err := e.set(lan, true)
	if err == nil || ops.CodeOf(err) != ops.CodeOf(propsErr) || err.Error() != propsErr.Error() {
		t.Errorf("开关应与修改 server.properties 得到同样的拒绝：\n开关：%v\n修改：%v", err, propsErr)
	}
	if after, _ := os.ReadFile(e.props); string(after) != string(before) {
		t.Errorf("被拒绝以后文件不该变：%q", after)
	}
	if res, err := e.set(localUI, true); err != nil || !res.On {
		t.Errorf("本机不受这项核验限制：%+v %v", res, err)
	}
}
