package inst

import (
	"strings"
	"testing"
)

func TestPipeLineStripsJLinePrompt(t *testing.T) {
	paper := "> \r  \r[01:40:40 INFO]: Done (4.989s)! For help, type \"help\"\r"

	// 现象复现：不做提示符清理时，行首是 "> "，serverReady 会把它当命令回显跳过。
	if serverReady(paper) {
		t.Fatal("未清理 JLine 提示符时 serverReady 不应直接匹配")
	}

	got := pipeLine([]byte(paper), "auto")
	if !serverReady(got) {
		t.Fatalf("pipeLine 清理后应识别启动完成，实际行：%q", got)
	}
	if strings.HasPrefix(got, "> ") {
		t.Fatalf("pipeLine 清理后行首不应保留 \"> \"：%q", got)
	}

	level := "> \r  \r[01:40:39 INFO]: Preparing level \"world\""
	if !preparingLevel(pipeLine([]byte(level), "auto")) {
		t.Fatalf("pipeLine 清理后应识别加载存档行，实际：%q", pipeLine([]byte(level), "auto"))
	}

	var pipeGot []string
	readPipeLines(strings.NewReader(paper+"\n"), func(raw []byte) {
		pipeGot = append(pipeGot, pipeLine(raw, "auto"))
	})
	if len(pipeGot) != 1 || !serverReady(pipeGot[0]) {
		t.Fatalf("经 readPipeLines 读取并清理后应识别启动完成，实际：%q", pipeGot)
	}

	echo := pipeLine([]byte("> stop"), "auto")
	if echo != "> stop" {
		t.Fatalf("MineDeck 自己的命令回显不应被改写，实际：%q", echo)
	}
	if serverReady(echo) {
		t.Fatal("MineDeck 自己的命令回显不应被认成启动完成")
	}
}
