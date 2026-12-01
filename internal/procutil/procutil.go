// Package procutil 提供 inst 与 tunnel 共用的进程工具：
// 窗口隐藏、环境净化、Job Object 防孤儿、控制台环形缓冲与订阅。
package procutil

import (
	"os"
	"strings"
	"sync"
)

// ---------- 控制台缓冲与订阅 ----------

const (
	consoleMaxLines = 50000
	consoleMaxBytes = 32 << 20
)

type Console struct {
	mu      sync.Mutex
	lines   []string
	bytes   int
	baseSeq uint64
	subs    map[chan string]struct{}
	waiters map[chan struct{}]struct{}
}

func NewConsole() *Console {
	return &Console{
		subs:    map[chan string]struct{}{},
		waiters: map[chan struct{}]struct{}{},
	}
}

func (c *Console) Append(line string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lines = append(c.lines, line)
	c.bytes += len(line)
	evicted := 0
	for len(c.lines) > consoleMaxLines || (len(c.lines) > 1 && c.bytes > consoleMaxBytes) {
		c.bytes -= len(c.lines[0])
		c.lines[0] = ""
		c.lines = c.lines[1:]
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

// Subscribe 返回历史回放与实时通道（兼容旧调用方）。
func (c *Console) Subscribe() (replay []string, ch chan string, cancel func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	replay = append(replay, c.lines...)
	ch = make(chan string, 256)
	c.subs[ch] = struct{}{}
	return replay, ch, func() {
		c.mu.Lock()
		delete(c.subs, ch)
		c.mu.Unlock()
	}
}

// SubscribeCursor 返回基于单调游标的增量读取器与唤醒通道：
// 只要未落后超过环形缓冲容量（50000 行 / 32 MiB），突发大量日志时绝不丢行；
// 调用方在 select 里监听 wake 通道并调用 poll() 取出全部新增行。
func (c *Console) SubscribeCursor() (poll func() (lines []string, dropped bool), wake <-chan struct{}, cancel func()) {
	ch := make(chan struct{}, 1)
	c.mu.Lock()
	if c.waiters == nil {
		c.waiters = map[chan struct{}]struct{}{}
	}
	c.waiters[ch] = struct{}{}
	c.mu.Unlock()

	var cursor uint64
	started := false

	poll = func() ([]string, bool) {
		c.mu.Lock()
		defer c.mu.Unlock()
		end := c.baseSeq + uint64(len(c.lines))
		if !started {
			started = true
			out := append([]string(nil), c.lines...)
			cursor = end
			return out, false
		}
		dropped := false
		if cursor < c.baseSeq {
			dropped = true
			cursor = c.baseSeq
		}
		if cursor >= end {
			return nil, dropped
		}
		out := append([]string(nil), c.lines[cursor-c.baseSeq:]...)
		cursor = end
		return out, dropped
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
