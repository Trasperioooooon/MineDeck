package tunnel

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/dl"
	"minedeck/internal/procutil"
)

// 这一组测 OpenFrp 的 frpc 跟着软件接口的 latest_full 换版本（PR #37，以及复审以后的改法，见 frpcversion.go）。

// useFrpcMemo 这个用例里把进程内记版本的时长设回来（TestMain 里默认都是 0），用例结束时改回去。
func useFrpcMemo(t *testing.T, latestTTL, failTTL, retryAfter time.Duration) {
	t.Helper()
	oldL, oldF, oldR := frpcLatestTTL, frpcLatestFailTTL, frpcRetryAfter
	frpcLatestTTL, frpcLatestFailTTL, frpcRetryAfter = latestTTL, failTTL, retryAfter
	t.Cleanup(func() { frpcLatestTTL, frpcLatestFailTTL, frpcRetryAfter = oldL, oldF, oldR })
}

// installOpenfrpOld 先装好一份 OF_t1 的 frpc（带版本记录），再把接口改成 OF_t2。返回装好的路径和旧内容。
// newZip 为空时 OF_t2 的包不放（下载会 404）。
func installOpenfrpOld(t *testing.T, f *frpcFake, newZip []byte) (exe, oldBody string) {
	t.Helper()
	oldBody = string(fakeFrpcExe()) + "旧版"
	f.set(func(f *frpcFake) { f.files["/client/OF_t1/"+openfrpArchive()] = openfrpZip(t, oldBody) })
	exe, err := (openfrpProvider{}).EnsureFrpc(procutil.NewConsole())
	if err != nil || readFile(t, exe) != oldBody {
		t.Fatalf("先装上旧版：%s %v", exe, err)
	}
	if ver, ok := readFrpcStamp(exe, openfrpVersionName); !ok || ver != "OF_t1" {
		t.Fatalf("应记下刚下的版本：%q %v", ver, ok)
	}
	f.set(func(f *frpcFake) {
		f.full = "OF_t2"
		if newZip != nil {
			f.files["/client/OF_t2/"+openfrpArchive()] = newZip
		}
	})
	return exe, oldBody
}

// noBak 文件夹里不该留下挪开的旧文件（.bak）。
func noBak(t *testing.T, dir string) {
	t.Helper()
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".bak") {
			t.Errorf("不该留下挪开的旧文件：%s", e.Name())
		}
	}
}

// 已经记下的版本和接口上的 latest_full 不一样：换成新的，版本记录跟着改，不留下 .bak。
func TestOpenfrpStaleClientIsReplaced(t *testing.T) {
	f := newFrpcFake(t)
	newBody := string(fakeFrpcExe()) + "新版"
	installOpenfrpOld(t, f, openfrpZip(t, newBody))
	con := procutil.NewConsole()
	got, err := (openfrpProvider{}).EnsureFrpc(con)
	if err != nil || readFile(t, got) != newBody {
		t.Fatalf("应换成新版本：%s %v", got, err)
	}
	if ver, ok := readFrpcStamp(got, openfrpVersionName); !ok || ver != "OF_t2" {
		t.Fatalf("版本记录应换成新的：%q %v", ver, ok)
	}
	noBak(t, frpcDir("openfrp"))
	lines := strings.Join(con.Lines(), "\n")
	if !strings.Contains(lines, "已有的 frpc 是 OF_t1，不是 OpenFrp 当前的版本 OF_t2") || !strings.Contains(lines, "正在更换") {
		t.Fatalf("控制台要说在更换：%s", lines)
	}
}

// 没有版本记录、问 frpc -v 也问不出来（复审第四条）：当它是旧的去换，换好以后记下版本，下次不再换。
// 以前这种情况永远不换，退出说明却叫人「再启动一次会换」。
func TestOpenfrpUnreadableVersionIsReplaced(t *testing.T) {
	f := newFrpcFake(t)
	body := string(fakeFrpcExe()) + "新下的"
	f.set(func(f *frpcFake) { f.files["/client/OF_t1/"+openfrpArchive()] = openfrpZip(t, body) })
	exe := filepath.Join(frpcDir("openfrp"), "frpc_windows_amd64.exe")
	writeFile(t, exe, fakeFrpcExe())
	asked := 0
	openfrpReadVersion = func(string) (string, error) { asked++; return "", errors.New("被拦下了") } // newFrpcFake 用例结束时改回去
	con := procutil.NewConsole()
	got, err := (openfrpProvider{}).EnsureFrpc(con)
	if err != nil || got != exe || readFile(t, got) != body {
		t.Fatalf("读不出版本应换成当前版本：%s %v", got, err)
	}
	if !strings.Contains(strings.Join(con.Lines(), "\n"), "已有的 frpc 读不出版本，不是 OpenFrp 当前的版本 OF_t1，正在更换") {
		t.Fatalf("控制台：%v", con.Lines())
	}
	if ver, ok := readFrpcStamp(got, openfrpVersionName); !ok || ver != "OF_t1" {
		t.Fatalf("换好以后应记下版本：%q %v", ver, ok)
	}
	if again, err := (openfrpProvider{}).EnsureFrpc(procutil.NewConsole()); err != nil || again != exe || f.hitCount(".zip") != 1 || asked != 1 {
		t.Fatalf("有了版本记录就不再问、不再换：%s %v（下载 %d 次，问版本 %d 次）", again, err, f.hitCount(".zip"), asked)
	}
}

// 客户端自己报的是旧版本（这里把问版本那一步换掉了，不用真的运行）：换成接口上的当前版，人手放的 frpc.exe 挪走、不再被优先用到。
func TestOpenfrpProbedOldVersionIsReplaced(t *testing.T) {
	f := newFrpcFake(t)
	body := string(fakeFrpcExe()) + "新下的"
	f.set(func(f *frpcFake) {
		f.files["/client/OF_t1/"+openfrpArchive()] = openfrpZip(t, body)
	})
	exe := filepath.Join(frpcDir("openfrp"), "frpc.exe")
	writeFile(t, exe, append(fakeFrpcExe(), "人手放的旧的"...))
	openfrpReadVersion = func(string) (string, error) { return "OF_0.72.0_239492a4_261128", nil }
	got, err := (openfrpProvider{}).EnsureFrpc(procutil.NewConsole())
	if err != nil || readFile(t, got) != body {
		t.Fatalf("报出旧版本应换掉：%s %v", got, err)
	}
	if _, err := os.Stat(exe); !os.IsNotExist(err) {
		t.Fatal("旧的 frpc.exe 应被换掉，免得下次还优先用它")
	}
	noBak(t, frpcDir("openfrp"))
}

// 已有 frpc（自己报的是旧版本），核对接口却失败：留下已有的，不把它挪走。
func TestOpenfrpVersionAPIFailureKeepsClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	oldDL := dl.Client
	dl.Client = &http.Client{Transport: openfrpRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		clone := r.Clone(r.Context())
		clone.URL.Scheme, clone.URL.Host = target.Scheme, target.Host
		return http.DefaultTransport.RoundTrip(clone)
	})}
	t.Cleanup(func() { dl.Client = oldDL })
	frpcTempDirs(t)
	exe := filepath.Join(frpcDir("openfrp"), "frpc_windows_amd64.exe")
	kept := append(fakeFrpcExe(), "留着"...)
	writeFile(t, exe, kept)
	old := openfrpReadVersion
	t.Cleanup(func() { openfrpReadVersion = old })
	openfrpReadVersion = func(string) (string, error) { return "OF_0.72.0_239492a4_261128", nil }
	con := procutil.NewConsole()
	got, err := (openfrpProvider{}).EnsureFrpc(con)
	if err != nil || got != exe || readFile(t, got) != string(kept) {
		t.Fatalf("核对接口失败时应留下原来的：%s %v", got, err)
	}
	if !strings.Contains(strings.Join(con.Lines(), "\n"), "没能向 OpenFrp 核对 frpc 的版本，先用已有的") {
		t.Fatalf("控制台：%v", con.Lines())
	}
}

// 复审第一条：判定要换以后下载失败，放着原来的 frpc 用它启动，日志里说没换成；同一个版本一段时间内不再试，过了这段再试。
// 换版本的下载另有一个短的总时限（frpcReplaceTimeout）：这里设成半秒，404 以后 dl 等下一轮的那两秒里就停了。
func TestOpenfrpReplaceDownloadFailureFallsBack(t *testing.T) {
	f := newFrpcFake(t)
	exe, oldBody := installOpenfrpOld(t, f, nil)
	oldTimeout := frpcReplaceTimeout
	frpcReplaceTimeout = 500 * time.Millisecond
	t.Cleanup(func() { frpcReplaceTimeout = oldTimeout })
	useFrpcMemo(t, 0, 0, 30*time.Minute)
	zipURL := "/client/OF_t2/" + openfrpArchive()

	con := procutil.NewConsole()
	start := time.Now()
	got, err := (openfrpProvider{}).EnsureFrpc(con)
	if err != nil || got != exe || readFile(t, got) != oldBody {
		t.Fatalf("下载失败应照用原来的：%s %v", got, err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("换版本的下载应受短时限：用了 %v", d)
	}
	lines := strings.Join(con.Lines(), "\n")
	if !strings.Contains(lines, "frpc 没换成，先用原来的启动") || !strings.Contains(lines, "下载新版本没成") {
		t.Fatalf("日志里要说没换成：%s", lines)
	}
	if ver, _ := readFrpcStamp(exe, openfrpVersionName); ver != "OF_t1" {
		t.Fatalf("没换成，版本记录不该改：%q", ver)
	}
	noBak(t, frpcDir("openfrp"))
	tried := f.hitCount(zipURL)
	if tried == 0 {
		t.Fatal("应该试过下载新版本")
	}

	// 半小时之内再启动：不再试，直接用原来的
	con = procutil.NewConsole()
	if got, err := (openfrpProvider{}).EnsureFrpc(con); err != nil || got != exe || f.hitCount(zipURL) != tried {
		t.Fatalf("刚失败过的版本不该再下：%s %v（下载 %d 次）", got, err, f.hitCount(zipURL)-tried)
	}
	if !strings.Contains(strings.Join(con.Lines(), "\n"), "分钟之内不再重试") {
		t.Fatalf("日志里要说这次不试：%v", con.Lines())
	}

	// 过了这段时间（这里把时长改成 0）：再试，这次下得到就换上。
	// 换版本的总时限换回默认的：上面那半秒只为 404 以后不等下一轮；下载、解压一个 1 MB 多的包，机器忙时半秒不够，
	// 没换成就照用原来的（12-06 发版工作流挂过一次）
	frpcRetryAfter = 0
	frpcReplaceTimeout = oldTimeout
	newBody := string(fakeFrpcExe()) + "新版"
	f.set(func(f *frpcFake) { f.files[zipURL] = openfrpZip(t, newBody) })
	if got, err := (openfrpProvider{}).EnsureFrpc(procutil.NewConsole()); err != nil || readFile(t, got) != newBody {
		t.Fatalf("过了冷却应再试并换上：%s %v", got, err)
	}
}

// 下回来的新包里 frpc 那一项坏了（CRC 错，解压失败）：已经挪开的旧 frpc 放回原处，照用它；坏了的缓存删掉，不留 .bak。
// （坏的不能是包里的 README：文件夹里已经有上次解压出来的 README，解压时同名的跳过、读都不读。）
func TestOpenfrpReplaceInstallFailureRestoresOld(t *testing.T) {
	f := newFrpcFake(t)
	newBody := string(fakeFrpcExe()) + "新版"
	exe, oldBody := installOpenfrpOld(t, f, breakEntry(t, openfrpZip(t, newBody), newBody))
	con := procutil.NewConsole()
	got, err := (openfrpProvider{}).EnsureFrpc(con)
	if err != nil || got != exe || readFile(t, got) != oldBody {
		t.Fatalf("解压失败应放回原来的并照用：%s %v", got, err)
	}
	if !strings.Contains(strings.Join(con.Lines(), "\n"), "frpc 没换成，先用原来的启动") {
		t.Fatalf("日志：%v", con.Lines())
	}
	noBak(t, frpcDir("openfrp"))
	if _, err := os.Stat(openfrpArchiveCache("OF_t2")); !os.IsNotExist(err) {
		t.Fatalf("解压不了的缓存应删掉：%v", err)
	}
}

// 挪不开原来的 frpc（改名被拦下）：不装新的，照用原来的，日志里说没换成。
func TestOpenfrpReplaceParkFailureFallsBack(t *testing.T) {
	f := newFrpcFake(t)
	exe, oldBody := installOpenfrpOld(t, f, openfrpZip(t, string(fakeFrpcExe())+"新版"))
	old := renameFile
	t.Cleanup(func() { renameFile = old })
	renameFile = func(from, to string) error {
		if strings.HasSuffix(to, ".bak") {
			return errors.New("改名被拦下了")
		}
		return os.Rename(from, to)
	}
	con := procutil.NewConsole()
	got, err := (openfrpProvider{}).EnsureFrpc(con)
	if err != nil || got != exe || readFile(t, got) != oldBody {
		t.Fatalf("挪不开应照用原来的：%s %v", got, err)
	}
	if lines := strings.Join(con.Lines(), "\n"); !strings.Contains(lines, "挪不开原来的 frpc") || !strings.Contains(lines, "先用原来的启动") {
		t.Fatalf("日志：%s", lines)
	}
}

// 复审第三条：上次留下的 .bak 删不掉（另一条隧道还用它跑着；这里用一个非空的文件夹顶着同一个名字）：
// 换一个带时间的名字挪开，不去盖它，换版本照样成；那个删不掉的原样留着。
func TestOpenfrpBusyBakGetsTimestampedName(t *testing.T) {
	f := newFrpcFake(t)
	newBody := string(fakeFrpcExe()) + "新版"
	exe, _ := installOpenfrpOld(t, f, openfrpZip(t, newBody))
	busy := filepath.Join(exe+".bak", "还在运行")
	writeFile(t, busy, []byte("x"))
	got, err := (openfrpProvider{}).EnsureFrpc(procutil.NewConsole())
	if err != nil || got != exe || readFile(t, got) != newBody {
		t.Fatalf("应换成新版：%s %v", got, err)
	}
	if readFile(t, busy) != "x" {
		t.Fatal("删不掉的那个不该动")
	}
	ents, _ := os.ReadDir(frpcDir("openfrp"))
	for _, e := range ents {
		if n := e.Name(); strings.HasSuffix(n, ".bak") && n != filepath.Base(exe)+".bak" {
			t.Errorf("换成以后带时间的旧文件应删掉：%s", n)
		}
	}
}

// 复审第二条：同一台服务器的两条隧道同时启动，版本刚好要换。准备 frpc 按服务商加了锁，拿到锁以后再看版本记录：
// 只有先到的那条去换，后到的看到已经是新版、直接用；两条都拿到能用的新 frpc。
// 查版本的接口等两个请求到齐了再一起回（最多等 1 秒）：没有锁的话两条一定都看到旧版本、都去换（拿掉锁这条会挂，反向验证过）。
func TestOpenfrpConcurrentStartsReplaceOnce(t *testing.T) {
	f := newFrpcFake(t)
	newBody := string(fakeFrpcExe()) + "新版"
	exe, _ := installOpenfrpOld(t, f, openfrpZip(t, newBody))
	var mu sync.Mutex
	arrived := 0
	both := make(chan struct{})
	f.set(func(f *frpcFake) {
		f.queryHook = func(*http.Request) {
			mu.Lock()
			if arrived++; arrived == 2 {
				close(both)
			}
			mu.Unlock()
			select {
			case <-both:
			case <-time.After(time.Second):
			}
		}
	})
	const n = 2
	cons := make([]*procutil.Console, n)
	gots := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		cons[i] = procutil.NewConsole()
		wg.Add(1)
		go func() {
			defer wg.Done()
			gots[i], errs[i] = (openfrpProvider{}).EnsureFrpc(cons[i])
		}()
	}
	wg.Wait()
	replacing := 0
	for i := range n {
		if errs[i] != nil || gots[i] != exe || readFile(t, gots[i]) != newBody {
			t.Errorf("第 %d 条应拿到新版：%s %v", i+1, gots[i], errs[i])
		}
		replacing += strings.Count(strings.Join(cons[i].Lines(), "\n"), "正在更换")
	}
	if replacing != 1 {
		t.Fatalf("只该换一次，实际 %d 次", replacing)
	}
	if ver, ok := readFrpcStamp(exe, openfrpVersionName); !ok || ver != "OF_t2" {
		t.Fatalf("版本记录：%q %v", ver, ok)
	}
	noBak(t, frpcDir("openfrp"))
}

// 复审第六条：查版本的接口挂住不回，最多等 frpcQueryTimeout 就照用已有的；没查到的结果记一会儿，
// 紧接着启动的另一条不再等一遍。查到的结果也共用：几分钟之内再启动不再问。
func TestOpenfrpVersionQueryTimeoutAndShared(t *testing.T) {
	f := newFrpcFake(t)
	exe, _ := installOpenfrpOld(t, f, nil)
	f.set(func(f *frpcFake) { f.full = "OF_t1" })
	useFrpcMemo(t, 5*time.Minute, 30*time.Second, 0)
	resetFrpcMemo(t)
	oldTimeout := frpcQueryTimeout
	frpcQueryTimeout = 300 * time.Millisecond
	t.Cleanup(func() { frpcQueryTimeout = oldTimeout })
	var asked atomic.Int32
	f.set(func(f *frpcFake) {
		f.queryHook = func(r *http.Request) {
			asked.Add(1)
			<-r.Context().Done()
		}
	})

	start := time.Now()
	for range 2 {
		con := procutil.NewConsole()
		if got, err := (openfrpProvider{}).EnsureFrpc(con); err != nil || got != exe {
			t.Fatalf("接口挂住时照用已有的：%s %v", got, err)
		}
		if !strings.Contains(strings.Join(con.Lines(), "\n"), "没能向 OpenFrp 核对 frpc 的版本") {
			t.Fatalf("日志：%v", con.Lines())
		}
	}
	if d := time.Since(start); d > 6*time.Second { // 要是没用上 frpcQueryTimeout、等的是默认的 8 秒，这里就超了
		t.Fatalf("两次启动一共不该等这么久：%v", d)
	}
	if n := asked.Load(); n != 1 {
		t.Fatalf("没查到的结果应共用，接口只该问一次，实际 %d 次", n)
	}

	// 接口好了：查到的结果五分钟内共用。等的时间换回默认的，机器忙时这一次也查得到。
	// 用新钩子数请求，不拿 hits 前后相减：上面挂住的那个请求要等连接断了才记进 hits，机器忙时晚到，
	// 会算进这一段（12-06 发版工作流里多数了一次）。
	frpcQueryTimeout = oldTimeout
	resetFrpcMemo(t)
	var asked2 atomic.Int32
	f.set(func(f *frpcFake) { f.queryHook = func(*http.Request) { asked2.Add(1) } })
	for range 3 {
		if got, err := (openfrpProvider{}).EnsureFrpc(procutil.NewConsole()); err != nil || got != exe {
			t.Fatalf("%s %v", got, err)
		}
	}
	if n := asked2.Load(); n != 1 {
		t.Fatalf("查到的版本应共用，接口只该问一次，实际 %d 次", n)
	}
}

// 不能下载 frpc 的系统上（frpcDownloadable 为假）已经有 frpc：直接用，不联网核对版本（复审可维护性：以前先核对、再报「不能下载」）。
func TestOpenfrpNoVersionCheckWhereNotDownloadable(t *testing.T) {
	f := newFrpcFake(t)
	exe := filepath.Join(frpcDir("openfrp"), "frpc_windows_amd64.exe")
	writeFile(t, exe, fakeFrpcExe())
	old := frpcDownloadable
	frpcDownloadable = false
	t.Cleanup(func() { frpcDownloadable = old })
	if got, err := (openfrpProvider{}).EnsureFrpc(procutil.NewConsole()); err != nil || got != exe || f.hitCount("") != 0 {
		t.Fatalf("应直接用、不联网：%s %v（请求 %d 次）", got, err, f.hitCount(""))
	}
}

// 版本记录只对得上当时那个文件。覆盖过以后不能沿用旧记录。
func TestOpenfrpStampIgnoresReplacedFile(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "frpc.exe")
	writeFile(t, exe, fakeFrpcExe())
	if err := writeFrpcStamp(exe, openfrpVersionName, "OF_t1"); err != nil {
		t.Fatal(err)
	}
	if ver, ok := readFrpcStamp(exe, openfrpVersionName); !ok || ver != "OF_t1" {
		t.Fatalf("刚记下的应读得回来：%q %v", ver, ok)
	}
	writeFile(t, exe, append(fakeFrpcExe(), "改过"...))
	if _, ok := readFrpcStamp(exe, openfrpVersionName); ok {
		t.Fatal("文件变了不应沿用旧记录")
	}
}

func TestOpenfrpVersionFromOutput(t *testing.T) {
	got := openfrpVersionFromOutput([]byte("OF_0.72.1_e260f95c_261204\n"))
	if got != "OF_0.72.1_e260f95c_261204" {
		t.Fatalf("整行就是版本：%q", got)
	}
	got = openfrpVersionFromOutput([]byte("发行版本: OF_0.72.0_239492a4_261128\n"))
	if got != "OF_0.72.0_239492a4_261128" {
		t.Fatalf("行内的版本：%q", got)
	}
	if openfrpVersionFromOutput([]byte("没有版本\n")) != "" {
		t.Fatal("没有 OF_ 不应认出版本")
	}
}

// 旧客户端拿不到配置退出时（复审第五条）：说多半是版本旧了被拒，不说死；换成新版以后还这样再查隧道 ID。不叫人手动放。
func TestOpenfrpUnsupportedExitNote(t *testing.T) {
	m := &Manager{}
	tun := &Tunnel{ID: "tun1", Provider: "openfrp"}
	rs := &runState{}
	for _, line := range []string{
		"发现新版本: OF_0.72.1_e260f95c_261204",
		"您当前使用的版本不受支持, 请尽快更新您的客户端",
		"未能获取到任何可用配置, 程序退出",
	} {
		m.handleLineMasked(tun, rs, line, func(s string) string { return s })
	}
	note := openfrpExitReason(rs)
	if !strings.Contains(note, "多半是客户端版本旧了被拒") || !strings.Contains(note, "换成新版以后还这样，再核对用户密钥和隧道 ID") ||
		strings.Contains(note, "不是凭据或隧道 ID 填错") || strings.Contains(note, "手动") {
		t.Fatalf("退出说明：%q", note)
	}
	onlyMissing := &runState{openfrpNoConfig: true}
	if note := openfrpExitReason(onlyMissing); !strings.Contains(note, "请核对用户密钥和隧道 ID 是否还在") || strings.Contains(note, "版本") {
		t.Fatalf("只有没配置、没有版本警告时：%q", note)
	}
	if openfrpExitReason(&runState{openfrpOutdated: true}) != "" {
		t.Fatal("只发现新版本、配置还在时不应改退出说明")
	}
	other := &runState{}
	m.handleLineMasked(&Tunnel{ID: "tun2", Provider: "natfrp"}, other, "未能获取到任何可用配置, 程序退出", func(s string) string { return s })
	if other.openfrpNoConfig || openfrpExitReason(other) != "" {
		t.Fatal("这句只对 OpenFrp 生效")
	}
}
