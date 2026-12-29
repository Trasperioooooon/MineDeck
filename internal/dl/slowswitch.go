package dl

// slowswitch.go 下载中变慢就换线路（B5-40，2026-12-05）。
//
// 以前一条线路只要还在出数据，哪怕每秒几 KB 也会一直下下去，90 秒一个字节都没有才换。现在一次下载有别的候选地址时，
// 旁边跟一个看门的：连续 slowWindow（15 秒）平均低于 slowFloor（100 KB/秒），或者 15 秒没有新数据，就同时试一下别的候选地址
// （和下载前测速一样只要前 64 KB），别的明显更快（switchRatio，一倍以上）就切过去。没有更快的就接着下，过一阵再看，间隔一次比一次长。
// 有校验值的文件在新线路上接着断点续传（.part 留着，fetchOne 按校验值续）；没有的从头下（.part.etag 只认原来那个地址）。
// 一个文件最多换 maxSwitches 次，免得在两条都慢的线路之间来回换。只有一个候选地址的下载照旧，只有 90 秒的看门。
// 换线路不算失败：不调 OnRetry，不进失败汇总，调 OnSwitch。

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"minedeck/internal/msg"
)

const (
	// switchRatio 别的线路至少快这么多倍才换。
	switchRatio = 2.0
	// maxSwitches 一个文件最多换几次线路。
	maxSwitches = 3
)

// 下面几个用例里改短。
var (
	// slowWindow 看多长一段的平均速度；这么久没有新数据也算慢。
	slowWindow = 15 * time.Second
	// slowFloor 平均速度低于它算慢（字节每秒）。
	slowFloor = float64(100 << 10)
	// guardTick 看门的多久看一次。
	guardTick = time.Second
	// recheckFirst、recheckMax 试过别的线路、没有更快的以后，隔多久再看（每次翻倍，最多 recheckMax）。
	recheckFirst = 15 * time.Second
	recheckMax   = 4 * time.Minute
)

// rateText 速度写成「38 KB」「1.2 MB」这样，后面由调用方接「/秒」（换线路的日志用，见 SwitchLine）。
func rateText(bps int64) string {
	switch {
	case bps >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(bps)/(1<<20))
	case bps >= 1<<10:
		return fmt.Sprintf("%d KB", bps>>10)
	default:
		return fmt.Sprintf("%d B", max(bps, 0))
	}
}

// SwitchLine 下载中换了线路（Request.OnSwitch 的三个参数）记的那一句：「从 A 下载 X 速度过慢（约 38 KB/秒），已切换至 B」。
// 任务日志（SwitchLogger）、服务器控制台（伙伴模组、装 Simple Voice Chat、资源页装模组）、Java 下载、软件更新的程序日志
// 都用这一份说法，别处不另拼。
func SwitchLine(name, from, to string, bytesPerSec int64) string {
	return SwitchMessage(name, from, to, bytesPerSec).Text
}

func SwitchMessage(name, from, to string, bytesPerSec int64) *msg.Message {
	return msg.Sprintf("download.slow", msg.Args{"from": from, "file": name, "speed": msg.Bytes{Bytes: bytesPerSec}, "to": to}, "从 %s 下载 %s 速度过慢（约 %s/秒），已切换至 %s", from, name, rateText(bytesPerSec), to)
}

type switchTask interface {
	Logf(format string, a ...any)
	NetSwitch(from, to string)
}

// SwitchLogger 给 Request.OnSwitch 用：下载中换了线路（B5-40），任务日志记一行，任务页那条「慢」写「已切换至 xxx（原线路速度过慢）」。
// 待装清单、已装模组的在线更新也用它（ops/catalog）。
func SwitchLogger(t switchTask, name string) func(from, to string, bytesPerSec int64) {
	return func(from, to string, bytesPerSec int64) {
		t.Logf("%s", SwitchMessage(name, from, to, bytesPerSec))
		t.NetSwitch(from, to)
	}
}

// switchError 看门的决定换线路：这次尝试是它取消的，不是失败。
type switchError struct {
	from, to string
	speed    float64 // 原线路最近一段的平均速度（字节每秒）
}

func (e *switchError) Error() string {
	return e.ErrorMessage().Text
}
func (e *switchError) ErrorMessage() *msg.Message {
	from, to := shortURL(e.from), shortURL(e.to)
	return msg.Sprintf("download.switch", msg.Args{"from": from, "to": to}, "%s 速度过慢，改用 %s", from, to)
}

// speedGuard 一次下载尝试的速度看门。
type speedGuard struct {
	client    *http.Client
	alts      []string
	resumable bool // 换过去以后能不能接着断点续传（有校验值）
	cancel    context.CancelFunc

	got    atomic.Int64 // 这一次尝试已经拿到的字节
	offset atomic.Int64 // 这一次是从第几个字节续的
	total  atomic.Int64 // 整个文件多大，不知道是 -1

	mu    sync.Mutex
	to    string
	speed float64

	stop chan struct{}
	done chan struct{}
}

// newSpeedGuard alts 为空时不看门（返回 nil，各方法对 nil 都是空操作）。测别的线路用这次下载自己的 client
// （整合包下载的 GuardedClient 只许连公网、跳转只跟 https，测速不能绕开它）。
func newSpeedGuard(client *http.Client, resumable bool, alts []string, cancel context.CancelFunc) *speedGuard {
	if len(alts) == 0 {
		return nil
	}
	g := &speedGuard{client: client, alts: alts, resumable: resumable, cancel: cancel,
		stop: make(chan struct{}), done: make(chan struct{})}
	g.total.Store(-1)
	return g
}

func (g *speedGuard) add(n int) {
	if g != nil {
		g.got.Add(int64(n))
	}
}

func (g *speedGuard) setRange(offset, total int64) {
	if g != nil {
		g.offset.Store(offset)
		g.total.Store(total)
	}
}

// finish 这次尝试结束了：停掉看门的并等它退出。返回它是不是决定了换线路。
func (g *speedGuard) finish() (to string, speed float64, switched bool) {
	if g == nil {
		return "", 0, false
	}
	close(g.stop)
	<-g.done
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.to, g.speed, g.to != ""
}

func (g *speedGuard) run(ctx context.Context) {
	defer close(g.done)
	tk := time.NewTicker(guardTick)
	defer tk.Stop()
	type sample struct {
		at time.Time
		n  int64
	}
	start := time.Now()
	samples := []sample{{start, 0}}
	var lastN int64
	lastByteAt := start
	nextCheck := start.Add(slowWindow)
	wait := recheckFirst
	for {
		select {
		case <-g.stop:
			return
		case <-ctx.Done():
			return
		case now := <-tk.C:
			n := g.got.Load()
			if n != lastN {
				lastN, lastByteAt = n, now
			}
			samples = append(samples, sample{now, n})
			cut := now.Add(-slowWindow)
			for len(samples) > 1 && !samples[1].at.After(cut) {
				samples = samples[1:]
			}
			if now.Before(nextCheck) {
				continue
			}
			base := samples[0]
			span := now.Sub(base.at).Seconds()
			if span <= 0 {
				continue
			}
			speed := float64(n-base.n) / span
			idle := now.Sub(lastByteAt) >= slowWindow
			if !idle && speed >= slowFloor {
				continue
			}
			to, toSpeed := g.bestAlt(ctx)
			if ctx.Err() != nil {
				return // 测速时这次尝试已经结束或被取消了：不算换线路（复审 5-5）
			}
			if to != "" && g.worth(speed, toSpeed) {
				g.mu.Lock()
				g.to, g.speed = to, speed
				g.mu.Unlock()
				g.cancel()
				return
			}
			nextCheck = time.Now().Add(wait)
			wait = min(wait*2, recheckMax)
		}
	}
}

// bestAlt 同时测一下别的候选地址（跳过最近连不上的），返回最快的那个；都不能用时返回空串。测出来的数也记进测速结果。
func (g *speedGuard) bestAlt(ctx context.Context) (string, float64) {
	client := g.client
	pctx, cancel := context.WithTimeout(ctx, probeWindow)
	defer cancel()
	speeds := make([]float64, len(g.alts))
	var wg sync.WaitGroup
	for i, u := range g.alts {
		if HostDown(u) {
			speeds[i] = -1
			continue
		}
		wg.Add(1)
		go func(i int, u string) {
			defer wg.Done()
			sp, ok := probeOne(pctx, client, u)
			if !ok {
				speeds[i] = -1
				return
			}
			speeds[i] = sp
			if h := hostKey(u); h != "" && ctx.Err() == nil {
				probeMu.Lock()
				probeCache[h] = probeEntry{at: time.Now(), speed: sp}
				probeMu.Unlock()
			}
		}(i, u)
	}
	wg.Wait()
	best, bestSpeed := "", 0.0
	for i, sp := range speeds {
		if sp > bestSpeed {
			best, bestSpeed = g.alts[i], sp
		}
	}
	return best, bestSpeed
}

// worth 值不值得换：别的线路至少快 switchRatio 倍。没有校验值的文件换过去要从头下，
// 照新线路下完整个文件也得比照原线路下完剩下的快 switchRatio 倍才换（原线路一个字节都不出时不比）。
func (g *speedGuard) worth(cur, alt float64) bool {
	if alt <= 0 || alt < switchRatio*cur {
		return false
	}
	if g.resumable || cur <= 0 {
		return true
	}
	total := g.total.Load()
	if total <= 0 {
		return true
	}
	done := g.offset.Load() + g.got.Load()
	if done >= total {
		return false // 其实已经下完了（复审 5-6）
	}
	return float64(total)/alt*switchRatio <= float64(total-done)/cur
}
