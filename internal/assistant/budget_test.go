package assistant

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"minedeck/internal/ops"
)

func budgetFixture(t *testing.T) *fixture {
	f := newFixture(t)
	for _, name := range []string{"task.wait", "task.get"} {
		f.reg.Register(&ops.Op{Name: name, Title: "查询任务", Level: ops.Read, Run: f.run(name)})
	}
	return f
}

func TestTaskWaitSeparateBudget(t *testing.T) {
	f := budgetFixture(t)
	id := f.open(local)
	var calls []call
	for k := range maxTools {
		calls = append(calls, call{fmt.Sprintf("get%d", k), "task_get", `{}`})
	}
	for k := range maxWaits + 1 {
		calls = append(calls, call{fmt.Sprintf("wait%d", k), "task_wait", `{}`})
	}
	calls = append(calls, call{"extra", "task_get", `{}`})
	f.ai.queue(toolReply("", calls...), textReply("结束"))
	if err := f.as.Send(local, id, "等待任务", false); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, nil)
	ts := v.Items[1].Tools
	if len(ts) != len(calls) || f.count("task.get") != maxTools || f.count("task.wait") != maxWaits ||
		ts[len(ts)-2].Status != "skipped" || !strings.Contains(ts[len(ts)-2].Error, "等待") || ts[len(ts)-1].Status != "skipped" {
		t.Fatalf("两类额度应当独立且都有上限：普通调用 %d 次，等待 %d 次", f.count("task.get"), f.count("task.wait"))
	}
}

func TestTaskWaitCannotExtendRoundsForever(t *testing.T) {
	f := budgetFixture(t)
	id := f.open(local)
	for k := range maxRounds + maxWaits + 1 {
		f.ai.queue(toolReply("", call{fmt.Sprintf("wait%d", k), "task_wait", `{}`}))
	}
	if err := f.as.Send(local, id, "等待任务", false); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, nil)
	if f.count("task.wait") != maxWaits || len(f.ai.requests()) != maxRounds+maxWaits || !strings.Contains(notices(v), "上限") {
		t.Fatalf("超限的等待不能继续增加请求次数：等待 %d 次，请求 %d 次", f.count("task.wait"), len(f.ai.requests()))
	}
}

// 在每次确认前用尽两种工具额度，并让每个工具各占一次请求。只重置工具或只重置请求都到不了下一张卡片。
func TestConfirmationRestartsBudgets(t *testing.T) {
	f := budgetFixture(t)
	id := f.open(local)
	for n := range 2 {
		for k := range maxWaits {
			f.ai.queue(toolReply("", call{fmt.Sprintf("wait%d_%d", n, k), "task_wait", `{}`}))
		}
		for k := range maxTools - 1 {
			f.ai.queue(toolReply("", call{fmt.Sprintf("get%d_%d", n, k), "task_get", `{}`}))
		}
		f.ai.queue(toolReply("", call{fmt.Sprintf("write%d", n), "t_localw", `{}`}))
	}
	f.ai.queue(toolReply("", call{"last", "task_get", `{}`}), textReply("已验收"))
	if err := f.as.Send(local, id, "分步处理", false); err != nil {
		t.Fatal(err)
	}
	var received int64
	for n := range 2 {
		v := f.wait(id, nil)
		p := f.reg.Pending(id)
		if !v.Waiting || len(p) != 1 || f.count("t.localw") != n || f.count("task.wait") != (n+1)*maxWaits ||
			f.count("task.get") != (n+1)*(maxTools-1) {
			t.Fatalf("第 %d 次写操作应等待单独确认：普通调用 %d 次，等待 %d 次，提案 %d 个；%s",
				n+1, f.count("task.get"), f.count("task.wait"), len(p), notices(v))
		}
		w := f.as.sessions[id].Wait
		if w.Rounds != maxWaits+maxTools || w.ResponseBytes <= received {
			t.Fatalf("请求次数应重新计算，回复字节应累计：%d 次，%d 字节", w.Rounds, w.ResponseBytes)
		}
		received = w.ResponseBytes
		if _, err := f.reg.Confirm(t.Context(), p[0].Caller, p[0].ID, true); ops.CodeOf(err) != 403 || f.count("t.localw") != n {
			t.Fatalf("助手不能自行确认：%v", err)
		}
		if _, err := f.reg.Confirm(t.Context(), local, p[0].ID, false); err != nil {
			t.Fatal(err)
		}
	}
	v := f.wait(id, nil)
	if v.Waiting || f.count("t.localw") != 2 || f.count("task.get") != 2*maxTools-1 || v.Items[len(v.Items)-1].Text != "已验收" {
		t.Fatalf("第二次确认后应能继续验收：%s", notices(v))
	}
}

func TestRejectedProposalKeepsBudgets(t *testing.T) {
	f := budgetFixture(t)
	id := f.open(local)
	var calls []call
	for k := range maxTools - 1 {
		calls = append(calls, call{fmt.Sprintf("get%d", k), "task_get", `{}`})
	}
	for k := range maxWaits {
		calls = append(calls, call{fmt.Sprintf("wait%d", k), "task_wait", `{}`})
	}
	calls = append(calls, call{"write", "t_localw", `{}`})
	f.ai.queue(toolReply("", calls...), toolReply("", call{"a", "task_get", `{}`}, call{"b", "task_wait", `{}`}), textReply("已停止"))
	if err := f.as.Send(local, id, "检查", false); err != nil {
		t.Fatal(err)
	}
	f.wait(id, nil)
	p := f.reg.Pending(id)
	if len(p) != 1 {
		t.Fatal("应有一张待确认卡片")
	}
	if err := f.reg.Reject(local, p[0].ID, "停止"); err != nil {
		t.Fatal(err)
	}
	v := f.wait(id, nil)
	if f.count("t.localw") != 0 || f.count("task.get") != maxTools-1 || f.count("task.wait") != maxWaits ||
		len(v.Items) < 4 || v.Items[2].Tools[0].Status != "skipped" || v.Items[2].Tools[1].Status != "skipped" {
		t.Fatal("拒绝提案不应执行或重置额度")
	}
}

func TestConfirmationDuringWait(t *testing.T) {
	f := newFixture(t)
	started := make(chan struct{})
	release := make(chan struct{})
	f.reg.Register(&ops.Op{Name: "task.wait", Title: "等待任务", Level: ops.Read,
		Run: func(ctx context.Context, _ ops.Caller, _ ops.Args) (any, error) {
			close(started)
			select {
			case <-release:
				return "已完成", nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}})
	id := f.open(local)
	t.Cleanup(func() { _ = f.as.Stop(local, id) })
	var calls []call
	for k := range maxTools - 1 {
		calls = append(calls, call{fmt.Sprintf("read%d", k), "instance_list", `{}`})
	}
	calls = append(calls, call{"write", "t_localw", `{}`}, call{"wait", "task_wait", `{}`}, call{"extra", "instance_list", `{}`})
	f.ai.queue(toolReply("", calls...), toolReply("", call{"next", "instance_list", `{}`}), textReply("完成"))
	if err := f.as.Send(local, id, "检查", false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("普通工具额度用尽后仍应能等待")
	}
	p := f.reg.Pending(id)
	if len(p) != 1 {
		t.Fatal("应有一张待确认卡片")
	}
	if _, err := f.reg.Confirm(t.Context(), local, p[0].ID, false); err != nil {
		t.Fatal(err)
	}
	close(release)
	v := f.wait(id, nil)
	if len(v.Items) != 4 || v.Items[1].Tools[len(calls)-1].Status != "skipped" || v.Items[2].Tools[0].Status != "done" {
		t.Fatal("等待中收到确认，额度应从下一次请求开始重算")
	}
}
