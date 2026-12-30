package tunnel

import (
	"errors"
	"fmt"
	"log"
	"time"

	"minedeck/internal/events"
)

// followActor 跟随实例自动启停时，操作记录里写的「谁做的」。
const followActor = "跟随服务器"

// startDelay 实例启动后等多久再拉起跟随的隧道：等服务器进入启动流程。
var startDelay = 2 * time.Second

// followArgs 跟随启停写进操作记录的参数：带上实例名 inst，按实例查操作记录时查得到。
func (m *Manager) followArgs(id, instance string) map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	args := map[string]any{"id": id, "inst": instance}
	if t := m.get(id); t != nil {
		args["tunnel"] = t.Name
	}
	return args
}

// 实例事件依次送达，但延时和下载都可能跨过下一次重启。用事件本身区分启停周期，
// 避免前一次停服的检查落到下一次停服的宽限期里。
type followEvent struct {
	instance string
	status   func(string) string
}

func (m *Manager) newFollowEvent(instance string, status func(string) string) *followEvent {
	e := &followEvent{instance: instance, status: status}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.followEvents == nil {
		m.followEvents = make(map[string]*followEvent)
	}
	m.followEvents[instance] = e
	return e
}

func (e *followEvent) stopped() bool { return e.status == nil || e.status(e.instance) == "stopped" }

// 停服时取消尚未完成的启动。没有登记过运行，就不记一条成功启动再停止的记录。
var errStartStopped = errors.New("隧道已停止")
var errSkipStart = errors.New("无需跟随启动")

// StartBound 启动绑定到某实例且开启了跟随启动的隧道（实例启动后调用）。每拉起（或拉不起）一条记一条操作记录。
func (m *Manager) StartBound(instance string) {
	event := m.newFollowEvent(instance, nil)
	delay := startDelay // 在派发前固定本次等待时间，后台不再读可调整的默认值。
	// tunnels.json 开机时被占着、之后又没人打开隧道页：这里再读一次，读成了照常拉起跟随的隧道
	if err := m.LoadErr(); err != nil {
		m.noteFollowLoadErr(instance, err)
		return
	}
	for _, id := range m.bound(instance) {
		id := id
		go func() {
			time.Sleep(delay)
			start := time.Now()
			err := m.start(id, "跟随启动失败：", event, nil)
			if err == errSkipStart {
				return
			}
			if err != nil && err != errStartStopped {
				m.Console(id).Append("[MineDeck] 跟随启动失败: " + err.Error())
			}
			m.noteAuto(AutoAction{Op: "tunnel.start", Actor: followActor, Args: m.followArgs(id, instance), Err: err, Dur: time.Since(start)})
		}()
	}
}

// noteFollowLoadErr 服务器启动了、tunnels.json 却还是没读成：不知道有哪些隧道跟着这台服务器，一条也拉不起来。
// 以前只记一行程序日志，事后在操作记录和服务器控制台里都看不出隧道为什么没起来（A59）。现在操作记录里记一条
// （没有隧道编号，参数只有实例名），服务器的控制台里也说一句。
func (m *Manager) noteFollowLoadErr(instance string, err error) {
	log.Printf("服务器「%s」启动了，但隧道配置没读出来，跟随它启动的隧道这次拉不起来: %v", instance, err)
	m.noteAuto(AutoAction{Op: "tunnel.start", Actor: followActor, Args: map[string]any{"inst": instance},
		Err: fmt.Errorf("隧道配置读不出来，这次没有拉起跟随启动的隧道。%w", err)})
	// 读不出来就不知道这台服务器有没有绑隧道，每台开服的都会收到这句，所以不说成一定有。
	// 原因用 LoadError 给人看的那句（短、不带路径和系统的英文原话，局域网里也看得到控制台），原文在上面的操作记录和程序日志里
	why := "隧道配置文件 tunnels.json 读不出来"
	if le := (*LoadError)(nil); errors.As(err, &le) {
		why = le.Hint()
	}
	m.sayToInstance(instance, "[MineDeck] 隧道配置读不出来，有隧道跟随这台服务器启动的话，这次没有拉起。"+why+
		"。处理好以后到「内网穿透」页手动启动隧道")
}

// stopBound 停掉绑定到某实例、开了跟随启动、正在运行的隧道，返回当场停了几条。
// 正在启动的隧道在登记运行前单独检查，避免一条慢下载拖住其他隧道。
// 和 StartBound 对称：手动开的、没勾跟随启动的隧道不动。停的每一条记一条操作记录。
func (m *Manager) stopBound(event *followEvent) int {
	instance := event.instance
	if !event.stopped() {
		return 0
	}
	type target struct {
		id  string
		run *runState
	}
	var targets []target
	m.mu.Lock()
	if m.followEvents[instance] != event {
		m.mu.Unlock()
		return 0
	}
	for _, t := range m.tunnels {
		if t.Bound != instance || !m.followsStopLocked(t) {
			continue
		}
		id := t.ID
		if trial := m.trials[id]; trial != nil {
			trial.stop = event
		}
		if run := m.running[id]; run != nil {
			targets = append(targets, target{id, run})
		} else if pending := m.starting[id]; pending != nil {
			pending.stop = event
		}
	}
	m.mu.Unlock()
	n := 0
	for _, target := range targets {
		if !event.stopped() {
			break
		}
		id := target.id
		start := time.Now()
		if m.stopRun(id, target.run, event) != nil {
			continue
		}
		m.noteFollowStop(id, instance)
		n++
		m.noteAuto(AutoAction{Op: "tunnel.stop", Actor: followActor, Args: m.followArgs(id, instance), Dur: time.Since(start)})
	}
	return n
}

func (m *Manager) noteFollowStop(id, instance string) {
	m.Console(id).Append(fmt.Sprintf("[MineDeck] 服务器「%s」停了，隧道跟着停止", instance))
}

// 调用方持有 m.mu。查询服务器状态必须临时放锁，回来时重新核对事件和绑定。
func (m *Manager) cancelStartLocked(pending *startState, t *Tunnel) *followEvent {
	for pending.stop != nil {
		e := pending.stop
		if m.followEvents[e.instance] != e {
			return nil
		}
		m.mu.Unlock()
		stopped := e.stopped()
		m.mu.Lock()
		if pending.stop == e {
			if stopped && m.followEvents[e.instance] == e && t.Bound == e.instance && m.followsStopLocked(t) {
				return e
			}
			return nil
		}
	}
	return nil
}

// bound 绑定到某实例、开了跟随启动的隧道。
func (m *Manager) bound(instance string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []string
	for _, t := range m.tunnels {
		if t.Bound == instance && t.AutoStart && t.SwitchFrom == "" {
			ids = append(ids, t.ID)
		}
	}
	return ids
}

// stopGrace 实例停了之后等多久再停跟随的隧道：重启（先停再开）时不来回开关隧道。
var stopGrace = 5 * time.Second

// FollowInstances 让开了「跟随实例启动」的隧道跟着实例启停（订阅实例事件；main 里调一次）：实例启动时拉起，
// 包括崩溃自动重启那次；实例停了（用户停服、强杀、崩溃）stopGrace 之后还是停着，就停掉——停服后公网端口不再开着
// （测试报告 C-03）。status 查实例现在的状态（stopped | starting | running | stopping）。
func (m *Manager) FollowInstances(status func(instance string) string) {
	events.Subscribe(func(e events.Event) { m.follow(e, status) })
}

func (m *Manager) follow(e events.Event, status func(string) string) {
	name, _ := e.Data["instance"].(string)
	if name == "" {
		return
	}
	switch e.Type {
	case "instance.start":
		m.StartBound(name)
	case "instance.stop", "instance.crash":
		event := m.newFollowEvent(name, status)
		grace := stopGrace
		go func() {
			time.Sleep(grace)
			m.stopBound(event)
		}()
	}
}
