package assistant

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"minedeck/internal/ops"
)

// restartDuring 等到 task_wait 正在等的时候，按那一刻盘上的会话文件另起一份服务，相当于程序突然退出以后重开。
// 原来那一份在测试结束时停掉。confirm 为真时，等待期间先处理同一批里的写操作提案。
func restartDuring(t *testing.T, calls []call, decide func(f *fixture, id string)) (*fixture, string) {
	t.Helper()
	f := newFixture(t)
	started := make(chan struct{})
	f.reg.Register(&ops.Op{Name: "task.wait", Title: "等待任务", Level: ops.Read,
		Run: func(ctx context.Context, _ ops.Caller, _ ops.Args) (any, error) {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}})
	id := f.open(local)
	f.ai.queue(toolReply("", calls...), textReply("接着做"))
	if err := f.as.Send(local, id, "建好再告诉我", false); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("没有开始等待")
	}
	if decide != nil {
		decide(f, id)
	}
	dir := filepath.Join(f.dir, "sessions-after-restart")
	if err := os.CopyFS(dir, os.DirFS(f.as.dir)); err != nil {
		t.Fatal(err)
	}
	old := f.as
	_ = old.Stop(local, id)
	f.wait(id, nil)
	f.reg = ops.NewRegistry(nil)
	f.register()
	f.as = New(Options{Ops: f.reg, AI: f.svc, Dir: dir, Redact: old.redact})
	return f, id
}

func checkUsableAfterRestart(t *testing.T, f *fixture, id string) {
	t.Helper()
	v, err := f.as.Get(local, id)
	if err != nil {
		t.Fatal(err)
	}
	if v.Waiting || v.Busy || !v.NeedReply {
		t.Errorf("重启以后应能「继续回复」：waiting=%v busy=%v needReply=%v", v.Waiting, v.Busy, v.NeedReply)
	}
	for _, it := range v.Items {
		for _, ti := range it.Tools {
			if ti.Status == "running" {
				t.Errorf("%s 不应一直停在执行中", ti.Name)
			}
		}
	}
	f.ai.queue(textReply("好的"))
	if err := f.as.Send(local, id, "还在吗", false); err != nil {
		t.Fatalf("重启以后应能接着说话：%v", err)
	}
	if v = f.wait(id, nil); strings.Contains(notices(v), "发不出去") || v.Items[len(v.Items)-1].Kind == "user" {
		t.Fatalf("重启以后发的话应得到回复：%s", dump(v))
	}
}

// 等任务要等很久，这时关掉程序很平常：会话重新读回来以后还能接着用。
func TestRestartDuringTaskWait(t *testing.T) {
	f, id := restartDuring(t, []call{{"w", "task_wait", `{}`}}, nil)
	checkUsableAfterRestart(t, f, id)
}

// 同一批里的写操作已经由人处理过，会话在等待期间存过一次盘。
func TestRestartDuringTaskWaitAfterDecision(t *testing.T) {
	f, id := restartDuring(t, []call{{"p", "t_localw", `{}`}, {"w", "task_wait", `{}`}}, func(f *fixture, id string) {
		if _, err := f.reg.Confirm(t.Context(), local, f.reg.Pending(id)[0].ID, false); err != nil {
			t.Fatal(err)
		}
	})
	checkUsableAfterRestart(t, f, id)
	if body := string(f.ai.requests()[1]); !strings.Contains(body, "已经执行") || !strings.Contains(body, "中断") {
		t.Error("已确认的结果要留着，中断的那次要说明没有拿到结果")
	}
}

// 最后一张卡片恰好在「决定暂停」和「标成空闲」之间处理完，而用户刚点过停止：不自动接着跑，但结果要交回去、
// 能点「继续回复」，不能停在「有卡片待确认」却没有卡片可点。
func TestStopThenLastCardDuringPause(t *testing.T) {
	f := newFixture(t)
	id := f.open(local)
	f.ai.queue(toolReply("", call{"p", "t_localw", `{}`}), textReply("接着做"))
	if err := f.as.Send(local, id, "改一下", false); err != nil {
		t.Fatal(err)
	}
	if v := f.wait(id, nil); !v.Waiting {
		t.Fatal("应在等确认卡片")
	}
	sess := f.as.sessions[id]
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	sess.mu.Lock()
	sess.busy = true
	w := sess.Wait
	sess.Wait = nil // 开头的收尾不处理它，收尾之前再放回去，正好落在那个空当里
	sess.mu.Unlock()
	f.as.turn(ctx, local, sess, func(context.Context) bool {
		sess.mu.Lock()
		sess.Wait = w
		sess.mu.Unlock()
		if _, err := f.reg.Confirm(t.Context(), local, f.reg.Pending(id)[0].ID, false); err != nil {
			t.Error(err)
		}
		return false
	})
	if v := f.wait(id, nil); v.Waiting || !v.NeedReply || len(f.ai.requests()) != 1 {
		t.Fatalf("点过停止不能自动接着跑，应停在「继续回复」：waiting=%v needReply=%v 请求 %d 次", v.Waiting, v.NeedReply, len(f.ai.requests()))
	}
	if err := f.as.Continue(local, id); err != nil {
		t.Fatal(err)
	}
	if v := f.wait(id, nil); v.Items[len(v.Items)-1].Text != "接着做" {
		t.Fatalf("继续回复应接上：%s", dump(v))
	}
}

// 拒绝理由写得长时，密钥不能先被截成半截再脱敏。
func TestLongRejectReasonKeepsSecretsHidden(t *testing.T) {
	f := newFixture(t)
	id := f.open(local)
	f.ai.queue(toolReply("", call{"p", "t_localw", `{}`}), textReply("好"))
	if err := f.as.Send(local, id, "改一下", false); err != nil {
		t.Fatal(err)
	}
	f.wait(id, nil)
	if err := f.reg.Reject(local, f.reg.Pending(id)[0].ID, strings.Repeat("不", 188)+aiSecret); err != nil {
		t.Fatal(err)
	}
	f.wait(id, nil)
	if body := string(f.ai.requests()[1]); strings.Contains(body, aiSecret[:8]) || !strings.Contains(body, "不***") {
		t.Error("跨过原来 200 字上限的密钥应整串遮住")
	}
}
