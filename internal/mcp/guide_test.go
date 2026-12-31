package mcp

import (
	"strings"
	"testing"

	"minedeck/internal/assistant"
)

func TestGuideOnlyReturnsText(t *testing.T) {
	f := newFixture(t)
	f.on()
	f.reg.Register(assistant.GuideOp(nil))
	_, sid := f.initialize("2025-06-18", "测试客户端")
	got, failed := f.call(sid, "ui_guide", map[string]any{
		"target": "settings.tunnels", "instruction": "请核对隧道设置 " + aiSecret,
	}).text()
	if failed || !strings.Contains(got, "请转告用户") || !strings.Contains(got, "设置 → 内网穿透") ||
		!strings.Contains(got, "请核对隧道设置 ***") || strings.Contains(got, aiSecret) ||
		!strings.HasPrefix(got, "【数据开始") || !strings.HasSuffix(got, "【数据结束】") {
		t.Fatal("外部助手应只收到带数据边界的脱敏文字")
	}
	if !strings.Contains(got, "没有核对") {
		t.Fatal("外部助手自己写的步骤要标明没有核对")
	}
	if got, failed := f.call(sid, "ui_guide", map[string]any{"target": "tunnel.log", "instruction": "请点详情。"}).text(); failed ||
		!strings.Contains(got, "「全部隧道」") || strings.Contains(got, "请点详情") || strings.Contains(got, "没有核对") {
		t.Fatalf("核对过的入口应由程序给出步骤：%s", got)
	}
	if _, failed := f.call(sid, "ui_guide", map[string]any{"target": "new", "instruction": "请选择核心。", "url": "https://example.invalid"}).text(); !failed {
		t.Fatal("不能夹带地址")
	}
	if len(f.svc.Pending()) != 0 || len(f.records()) != 0 {
		t.Fatal("MCP 引导不能生成提案或写入操作记录")
	}
}
