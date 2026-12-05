package dl

// route.go 下载线路的两件事（下载整改第二批，2026-12-05，依据是两份大陆实测）：
//
//  1. 连不上的下载站不让每个文件都干等。连接超时设短（dialTimeout）；一个下载站连接没建立起来，就在内存里记一段时间（hostDownFor），
//     之后的下载把它排到候选地址的最后（只是往后排，不拿掉：它可能是唯一的地址，也可能过一会儿就好了）。
//     大陆实测 maven.neoforged.net 是连接一直建立不起来，36 次全部超时。下载中因为太慢被换掉的下载站（B5-40）也记一阵
//     （hostSlowFor），之后的文件把它排在正常的后面、连不上的前面。
//  2. 「自动」线路在下载之前测一下速（B5-39）。对这次的几个候选地址同时发一个只要前 64 KB 的请求，最多等 2.5 秒，按快慢重排。
//     结果只记在内存里，同一个下载站 30 分钟内不重测（一个字节都没拿到的记 5 分钟）。只有调用方设了 Request.Probe 才测：
//     线路选「自动」、而且是值得测的大文件（原版服务端、安装器、Java、模组、软件更新）；依赖库和版本列表按 B5-41 固定 BMCLAPI 在前，不测。
//
// 下载中变慢就换线路（B5-40）在 slowswitch.go，测别的线路用的也是这里的 probeOne。

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	// dialTimeout 建立一个连接（含域名解析）最多等多久。不设的话要等系统的超时（Windows 约 21 秒）。
	// 两份大陆实测里能连上的下载站，连上都在 1.3 秒以内。
	dialTimeout = 6 * time.Second
	// hostDownFor 一个下载站连接没建立起来以后，多久之内把它排到候选地址的最后。
	hostDownFor = 10 * time.Minute
	// hostSlowFor 一个下载站下着下着太慢、被换掉以后（B5-40），多久之内后面的文件不再先从它下
	// （排在正常的后面、连不上的前面）。12-05 在日本实测：BMCLAPI 给依赖库只有每秒十几 KB，每个文件都先等 15 秒再换太慢。
	hostSlowFor = 5 * time.Minute

	// probeTTL 一个下载站测过速以后，多久之内直接用这次的结果。
	probeTTL = 30 * time.Minute
	// probeZeroTTL 测速时一个字节都没拿到（很慢或者连不上）的结果记多久：比正常结果短，网络好了能早点重测。
	probeZeroTTL = 5 * time.Minute
	// probeWindow 一次测速最多等多久（B5-39：2 到 3 秒内比出谁快）。
	probeWindow = 2500 * time.Millisecond
	// probeBytes 测速读多少就断开（几十 KB）。
	probeBytes int64 = 64 << 10
)

// newDialer 下载用的拨号器：连接超时见 dialTimeout。
func newDialer() *net.Dialer {
	return &net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}
}

// ---------- 连不上的下载站 ----------

var (
	downMu    sync.Mutex
	downUntil = map[string]time.Time{}
	slowUntil = map[string]time.Time{} // 刚因为太慢被换掉的下载站，也归 downMu 管
)

// hostKey 地址的主机部分（带端口，小写），解析不了是空串。
func hostKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Host)
}

// HostDown 这个地址所在的下载站最近是不是连不上（hostDownFor 之内连接没建立起来过，之后也没有再连上）。
// 可有可无的请求（比如 NeoForge 安装器的官方校验值）可以据此直接跳过，不再等一次连接超时。
func HostDown(raw string) bool {
	h := hostKey(raw)
	if h == "" {
		return false
	}
	downMu.Lock()
	defer downMu.Unlock()
	until, ok := downUntil[h]
	if !ok {
		return false
	}
	if time.Now().After(until) {
		delete(downUntil, h)
		return false
	}
	return true
}

func markDown(host string) {
	if host == "" {
		return
	}
	downMu.Lock()
	downUntil[host] = time.Now().Add(hostDownFor)
	downMu.Unlock()
}

// markSlow 记下这个下载站刚因为太慢被换掉了（见 hostSlowFor）。
func markSlow(host string) {
	if host == "" {
		return
	}
	downMu.Lock()
	slowUntil[host] = time.Now().Add(hostSlowFor)
	downMu.Unlock()
}

// hostSlow 这个地址所在的下载站是不是刚因为太慢被换掉过。
func hostSlow(raw string) bool {
	h := hostKey(raw)
	if h == "" {
		return false
	}
	downMu.Lock()
	defer downMu.Unlock()
	until, ok := slowUntil[h]
	if !ok {
		return false
	}
	if time.Now().After(until) {
		delete(slowUntil, h)
		return false
	}
	return true
}

func clearDown(host string) {
	if host == "" {
		return
	}
	downMu.Lock()
	delete(downUntil, host)
	downMu.Unlock()
}

// connectFailure 这次请求的错误是不是「连接没建立起来」：域名解析失败、连接被拒、连接超时、代理连不上、加密握手超时。
// 对面回了话的（HTTP 错误码、TLS 警报、读到一半断开）不算。返回连不上的那个主机（跳转以后的那一个）。
func connectFailure(err error) (string, bool) {
	var ue *url.Error
	if !errors.As(err, &ue) {
		return "", false
	}
	host := hostKey(ue.URL)
	if host == "" {
		return "", false
	}
	var op *net.OpError
	if errors.As(err, &op) && (op.Op == "dial" || op.Op == "proxyconnect") {
		return host, true
	}
	if strings.Contains(err.Error(), "TLS handshake timeout") {
		return host, true
	}
	return "", false
}

// noteConnectFailure 请求出错时调：是连接没建立起来、而且不是这边自己取消或到点（取消下载、测速窗口到了）的，记下这个下载站连不上。
func noteConnectFailure(ctx context.Context, err error) {
	if err == nil || ctx.Err() != nil {
		return
	}
	if h, ok := connectFailure(err); ok {
		markDown(h)
	}
}

// noteReachable 对面回了话（不管状态码）：这个下载站连得上，候选地址的主机和跳转以后的主机都算。
func noteReachable(rawURL string, resp *http.Response) {
	clearDown(hostKey(rawURL))
	if resp != nil && resp.Request != nil && resp.Request.URL != nil {
		clearDown(strings.ToLower(resp.Request.URL.Host))
	}
}

// demoteDown 把最近连不上的下载站排到最后，刚因为太慢被换掉的排在它们前面，其余的先后不变。一个都不拿掉。
func demoteDown(urls []string) []string {
	if len(urls) < 2 {
		return urls
	}
	up := make([]string, 0, len(urls))
	var slow, down []string
	for _, u := range urls {
		switch {
		case HostDown(u):
			down = append(down, u)
		case hostSlow(u):
			slow = append(slow, u)
		default:
			up = append(up, u)
		}
	}
	if len(slow)+len(down) == 0 {
		return urls
	}
	return append(append(up, slow...), down...)
}

// ---------- 测速 ----------

type probeEntry struct {
	at    time.Time
	speed float64 // 字节每秒；0 表示测速窗口里一个字节都没拿到（很慢或连不上）
}

func (e probeEntry) fresh(now time.Time) bool {
	ttl := probeTTL
	if e.speed <= 0 {
		ttl = probeZeroTTL
	}
	return now.Sub(e.at) < ttl
}

var (
	probeMu     sync.Mutex
	probeCache  = map[string]probeEntry{}
	probeFlight = map[string]chan struct{}{} // 正在测的下载站：同时开始的几个下载只测一次
)

// probeOne 测一个地址：要前 probeBytes 个字节（Range），拿到就断开，速度按「拿到的字节 ÷ 从发请求起的时间」算，
// 连接、等首字节的时间都算在里面。ok 为假表示这个地址对这个文件不能用（回了错误码），这种结果不记：换个文件可能就有。
// 出错（连不上、窗口到了还没回话）算速度 0。读到一半出错也算 0：坏节点吐几 KB 就断开、这次下载被取消了，
// 已读的几 KB 算不出真实速度（复审 5-4）；只有测速窗口到期是正常的结束，照读到的算。
func probeOne(ctx context.Context, client *http.Client, rawURL string) (speed float64, ok bool) {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, false
	}
	req.Header.Set("User-Agent", UA)
	req.Header.Set("Range", "bytes=0-"+strconv.FormatInt(probeBytes-1, 10))
	resp, err := client.Do(req)
	if err != nil {
		noteConnectFailure(ctx, err)
		return 0, true
	}
	defer resp.Body.Close()
	noteReachable(rawURL, resp)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return 0, false
	}
	n, rerr := io.Copy(io.Discard, io.LimitReader(resp.Body, probeBytes))
	if rerr != nil && !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return 0, true
	}
	if n <= 0 {
		return 0, true
	}
	el := time.Since(start).Seconds()
	if el < 1e-6 {
		el = 1e-6
	}
	return float64(n) / el, true
}

// probeHost 测一个地址所在的下载站，有新鲜的结果就直接用；别的下载正在测同一个下载站时等它的结果。
// pctx 是测速窗口，parent 是这次下载本身：下载被取消时测出来的数不记。不能用的地址返回 -1。
func probeHost(pctx, parent context.Context, client *http.Client, rawURL string) float64 {
	h := hostKey(rawURL)
	if h == "" {
		return -1
	}
	for {
		probeMu.Lock()
		if e, ok := probeCache[h]; ok && e.fresh(time.Now()) {
			probeMu.Unlock()
			return e.speed
		}
		if ch, busy := probeFlight[h]; busy {
			probeMu.Unlock()
			select {
			case <-ch:
				continue
			case <-pctx.Done():
				return 0
			}
		}
		ch := make(chan struct{})
		probeFlight[h] = ch
		probeMu.Unlock()

		sp, ok := probeOne(pctx, client, rawURL)

		probeMu.Lock()
		if ok && parent.Err() == nil {
			probeCache[h] = probeEntry{at: time.Now(), speed: sp}
		}
		delete(probeFlight, h)
		close(ch)
		probeMu.Unlock()
		if !ok {
			return -1
		}
		return sp
	}
}

// rankByProbe 「自动」线路下载之前测一下速（B5-39）：没有新鲜结果的下载站同时测，最多等 probeWindow，
// 然后按速度从快到慢重排；一样快的、都没测出来的保持原来的先后。不能用的地址排最后。
func rankByProbe(ctx context.Context, client *http.Client, urls []string) []string {
	if len(urls) < 2 {
		return urls
	}
	speeds := make([]float64, len(urls))
	pctx, cancel := context.WithTimeout(ctx, probeWindow)
	var wg sync.WaitGroup
	for i, u := range urls {
		wg.Add(1)
		go func(i int, u string) {
			defer wg.Done()
			speeds[i] = probeHost(pctx, ctx, client, u)
		}(i, u)
	}
	wg.Wait()
	cancel()
	idx := make([]int, len(urls))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return speeds[idx[a]] > speeds[idx[b]] })
	out := make([]string, len(urls))
	for i, j := range idx {
		out[i] = urls[j]
	}
	return out
}

// resetRouteState 测试用：清掉连不上的记忆和测速结果。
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
