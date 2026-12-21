package mcp

import (
	"context"
	"strings"
	"testing"

	"minedeck/internal/ops"
)

func TestMCPStageAndRaisedRisk(t *testing.T) {
	f := newFixture(t)
	f.on()
	for _, name := range []string{"modcart.add", "modcart.remove"} {
		f.reg.Register(&ops.Op{Name: name, Title: "暂存", Level: ops.Stage, Run: f.run(name)})
	}
	f.reg.Register(&ops.Op{Name: "modcart.clear", Title: "清空待装清单", Level: ops.Write, Run: f.run("modcart.clear")})
	const name = "instance.policies.set"
	f.reg.Register(&ops.Op{Name: name, Title: "定时任务", Level: ops.Write, Run: f.run(name),
		RiskPreview: func(context.Context, ops.Caller, ops.Args) (*ops.Plan, bool, error) {
			return &ops.Plan{Summary: "修改定时任务", Changes: []ops.Change{
				{What: "定时任务", After: "08:00 command：say 早安"},
			}}, true, nil
		}})
	list := f.modern(1, "tools/list", nil)
	_, sid := f.initialize("2025-06-18", "测试客户端")
	for _, op := range []string{"modcart.add", "modcart.remove"} {
		tool := ops.ToolName(op)
		def := toolByName(list, tool)
		if js(def["annotations"]) != `{"destructiveHint":false,"readOnlyHint":false}` || !strings.Contains(def["description"].(string), "暂存操作") {
			t.Fatalf("%s 不应标成只读", tool)
		}
		if _, failed := f.call(sid, tool, nil).text(); failed || f.count(op) != 1 || len(f.svc.Pending()) != 0 {
			t.Fatal("暂存操作不应生成提案")
		}
	}
	if got := js(toolByName(list, "instance_policies_set")["annotations"]); got != `{"destructiveHint":true,"readOnlyHint":false}` {
		t.Fatalf("工具列表应提示可能有危险：%s", got)
	}
	text, failed := f.call(sid, "instance_policies_set", nil).text()
	if failed || !strings.Contains(text, "危险操作") || !strings.Contains(text, "08:00 command：say 早安") ||
		len(f.svc.Pending()) != 1 || f.svc.Pending()[0].Level != "D" {
		t.Fatal("MCP 和待确认卡应显示同一危险等级、时间和完整命令")
	}
	pid := proposalID(t, text)
	if _, err := f.reg.Confirm(t.Context(), local, pid, false); err == nil || f.count(name) != 0 {
		t.Fatal("危险操作未额外确认不得执行")
	}
	if _, err := f.reg.Confirm(t.Context(), local, pid, true); err != nil || f.count(name) != 1 {
		t.Fatal("危险确认后应只执行一次")
	}
	if _, failed := f.call(sid, "modcart_clear", nil).text(); failed || f.count("modcart.clear") != 0 ||
		len(f.svc.Pending()) != 1 || f.svc.Pending()[0].Level != "W" {
		t.Fatal("MCP 清空清单须等人确认")
	}
}

func TestSchedulePreviewRedactsInlineValues(t *testing.T) {
	f := newFixture(t)
	change := ops.Change{What: "定时任务", Before: "08:00 command：say apiKey=示例旧值", After: "09:00 command：say token=示例新值"}
	p := &ops.Proposal{Op: "instance.policies.set", Level: ops.Danger, Plan: &ops.Plan{Changes: []ops.Change{change}}}
	got := f.svc.proposalText(p)
	if strings.Contains(got, "示例旧值") || strings.Contains(got, "示例新值") || !strings.Contains(got, "***") {
		t.Fatal("定时任务摘要中命令里的密钥类字段不能交给外部助手")
	}
	if p.Plan.Changes[0] != change {
		t.Fatal("给用户核对的命令应保留原文")
	}
}
