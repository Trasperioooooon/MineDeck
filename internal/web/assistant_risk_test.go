package web

import (
	"strings"
	"testing"
)

func TestAssistantScheduledCommandNeedsAck(t *testing.T) {
	e := newFullEnv(t)
	llm := e.useFakeLLM(t)
	sid := e.newSession(t, "生存服", fromUI)
	llm.queue(llmTool("timer", "instance_policies_set",
		`{"inst":"生存服","addSchedules":[{"type":"command","at":"9:05","args":"say 早安"}]}`), llmText("已保存。"))
	e.call(t, "POST", "/api/assistant/sessions/"+sid+"/messages", `{"text":"定时广播"}`, 200, fromUI)
	v := e.settle(t, sid)
	if !v.Waiting || len(v.Items) < 2 || len(v.Items[1].Tools) != 1 {
		t.Fatal("应生成待确认卡片")
	}
	tool := v.Items[1].Tools[0]
	p := tool.Proposal
	if tool.Level != "D" || p == nil || p.Level != "D" || !strings.Contains(p.Plan.Changes[0].After, "09:05 command：say 早安") {
		t.Fatal("会话工具项和确认卡应同时显示提级结果与实际命令")
	}
	path := "/api/ops/proposals/" + p.ID + "/confirm"
	e.call(t, "POST", path, `{"consent":true}`, 400, fromUI)
	if !e.settle(t, sid).Waiting || len(llm.requests()) != 1 {
		t.Fatal("条款同意不能替代危险确认")
	}
	e.call(t, "POST", path, `{"ack":true}`, 200, fromUI)
	if e.settle(t, sid).Waiting || len(llm.requests()) != 2 {
		t.Fatal("确认后应恢复会话")
	}
}
