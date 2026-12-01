package procutil

import (
	"fmt"
	"slices"
	"testing"
)

func TestStackExpanderCausedByAndSuppressed(t *testing.T) {
	in := []string{
		"[12:00:00] [Server thread/ERROR]: Encountered an unexpected exception",
		"java.lang.RuntimeException: outer",
		"\tat app.Main.a(Main.java:10)",
		"\tat app.Main.b(Main.java:20)",
		"\tat app.Main.c(Main.java:30)",
		"Caused by: java.lang.IllegalStateException: mid",
		"\tat app.Sub.x(Sub.java:5)",
		"\t... 2 more",
		"\tSuppressed: java.io.IOException: close failed",
		"\t\tat app.Res.close(Res.java:9)",
		"\t\t... 2 more",
		"Caused by: java.lang.NullPointerException: root",
		"\tat app.Leaf.y(Leaf.java:1)",
		"\t... 3 more",
	}

	got := ExpandMorePlain(in)
	want := []string{
		"[12:00:00] [Server thread/ERROR]: Encountered an unexpected exception",
		"java.lang.RuntimeException: outer",
		"\tat app.Main.a(Main.java:10)",
		"\tat app.Main.b(Main.java:20)",
		"\tat app.Main.c(Main.java:30)",
		"Caused by: java.lang.IllegalStateException: mid",
		"\tat app.Sub.x(Sub.java:5)",
		"\tat app.Main.b(Main.java:20)",
		"\tat app.Main.c(Main.java:30)",
		"\tSuppressed: java.io.IOException: close failed",
		"\t\tat app.Res.close(Res.java:9)",
		"\t\tat app.Main.b(Main.java:20)",
		"\t\tat app.Main.c(Main.java:30)",
		"Caused by: java.lang.NullPointerException: root",
		"\tat app.Leaf.y(Leaf.java:1)",
		"\tat app.Sub.x(Sub.java:5)",
		"\tat app.Main.b(Main.java:20)",
		"\tat app.Main.c(Main.java:30)",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("展开结果不对:\ngot:  %q\nwant: %q", got, want)
	}

	// 数量超出父帧数时原样保留
	bad := []string{
		"java.lang.RuntimeException: outer",
		"\tat app.Main.a(Main.java:10)",
		"Caused by: java.lang.Exception: inner",
		"\t... 99 more",
	}
	if gotBad := ExpandMorePlain(bad); !slices.Equal(gotBad, bad) {
		t.Fatalf("父帧不足时应原样保留，实际: %q", gotBad)
	}

	// tagged 模式在展开出的行前加 ExpandedPrefix
	exp := NewStackExpander(true)
	var tagged []string
	for _, l := range []string{
		"java.lang.RuntimeException: outer",
		"\tat app.Main.a(Main.java:10)",
		"Caused by: java.lang.Exception: inner",
		"\t... 1 more",
	} {
		tagged = append(tagged, exp.Push(l)...)
	}
	if tagged[len(tagged)-1] != ExpandedPrefix+"\tat app.Main.a(Main.java:10)" {
		t.Fatalf("tagged 展开前缀不对: %q", tagged[len(tagged)-1])
	}
}

func TestConsoleSubscribeCursorNoDropOnBurst(t *testing.T) {
	c := NewConsole()
	c.Append("init-0")
	c.Append("init-1")

	poll, wake, cancel := c.SubscribeCursor()
	defer cancel()

	replay, dropped := poll()
	if dropped || !slices.Equal(replay, []string{"init-0", "init-1"}) {
		t.Fatalf("首次回放不对: lines=%v dropped=%v", replay, dropped)
	}

	// 突发写入 5000 行（远超旧 256 通道），游标订阅应一行不丢
	const burst = 5000
	for i := 0; i < burst; i++ {
		c.Append(fmt.Sprintf("burst-%d", i))
	}
	select {
	case <-wake:
	default:
		t.Fatal("写入后应收到 wake 信号")
	}
	got, dropped := poll()
	if dropped || len(got) != burst || got[0] != "burst-0" || got[burst-1] != fmt.Sprintf("burst-%d", burst-1) {
		t.Fatalf("突发 5000 行应零丢行，实际 len=%d dropped=%v", len(got), dropped)
	}
}
