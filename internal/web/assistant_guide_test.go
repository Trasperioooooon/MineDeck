package web

import (
	"strings"
	"testing"
)

func TestAssistantGuideDecisions(t *testing.T) {
	e := newFullEnv(t)
	llm := e.useFakeLLM(t)
	for n, decision := range []string{"skip", "done"} {
		sid := e.newSession(t, "")
		path := "/api/assistant/sessions/" + sid
		llm.queue(llmTool("g", "ui_guide", `{"target":"import.modpack","instruction":"请选择整合包。"}`), llmText("收到反馈"))
		e.call(t, "POST", path+"/messages", `{"text":"导入整合包"}`, 200)
		v := e.settle(t, sid)
		if !v.Waiting || len(v.Items) < 2 || len(v.Items[1].Tools) != 1 {
			t.Fatal("未生成引导卡")
		}
		p := v.Items[1].Tools[0].Proposal
		if p == nil || p.Kind != "guide" || p.Guide.Label != "导入整合包" {
			t.Fatal("页面引导信息不完整")
		}
		body := `{"id":` + jsStr(p.ID) + `,"decision":` + jsStr(decision) + `}`
		e.call(t, "POST", path+"/guide", body, 404, fromLAN)
		e.call(t, "POST", path+"/guide", `{"id":`+jsStr(p.ID)+`,"decision":"confirm"}`, 400)
		e.call(t, "POST", path+"/guide", body, 200)
		v = e.settle(t, sid)
		e.call(t, "POST", path+"/guide", body, 409)
		requests := llm.requests()
		if v.Waiting || lastText(v) != "收到反馈" || len(requests) != 2*(n+1) {
			t.Fatal("完成或跳过后应只恢复一次")
		}
		last := requests[len(requests)-1]
		if decision == "done" && (!strings.Contains(last, "用户自述") || !strings.Contains(last, "请用只读操作核对") || !strings.Contains(last, "无法核实时请明确说明")) {
			t.Fatal("回报完成时必须要求核实")
		}
		if decision == "skip" && !strings.Contains(last, "用户跳过了手动步骤") {
			t.Fatal("跳过不能当作完成")
		}
	}
}
