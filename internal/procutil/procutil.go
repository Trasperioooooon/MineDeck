// Package procutil 提供 inst 与 tunnel 共用的进程工具：
// 窗口隐藏、环境净化、Job Object 防孤儿、控制台环形缓冲与订阅。
package procutil

import (
	"cmp"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"

	"minedeck/internal/mclog"
	"minedeck/internal/msg"
)

// ---------- 控制台缓冲与订阅 ----------

const (
	consoleMaxLines = 50000
	consoleMaxBytes = 32 << 20
)

type Console struct {
	mu       sync.Mutex
	lines    []string
	bytes    int
	baseSeq  uint64
	messages map[uint64]*msg.Message
	events   map[uint64]mclog.Event // 跟随原文按绝对行号淘汰
	subs     map[chan string]struct{}
	waiters  map[chan struct{}]struct{}
}

func NewConsole() *Console {
	return &Console{
		subs:    map[chan string]struct{}{},
		waiters: map[chan struct{}]struct{}{},
	}
}

func (c *Console) Append(line string) {
	c.appendLine(line, mclog.NoEvent, nil)
}

func (c *Console) AppendEvent(event mclog.Event, detail string) {
	c.appendLine(event.Line(detail), event, nil)
}

// AppendMessage 仅用于程序自己生成的行。进程输出始终走 Append。
func (c *Console) AppendMessage(m *msg.Message) {
	c.appendLine(m.Text, mclog.NoEvent, m)
}

// AppendEventMessage 保留原进程事件的文本生成方式和事件类型。
func (c *Console) AppendEventMessage(event mclog.Event, detail string, m *msg.Message) {
	c.appendLine(event.Line(detail), event, m)
}

func (c *Console) appendLine(line string, event mclog.Event, m *msg.Message) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m != nil && m.Text == line {
		if c.messages == nil {
			c.messages = make(map[uint64]*msg.Message)
		}
		c.messages[c.baseSeq+uint64(len(c.lines))] = m
	}
	if event != mclog.NoEvent {
		if c.events == nil {
			c.events = make(map[uint64]mclog.Event)
		}
		c.events[c.baseSeq+uint64(len(c.lines))] = event
	}
	c.lines = append(c.lines, line)
	c.bytes += len(line)
	evicted := 0
	for len(c.lines) > consoleMaxLines || (len(c.lines) > 1 && c.bytes > consoleMaxBytes) {
		c.bytes -= len(c.lines[0])
		c.lines[0] = ""
		c.lines = c.lines[1:]
		delete(c.events, c.baseSeq)
		delete(c.messages, c.baseSeq)
		c.baseSeq++
		evicted++
	}
	// 定期压缩底层数组，避免长期运行导致已淘汰行无法回收
	if evicted > 0 && cap(c.lines) > len(c.lines)*2 && cap(c.lines) > 1024 {
		c.lines = append([]string(nil), c.lines...)
	}
	for ch := range c.subs {
		select {
		case ch <- line:
		default: // 兼容旧订阅者：阻塞时丢弃，避免拖死输出
		}
	}
	for w := range c.waiters {
		select {
		case w <- struct{}{}:
		default:
		}
	}
}

// Lines 当前缓冲里的全部行（最多 50000 行 / 32 MiB）的副本。
func (c *Console) Lines() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.lines...)
}

// Snapshot 原文和进程事件必须取自同一轮缓冲。
func (c *Console) Snapshot() ([]string, mclog.Events) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotLocked()
}

func (c *Console) snapshotLocked() ([]string, mclog.Events) {
	var events mclog.Events
	if len(c.events) != 0 {
		events = make(mclog.Events, len(c.events))
		for seq, event := range c.events {
			events[int(seq-c.baseSeq)] = event
		}
	}
	return slices.Clone(c.lines), events
}

// Subscribe 返回历史回放与实时通道（兼容旧调用方）。
func (c *Console) Subscribe() (replay []string, ch chan string, cancel func()) {
	replay, _, ch, cancel = c.SubscribeEvents()
	return
}

// SubscribeEvents 仅回放附带事件，实时通道仍只传原文。
func (c *Console) SubscribeEvents() (replay []string, events mclog.Events, ch chan string, cancel func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	replay, events = c.snapshotLocked()
	ch = make(chan string, 256)
	c.subs[ch] = struct{}{}
	return replay, events, ch, func() {
		c.mu.Lock()
		delete(c.subs, ch)
		c.mu.Unlock()
	}
}

// SubscribeCursor 返回基于单调游标的增量读取器与唤醒通道：
// 只要未落后超过环形缓冲容量（50000 行 / 32 MiB），突发大量日志时绝不丢行；
// 调用方在 select 里监听 wake 通道并调用 poll() 取出全部新增行。
func (c *Console) SubscribeCursor() (poll func() (lines []string, dropped bool), wake <-chan struct{}, cancel func()) {
	read, wake, cancel := c.subscribeCursor(false)
	return func() ([]string, bool) { lines, _, dropped := read(); return lines, dropped }, wake, cancel
}

// SubscribeMessages 与原文用同一游标。消息下标相对于本次读取的行，
// 不受订阅前的淘汰、重复内容或分批唤醒影响。
func (c *Console) SubscribeMessages() (func() ([]string, map[int]*msg.Message, bool), <-chan struct{}, func()) {
	return c.subscribeCursor(true)
}

func (c *Console) subscribeCursor(withMessages bool) (poll func() ([]string, map[int]*msg.Message, bool), wake <-chan struct{}, cancel func()) {
	ch := make(chan struct{}, 1)
	c.mu.Lock()
	if c.waiters == nil {
		c.waiters = map[chan struct{}]struct{}{}
	}
	c.waiters[ch] = struct{}{}
	c.mu.Unlock()

	var cursor uint64
	started := false

	poll = func() ([]string, map[int]*msg.Message, bool) {
		c.mu.Lock()
		defer c.mu.Unlock()
		end := c.baseSeq + uint64(len(c.lines))
		dropped := started && cursor < c.baseSeq
		if !started || dropped {
			started = true
			cursor = c.baseSeq
		}
		if cursor >= end {
			return nil, nil, dropped
		}
		out := slices.Clone(c.lines[cursor-c.baseSeq:])
		var messages map[int]*msg.Message
		if withMessages && len(c.messages) != 0 {
			for i := range out {
				if m := c.messages[cursor+uint64(i)]; m != nil {
					if messages == nil {
						messages = make(map[int]*msg.Message)
					}
					messages[i] = m
				}
			}
		}
		cursor = end
		return out, messages, dropped
	}

	cancel = func() {
		c.mu.Lock()
		delete(c.waiters, ch)
		c.mu.Unlock()
	}
	return poll, ch, cancel
}

// ---------- 环境隔离 ----------
//
// Job Object（防孤儿）和隐藏窗口按平台分在 procutil_windows.go / procutil_unix.go。

// CleanEnv 移除会污染 Java/frpc 行为的环境变量。
func CleanEnv() []string {
	drop := map[string]bool{
		"JAVA_TOOL_OPTIONS": true, "_JAVA_OPTIONS": true,
		"JAVA_OPTS": true, "CLASSPATH": true, "JAVA_HOME": true, "JDK_JAVA_OPTIONS": true,
	}
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[strings.ToUpper(k)] {
			out = append(out, kv)
		}
	}
	return out
}

// JavaEnv 给服务器、核心安装器和开服验证用。Linux 上 Java 按区域设置转换文件名，
// 仅设 -Dfile.encoding=UTF-8 仍可能无法读写中文路径。
func JavaEnv() []string {
	return javaEnvForOS(runtime.GOOS, CleanEnv())
}

func javaEnvForOS(goos string, env []string) []string {
	out := slices.Clone(env)
	if goos != "linux" {
		return out
	}
	var all, ctype, lang string
	for _, kv := range env {
		key, value, _ := strings.Cut(kv, "=")
		switch key {
		case "LC_ALL":
			all = value
		case "LC_CTYPE":
			ctype = value
		case "LANG":
			lang = value
		}
	}
	// 区域名可以带修饰符（如 zh_CN.UTF-8@...），只看生效的字符集。
	locale, _, _ := strings.Cut(cmp.Or(all, ctype, lang), "@")
	charset := locale[strings.LastIndexByte(locale, '.')+1:]
	if strings.EqualFold(charset, "UTF-8") || strings.EqualFold(charset, "UTF8") {
		return out
	}
	out = slices.DeleteFunc(out, func(kv string) bool { return strings.HasPrefix(kv, "LC_ALL=") })
	return append(out, "LC_ALL=C.UTF-8")
}
