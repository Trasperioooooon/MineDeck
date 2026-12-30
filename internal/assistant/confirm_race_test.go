package assistant

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"minedeck/internal/ops"
)

// 操作层已经取走提案，但助手还没有收到确认通知。让另一个窗口在这个间隙发消息。
func TestMessageDuringConfirmHandoff(t *testing.T) {
	f := newFixture(t)
	f.reg = ops.NewRegistry(nil)
	f.register()
	f.reg.OnConfirming(func(p *ops.Proposal) {
		if err := f.as.Continue(local, p.Caller.Session); ops.CodeOf(err) != 409 {
			t.Errorf("确认交接中不能提前继续：%v", err)
		}
		if err := f.as.Send(local, p.Caller.Session, "另一窗口的消息", false); ops.CodeOf(err) != 409 {
			t.Errorf("已确认的操作应阻止新一轮消息：%v", err)
			if err == nil {
				f.wait(p.Caller.Session, nil)
			}
		}
	})
	f.as = New(Options{Ops: f.reg, AI: f.svc, Dir: f.as.dir, Redact: f.as.redact})
	id := f.open(local)
	f.ai.queue(toolReply("", call{"a", "t_localw", "{}"}), textReply("已处理"))
	if err := f.as.Send(local, id, "修改设置", false); err != nil {
		t.Fatal(err)
	}
	pid := tool(f.wait(id, nil), "t_localw").Proposal.ID
	if _, err := f.reg.Confirm(t.Context(), local, pid, false); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, nil)
	got := tool(v, "t_localw")
	if f.count("t.localw") != 1 || got.Status != "confirmed" || len(f.ai.requests()) != 2 || !strings.Contains(string(f.ai.requests()[1]), "用户确认了，已经执行") {
		t.Fatalf("必须只执行一次并交回真实结果，状态 %s，请求数 %d", got.Status, len(f.ai.requests()))
	}
}

func restartDuringSave(t *testing.T, calls []call) (*fixture, string) {
	t.Helper()
	f := newFixture(t)
	dir := filepath.Join(f.dir, "restart")
	f.reg.Register(&ops.Op{Name: "t.save", Level: ops.Write, Title: "保存设置", Run: func(context.Context, ops.Caller, ops.Args) (any, error) {
		// 复制执行中实际落盘的会话，随后原进程的结果不应出现在副本里。
		return nil, os.CopyFS(dir, os.DirFS(f.as.dir))
	}})
	id := f.open(local)
	f.ai.queue(toolReply("", calls...))
	if err := f.as.Send(local, id, "保存", false); err != nil {
		t.Fatal(err)
	}
	pid := tool(f.wait(id, nil), "t_save").Proposal.ID
	if _, err := f.reg.Confirm(t.Context(), local, pid, false); err != nil {
		t.Fatal(err)
	}
	f.reg = ops.NewRegistry(nil)
	f.register()
	f.as = New(Options{Ops: f.reg, AI: f.svc, Dir: dir, Redact: f.as.redact})
	return f, id
}

func TestRestartDuringConfirmedProposal(t *testing.T) {
	f, id := restartDuringSave(t, []call{{"a", "t_save", "{}"}, {"b", "t_localw", "{}"}})
	f.ai.queue(textReply("收到"))
	v, err := f.as.Get(local, id)
	if err != nil {
		t.Fatal(err)
	}
	if v.Waiting || v.Busy || !v.NeedReply || tool(v, "t_save").Status != "unknown" || tool(v, "t_localw").Status != "expired" {
		t.Errorf("已确认的操作结果应未知，另一张未确认的卡片才过期：%s / %s", tool(v, "t_save").Status, tool(v, "t_localw").Status)
	}
	for _, item := range v.Items {
		for _, tool := range item.Tools {
			sent, err := f.as.Sent(local, id, item.ID, tool.ID)
			want := map[string]string{"a": interruptedProposalText, "b": outcomeText(string(ops.OutExpired), "")}[tool.ID]
			if err != nil || sent != want {
				t.Errorf("卡片 %s 的发送内容不符：%q %v", tool.ID, sent, err)
			}
		}
	}
	if err := f.as.Continue(local, id); err != nil {
		t.Fatal(err)
	}
	f.wait(id, nil)
	body := string(f.ai.requests()[1])
	if strings.Count(body, "已经过期，没有执行") != 1 || !strings.Contains(body, "操作可能已经执行") {
		t.Error("应如实告诉 AI 哪一项可能已经执行，只有未确认的一项过期")
	}
}

// 到期后注册表还会保留提案一段时间。此时继续回复和直接发消息都不是拒绝。
func TestExpiredProposalHandoff(t *testing.T) {
	for _, action := range []string{"继续回复", "发送消息", "刚好到期"} {
		t.Run(action, func(t *testing.T) {
			f := newFixture(t)
			if action != "刚好到期" {
				f.reg.TTL = 0
			}
			id := f.open(local)
			f.ai.queue(toolReply("", call{"a", "t_localw", "{}"}), textReply("收到"))
			if err := f.as.Send(local, id, "修改设置", false); err != nil {
				t.Fatal(err)
			}
			pid := tool(waitCards(f, id), "t_localw").Proposal.ID
			p := f.reg.Proposal(pid)
			if p == nil {
				t.Fatal("过期提案应仍保留在注册表内")
			}
			if action == "刚好到期" {
				f.as.now = func() time.Time { return p.Expires }
			}
			var err error
			if action == "发送消息" {
				err = f.as.Send(local, id, "换个问题", false)
			} else {
				err = f.as.Continue(local, id)
			}
			if err != nil {
				t.Fatal(err)
			}
			got := tool(f.wait(id, nil), "t_localw")
			if got.Status != "expired" || got.Proposal.Error != "" || got.Proposal.Reason != "" || f.count("t.localw") != 0 {
				t.Errorf("过期应只显示一次，状态 %s，错误 %q，原因 %q", got.Status, got.Proposal.Error, got.Proposal.Reason)
			}
			body := string(f.ai.requests()[1])
			if !strings.Contains(body, "已经过期，没有执行") || strings.Contains(body, "直接发了新消息") {
				t.Error("应把真实的过期结果交给 AI")
			}
		})
	}
}

func TestInterruptedConfirmationRestoresToolBudget(t *testing.T) {
	calls := []call{{"save", "t_save", "{}"}, guideCall}
	for len(calls) < maxTools {
		calls = append(calls, call{strconv.Itoa(len(calls)), "app_info", "{}"})
	}
	f, id := restartDuringSave(t, calls)
	f.ai.queue(toolReply("", call{"verify", "instance_list", "{}"}), textReply("已核对"))
	if err := f.as.DecideGuide(local, id, waitingGuide(t, f, id), "done"); err != nil {
		t.Fatal(err)
	}
	if got := tool(f.wait(id, nil), "instance_list"); got == nil || got.Status != "done" {
		t.Errorf("已确认的操作结果未知时仍应能核实状态：%+v", got)
	}
}
