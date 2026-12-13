package main

import (
	"strings"
	"testing"
	"unicode/utf16"

	"minedeck/internal/inst"
)

// 气泡正文：一两台写全名字，多于三台写前三台加「等 N 台」；最长的情况也放得进气泡（255 个 UTF-16 单元）。
func TestAutoStartNoticeText(t *testing.T) {
	f := func(names ...string) []inst.AutoStartFailure {
		var out []inst.AutoStartFailure
		for _, n := range names {
			out = append(out, inst.AutoStartFailure{Name: n, Err: "x"})
		}
		return out
	}
	if got, want := autoStartNoticeText(f("生存服")), "「生存服」未能随 MineDeck 启动，点击查看原因。"; got != want {
		t.Errorf("一台：%q", got)
	}
	if got, want := autoStartNoticeText(f("a", "b", "c", "d", "e")), "「a」「b」「c」等 5 台服务器未能随 MineDeck 启动，点击查看原因。"; got != want {
		t.Errorf("五台：%q", got)
	}
	long := strings.Repeat("服", 200)
	if got := autoStartNoticeText(f(long, long, long, long)); len(utf16.Encode([]rune(got))) > 255 || len([]rune(autoStartNoticeTitle)) > 63 {
		t.Errorf("放不进气泡：%d", len(utf16.Encode([]rune(got))))
	}
}
