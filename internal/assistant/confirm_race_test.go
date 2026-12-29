package assistant

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/ops"
)

// 操作层已经取走提案，但助手还没有收到确认通知。让另一个窗口在这个间隙发消息。
func TestMessageDuringConfirmHandoff(t *testing.T) {
	f := newFixture(t)
	f.reg = ops.NewRegistry(nil)
	f.register()
	f.reg.OnConfirming(func(p *ops.Proposal) {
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

func TestRestartDuringConfirmedProposal(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.dir, "restart")
	f.reg.Register(&ops.Op{Name: "t.save", Level: ops.Write, Title: "保存设置", Run: func(context.Context, ops.Caller, ops.Args) (any, error) {
		// 复制执行中实际落盘的会话，随后原进程的结果不应出现在副本里。
		return nil, os.CopyFS(dir, os.DirFS(f.as.dir))
	}})
	id := f.open(local)
	f.ai.queue(toolReply("", call{"a", "t_save", "{}"}, call{"b", "t_localw", "{}"}), textReply("收到"))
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
	v, err := f.as.Get(local, id)
	if err != nil {
		t.Fatal(err)
	}
	if v.Waiting || v.Busy || !v.NeedReply || tool(v, "t_save").Status != "unknown" || tool(v, "t_localw").Status != "expired" {
		t.Errorf("已确认的操作结果应未知，另一张未确认的卡片才过期：%s / %s", tool(v, "t_save").Status, tool(v, "t_localw").Status)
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
