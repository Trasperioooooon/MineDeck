package dl

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// 下载整改第二批（B5-39 测速、B5-40 慢了换线路、连不上的下载站排后）的用例。
// 用本机的假服务器或虚拟时钟下的内存响应：首字节很慢、下得很慢、连接建立不起来（拨号挡住），断言看的是各服务器收到了哪些请求、带没带 Range，不看墙钟时间。

const probeRange = "bytes=0-65535" // 测速请求的 Range（probeBytes = 64 KB）

// resetRouteState 清掉连不上的记忆和测速结果。
func resetRouteState() {
	downMu.Lock()
	downUntil = map[string]time.Time{}
	slowUntil = map[string]time.Time{}
	downMu.Unlock()
	probeMu.Lock()
	probeCache = map[string]probeEntry{}
	probeFlight = map[string]chan struct{}{}
	probeMu.Unlock()
}

// quickRoutes 把看门和测速的时间缩短，跑完恢复；测速结果、连不上的记忆每个用例前后都清掉。
// 看门的标准留了余量：用例里慢的下载站每秒几十 KB，快的是本机，可机器一忙本机的也会停上几百毫秒
// （12-06 发版工作流里快的那个送完头 512 字节就停了三百多毫秒），窗口太短、下限太高会把快的也判成慢，多测一次速，甚至换回慢的。
// 所以窗口一秒、下限 256 KB/秒：快的要停将近一整秒才会被误判。测的不是看门的用例另外调 noGuard。
func quickRoutes(t *testing.T) {
	t.Helper()
	resetRouteState()
	oldW, oldTick, oldFloor, oldPW := slowWindow, guardTick, slowFloor, probeWindow
	oldRF, oldRM, oldRetry := recheckFirst, recheckMax, retryWait
	slowWindow, guardTick, slowFloor, probeWindow = time.Second, 20*time.Millisecond, float64(256<<10), time.Second
	recheckFirst, recheckMax = 200*time.Millisecond, 400*time.Millisecond
	retryWait = func(int) time.Duration { return time.Millisecond }
	t.Cleanup(func() {
		slowWindow, guardTick, slowFloor, probeWindow = oldW, oldTick, oldFloor, oldPW
		recheckFirst, recheckMax, retryWait = oldRF, oldRM, oldRetry
		resetRouteState()
	})
}

// noGuard 测的不是看门、又有两个以上地址的用例（测速重排、连不上的排后……）在 quickRoutes 之后调：
// 看门的窗口拉到用例跑不到的长度，免得机器忙时快的下载站被判成慢，多出测速请求、换了线路，把断言搅乱
// （12-06 发版工作流里挂过两次）。跑完由 quickRoutes 恢复。
func noGuard() { slowWindow = time.Hour }

// reqLog 一个假服务器收到的请求：每个记下 Range 头（没有就是空串）。
type reqLog struct {
	mu     sync.Mutex
	ranges []string
}

func (l *reqLog) add(r *http.Request) {
	l.mu.Lock()
	l.ranges = append(l.ranges, r.Header.Get("Range"))
	l.mu.Unlock()
}

func (l *reqLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.ranges...)
}

// probes 测速请求有几个；full 从头下的请求（不带 Range）有几个；resumes 从中间续的请求（bytes=N-，N>0）。
func (l *reqLog) probes() (n int) {
	for _, r := range l.all() {
		if r == probeRange {
			n++
		}
	}
	return
}

func (l *reqLog) full() (n int) {
	for _, r := range l.all() {
		if r == "" {
			n++
		}
	}
	return
}

func (l *reqLog) resumes() (out []int64) {
	for _, r := range l.all() {
		if r == "" || r == probeRange || !strings.HasPrefix(r, "bytes=") || !strings.HasSuffix(r, "-") {
			continue
		}
		if n, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(r, "bytes="), "-"), 10, 64); err == nil && n > 0 {
			out = append(out, n)
		}
	}
	return
}

func randomData(t *testing.T, n int) ([]byte, string) {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	s := sha1.Sum(b)
	return b, hex.EncodeToString(s[:])
}

// serveFast 正常的下载站：支持 Range，可选先等一会儿再回话（首字节慢）。
func serveFast(log *reqLog, data []byte, delay time.Duration) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.add(r)
		if delay > 0 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(delay):
			}
		}
		http.ServeContent(w, r, "f.bin", time.Time{}, bytes.NewReader(data))
	}))
}

// serveSlow 很慢的下载站：每隔 every 送 chunk 个字节（不管 Range，从头送）。
func serveSlow(log *reqLog, data []byte, chunk int, every time.Duration) *httptest.Server {
	return serveSlowETag(log, data, chunk, every, "")
}

// serveSlowETag 同 serveSlow，回话带 ETag（没有校验值的文件靠它在同一个地址上续传）。
func serveSlowETag(log *reqLog, data []byte, chunk int, every time.Duration, etag string) *httptest.Server {
	return httptest.NewServer(slowHandler(log, data, chunk, every, etag))
}

// slowHandler serveSlowETag 的处理函数，单拿出来给要另加花样的用例用（见 TestNoSwitchBackToFailedSource）。
func slowHandler(log *reqLog, data []byte, chunk int, every time.Duration, etag string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		log.add(r)
		if etag != "" {
			w.Header().Set("ETag", etag)
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		for off := 0; off < len(data); off += chunk {
			if _, err := w.Write(data[off:min(off+chunk, len(data))]); err != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(every):
			}
		}
	}
}

func checkFile(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("下载下来的内容不对：%d 字节，应为 %d 字节", len(got), len(want))
	}
}

// B5-39：设了 Probe 时先测速，首字节慢的那个排到后面，从快的那个整份下；慢的那个只收到一个测速请求。
func TestProbeReordersCandidates(t *testing.T) {
	quickRoutes(t)
	noGuard()
	probeWindow = 3 * time.Second // 慢的那个一秒半才回话、窗口三秒：机器忙、两边一起停上一两秒也比得出谁快
	data, sum := randomData(t, 300<<10)
	var slowLog, fastLog reqLog
	slow := serveFast(&slowLog, data, 1500*time.Millisecond)
	defer slow.Close()
	fast := serveFast(&fastLog, data, 0)
	defer fast.Close()

	dest := filepath.Join(t.TempDir(), "f.bin")
	if err := Fetch(context.Background(), Request{URLs: []string{slow.URL + "/f", fast.URL + "/f"}, Dest: dest, SHA1: sum, Probe: true}, nil); err != nil {
		t.Fatal(err)
	}
	checkFile(t, dest, data)
	if slowLog.probes() != 1 || fastLog.probes() != 1 {
		t.Fatalf("两个下载站应各收到一个测速请求：慢 %v，快 %v", slowLog.all(), fastLog.all())
	}
	if slowLog.full() != 0 || fastLog.full() != 1 {
		t.Fatalf("应从测出来快的那个整份下：慢 %v，快 %v", slowLog.all(), fastLog.all())
	}
}

// 没设 Probe（线路不是「自动」，或者依赖库这类先后定好的）：不测速，照调用方的先后下。
func TestNoProbeKeepsCallerOrder(t *testing.T) {
	quickRoutes(t)
	noGuard()
	data, sum := randomData(t, 300<<10)
	var slowLog, fastLog reqLog
	slow := serveFast(&slowLog, data, 100*time.Millisecond)
	defer slow.Close()
	fast := serveFast(&fastLog, data, 0)
	defer fast.Close()

	dest := filepath.Join(t.TempDir(), "f.bin")
	if err := Fetch(context.Background(), Request{URLs: []string{slow.URL + "/f", fast.URL + "/f"}, Dest: dest, SHA1: sum}, nil); err != nil {
		t.Fatal(err)
	}
	checkFile(t, dest, data)
	if slowLog.probes()+fastLog.probes() != 0 {
		t.Fatalf("没设 Probe 不该测速：%v %v", slowLog.all(), fastLog.all())
	}
	if slowLog.full() != 1 || len(fastLog.all()) != 0 {
		t.Fatalf("应照调用方的先后从第一个下：慢 %v，快 %v", slowLog.all(), fastLog.all())
	}
}

// 测过的下载站 probeTTL 之内不重测：第二个文件直接用上次的结果排。
func TestProbeResultReused(t *testing.T) {
	quickRoutes(t)
	noGuard()
	probeWindow = 3 * time.Second // 同 TestProbeReordersCandidates
	data, sum := randomData(t, 200<<10)
	var slowLog, fastLog reqLog
	slow := serveFast(&slowLog, data, 1500*time.Millisecond)
	defer slow.Close()
	fast := serveFast(&fastLog, data, 0)
	defer fast.Close()

	dir := t.TempDir()
	for i := range 2 {
		dest := filepath.Join(dir, "f"+strconv.Itoa(i)+".bin")
		if err := Fetch(context.Background(), Request{URLs: []string{slow.URL + "/f", fast.URL + "/f"}, Dest: dest, SHA1: sum, Probe: true}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if slowLog.probes() != 1 || fastLog.probes() != 1 {
		t.Fatalf("两个文件只该测一次速：慢 %v，快 %v", slowLog.all(), fastLog.all())
	}
	if fastLog.full() != 2 || slowLog.full() != 0 {
		t.Fatalf("两个文件都该从快的那个下：慢 %v，快 %v", slowLog.all(), fastLog.all())
	}
}

// 测速时读到一半出错（复审 5-4）：坏节点回了 206、吐几 KB 就断开，或者这次下载被取消了，已读的几 KB 算不出真实速度，算测速失败（速度 0），
// 不能算成每秒几百 KB 写进测速结果。测速窗口到期是正常的结束：很慢的下载站窗口里只给了一点，照读到的算。
func TestProbeReadErrorIsNotSpeed(t *testing.T) {
	data, _ := randomData(t, 8<<10)
	sent := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(64<<10)) // 说有 64 KB
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data)
		w.(http.Flusher).Flush()
		if r.URL.Path == "/drop" {
			panic(http.ErrAbortHandler) // 只给 8 KB 就断开
		}
		sent <- struct{}{}
		<-r.Context().Done() // 给了 8 KB 就不动了
	}))
	defer srv.Close()
	client := &http.Client{}

	if sp, ok := probeOne(context.Background(), client, srv.URL+"/drop"); sp != 0 || !ok {
		t.Errorf("读到一半断开应算测速失败（速度 0）：%v %v", sp, ok)
	}

	ctx, cancel := context.WithCancel(context.Background())
	res := make(chan float64, 1)
	go func() { sp, _ := probeOne(ctx, client, srv.URL+"/hold"); res <- sp }()
	<-sent
	time.Sleep(50 * time.Millisecond) // 让这边先把 8 KB 读进来（只影响反向验证的把握，不影响这条用例过不过）
	cancel()
	if sp := <-res; sp != 0 {
		t.Errorf("测速被取消时不该用已读的几 KB 算速度：%v", sp)
	}

	wctx, wcancel := context.WithTimeout(context.Background(), time.Second)
	defer wcancel()
	if sp, ok := probeOne(wctx, client, srv.URL+"/hold"); sp <= 0 || !ok {
		t.Errorf("测速窗口到期时照读到的算：%v %v", sp, ok)
	}
	<-sent
}

// blockDial 拨号到 dead 那个地址时卡住、到点报「连接超时」（*net.OpError，同真的连不上），别的照常连；记下拨了几次 dead。
func blockDial(dead string, after time.Duration, n *atomic.Int32) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == dead {
			n.Add(1)
			select {
			case <-ctx.Done():
				return nil, &net.OpError{Op: "dial", Net: network, Err: ctx.Err()}
			case <-time.After(after):
				return nil, &net.OpError{Op: "dial", Net: network, Err: errors.New("i/o timeout")}
			}
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
}

// 连接建立不起来的下载站记在内存里：下一个文件把它排到最后，不再先在它上面等一次连接超时（大陆连 maven.neoforged.net 就是这样）。
func TestDeadHostDemotedForNextFile(t *testing.T) {
	quickRoutes(t)
	noGuard()
	data, sum := randomData(t, 64<<10)
	var okLog reqLog
	ok := serveFast(&okLog, data, 0)
	defer ok.Close()
	// 先占一个地址再关掉，当成「连不上」的那个下载站；拨号由 blockDial 挡住，不真的去连
	deadSrv := httptest.NewServer(http.NotFoundHandler())
	dead := strings.TrimPrefix(deadSrv.URL, "http://")
	deadSrv.Close()

	var dials atomic.Int32
	client := &http.Client{Transport: &http.Transport{DialContext: blockDial(dead, 50*time.Millisecond, &dials)}}
	dir := t.TempDir()
	urls := []string{"http://" + dead + "/f", ok.URL + "/f"}
	for i := range 2 {
		dest := filepath.Join(dir, "f"+strconv.Itoa(i)+".bin")
		if err := Fetch(context.Background(), Request{URLs: urls, Dest: dest, SHA1: sum, Client: client}, nil); err != nil {
			t.Fatal(err)
		}
		checkFile(t, dest, data)
	}
	if got := dials.Load(); got != 1 {
		t.Fatalf("连不上的下载站只该拨一次（第二个文件应排到后面、先从别的下好），实际拨了 %d 次", got)
	}
	if !HostDown(urls[0]) || HostDown(urls[1]) {
		t.Fatalf("连不上的记忆不对：dead=%v ok=%v", HostDown(urls[0]), HostDown(urls[1]))
	}
}

// 只有它一个地址时不拿掉：照样去连（可能过一会儿就好了）。
func TestDeadHostStillTriedWhenAlone(t *testing.T) {
	quickRoutes(t)
	deadSrv := httptest.NewServer(http.NotFoundHandler())
	dead := strings.TrimPrefix(deadSrv.URL, "http://")
	deadSrv.Close()
	markDown(dead)
	var dials atomic.Int32
	client := &http.Client{Transport: &http.Transport{DialContext: blockDial(dead, 10*time.Millisecond, &dials)}}
	err := Fetch(context.Background(), Request{URLs: []string{"http://" + dead + "/f"}, Dest: filepath.Join(t.TempDir(), "f"), Client: client}, nil)
	if err == nil {
		t.Fatal("连不上应报错")
	}
	if dials.Load() != 3 {
		t.Fatalf("唯一的地址每一轮都该试，实际拨了 %d 次", dials.Load())
	}
}

// B5-40：下着下着很慢、别的线路快一倍以上，就切过去；有校验值的在新线路上从断的地方续（新线路收到 bytes=N-，N>0）。
// 换线路不算失败：OnRetry 一次都不调，OnSwitch 调一次。
func TestSlowSwitchResumesWithHash(t *testing.T) {
	quickRoutes(t)
	data, sum := randomData(t, 1<<20)
	var slowLog, fastLog reqLog
	slow := serveSlow(&slowLog, data, 2<<10, 40*time.Millisecond) // 约 50 KB/秒，低于用例里的下限 256 KB/秒；本机测速只要快过 100 KB/秒就换，余量六百毫秒上下
	defer slow.Close()
	fast := serveFast(&fastLog, data, 0)
	defer fast.Close()

	var switches []string
	var retries int
	dest := filepath.Join(t.TempDir(), "f.bin")
	err := Fetch(context.Background(), Request{
		URLs: []string{slow.URL + "/f", fast.URL + "/f"}, Dest: dest, SHA1: sum,
		OnRetry:  func(string, error) { retries++ },
		OnSwitch: func(from, to string, bps int64) { switches = append(switches, from+"→"+to) },
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkFile(t, dest, data)
	if len(switches) != 1 || !strings.HasSuffix(switches[0], strings.TrimPrefix(fast.URL, "http://")) {
		t.Fatalf("应换一次线路、换到快的那个：%v", switches)
	}
	if retries != 0 {
		t.Fatalf("换线路不是失败，不该调 OnRetry（调了 %d 次）", retries)
	}
	if fastLog.probes() < 1 {
		t.Fatalf("换之前应先测一下别的线路：%v", fastLog.all())
	}
	if r := fastLog.resumes(); len(r) != 1 || fastLog.full() != 0 {
		t.Fatalf("有校验值的文件应在新线路上从断的地方续：%v", fastLog.all())
	}
}

// 一个下载站因为太慢被换掉以后，接下来的文件先不从它下（12-05 日本实测：BMCLAPI 给依赖库每秒十几 KB，每个文件都先等 15 秒再换太慢）。
func TestSlowHostDemotedForNextFile(t *testing.T) {
	quickRoutes(t)
	data, sum := randomData(t, 1<<20)
	var slowLog, fastLog reqLog
	client := routeClient(data, testRoute{log: &slowLog, chunk: 2 << 10, every: 40 * time.Millisecond}, testRoute{log: &fastLog})
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		var switched int
		for i := range 2 {
			dest := filepath.Join(dir, "f"+strconv.Itoa(i)+".bin")
			if err := Fetch(t.Context(), Request{URLs: []string{firstRoute, secondRoute}, Client: client, Dest: dest, SHA1: sum,
				OnSwitch: func(string, string, int64) { switched++ }}, nil); err != nil {
				t.Fatal(err)
			}
			checkFile(t, dest, data)
			if switched != 1 || len(slowLog.all()) != 1 || !hostSlow(firstRoute) {
				t.Fatalf("下载第 %d 个文件后应只换过一次线路并记住慢站：换了 %d 次，慢站请求 %q，已记慢 %t", i+1, switched, slowLog.all(), hostSlow(firstRoute))
			}
		}
		if len(fastLog.resumes()) != 1 || fastLog.full() != 1 {
			t.Fatalf("第一个文件续传，第二个文件直接从快的下载：%q", fastLog.all())
		}
	})
}

// 没有校验值的文件换线路以后从头下（新线路收到的是不带 Range 的整份请求）。
// 原线路给了 ETag 也一样：.part.etag 只认原来那个地址，换了地址不能拿它续（拼出来的文件没法核对）。
func TestSlowSwitchRestartsWithoutHash(t *testing.T) {
	quickRoutes(t)
	data, _ := randomData(t, 1<<20)
	var slowLog, fastLog reqLog
	slow := serveSlowETag(&slowLog, data, 2<<10, 40*time.Millisecond, `"slow-v1"`)
	defer slow.Close()
	fast := serveFast(&fastLog, data, 0)
	defer fast.Close()

	var switched int
	dest := filepath.Join(t.TempDir(), "f.bin")
	err := Fetch(context.Background(), Request{
		URLs: []string{slow.URL + "/f", fast.URL + "/f"}, Dest: dest,
		OnSwitch: func(string, string, int64) { switched++ },
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkFile(t, dest, data)
	if switched != 1 {
		t.Fatalf("应换一次线路，实际 %d 次", switched)
	}
	if fastLog.full() != 1 || len(fastLog.resumes()) != 0 {
		t.Fatalf("没有校验值的文件换过去应从头下：%v", fastLog.all())
	}
}

// 这一轮已经失败过的地址不当换线路的目标（复审 5-3）：镜像很快、给的文件校验不符，官方对、但慢。
// 以前看门测出镜像快，就把官方切回坏镜像，坏镜像按 .part 续传拼出坏文件、把官方下好的 .part 删掉，来回换满 maxSwitches 次。
func TestNoSwitchBackToFailedSource(t *testing.T) {
	quickRoutes(t)
	data, sum := randomData(t, 128<<10)
	bad := bytes.Clone(data)
	bad[len(bad)-1] ^= 1
	var mirLog, offLog reqLog
	mirror := serveFast(&mirLog, bad, 0)
	defer mirror.Close()
	// 官方对、但慢：约 50 KB/秒，低于用例里的下限 256 KB/秒，128 KB 要下两秒多，看门的窗口（一秒）到点时还没下完。
	// 没有这一轮的修正的话，看门会去测镜像、切回坏镜像（这条用例就是靠这个查出来的）。
	// 测速请求一个字节都不给：先下镜像那一趟赶上机器忙、被看门判成慢的话，测官方测不出速度，不会换到官方
	// （只多一个测速请求，下面不算它；12-06 本机压着 CPU 跑出过一次）。
	slowOff := slowHandler(&offLog, data, 2<<10, 40*time.Millisecond, "")
	official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == probeRange {
			offLog.add(r)
			<-r.Context().Done()
			return
		}
		slowOff(w, r)
	}))
	defer official.Close()

	var switched int
	dest := filepath.Join(t.TempDir(), "f.bin")
	err := Fetch(context.Background(), Request{URLs: []string{mirror.URL + "/f", official.URL + "/f"}, Dest: dest, SHA1: sum,
		OnSwitch: func(string, string, int64) { switched++ }}, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkFile(t, dest, data)
	if switched != 0 {
		t.Fatalf("这一轮校验不符的镜像不该再当换线路的目标，实际换了 %d 次", switched)
	}
	if got := mirLog.all(); len(got) != 1 || got[0] != "" {
		t.Fatalf("镜像只该收到最开始那一个整份请求：%v", got)
	}
	if offLog.full() != 1 || len(offLog.all()) != 1+offLog.probes() {
		t.Fatalf("官方应一次下完（.part 没被删、没有从头重下）：%v", offLog.all())
	}
}

// 看门正在测别的线路时用户取消了（复审 5-5）：不算一次换线路，不把原下载站记慢，也不往任务日志里写「已切换至…」。
// 三个地址：原线路慢；一个备选很快；另一个备选收到测速请求就不回话，把这次测速拖到取消为止。
func TestCancelDuringGuardProbeIsNotSwitch(t *testing.T) {
	quickRoutes(t)
	probeWindow = 10 * time.Second // 挂住的那个备选把测速拖到取消为止；窗口放长，免得机器忙时窗口先到、真的换了线路
	data, sum := randomData(t, 1<<20)
	var slowLog, fastLog reqLog
	slow := serveSlow(&slowLog, data, 2<<10, 40*time.Millisecond)
	defer slow.Close()
	fast := serveFast(&fastLog, data, 0)
	defer fast.Close()
	probing := make(chan struct{}, 1)
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case probing <- struct{}{}:
		default:
		}
		<-r.Context().Done()
	}))
	defer hang.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var switched atomic.Int32
	done := make(chan error, 1)
	go func() {
		done <- Fetch(ctx, Request{URLs: []string{slow.URL + "/f", fast.URL + "/f", hang.URL + "/f"}, Dest: filepath.Join(t.TempDir(), "f.bin"),
			SHA1: sum, OnSwitch: func(string, string, int64) { switched.Add(1) }}, nil)
	}()
	select {
	case <-probing: // 看门开始测别的线路了
	case <-time.After(30 * time.Second):
		t.Fatal("看门一直没去测别的线路")
	}
	for wait := time.Now().Add(30 * time.Second); fastLog.probes() == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatal("快的那个备选一直没收到测速请求")
		}
	}
	time.Sleep(100 * time.Millisecond) // 让快的那个测速读完（只影响反向验证的把握，不影响这条用例过不过）
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("应按取消返回：%v", err)
	}
	if n := switched.Load(); n != 0 {
		t.Fatalf("取消不是换线路，不该调 OnSwitch（调了 %d 次）", n)
	}
	if hostSlow(slow.URL) {
		t.Fatal("取消时不该把原下载站记成慢")
	}
}

// 别的线路不比原线路快：不换，照原线路下完；别的线路只收到测速请求。
// 「快一倍以上才换」的边界不靠真的网速掐（CI 上忽快忽慢），由 TestSwitchWorth 直接核对。
func TestNoSwitchUnderRatio(t *testing.T) {
	quickRoutes(t)
	slowWindow, probeWindow = 600*time.Millisecond, 800*time.Millisecond
	data, sum := randomData(t, 320<<10)
	var curLog, altLog reqLog
	// 当前线路低于看门下限。备选线路在测速窗口里只送出一块，达不到切换条件。
	client := routeClient(data, testRoute{log: &curLog, chunk: 8 << 10, every: 50 * time.Millisecond}, testRoute{log: &altLog, chunk: 8 << 10, every: time.Second})
	dest := filepath.Join(t.TempDir(), "f.bin")
	synctest.Test(t, func(t *testing.T) {
		var switched int
		err := Fetch(t.Context(), Request{
			URLs: []string{firstRoute, secondRoute}, Client: client, Dest: dest, SHA1: sum,
			OnSwitch: func(string, string, int64) { switched++ },
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		checkFile(t, dest, data)
		if switched != 0 {
			t.Fatalf("别的线路快不到一倍时不该换（换了 %d 次）", switched)
		}
		if altLog.probes() < 1 || altLog.probes() != len(altLog.all()) {
			t.Fatalf("别的线路应只收到测速请求：%q", altLog.all())
		}
	})
}

// 值不值得换（worth）：快一倍以上才换；原线路一个字节都不出时有能用的就换；
// 没有校验值的文件换过去要从头下，照新线路下完整个文件还得比照原线路下完剩下的快一倍。
func TestSwitchWorth(t *testing.T) {
	mk := func(resumable bool, total, done int64) *speedGuard {
		g := &speedGuard{resumable: resumable}
		g.total.Store(total)
		g.got.Store(done)
		return g
	}
	cases := []struct {
		name     string
		g        *speedGuard
		cur, alt float64
		want     bool
	}{
		{"有校验值，快不到一倍", mk(true, 1000, 100), 100, 199, false},
		{"有校验值，正好一倍", mk(true, 1000, 100), 100, 200, true},
		{"原线路不出数据，别的能用", mk(true, 1000, 100), 0, 1, true},
		{"别的线路也不出数据", mk(true, 1000, 100), 0, 0, false},
		{"没有校验值，快下完了：从头下不划算", mk(false, 1000, 900), 10, 40, false},
		{"没有校验值，才下了一点：从头下也快", mk(false, 1000, 100), 10, 40, true},
		{"没有校验值，不知道多大：只看快不快一倍", mk(false, -1, 100), 10, 25, true},
		{"没有校验值，原线路不出数据", mk(false, 1000, 900), 0, 5, true},
		{"没有校验值，其实已经下完了：不换", mk(false, 1000, 1000), 10, 40, false}, // 复审 5-6
	}
	for _, c := range cases {
		if got := c.g.worth(c.cur, c.alt); got != c.want {
			t.Errorf("%s：worth(%v, %v) = %v，应为 %v", c.name, c.cur, c.alt, got, c.want)
		}
	}
}

// 连上了却一直不回话（首字节等不来）：15 秒没有新数据，换到能用的线路；这不是「连不上」，不记进连不上的下载站。
func TestSwitchWhenHeadersNeverCome(t *testing.T) {
	quickRoutes(t)
	data, sum := randomData(t, 256<<10)
	var hangLog, fastLog reqLog
	client := routeClient(data, testRoute{log: &hangLog, hang: true}, testRoute{log: &fastLog})
	dest := filepath.Join(t.TempDir(), "f.bin")
	synctest.Test(t, func(t *testing.T) {
		var switched int
		err := Fetch(t.Context(), Request{URLs: []string{firstRoute, secondRoute}, Client: client, Dest: dest, SHA1: sum,
			OnSwitch: func(string, string, int64) { switched++ }}, nil)
		if err != nil {
			t.Fatal(err)
		}
		checkFile(t, dest, data)
		if switched != 1 || len(hangLog.all()) != 1 || fastLog.probes() != 1 || fastLog.full() != 1 {
			t.Fatalf("首字节等不来时应换一次线路：换了 %d 次，卡住的收到 %q，快的收到 %q", switched, hangLog.all(), fastLog.all())
		}
		if HostDown(firstRoute) {
			t.Fatal("连上了只是不回话，不该记成连不上")
		}
	})
}

// 下到一半不动了（连接还开着）：15 秒没有新数据，换过去从断的地方续。
func TestSwitchWhenBodyStalls(t *testing.T) {
	quickRoutes(t)
	data, sum := randomData(t, 512<<10)
	const sent = 100 << 10
	var stallLog, fastLog reqLog
	stall := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stallLog.add(r)
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data[:sent])
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		<-r.Context().Done() // 送完前 100 KB 就不动了
	}))
	defer stall.Close()
	fast := serveFast(&fastLog, data, 0)
	defer fast.Close()

	var switched int
	dest := filepath.Join(t.TempDir(), "f.bin")
	err := Fetch(context.Background(), Request{URLs: []string{stall.URL + "/f", fast.URL + "/f"}, Dest: dest, SHA1: sum,
		OnSwitch: func(string, string, int64) { switched++ }}, nil)
	if err != nil {
		t.Fatal(err)
	}
	checkFile(t, dest, data)
	if switched != 1 {
		t.Fatalf("下到一半不动时应换一次线路，实际 %d 次", switched)
	}
	if r := fastLog.resumes(); len(r) != 1 || r[0] != sent {
		t.Fatalf("应在新线路上从第 %d 个字节续：%v", sent, fastLog.all())
	}
	if HostDown(stall.URL) {
		t.Fatal("下到一半不动不是连不上，不该记成连不上")
	}
}

// 只有一个地址：不看速度、不测速，照旧只有 90 秒的看门。
func TestSingleCandidateNoGuard(t *testing.T) {
	quickRoutes(t)
	data, sum := randomData(t, 64<<10)
	var log reqLog
	srv := serveSlow(&log, data, 8<<10, 50*time.Millisecond) // 比下限慢，但只有它一个
	defer srv.Close()
	var switched int
	dest := filepath.Join(t.TempDir(), "f.bin")
	if err := Fetch(context.Background(), Request{URLs: []string{srv.URL + "/f"}, Dest: dest, SHA1: sum, Probe: true,
		OnSwitch: func(string, string, int64) { switched++ }}, nil); err != nil {
		t.Fatal(err)
	}
	checkFile(t, dest, data)
	if log.probes() != 0 || len(log.all()) != 1 || switched != 0 {
		t.Fatalf("只有一个地址时不该测速、不该换：%v，换了 %d 次", log.all(), switched)
	}
}

// 测速重排以后，errors.Is 认的「最后一个地址」仍是调用方排在最后的那个（导入整合包靠它分转待决还是整次失败）：
// 调用方给 [A, B]，测速把 B 排到前面；B 给的内容对不上校验值，A 回 503。B 是调用方的最后一个，所以认得出 ErrVerify。
// 实际先试的是 B、后试的是 A 也要断言（复审 5-7）：没重排的话 B 本来就排在最后，只看 ErrVerify 测不到 inCallerOrder。
func TestLastErrorKeyedToCallerOrder(t *testing.T) {
	quickRoutes(t)
	noGuard()
	data, _ := randomData(t, 100<<10)
	_, otherSum := randomData(t, 10)
	var mu sync.Mutex
	var order []string // 整份请求（不算测速）的先后
	got := func(name string) {
		mu.Lock()
		order = append(order, name)
		mu.Unlock()
	}
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != probeRange {
			got("A")
		}
		// 测速时也回 503：测出来是「不能用」，排在最后，跟 B 那边测得快不快无关
		// （以前测速时一个字节都不回、算速度 0，机器忙时 B 在窗口里也一个字节没拿到，两边一样、照原先后，12-06 本机压着 CPU 跑出过一次）
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != probeRange {
			got("B")
		}
		http.ServeContent(w, r, "f", time.Time{}, bytes.NewReader(data)) // 内容对不上 otherSum
	}))
	defer b.Close()

	err := Fetch(context.Background(), Request{URLs: []string{a.URL + "/f", b.URL + "/f"}, Dest: filepath.Join(t.TempDir(), "f"), SHA1: otherSum, Probe: true}, nil)
	if err == nil {
		t.Fatal("应下载失败")
	}
	if !errors.Is(err, ErrVerify) {
		t.Fatalf("errors.Is 应认调用方排在最后的 B（校验不符），实际：%v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(order) < 2 || order[0] != "B" || order[1] != "A" {
		t.Fatalf("测速应把 B 排到前面、先试 B 再试 A：整份请求的先后是 %v", order)
	}
}
