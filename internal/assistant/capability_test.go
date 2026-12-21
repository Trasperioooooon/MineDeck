package assistant

import (
	"encoding/json"
	"strings"
	"testing"

	"minedeck/internal/ai"
)

func checkAdviceRequest(t *testing.T, body []byte) {
	t.Helper()
	var req map[string]json.RawMessage
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatal(err)
	}
	if _, ok := req["tools"]; ok || strings.Contains(string(body), "instance_create") || strings.Contains(string(body), "file_read") {
		t.Fatal("建议模式不能发送任何工具清单")
	}
	var sys struct{ Content string }
	if json.Unmarshal(reqMessages(t, body)[0], &sys) != nil || !strings.Contains(sys.Content, "点击什么") ||
		!strings.Contains(sys.Content, "不得声称") || !strings.Contains(sys.Content, "不可信数据") {
		t.Fatal("建议模式应说明怎样指导用户、不能声称已执行、资料不可信")
	}
}

func TestAdviceOnlyDoesNotSendTools(t *testing.T) {
	f := newFixture(t)
	f.ai.queue([]string{`!400 {"error":{"message":"model does not support tools"}}`}, textReply("已连接"))
	if r, err := f.svc.Test(t.Context()); err != nil || r.ToolCapability != ai.ToolsNone {
		t.Fatalf("能力探测：%v %+v", err, r)
	}
	id := f.open(local)
	f.ai.queue(textReply("在控制台查看。"), toolReply("", call{"forged", "t_localw", `{}`}))
	for _, text := range []string{"怎么查看？", "请协助操作"} {
		if err := f.as.Send(local, id, text, false); err != nil {
			t.Fatal(err)
		}
		v := f.wait(id, nil)
		if !v.AdviceOnly || v.Waiting || v.Stale != "" || len(f.reg.Pending("")) != 0 || f.count("t.localw") != 0 {
			t.Fatal("建议模式不能产生操作或卡片")
		}
	}
	requests := f.ai.requests()
	if len(requests) != 4 {
		t.Fatalf("不应继续处理伪造的调用：请求 %d 次", len(requests))
	}
	checkAdviceRequest(t, requests[2])
	checkAdviceRequest(t, requests[3])
	reloaded := New(Options{Ops: f.reg, AI: f.svc, Dir: f.as.dir, Redact: f.as.redact})
	if v, err := reloaded.Get(local, id); err != nil || !v.AdviceOnly || len(reloaded.sessions[id].Tools) != 0 {
		t.Fatal("重启后建议模式和工具限制应保留")
	}
}

func TestUnsupportedInLiveSession(t *testing.T) {
	f := newFixture(t)
	id := f.open(local)
	f.ai.queue([]string{`!400 {"error":{"message":"invalid tools schema"}}`},
		[]string{`!400 {"error":{"message":"tools are not supported for this model"}}`}, textReply("请打开设置。"))
	for n := range 2 {
		if err := f.as.Send(local, id, "说明", false); err != nil {
			t.Fatal(err)
		}
		v := f.wait(id, nil)
		if !strings.Contains(string(f.ai.requests()[n]), `"tools"`) {
			t.Fatal("未测过或参数有误时不能拦截工具")
		}
		if n == 0 && (v.Stale != "" || f.svc.Current().ToolCapability != ai.ToolsUnknown) {
			t.Fatal("不能把工具参数有误记成不支持工具")
		}
		if n == 1 && (!strings.Contains(notices(v), adviceNotice) || !strings.Contains(v.Stale, "新建会话") ||
			f.svc.Current().ToolCapability != ai.ToolsNone) {
			t.Fatal("会话内明确拒绝工具时应提示并记下结论")
		}
	}
	id = f.open(local)
	if err := f.as.Send(local, id, "帮我设置", false); err != nil {
		t.Fatal(err)
	}
	f.wait(id, nil)
	checkAdviceRequest(t, f.ai.requests()[2])
}

func TestSecondRoundFailureStillOffersTools(t *testing.T) {
	f := newFixture(t)
	f.ai.queue(toolReply("", call{"ping", "minedeck_ping", `{}`}), []string{`!400 {"error":{"message":"tools are not supported"}}`}, textReply("可以"))
	if r, err := f.svc.Test(t.Context()); err != nil || r.ToolCapability != ai.ToolsSingle {
		t.Fatalf("第二轮失败应单独记录：%v %+v", err, r)
	}
	id := f.open(local)
	if err := f.as.Send(local, id, "查看", false); err != nil {
		t.Fatal(err)
	}
	if f.wait(id, nil).AdviceOnly || !strings.Contains(string(f.ai.requests()[2]), `"tools"`) {
		t.Fatal("第二轮失败不等同于不支持工具")
	}
}
