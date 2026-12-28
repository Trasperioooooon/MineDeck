package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"minedeck/internal/ops"
)

// 操作还在执行时先处理同批的另一张卡片，原订阅应与重新读取的会话一起结束等待。
func checkOtherDecision(t *testing.T, f *fixture, id, other string, v *View) {
	t.Helper()
	second := tool(v, other)
	if second == nil || second.Status != "pending" || second.Proposal == nil {
		t.Fatalf("另一项仍应可以处理：%s", dump(v))
	}
	_, events, cancel, err := f.as.Subscribe(local, id)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	pid := second.Proposal.ID
	switch other {
	case "file_read":
		_, err = f.as.DecideFileRead(local, id, pid, "reject")
	case "ui_guide":
		err = f.as.DecideGuide(local, id, pid, "skip")
	default:
		err = f.reg.Reject(local, pid, "跳过")
	}
	if err != nil {
		t.Fatal(err)
	}
	get, err := f.as.Get(local, id)
	if err != nil || get.Waiting || get.Busy || len(f.ai.requests()) != 1 {
		t.Fatalf("只剩执行中的操作时不能继续回复或保持待确认：%v %s", err, dump(get))
	}
	// 操作由测试阻塞，卡片处理函数返回前已把变更写入订阅通道。
	for len(events) > 0 {
		var e struct {
			Type    string `json:"type"`
			Waiting *bool  `json:"waiting"`
		}
		if err := json.Unmarshal(<-events, &e); err != nil {
			t.Fatal(err)
		}
		if e.Type == "state" && e.Waiting != nil && !*e.Waiting {
			return
		}
	}
	t.Fatal("原订阅没有收到待确认状态解除的通知")
}

func runningCalls(t *testing.T, other string) (*fixture, []call) {
	t.Helper()
	calls := []call{{"a", "t_delayed", "{}"}}
	if other == "file_read" {
		f, _, home, _ := newFileReadFixture(t)
		const name = "sample.log"
		if err := os.WriteFile(filepath.Join(home, name), []byte("测试日志"), 0o600); err != nil {
			t.Fatal(err)
		}
		args := js(map[string]string{"path": filepath.Join("<用户目录>", name), "reason": "核对日志"})
		return f, append(calls, call{"b", other, args})
	}
	if other == "ui_guide" {
		calls = append(calls, guideCall)
	} else if other != "" {
		calls = append(calls, call{"b", other, "{}"})
	}
	return newFixture(t), calls
}

func TestConfirmedProposalRunningAcrossRefresh(t *testing.T) {
	others := []string{"", "t_localw", "ui_guide"}
	if runtime.GOOS != "linux" { // Linux 无界面版不提供本机文件确认卡
		others = append(others, "file_read")
	}
	for _, other := range others {
		name := "单项成功"
		if other != "" {
			name = "同批_" + other
		}
		t.Run(name, func(t *testing.T) {
			f, calls := runningCalls(t, other)
			multiple := len(calls) > 1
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
				checkOtherDecision(t, f, id, other, snap)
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

// 操作里 panic 时 net/http 会接住，进程照跑。会话要得到「执行失败」的结局，不能一直停在「正在执行」。
func TestConfirmPanicReleasesSession(t *testing.T) {
	f := newFixture(t)
	f.reg.Register(&ops.Op{Name: "t.boom", Title: "会崩的操作", Level: ops.Write,
		Run: func(context.Context, ops.Caller, ops.Args) (any, error) { panic("坏了") }})
	id := f.open(local)
	f.ai.queue(toolReply("", call{"a", "t_boom", "{}"}), textReply("没有做成"), textReply("好"))
	if err := f.as.Send(local, id, "做", false); err != nil {
		t.Fatal(err)
	}
	pid := tool(f.wait(id, nil), "t_boom").Proposal.ID
	func() {
		defer func() {
			if recover() == nil {
				t.Error("panic 应照旧交给上层")
			}
		}()
		_, _ = f.reg.Confirm(context.Background(), local, pid, false)
	}()
	v := f.wait(id, nil)
	if got := tool(v, "t_boom"); got.Status != "failed" || v.Waiting {
		t.Fatalf("应记为执行失败：%s", dump(v))
	}
	if err := f.as.Send(local, id, "下一条", false); err != nil {
		t.Fatalf("会话应能继续：%v", err)
	}
	f.wait(id, nil)
}
