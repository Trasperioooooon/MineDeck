package assistant

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"minedeck/internal/mcsrc"
	"minedeck/internal/ops"
)

var guideCall = call{"guide", "ui_guide", `{"target":"instance.world.map","inst":"生存服","instruction":"请选择地图并核对版本。"}`}

func TestGuideTargetAllowlist(t *testing.T) {
	reg := ops.NewRegistry(nil)
	// 即使存在性检查放行，也不能把名字当作地址。
	reg.Register(GuideOp(func(name string) (mcsrc.Core, bool) {
		if name == "代理" {
			return mcsrc.CoreVelocity, true
		}
		return mcsrc.CoreNeoForge, name != "不存在"
	}))
	c := ops.Caller{Source: ops.SrcAssistant, Local: true}
	for target, label := range guidePages {
		args := map[string]string{"target": target, "instruction": "请核对设置。"}
		if strings.HasPrefix(target, "instance.") {
			args["inst"] = "生存服"
		}
		if target == "instance.settings.proxy" {
			args["inst"] = "代理"
		}
		if guideBlocked(target, mcsrc.CoreNeoForge, runtime.GOOS, c) != "" && args["inst"] != "代理" {
			continue // 这个系统上没有的页面，见 guide_access_test.go
		}
		out, err := reg.Do(t.Context(), c, "ui.guide", ops.ArgsOf(args))
		if err != nil || !strings.Contains(out.(*Guide).Label, label) {
			t.Fatalf("%s 应可用：%v", target, err)
		}
	}
	for _, fields := range []map[string]string{
		{"target": "https://example.invalid"}, {"target": "#/settings/ai"}, {"target": "/new"},
		{"target": "settings.unknown"}, {"target": "instance.console"}, {"target": "new", "inst": "生存服"},
		{"target": "instance.files", "inst": "不存在"}, {"target": "instance.files", "inst": "../new"},
		{"target": "instance.net", "inst": "%2fnew"}, {"target": "instance.net", "inst": `a\b`},
		{"target": "instance.net", "inst": ".."}, {"target": "new", "url": "https://example.invalid"},
		{"target": "settings.ai", "path": "/new"}, {"target": "new", "Target": "import.map"},
		{"target": "new", "instruction": " "}, {"target": "new", "instruction": "请访问 https://example.invalid"},
	} {
		if _, ok := fields["instruction"]; !ok {
			fields["instruction"] = "请核对设置。"
		}
		if _, err := reg.Do(t.Context(), c, "ui.guide", ops.ArgsOf(fields)); err == nil || ops.CodeOf(err) != 400 {
			t.Errorf("不应允许目标或附加字段：%v", fields)
		}
	}
}

func waitingGuide(t *testing.T, f *fixture, id string) string {
	t.Helper()
	v := f.wait(id, nil)
	g := tool(v, "ui_guide")
	if !v.Waiting || g == nil || g.Status != "pending" || g.Proposal == nil || g.Proposal.Kind != "guide" ||
		g.Proposal.Guide == nil || g.Proposal.Guide.Target != "instance.world.map" || g.Proposal.Consent != nil {
		t.Fatal("应有一张可以处理的换地图引导卡")
	}
	return g.Proposal.ID
}

func startGuide(t *testing.T) (*fixture, string, string) {
	t.Helper()
	f := newFixture(t)
	id := f.open(local)
	f.ai.queue(toolReply("", guideCall), textReply("接着核对"))
	if err := f.as.Send(local, id, "换地图", false); err != nil {
		t.Fatal(err)
	}
	return f, id, waitingGuide(t, f, id)
}

func TestGuideRestart(t *testing.T) {
	f, id := restartDuring(t, []call{guideCall, {"wait", "task_wait", `{}`}}, nil)
	g := waitingGuide(t, f, id)
	if err := f.as.Continue(local, id); ops.CodeOf(err) != 409 {
		t.Fatal("未过期的引导卡不能被继续回复绕过")
	}
	if err := f.as.DecideGuide(local, id, g, "done"); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, nil)
	if v.Waiting || len(f.ai.requests()) != 2 {
		t.Fatal("重启后处理卡片应继续一次")
	}
	body := string(f.ai.requests()[1])
	if !strings.Contains(body, guideDone) || !strings.Contains(body, interruptedText) {
		t.Fatal("重启应保留引导卡和中断任务的各自结果")
	}
}

func TestGuideDuplicateCallID(t *testing.T) {
	f := newFixture(t)
	id := f.open(local)
	f.ai.queue(toolReply("", guideCall, guideCall), textReply("可以继续"))
	if err := f.as.Send(local, id, "换地图", false); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, nil)
	if v.Waiting || tool(v, "ui_guide") != nil || !strings.Contains(notices(v), "调用编号") {
		t.Fatal("同批编号重复时不能挂出无法逐一处理的引导卡")
	}
	if err := f.as.Send(local, id, "先不换了", false); err != nil {
		t.Fatal(err)
	}
	v = f.wait(id, nil)
	if v.Waiting || len(f.ai.requests()) != 2 || v.Items[len(v.Items)-1].Text != "可以继续" {
		t.Fatal("错误的调用不能留在历史中阻塞下一条消息")
	}
}

func TestGuideStop(t *testing.T) {
	f, id, g := startGuide(t)
	if err := f.as.Stop(local, id); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, nil)
	if v.Waiting || !v.NeedReply || len(f.ai.requests()) != 1 || tool(v, "ui_guide").Status != "canceled" {
		t.Fatal("停止应撤销待处理的引导，交回结果并留在继续回复")
	}
	if err := f.as.DecideGuide(local, id, g, "done"); ops.CodeOf(err) != 409 {
		t.Fatal("已取消的引导不能再次提交")
	}
	if err := f.as.Continue(local, id); err != nil {
		t.Fatal(err)
	}
	f.wait(id, nil)
	if !strings.Contains(string(f.ai.requests()[1]), guideStopped) {
		t.Fatal("继续时应说明用户停止过，不能推定已经完成")
	}
}

func TestGuideStopDuringTaskWait(t *testing.T) {
	f := newFixture(t)
	started := make(chan struct{})
	f.reg.Register(&ops.Op{Name: "task.wait", Level: ops.Read, Run: func(ctx context.Context, _ ops.Caller, _ ops.Args) (any, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}})
	id := f.open(local)
	f.ai.queue(toolReply("", guideCall, call{"wait", "task_wait", `{}`}))
	if err := f.as.Send(local, id, "请等待", false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("未开始等待任务")
	}
	if err := f.as.Stop(local, id); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, nil)
	if v.Waiting || !v.NeedReply || tool(v, "ui_guide").Status != "canceled" || len(f.ai.requests()) != 1 {
		t.Fatal("等待期间停止应收回引导、保留继续入口，不应自行请求模型")
	}
}

func TestGuideNewMessage(t *testing.T) {
	f, id, g := startGuide(t)
	if err := f.as.Send(local, id, "先不换了", false); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, nil)
	if v.Waiting || tool(v, "ui_guide").Status != "canceled" || len(f.ai.requests()) != 2 {
		t.Fatal("新消息应取消旧引导，不能再等旧卡片")
	}
	msgs := reqMessages(t, f.ai.requests()[1])
	if !strings.Contains(string(msgs[len(msgs)-2]), guideExpired) || !strings.Contains(string(msgs[len(msgs)-1]), "先不换了") {
		t.Fatal("旧的引导结果应在新消息之前交还")
	}
	if err := f.as.DecideGuide(local, id, g, "skip"); ops.CodeOf(err) != 409 {
		t.Fatal("旧卡片不能重复处理")
	}
}

func TestGuidePauseGap(t *testing.T) {
	for _, stop := range []bool{false, true} {
		f, id, g := startGuide(t)
		sess := f.as.sessions[id]
		ctx, cancel := context.WithCancel(t.Context())
		sess.mu.Lock()
		sess.busy, sess.cancel = true, cancel
		w := sess.Wait
		sess.Wait = nil
		sess.mu.Unlock()
		// 模拟工具已决定暂停、后台尚未清除 busy。两种次序都不能留下空等待。
		f.as.turn(ctx, local, sess, func(context.Context) bool {
			sess.mu.Lock()
			sess.Wait = w
			sess.mu.Unlock()
			if stop {
				_ = f.as.Stop(local, id)
			}
			if err := f.as.DecideGuide(local, id, g, "done"); err != nil {
				t.Error(err)
			}
			return false
		})
		cancel()
		v := f.wait(id, nil)
		if v.Waiting || v.NeedReply != stop || (stop && len(f.ai.requests()) != 1) || (!stop && len(f.ai.requests()) != 2) {
			t.Fatalf("暂停空当处理后：停止=%v，等待=%v，待回复=%v，请求=%d", stop, v.Waiting, v.NeedReply, len(f.ai.requests()))
		}
	}
}

func TestGuideDoesNotApprove(t *testing.T) {
	f := newFixture(t)
	id := f.open(local)
	f.ai.queue(toolReply("", guideCall, call{"create", "instance_create", `{"name":"新服","eula":true}`}), textReply("不再新建"))
	if err := f.as.Send(local, id, "引导并提案", false); err != nil {
		t.Fatal(err)
	}
	g := waitingGuide(t, f, id)
	p := f.reg.Pending(id)
	if len(p) != 1 || p[0].Consent == nil || f.reg.Proposal(g) != nil {
		t.Fatal("引导不是提案，也不能替代条款")
	}
	if err := f.as.DecideGuide(p[0].Caller, id, g, "done"); ops.CodeOf(err) != 403 {
		t.Fatal("AI 不能处理引导卡")
	}
	if err := f.as.DecideGuide(lan, id, g, "done"); ops.CodeOf(err) != 404 {
		t.Fatal("局域网不能处理本机会话")
	}
	if err := f.as.DecideGuide(local, id, p[0].ID, "done"); ops.CodeOf(err) != 409 {
		t.Fatal("不能用引导接口处理提案")
	}
	if err := f.as.DecideGuide(local, id, g, "done"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.reg.Confirm(t.Context(), local, p[0].ID, true); err == nil || !strings.Contains(err.Error(), "EULA") {
		t.Fatal("引导完成不表示同意 EULA")
	}
	if f.as.sessions[id].Wait.Confirmed || len(f.ai.requests()) != 1 || f.count("instance.create") != 0 {
		t.Fatal("引导不得重置额度、提前恢复或执行写操作")
	}
	if err := f.reg.Reject(local, p[0].ID, "不建了"); err != nil {
		t.Fatal(err)
	}
	f.wait(id, nil)
	if !strings.Contains(string(f.ai.requests()[1]), guideDone) || f.count("instance.create") != 0 {
		t.Fatal("只能回报用户自述，不能代替操作")
	}
}
