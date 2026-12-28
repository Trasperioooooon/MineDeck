package inst

import (
	"errors"
	"log"
	"net"
	"sort"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/events"
	"minedeck/internal/mcsrc"
)

// 随 MineDeck 启动（#47，作者 2026-12-09 定）：服务器策略里开了 AutoStart 的，MineDeck 每次启动都依次开一遍。
// 这个文件里是「两台开着这一项、端口又相同」的判断；执行见 AutoStartAll（同一文件后半）。

// autoStartClash 别的服务器里也开着「随 MineDeck 启动」、联机端口又和 i 相同的那一台（名字和端口）；没有时 other 为空。
// 端口认不出来的（代理端还没生成配置）不算。调用时不能拿着任何一台服务器的 procMu（要取别的服务器的策略）。
func (m *Manager) autoStartClash(i *Instance) (other string, port int) {
	port = i.ConnectPort()
	if port <= 0 {
		return "", 0
	}
	for _, o := range m.List() {
		if o == i || !o.PoliciesSnapshot().AutoStart {
			continue
		}
		if o.ConnectPort() == port {
			return o.Name, port
		}
	}
	return "", 0
}

// ---- 执行：MineDeck 每次启动时跑一遍（main 在网页服务起来以后 go 调用）----

// AutoStartActor 自动开服在操作记录、控制台里的说法。
const AutoStartActor = "随 MineDeck 启动"

// AutoStartOptions 随 MineDeck 启动的几个等待；都是零值时用默认（作者 2026-12-09 认的做法）。
type AutoStartOptions struct {
	Delay    time.Duration // 先等多久再开第一台（默认 10 秒）：开机自启时和别的开机程序错开
	NetWait  time.Duration // 接着最多等网络多久（默认 60 秒）：跟随启动的平台隧道要联网取配置；等不到照样开
	StepWait time.Duration // 一台最多等它离开「启动中」多久（默认 90 秒），再开下一台；超时不算失败
	NetReady func() bool   // 网络好了没有；nil 用 netReady
	// Notify 有失败时调一次（窗口版弹托盘气泡）；nil 不调。在 AutoStartAll 所在的协程里调
	Notify func([]AutoStartFailure)
}

// AutoStartFailure 一台没能随 MineDeck 启动的服务器和原因（原因同「上次没能启动」那句）。
type AutoStartFailure struct {
	Name string `json:"name"`
	Err  string `json:"error"`
}

// 测试里改短
var autoStartPoll = time.Second

// startEarlyExitMsg 进程起来了、却在启动完成前退出时记下的「上次没能启动」。
const startEarlyExitMsg = "启动过程中服务器进程已退出（详见控制台）"

// AutoStartAll 把开了「随 MineDeck 启动」的服务器依次启动一遍（#47）。没同意协议（还没落盘）时什么都不做。
// 顺序：游戏服、混合服在前，代理端在后（后端先起，玩家连代理时就进得去），同类按名字。每台只试一次，不重试：
//   - 不是停着的（用户已经点了启动）跳过；
//   - 启动报错（端口被占、找不到 Java、正在换地图……）记成「上次没能启动」，卡片和详情页头常驻显示；
//   - 进程起来了，就等它离开「启动中」（最多 StepWait）：变成运行中算成了；在那以前退出了（EULA、模组报错）也算没成，同样记下；
//     这期间有人手动启停过（运行代际变了）就不管它了。
//
// 每台记一条操作记录（instance.start，来源 schedule，操作者「随 MineDeck 启动」）；没成的另发事件 instance.startfail（Webhook 推得到），
// 最后有没成的调一次 Notify。程序正在退出（ShutdownAll 以后）就不再往下开。返回没成的那几台。
func (m *Manager) AutoStartAll(opt AutoStartOptions) []AutoStartFailure {
	if !app.StorageReady() {
		return nil
	}
	if opt.Delay <= 0 {
		opt.Delay = 10 * time.Second
	}
	if opt.NetWait <= 0 {
		opt.NetWait = 60 * time.Second
	}
	if opt.StepWait <= 0 {
		opt.StepWait = 90 * time.Second
	}
	if opt.NetReady == nil {
		opt.NetReady = netReady
	}
	list := m.autoStartList()
	if len(list) == 0 {
		return nil
	}
	if !m.autoSleep(opt.Delay) {
		return nil
	}
	for end := time.Now().Add(opt.NetWait); !opt.NetReady() && time.Now().Before(end); {
		if !m.autoSleep(autoStartPoll) {
			return nil
		}
	}
	var fails []AutoStartFailure
	for _, i := range list {
		if m.isClosing() {
			break
		}
		if cur, err := m.Get(i.Name); err != nil || cur != i || i.Status() != "stopped" {
			continue // 删掉了、换成同名的另一台了，或者已经有人把它开起来了
		}
		if !i.PoliciesSnapshot().AutoStart {
			continue // 名单是一开始定的：等网络、等前面几台的这段时间里，有人把这台的「随 MineDeck 启动」关了
		}
		if msg := m.autoStartOne(i, opt.StepWait); msg != "" {
			fails = append(fails, AutoStartFailure{Name: i.Name, Err: msg})
			events.Publish("instance.startfail", map[string]any{"instance": i.Name, "error": msg, "auto": true})
		}
	}
	if len(fails) > 0 {
		names := make([]string, len(fails))
		for k, f := range fails {
			names[k] = f.Name
		}
		log.Printf("随 MineDeck 启动：%d 台没能启动：%s", len(fails), strings.Join(names, "、"))
		if opt.Notify != nil {
			opt.Notify(fails)
		}
	}
	return fails
}

// autoStartList 开了「随 MineDeck 启动」的服务器，排好先后（见 AutoStartAll）。
func (m *Manager) autoStartList() []*Instance {
	var out []*Instance
	for _, i := range m.List() {
		if i.PoliciesSnapshot().AutoStart {
			out = append(out, i)
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		pa, pb := mcsrc.KindOf(out[a].Core) == mcsrc.KindProxy, mcsrc.KindOf(out[b].Core) == mcsrc.KindProxy
		if pa != pb {
			return !pa
		}
		return out[a].Name < out[b].Name
	})
	return out
}

// autoStartOne 开一台并等出结果；返回没成的原因（成了、或者等超时、或者中途有人手动启停是空串）。
func (m *Manager) autoStartOne(i *Instance, wait time.Duration) string {
	start := time.Now()
	i.Console.Append("[MineDeck] " + AutoStartActor + "：正在启动服务器")
	note := func(msg string) string {
		var err error
		if msg != "" {
			err = errors.New(msg)
		}
		m.noteAuto(AutoAction{Op: "instance.start", Actor: AutoStartActor, Args: map[string]any{"inst": i.Name}, Err: err, Dur: time.Since(start)})
		return msg
	}
	if err := m.Start(i.Name); err != nil {
		if errors.Is(err, errExiting) || errors.Is(err, errUpdating) {
			return "" // 正开着就退出或更新程序了，不是这台起不来：不留「上次没能启动」，下次打开再开
		}
		i.noteStartFailure(err.Error()) // 端口被占、找不到 Java 这些 startFailed 已经记过；正在换地图这类在这里补上
		return note(err.Error())
	}
	i.procMu.Lock()
	gen := i.runGen
	i.procMu.Unlock()
	for end := time.Now().Add(wait); time.Now().Before(end); {
		if !m.autoSleep(autoStartPoll) {
			return note("")
		}
		i.procMu.Lock()
		st, g := i.state, i.runGen
		i.procMu.Unlock()
		switch {
		case g != gen || st == "running" || st == "stopping":
			return note("") // 起来了；或者有人手动启停过、正在停：不归这里管了
		case st == "" || st == "stopped":
			i.Console.Append("[MineDeck] " + AutoStartActor + "：服务器在启动完成前退出")
			i.noteStartFailure(startEarlyExitMsg)
			return note(startEarlyExitMsg)
		}
	}
	return note("") // 还在启动中（大整合包要好几分钟）：不算失败，接着开下一台
}

// autoSleep 等 d；程序正在退出时提前返回 false。
func (m *Manager) autoSleep(d time.Duration) bool {
	for end := time.Now().Add(d); ; {
		if m.isClosing() {
			return false
		}
		left := time.Until(end)
		if left <= 0 {
			return true
		}
		time.Sleep(min(left, 200*time.Millisecond))
	}
}

// netReady 这台电脑有没有一个能用的网络地址（不是回环、不是 169.254 / fe80 这种没拿到地址时的自动地址）。
func netReady() bool {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return true // 看不出来就不等
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() && !n.IP.IsUnspecified() {
			return true
		}
	}
	return false
}
