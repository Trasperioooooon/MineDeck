package mclog

import "strings"

// Event 是 MineDeck 写入控制台的进程事件。不同停服原因保留各自的原文。
type Event uint8

const (
	NoEvent Event = iota
	Start
	Stop
	WorldStop
	ForceStop
	TimeoutStop
	CommandStop
	ProcessExit
	CleanExit
)

const StartMark = "[MineDeck] 启动:"

// 固定前缀也是纯文本日志的兼容格式。附加的命令和退出原因不参与判断。
var prefixes = [...]string{
	Start:       StartMark,
	Stop:        "[MineDeck] 正在保存存档并停止服务器",
	WorldStop:   "[MineDeck] 换地图：正在保存世界并停止服务器",
	ForceStop:   "[MineDeck] 强制结束进程",
	TimeoutStop: "[MineDeck] 停止超时，强制结束进程",
	CommandStop: "[MineDeck] 服务器正在关闭（有人执行了 stop）",
	ProcessExit: "[MineDeck] 服务器进程已退出",
	CleanExit:   "[MineDeck] 服务器已正常关闭",
}

func (e Event) Line(detail string) string {
	text := prefixes[e]
	switch e {
	case Start:
		return text + " " + detail
	case Stop:
		return text + "…"
	case WorldStop:
		return text + "（不会强制结束）..."
	case ProcessExit:
		return text + "（" + detail + "）"
	}
	return text
}

// Events 只记录有事件的行，下标相对于同一次快照。
type Events map[int]Event

func (events Events) At(i int, line string) Event {
	if event, ok := events[i]; ok {
		return event
	}
	if !strings.HasPrefix(line, "[MineDeck] ") {
		return NoEvent
	}
	for e := Start; e <= CleanExit; e++ {
		if strings.HasPrefix(line, prefixes[e]) {
			return e
		}
	}
	// 旧版本普通停服和换地图曾各自使用另一种存档名称。
	switch {
	case strings.HasPrefix(line, "[MineDeck] 正在保存世界并停止服务器"):
		return Stop
	case strings.HasPrefix(line, "[MineDeck] 换地图：正在保存存档并停止服务器"):
		return WorldStop
	}
	return NoEvent
}

// LastStart 返回最后一轮的起始行。启动行已经被缓冲区淘汰时返回 -1。
func (events Events) LastStart(lines []string) int {
	for i := len(lines) - 1; i >= 0; i-- {
		if events.At(i, lines[i]) == Start {
			return i
		}
	}
	return -1
}

func (events Events) SinceStart(lines []string) ([]string, Events) {
	start := events.LastStart(lines)
	if start <= 0 {
		return lines, events
	}
	tail := Events{}
	for i, event := range events {
		if i >= start {
			tail[i-start] = event
		}
	}
	return lines[start:], tail
}
