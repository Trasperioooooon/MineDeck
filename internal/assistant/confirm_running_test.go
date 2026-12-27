package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"minedeck/internal/ops"
)

func TestConfirmedProposalRunningAcrossRefresh(t *testing.T) {
	for _, multiple := range []bool{false, true} {
		t.Run(map[bool]string{false: "单项成功", true: "两项中一项失败"}[multiple], func(t *testing.T) {
			f := newFixture(t)
			started, release := make(chan struct{}), make(chan struct{})
			finish := sync.OnceFunc(func() { close(release) })
			f.reg.Register(&ops.Op{Name: "t.delayed", Title: "保存测试设置", Level: ops.Write,
				Run: func(ctx context.Context, _ ops.Caller, _ ops.Args) (any, error) {
					close(started)
					select {
					case <-release:
						if multiple {
							return nil, errors.New("模拟写入失败")
						}
						return "完成", nil
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				}})
			id := f.open(local)
			calls := []call{{"a", "t_delayed", "{}"}}
			if multiple {
				calls = append(calls, call{"b", "t_localw", "{}"})
			}
			f.ai.queue(toolReply("", calls...), textReply("已经处理。"))
			if err := f.as.Send(local, id, "修改设置", false); err != nil {
				t.Fatal(err)
			}
			v := f.wait(id, nil)
			first := tool(v, "t_delayed")
			if first == nil || first.Status != "pending" || first.Proposal == nil {
				t.Fatalf("应先等人确认：%s", dump(v))
			}
			pid := first.Proposal.ID
			_, events, cancel, err := f.as.Subscribe(local, id)
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := f.reg.Confirm(t.Context(), local, pid, false)
				done <- err
				close(done)
			}()
			defer func() { finish(); <-done }()
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("操作没有开始")
			}

			// 已打开的界面收到更新，重新订阅和普通读取也得到相同的状态。
			check := func(v *View) {
				t.Helper()
				it := tool(v, "t_delayed")
				if it == nil || it.Status != "running" || it.Proposal == nil || it.Proposal.Outcome != "" || v.Waiting != multiple {
					t.Fatalf("正在执行的操作不再等确认：%s", dump(v))
				}
			}
			snap, _, off, err := f.as.Subscribe(local, id)
			if err != nil {
				t.Fatal(err)
			}
			defer off()
			check(snap)
			get, err := f.as.Get(local, id)
			if err != nil {
				t.Fatal(err)
			}
			check(get)
			summaries, err := f.as.List(local)
			if err != nil || len(summaries) != 1 || summaries[0].Waiting != multiple {
				t.Fatalf("列表中的待确认状态：%+v %v", summaries, err)
			}
			timer := time.After(5 * time.Second)
			for found := false; !found; {
				select {
				case b := <-events:
					var e struct {
						Item *Item `json:"item"`
					}
					if err := json.Unmarshal(b, &e); err != nil {
						t.Fatal(err)
					}
					if e.Item != nil {
						for _, it := range e.Item.Tools {
							if it.ID == "a" && it.Status == "running" {
								found = true
							}
						}
					}
				case <-timer:
					t.Fatal("原订阅没有收到执行中的状态")
				}
			}
			if multiple {
				second := tool(snap, "t_localw")
				if second == nil || second.Status != "pending" {
					t.Fatal("另一项仍应可以处理")
				}
				if err := f.reg.Reject(local, second.Proposal.ID, "跳过"); err != nil {
					t.Fatal(err)
				}
			}
			if err := f.as.Continue(local, id); ops.CodeOf(err) != 409 {
				t.Fatalf("不能把执行中的操作当作过期后继续：%v", err)
			}
			if err := f.as.Send(local, id, "下一条", false); ops.CodeOf(err) != 409 {
				t.Fatalf("新消息不能作废正在执行的操作：%v", err)
			}
			if _, err := f.reg.Confirm(t.Context(), local, pid, false); ops.CodeOf(err) != 404 {
				t.Fatalf("同一操作不能重复确认：%v", err)
			}
			finish()
			if err := <-done; (err != nil) != multiple {
				t.Fatalf("执行结果不符：%v", err)
			}
			v = f.wait(id, func(v *View) bool { return len(f.ai.requests()) == 2 })
			want := "confirmed"
			if multiple {
				want = "failed"
			}
			if v.Waiting || tool(v, "t_delayed").Status != want || first.Status != "pending" {
				t.Fatalf("应收到真实结局，旧快照不变：%s", dump(v))
			}
		})
	}
}
