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

func TestAdviceOnlyChangeModel(t *testing.T) {
	f := newFixture(t)
	if err := f.svc.NoteUnsupported(f.svc.Current()); err != nil {
		t.Fatal(err)
	}
	old := f.open(local)
	model := "可调用工具的模型"
	if err := f.svc.SetProvider(ai.ProviderPatch{Model: &model}); err != nil {
		t.Fatal(err)
	}
	if v, err := f.as.Get(local, old); err != nil || !v.AdviceOnly || !strings.Contains(v.Stale, "新建会话") {
		t.Fatal("旧会话应提示新建会话，不改写原有工具清单")
	}
	f.ai.queue(toolReply("", call{"ping", "minedeck_ping", `{}`}), textReply("正常"),
		toolReply("", call{"list", "instance_list", `{}`}), textReply("已核对"))
	if r, err := f.svc.Test(t.Context()); err != nil || r.ToolCapability != ai.ToolsMulti {
		t.Fatalf("新模型应能连续调用工具：%v", err)
	}
	id := f.open(local)
	if err := f.as.Send(local, id, "列出服务器", false); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, nil)
	if v.AdviceOnly || v.Stale != "" || len(f.ai.requests()) != 4 || !strings.Contains(string(f.ai.requests()[2]), `"tools"`) ||
		tool(v, "instance_list") == nil || tool(v, "instance_list").Status != "done" {
		t.Fatal("换模型后新会话应正常携带并使用工具")
	}
}

func TestAdviceOnlyDoesNotClaimExecution(t *testing.T) {
	f := newFixture(t)
	if err := f.svc.NoteUnsupported(f.svc.Current()); err != nil {
		t.Fatal(err)
	}
	id := f.open(local)
	_, events, cancel, err := f.as.Subscribe(local, id)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	claims := []string{"我已经帮你改好了。", "我已将服务器端口改为默认值。", "已修改配置。"}
	f.ai.queue(textReply(claims[0]), textReply(claims[1]), toolReply(claims[2], call{"fake", "t_localw", `{}`}),
		textReply("如果已经改好了，请在控制台核对。"))
	for _, claim := range claims {
		if err := f.as.Send(local, id, "帮忙改配置", false); err != nil {
			t.Fatal(err)
		}
		v := f.wait(id, nil)
		if v.Waiting || strings.Contains(dump(v), claim) || !strings.Contains(notices(v), "没有执行任何操作") {
			t.Fatal("不能留下自称已修改的回复")
		}
	}
	for len(events) > 0 {
		var e struct{ Type string }
		if err := json.Unmarshal(<-events, &e); err != nil {
			t.Fatal(err)
		}
		if e.Type == "delta" || e.Type == "tool_start" {
			t.Fatal("不能先把虚假的操作结果推给界面")
		}
	}
	if err := f.as.Send(local, id, "如何核对？", false); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, nil)
	requests := f.ai.requests()
	if len(requests) != len(claims)+1 || v.Items[len(v.Items)-1].Text != "如果已经改好了，请在控制台核对。" {
		t.Fatal("应保留正常建议")
	}
	for _, claim := range claims {
		if strings.Contains(string(requests[len(claims)]), claim) {
			t.Fatal("不能把虚假的操作结果写入会话历史")
		}
	}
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
