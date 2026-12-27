package inst

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/mcsrc"
)

// A05-1：崩溃自动重启遇上端口一直被占，不再只等 waitPortFree 那一次就报「不再自动重试」，
// 而是按崩溃重启已有的退避间隔和 3 次上限接着排，每次控制台说一句在等端口；占满 3 次才放弃。
func TestCrashRestartPortBusyRetriesUpToLimit(t *testing.T) {
	t.Setenv(fakeServerEnv, "1")
	oldDelays := crashRestartDelays
	oldTimes, oldGap := portWaitTimes, portWaitGap
	t.Cleanup(func() {
		crashRestartDelays = oldDelays
		portWaitTimes, portWaitGap = oldTimes, oldGap
	})
	crashRestartDelays = []time.Duration{20 * time.Millisecond, 30 * time.Millisecond, 40 * time.Millisecond}
	portWaitTimes, portWaitGap = 2, 10*time.Millisecond

	t.Run("第二次重试前端口释放则成功拉起", func(t *testing.T) {
		ln, port := occupy(t, "127.0.0.1")
		// 第一次实测占用。释放后原端口可能被同机的其他测试复用，后续对这个地址的
		// 试绑改由系统分配空闲回环端口，确定性地模拟端口已放开。仍走真实的重试和启动。
		target := ln.Addr().String()
		listen := listenBindPort
		t.Cleanup(func() { listenBindPort = listen })
		var released, checked atomic.Bool
		listenBindPort = func(ctx context.Context, network, address string) (net.Listener, error) {
			if address == target && released.Load() {
				checked.Store(true)
				address = "127.0.0.1:0"
			}
			return listen(ctx, network, address)
		}
		m, i := portInst(t, "崩重等端口成功", fmt.Sprintf("server-ip=127.0.0.1\nserver-port=%d\n", port), mcsrc.CoreVanilla)
		i.Policies.CrashRestart = true
		i.startedAt = time.Now()

		var mu sync.Mutex
		var attempts []AutoAction
		m.SetAutoHook(func(a AutoAction) {
			mu.Lock()
			attempts = append(attempts, a)
			n := len(attempts)
			mu.Unlock()
			if n == 1 {
				// 第一次自动重启因为端口被占失败后释放端口，等第 2 次退避把它拉起来
				if err := ln.Close(); err != nil {
					t.Errorf("释放端口：%v", err)
				}
				released.Store(true)
			}
		})

		m.crashRestart(i, 0)
		t.Cleanup(func() {
			if i.Status() != "stopped" {
				_ = m.Kill(i.Name)
				waitStatus(t, i, "stopped")
			}
		})
		waitStatus(t, i, "running")
		if !checked.Load() {
			t.Fatal("第一次失败后没有复查原端口")
		}

		mu.Lock()
		gotAttempts := append([]AutoAction(nil), attempts...)
		mu.Unlock()
		if len(gotAttempts) != 2 || gotAttempts[0].Err == nil || gotAttempts[1].Err != nil {
			t.Fatalf("应在第 1 次端口被占失败后排第 2 次并成功：%+v", gotAttempts)
		}
		con := strings.Join(i.Console.Lines(), "\n")
		if strings.Contains(con, "不再自动重试") {
			t.Errorf("还有重试次数时不应报不再自动重试：\n%s", con)
		}
		if !strings.Contains(con, "仍在等待端口") {
			t.Errorf("控制台应说明仍在等待端口：\n%s", con)
		}
	})

	t.Run("端口一直占着按上限试满3次后放弃", func(t *testing.T) {
		_, port := occupy(t, "127.0.0.1")
		m, i := portInst(t, "崩重等端口放弃", fmt.Sprintf("server-ip=127.0.0.1\nserver-port=%d\n", port), mcsrc.CoreVanilla)
		i.Policies.CrashRestart = true
		i.startedAt = time.Now()

		var mu sync.Mutex
		var attempts []AutoAction
		m.SetAutoHook(func(a AutoAction) {
			mu.Lock()
			attempts = append(attempts, a)
			mu.Unlock()
		})

		m.crashRestart(i, 0)

		mu.Lock()
		gotAttempts := append([]AutoAction(nil), attempts...)
		mu.Unlock()
		if len(gotAttempts) != 3 {
			t.Fatalf("端口一直被占时应按上限试满 3 次即停，实际 %d 次：%+v", len(gotAttempts), gotAttempts)
		}
		for idx, a := range gotAttempts {
			if a.Err == nil || a.Args["attempt"] != idx+1 {
				t.Errorf("第 %d 次记录不对：%+v", idx+1, a)
			}
		}
		con := strings.Join(i.Console.Lines(), "\n")
		if got := strings.Count(con, "仍在等待端口"); got != 2 {
			t.Errorf("前两次失败应各说一句仍在等待端口（共 2 次），实际 %d 次：\n%s", got, con)
		}
		if got := strings.Count(con, "不再自动重试，端口放开以后请手动启动"); got != 1 {
			t.Errorf("第 3 次用完上限后应报一次不再自动重试，实际 %d 次：\n%s", got, con)
		}
	})
}

// A05-2：server-ip 写了解析很慢的域名时，域名解析在 procMu 锁外做，等解析期间读状态等操作不被挡住。
func TestStartSlowServerIPDoesNotHoldProcLock(t *testing.T) {
	t.Setenv(fakeServerEnv, "1")
	oldLookup := lookupIPAddr
	t.Cleanup(func() { lookupIPAddr = oldLookup })

	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	lookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		if host == "slow-bind.invalid" {
			once.Do(func() { close(entered) })
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
		}
		return net.DefaultResolver.LookupIPAddr(ctx, host)
	}

	ln, port := occupy(t, "127.0.0.1")
	_ = ln.Close()
	m, i := portInst(t, "慢域名测试", fmt.Sprintf("server-ip=slow-bind.invalid\nserver-port=%d\n", port), mcsrc.CoreVanilla)

	startDone := make(chan struct{})
	var startErr error
	go func() {
		defer close(startDone)
		startErr = m.Start(i.Name)
	}()
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
		<-startDone
		if i.Status() != "stopped" {
			_ = m.Kill(i.Name)
			waitStatus(t, i, "stopped")
		}
	})

	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("Start 没有走到域名解析")
	}

	// 此时 Start 正卡在慢域名解析里：读状态、读上次启动错误、读内存快照都不能被 procMu 挡住
	readDone := make(chan string, 1)
	go func() {
		st := i.Status()
		_ = i.LastStartError()
		_, _, _ = i.MemSnapshot()
		readDone <- st
	}()
	select {
	case st := <-readDone:
		if st != "stopped" {
			t.Errorf("解析期间状态应仍是 stopped，得到 %q", st)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("慢域名解析期间 i.Status() 被锁挡住了")
	}

	close(release)
	<-startDone
	if startErr != nil {
		t.Fatalf("放行解析后 Start 应成功：%v", startErr)
	}
	waitStatus(t, i, "running")
}

// A06：serverReady 认整行格式（原版、Paper、Forge、NeoForge、Fabric、Velocity + Mohist、Waterfall），模组提前打印或聊天里的不算。
func TestServerReadyStrictFormats(t *testing.T) {
	positives := []string{
		`[20:15:00] [Server thread/INFO]: Done (7.812s)! For help, type "help"`,
		`[20:15:00] [Server thread/INFO]: Done (8.123s)! For help, type "help"`,
		`[20:14:59 INFO]: Done (6.812s)! For help, type "help"`,
		`[20:14:59] [Server thread/INFO]: Done (6.812s)! For help, type "help" or "?"`,
		`[20:15:05] [Server thread/INFO] [minecraft/DedicatedServer]: Done (12.345s)! For help, type "help"`,
		`[09:31:09] [main/INFO] [minecraft/DedicatedServer]: Done (7.212s)! For help, type "help"`,
		`[02Nov2026 12:34:03.123] [Server thread/INFO] [net.minecraft.server.dedicated.DedicatedServer/]: Done (12.345s)! For help, type "help"`,
		`[20:15:00] [Server thread/INFO]: Done (3,456s)! For help, type "help"`,
		`[12:00:00] [Server thread/INFO]: Done (1.0s)!`,
		`[20:15:00 INFO]: Done (0.36s)!`,
		"\x1b[32m[20:15:00 INFO]: Done (0.36s)!\x1b[m",
		`[20:15:00] [main/INFO] [com.velocitypowered.proxy.VelocityServer]: Done (1.23s)!`,
		`[20:15:00 INFO]: Mohist 启动成功`,
		`[20:15:00 INFO]: Mohist started`,
		`20:15:00 [INFO] Listening on /0.0.0.0:25577`,
	}
	for _, line := range positives {
		if !serverReady(line) {
			t.Errorf("正例应识别为启动完成：%q", line)
		}
	}

	negatives := []string{
		`[20:15:00] [Modloading-worker-1/INFO]: Done (loading 3 things)!`,
		`[20:15:00] [Server thread/INFO]: [MyMod] Done (1.234s)!`,
		`[20:15:00] [Server thread/INFO]: ModInit: Done (1.234s)! For help, type "help"`,
		`[20:15:00] [Server thread/INFO] [create/KineticNetwork]: Done (0.123s)!`,
		`[20:15:00] [Server thread/INFO]: <Steve> Done (1.234s)! For help, type "help"`,
		`[20:15:00] [Server thread/INFO]: [Not Secure] <Steve> Done (1.234s)!`,
		`[20:15:00] [Server thread/WARN]: Done (1.234s)! For help, type "help"`,
		`[20:15:00] [Server thread/INFO]: Done (1.234s)! extra trailing words`,
		`Done (1.234s)! For help, type "help"`,
		`[MineDeck] Done (1.234s)!`,
	}
	for _, line := range negatives {
		if serverReady(line) {
			t.Errorf("反例不应被误判为启动完成：%q", line)
		}
	}
}

// A07：上次启动失败原因落盘在 .minedeck/ 下（不改 instance.json），新建 Manager 重加载仍在；手动关闭提示或下次启动成功后删除。
func TestStartFailPersistedAcrossManagerReload(t *testing.T) {
	t.Setenv(fakeServerEnv, "1")
	old := []string{app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir}
	t.Cleanup(func() {
		app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir = old[0], old[1], old[2], old[3], old[4]
	})
	app.Base = t.TempDir()
	app.ServersDir = filepath.Join(app.Base, "servers")
	app.BackupsDir = filepath.Join(app.Base, "backups")
	app.CacheDir = filepath.Join(app.Base, "cache")
	app.RuntimesDir = filepath.Join(app.Base, "runtimes")
	if _, err := app.UpdateConfig(func(c *app.Config) error { *c = app.Config{Source: "auto"}; return nil }); err != nil {
		t.Fatal(err)
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ln, port := occupy(t, "127.0.0.1")
	dir := filepath.Join(app.ServersDir, "s1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	settingsBytes, _ := json.MarshalIndent(Settings{
		Name: "落盘测试服", Core: mcsrc.CoreVanilla, MC: "1.21.4", JavaMajor: 21, JavaPath: exe,
		XmxMB: 64, XmsMB: 64, LaunchTarget: "jar:server.jar",
	}, "", "  ")
	instJSONPath := filepath.Join(dir, "instance.json")
	if err := os.WriteFile(instJSONPath, settingsBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte(fmt.Sprintf("server-ip=127.0.0.1\nserver-port=%d\n", port)), 0o644); err != nil {
		t.Fatal(err)
	}

	m1, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	if err := m1.Start("落盘测试服"); err == nil {
		t.Fatal("端口占着时应启动失败")
	}
	afterJSON, err := os.ReadFile(instJSONPath)
	if err != nil || !bytes.Equal(afterJSON, settingsBytes) {
		t.Fatalf("落盘启动失败原因不应改动 instance.json")
	}
	failFile := filepath.Join(dir, ".minedeck", startFailFileName)
	if _, err := os.Stat(failFile); err != nil {
		t.Fatalf("应在 .minedeck 下生成启动失败文件：%v", err)
	}

	// 模拟程序重开：新建 Manager 再加载，错误原因与端口占用详情仍在
	m2, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	i2, err := m2.Get("落盘测试服")
	if err != nil {
		t.Fatal(err)
	}
	if got := i2.LastStartError(); !strings.Contains(got, fmt.Sprintf("端口 %d", port)) {
		t.Fatalf("重开后 LastStartError 丢失：%q", got)
	}
	if pb := i2.LastStartPortBusy(); pb == nil || pb.Port != port {
		t.Fatalf("重开后 LastStartPortBusy 丢失：%+v", pb)
	}

	// 用户在界面上关掉提示：内存和磁盘上的文件都清掉，但不删 .minedeck 文件夹本身（R5.5）
	if err := m2.DismissStartError("落盘测试服"); err != nil {
		t.Fatal(err)
	}
	if i2.LastStartError() != "" || i2.LastStartPortBusy() != nil {
		t.Fatalf("关闭提示后内存中应清空：%q %+v", i2.LastStartError(), i2.LastStartPortBusy())
	}
	if _, err := os.Stat(failFile); !os.IsNotExist(err) {
		t.Fatalf("关闭提示后磁盘文件应删掉：%v", err)
	}
	if st, err := os.Stat(filepath.Dir(failFile)); err != nil || !st.IsDir() {
		t.Fatalf("clearStartFail 不应把 .minedeck 文件夹本身删掉：%v", err)
	}

	// 再次启动失败落盘，然后放开端口启动成功：文件同样被清掉，.minedeck 文件夹保留
	if err := m2.Start("落盘测试服"); err == nil {
		t.Fatal("端口仍占着应失败")
	}
	_ = ln.Close()
	m3, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	if err := m3.Start("落盘测试服"); err != nil {
		t.Fatalf("端口放开后启动应成功：%v", err)
	}
	i3, _ := m3.Get("落盘测试服")
	t.Cleanup(func() {
		if i3.Status() != "stopped" {
			_ = m3.Kill("落盘测试服")
			waitStatus(t, i3, "stopped")
		}
	})
	waitStatus(t, i3, "running")
	if i3.LastStartError() != "" || i3.LastStartPortBusy() != nil {
		t.Fatalf("启动成功后内存中应清空：%q %+v", i3.LastStartError(), i3.LastStartPortBusy())
	}
	if _, err := os.Stat(failFile); !os.IsNotExist(err) {
		t.Fatalf("启动成功后磁盘文件应删掉：%v", err)
	}
	if st, err := os.Stat(filepath.Dir(failFile)); err != nil || !st.IsDir() {
		t.Fatalf("启动成功清掉失败文件后也不应把 .minedeck 文件夹删掉：%v", err)
	}
	_ = m3.Kill("落盘测试服")
	waitStatus(t, i3, "stopped")

	// 文件损坏读不出来时当没有，不影响加载实例
	if err := os.MkdirAll(filepath.Dir(failFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(failFile, []byte("{broken json"), 0o644); err != nil {
		t.Fatal(err)
	}
	m4, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	if i4, err := m4.Get("落盘测试服"); err != nil || i4.LastStartError() != "" || i4.LastStartPortBusy() != nil {
		t.Fatalf("损坏的启动失败文件应按没有处理：%v %q", err, i4.LastStartError())
	}
}

// A14：server.properties 缺 white-list 行时，26.3 起按服务端默认「开」算，更早版本按「关」算；写了这一行时以最后一行值为准。
func TestEffectiveWhitelistOnByVersion(t *testing.T) {
	emptyDir := t.TempDir()
	for _, c := range []struct {
		mc   string
		want bool
	}{
		{"", false},
		{"1.20.1", false},
		{"1.21.11", false},
		{"26.2", false},
		{"26.3", true},
		{"26.3-snapshot-1", true},
		{"26.3-pre-2", true},
		{"26.4", true},
		{"27.1", true},
	} {
		if got := EffectiveWhitelistOn(emptyDir, c.mc); got != c.want {
			t.Errorf("缺行时 EffectiveWhitelistOn(mc=%q) = %v，应为 %v", c.mc, got, c.want)
		}
	}

	dirExplicitOff := t.TempDir()
	_ = os.WriteFile(filepath.Join(dirExplicitOff, "server.properties"), []byte("white-list=true\nwhite-list=false\n"), 0o644)
	if EffectiveWhitelistOn(dirExplicitOff, "26.3") {
		t.Error("26.3 明确写了最后一行 white-list=false 时应为 false")
	}

	dirExplicitOn := t.TempDir()
	_ = os.WriteFile(filepath.Join(dirExplicitOn, "server.properties"), []byte("white-list=true\n"), 0o644)
	if !EffectiveWhitelistOn(dirExplicitOn, "1.20.1") {
		t.Error("老版本明确写了 white-list=true 时应为 true")
	}
}

// R2：试绑报 WSAEACCES、需要查 netsh 保留段时，netsh 不得在 procMu 锁里跑，Start 进行期间 i.Status() 要在 100ms 内返回。
func TestStartNetshDoesNotHoldProcLock(t *testing.T) {
	oldRun, oldQuery, oldListen := runNetshExcluded, queryExcludedPorts, listenBindPort
	resetExcludedCache()
	t.Cleanup(func() {
		runNetshExcluded, queryExcludedPorts, listenBindPort = oldRun, oldQuery, oldListen
		resetExcludedCache()
	})
	queryExcludedPorts = loadExcludedPorts

	ln, port := occupy(t, "127.0.0.1")
	_ = ln.Close()

	listenBindPort = func(ctx context.Context, network, address string) (net.Listener, error) {
		return nil, &net.OpError{Op: "listen", Net: network, Err: errAddrAccess}
	}
	entered := make(chan struct{})
	var once sync.Once
	runNetshExcluded = func(ipv6 bool) (string, error) {
		once.Do(func() { close(entered) })
		time.Sleep(500 * time.Millisecond)
		if ipv6 {
			return "", nil
		}
		return fmt.Sprintf("Start Port End Port\n%d %d\n", port, port), nil
	}

	m, i := portInst(t, "慢netsh测试", fmt.Sprintf("server-ip=127.0.0.1\nserver-port=%d\n", port), mcsrc.CoreVanilla)
	startDone := make(chan struct{})
	var startErr error
	go func() {
		defer close(startDone)
		startErr = m.Start(i.Name)
	}()
	t.Cleanup(func() { <-startDone })

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("试绑报 WSAEACCES 后没有去查 netsh 保留段")
	}

	readDone := make(chan string, 1)
	go func() {
		readDone <- i.Status()
	}()
	select {
	case st := <-readDone:
		if st != "stopped" {
			t.Errorf("查 netsh 期间状态应为 stopped，得到 %q", st)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("Start 查 netsh 期间 i.Status() 超过 100ms 未返回（netsh 跑在了 procMu 锁里）")
	}

	<-startDone
	if startErr == nil || !strings.Contains(startErr.Error(), "系统保留") {
		t.Fatalf("查完 netsh 命中保留段后应报系统保留：%v", startErr)
	}
}

// R3：新建、导入提交复查端口（CheckFormPort）时，本软件自己的服务器（不管停着还是正开着、在监听表里）一律不拦；
// 别的程序监听着或系统保留段照旧拦下。
func TestCheckFormPortOwnServerNotBlocked(t *testing.T) {
	t.Setenv(fakeServerEnv, "1")
	ln1, stoppedPort := occupy(t, "127.0.0.1")
	_ = ln1.Close()
	ln2, runningPort := occupy(t, "127.0.0.1")
	_ = ln2.Close()

	m, _ := portInst(t, "停着的服", fmt.Sprintf("server-port=%d\n", stoppedPort), mcsrc.CoreVanilla)
	_, iRun := portInst(t, "开着的服", fmt.Sprintf("server-ip=127.0.0.1\nserver-port=%d\n", runningPort), mcsrc.CoreVanilla)
	m.insts[iRun.Name] = iRun

	if err := m.Start(iRun.Name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if iRun.Status() != "stopped" {
			_ = m.Kill(iRun.Name)
			waitStatus(t, iRun, "stopped")
		}
	})
	waitStatus(t, iRun, "running")

	otherPort := runningPort + 10
	resPort := runningPort + 20
	if otherPort > 65000 {
		otherPort = 25610
		resPort = 25620
	}
	// 监听表里同时有「开着的服」那个端口（模拟它的 java.exe 正在监听）和另一个外部程序 nginx.exe 占着的端口
	restore := SetPortProbesForTest(
		map[int]string{
			runningPort: "java.exe",
			otherPort:   "nginx.exe",
		},
		[][2]int{{resPort, resPort + 2}},
	)
	defer restore()

	if got := m.CheckFormPort(stoppedPort); got != nil {
		t.Errorf("另一台停着的本软件服务器用着端口 %d 时不应拦下：%+v", stoppedPort, got)
	}
	if got := m.CheckFormPort(runningPort); got != nil {
		t.Errorf("另一台正开着的本软件服务器用着端口 %d（监听表里是它的 java.exe）时不应拦下：%+v", runningPort, got)
	}
	if got := m.CheckFormPort(otherPort); got == nil || got.Process != "nginx.exe" || got.Reserved {
		t.Errorf("别的程序监听着端口 %d 时应照旧拦下：%+v", otherPort, got)
	}
	if got := m.CheckFormPort(resPort + 1); got == nil || !got.Reserved {
		t.Errorf("系统保留段端口 %d 应照旧拦下：%+v", resPort+1, got)
	}
}

// R5.3：freePortFrom 找建议端口时复用拿锁前已解析好的地址，不逐个端口重复解析 server-ip 域名。
func TestFreePortFromDoesNotReResolveDomain(t *testing.T) {
	t.Setenv(fakeServerEnv, "1")
	oldLookup := lookupIPAddr
	t.Cleanup(func() { lookupIPAddr = oldLookup })

	resolves := 0
	var mu sync.Mutex
	lookupIPAddr = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		if host == "peer-host.invalid" {
			mu.Lock()
			resolves++
			mu.Unlock()
			return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
		}
		return net.DefaultResolver.LookupIPAddr(ctx, host)
	}

	hold, port := occupy(t, "127.0.0.1")
	defer hold.Close()
	holdNext, _ := listenOn("127.0.0.1", port+1)
	if holdNext != nil {
		defer holdNext.Close()
	}

	m, a := portInst(t, "运行服", fmt.Sprintf("server-ip=127.0.0.1\nserver-port=%d\n", port), mcsrc.CoreVanilla)
	a.procMu.Lock()
	a.state = "running"
	a.procMu.Unlock()
	_, b := portInst(t, "撞端口服", fmt.Sprintf("server-ip=peer-host.invalid\nserver-port=%d\n", port), mcsrc.CoreVanilla)
	_, c := portInst(t, "占位服", fmt.Sprintf("server-port=%d\n", port+2), mcsrc.CoreVanilla)
	m.insts[b.Name], m.insts[c.Name] = b, c

	err := m.Start(b.Name)
	if err == nil {
		t.Fatal("端口占着时应启动失败")
	}
	mu.Lock()
	gotResolves := resolves
	mu.Unlock()
	if gotResolves != 1 {
		t.Fatalf("Start + freePortFrom 全程应只解析一次 server-ip 域名，实际解析了 %d 次", gotResolves)
	}
	if pb := b.LastStartPortBusy(); pb == nil || pb.Owner != "运行服" || pb.Suggest <= port {
		t.Fatalf("应给出建议端口：%+v", pb)
	}
}

// A04：本软件一台服务器真开着，正在监听和自己当前配置不一样的端口（比如运行中改过端口还没重启）：
// liveOwn 为假，只靠 ownPIDs[pid] 认出是自家进程，CheckFormPort 不拦。
func TestCheckFormPortOwnPIDWithoutLiveOwn(t *testing.T) {
	t.Setenv(fakeServerEnv, "1")
	ln1, actualPort := occupy(t, "127.0.0.1")
	_ = ln1.Close()
	cfgPort := actualPort + 1
	otherPort := actualPort + 2
	if otherPort > 65000 {
		cfgPort = 25631
		otherPort = 25632
	}

	m, iRun := portInst(t, "改过端口还没重启的服", fmt.Sprintf("server-ip=127.0.0.1\nserver-port=%d\n", actualPort), mcsrc.CoreVanilla)
	if err := m.Start(iRun.Name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if iRun.Status() != "stopped" {
			_ = m.Kill(iRun.Name)
			waitStatus(t, iRun, "stopped")
		}
	})
	waitStatus(t, iRun, "running")

	pid := iRun.PID()
	if pid <= 0 {
		t.Fatalf("运行中的服务器应有真实进程号，实际 %d", pid)
	}
	// 模拟运行中改了 server.properties 的端口（下次重启才生效）：ConnectPort 已变成 cfgPort，actualPort 上 liveOwn 为假
	if err := os.WriteFile(iRun.PropsPath(), []byte(fmt.Sprintf("server-ip=127.0.0.1\nserver-port=%d\n", cfgPort)), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := iRun.ConnectPort(); got != cfgPort {
		t.Fatalf("配置端口应已变成 %d，实际 %d", cfgPort, got)
	}

	oldL, oldN, oldE, oldM := queryListenPorts, queryProcessName, queryExcludedPorts, listenProbesMocked
	t.Cleanup(func() {
		queryListenPorts, queryProcessName, queryExcludedPorts, listenProbesMocked = oldL, oldN, oldE, oldM
	})
	queryListenPorts = func() map[int]int {
		return map[int]int{
			actualPort: pid,
			otherPort:  pid + 50000,
		}
	}
	queryProcessName = func(p int) string {
		if p == pid {
			return "java.exe"
		}
		return "other.exe"
	}
	queryExcludedPorts = func() ([]portRange, []portRange) { return nil, nil }
	listenProbesMocked = true

	if got := m.CheckFormPort(actualPort); got != nil {
		t.Fatalf("自家运行中进程（PID=%d）监听的旧端口 %d 不应被拦下：%+v", pid, actualPort, got)
	}
	if got := m.CheckFormPort(otherPort); got == nil || got.Process != "other.exe" {
		t.Fatalf("别的进程监听的端口 %d 仍应拦下：%+v", otherPort, got)
	}
}

// A07：startInstance 试绑失败后放开 procMu 去查保留段的窗口里，另一次启动已成功（含仍在运行、或随后正常停服），
// 迟到的第一次 Start 返回错误时不得补写过期的失败记录。
func TestStartPortFailWindowInterleave(t *testing.T) {
	t.Setenv(fakeServerEnv, "1")
	for _, stopBeforeRelease := range []bool{false, true} {
		name := "窗口内启动成功保持运行"
		if stopBeforeRelease {
			name = "窗口内启动成功又正常停服"
		}
		t.Run(name, func(t *testing.T) {
			oldRun, oldQuery, oldListen := runNetshExcluded, queryExcludedPorts, listenBindPort
			resetExcludedCache()
			t.Cleanup(func() {
				runNetshExcluded, queryExcludedPorts, listenBindPort = oldRun, oldQuery, oldListen
				resetExcludedCache()
			})
			queryExcludedPorts = loadExcludedPorts

			ln, port := occupy(t, "127.0.0.1")
			_ = ln.Close()

			var firstProbe atomic.Bool
			firstProbe.Store(true)
			listenBindPort = func(ctx context.Context, network, address string) (net.Listener, error) {
				if firstProbe.CompareAndSwap(true, false) {
					return nil, &net.OpError{Op: "listen", Net: network, Err: errAddrAccess}
				}
				return oldListen(ctx, network, address)
			}

			entered := make(chan struct{})
			gate := make(chan struct{})
			var enterOnce, gateOnce sync.Once
			releaseGate := func() { gateOnce.Do(func() { close(gate) }) }
			t.Cleanup(releaseGate)

			runNetshExcluded = func(ipv6 bool) (string, error) {
				enterOnce.Do(func() { close(entered) })
				<-gate
				if ipv6 {
					return "", nil
				}
				return fmt.Sprintf("Start Port End Port\n%d %d\n", port, port), nil
			}

			m, i := portInst(t, "放锁交错服", fmt.Sprintf("server-ip=127.0.0.1\nserver-port=%d\n", port), mcsrc.CoreVanilla)
			t.Cleanup(func() {
				if i.Status() != "stopped" {
					_ = m.Kill(i.Name)
					waitStatus(t, i, "stopped")
				}
			})

			done1 := make(chan error, 1)
			go func() {
				done1 <- m.Start(i.Name)
			}()

			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("第一次 Start 没有进入放锁查保留段窗口")
			}

			// 在第一次 Start 放开 procMu 的窗口里，第二次 Start 成功把服务器拉起
			if err := m.Start(i.Name); err != nil {
				t.Fatalf("窗口内第二次 Start 应成功：%v", err)
			}
			waitStatus(t, i, "running")
			if stopBeforeRelease {
				if err := m.Command(i.Name, "stop"); err != nil {
					t.Fatal(err)
				}
				waitStatus(t, i, "stopped")
			}

			releaseGate()
			err1 := <-done1
			if err1 == nil {
				t.Fatal("第一次 Start 试绑失败，应返回错误")
			}
			if got := i.LastStartError(); got != "" {
				t.Fatalf("已有新一次运行后，迟到的失败不应写入 LastStartError：%q", got)
			}
			if pb := i.LastStartPortBusy(); pb != nil {
				t.Fatalf("已有新一次运行后，迟到的失败不应写入 LastStartPortBusy：%+v", pb)
			}
			failFile := filepath.Join(i.Dir, ".minedeck", startFailFileName)
			if _, err := os.Stat(failFile); !os.IsNotExist(err) {
				t.Fatalf("不应生成 .minedeck/start-fail.json：%v", err)
			}
		})
	}
}
