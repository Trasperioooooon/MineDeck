package catalog

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"minedeck/internal/assistant"
	"minedeck/internal/errhint"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
	"minedeck/internal/tunnel"
)

func TestVerificationPermissions(t *testing.T) {
	reg, _ := newCatalog(t)
	for _, name := range []string{"task.wait", "instance.verify", "instance.diag.pack"} {
		for _, c := range []ops.Caller{bot, {Source: ops.SrcAssistant}, {Source: ops.SrcMCP, Local: true}} {
			if !slices.ContainsFunc(assistant.ToolOps(reg, c), func(op *ops.Op) bool {
				return op.Name == name && op.Level == ops.Read
			}) {
				t.Errorf("%s 的只读工具缺少 %s", c.Source, name)
			}
			for _, humanOnly := range []string{"task.cancel", "task.retry", "tunnel.add"} {
				if err := reg.Check(c, humanOnly); ops.CodeOf(err) != 403 {
					t.Errorf("%s 不应能调用 %s：%v", c.Source, humanOnly, err)
				}
			}
		}
		for _, src := range []ops.Source{ops.SrcGameChat, ops.SrcCompanion} {
			if _, err := reg.Do(t.Context(), ops.Caller{Source: src, Local: true}, name, nil); ops.CodeOf(err) != 403 {
				t.Errorf("%s 不应能调用 %s：%v", src, name, err)
			}
		}
	}
}

func TestTaskWaitTimeoutAndContext(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	synctest.Test(t, func(t *testing.T) {
		task, taskCtx := mgr.Tasks.New("部署", nil)
		task.EnableCancel()
		for _, args := range []string{`{}`, `{"id":"t1","wait":0}`, `{"id":"t1","wait":121}`, `{"id":"t1","wait":1.5}`} {
			if _, err := reg.Do(t.Context(), bot, "task.wait", ops.Args(args)); err == nil || ops.CodeOf(err) != 400 {
				t.Fatalf("应拒绝参数 %s：%v", args, err)
			}
		}
		if _, err := reg.Do(t.Context(), bot, "task.wait", ops.Args(`{"id":"不存在"}`)); ops.CodeOf(err) != 404 {
			t.Fatalf("不存在的任务应报错：%v", err)
		}
		wait := func(ctx context.Context, seconds int) (taskWaitResult, error) {
			args := map[string]any{"id": task.ID()}
			if seconds != 0 {
				args["wait"] = seconds
			}
			out, err := reg.Do(ctx, bot, "task.wait", ops.ArgsOf(args))
			if err != nil {
				return taskWaitResult{}, err
			}
			return out.(taskWaitResult), nil
		}
		for _, tc := range []struct{ wait, seconds int }{{1, 1}, {0, 30}, {120, 120}} {
			start := time.Now()
			r, err := wait(t.Context(), tc.wait)
			if err != nil || time.Since(start) != time.Duration(tc.seconds)*time.Second ||
				r.Status != "running" || !r.TimedOut || r.Ended || !strings.Contains(r.Note, "任务仍在进行") || taskCtx.Err() != nil {
				t.Fatalf("等待 %d 秒超时只能结束等待：%+v %v，耗时 %v", tc.seconds, r, err, time.Since(start))
			}
		}
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Second, cancel)
		start := time.Now()
		if _, err := wait(ctx, 120); !errors.Is(err, context.Canceled) || time.Since(start) != time.Second || taskCtx.Err() != nil {
			t.Fatalf("取消请求应立即结束等待，不应取消任务：%v，耗时 %v", err, time.Since(start))
		}
		if !mgr.Tasks.Cancel(task.ID()) {
			t.Fatal("等待不应消耗任务的取消权限")
		}
		if r, err := wait(t.Context(), 1); err != nil || r.Status != "cancelling" || !r.TimedOut || r.Ended {
			t.Fatalf("清理中不能报告已取消：%+v %v", r, err)
		}
		time.AfterFunc(time.Second, func() { task.EndCancelled(errors.New("已取消部署")) })
		if r, err := wait(t.Context(), 10); err != nil || !r.Ended || r.Status != "cancelled" || r.TimedOut || r.Err != "已取消部署" {
			t.Fatalf("清理完成后应返回取消结果：%+v %v", r, err)
		}
	})
}

func TestTaskWaitCompletion(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	synctest.Test(t, func(t *testing.T) {
		task, _ := mgr.Tasks.New("下载", nil)
		task.Logf("%s", strings.Repeat("冗长的过程日志", 10000))
		time.AfterFunc(time.Second, func() { task.Fail(fs.ErrPermission) })
		start := time.Now()
		for _, c := range []ops.Caller{{Source: ops.SrcMCP, Local: true}, bot} {
			out, err := reg.Do(t.Context(), c, "task.wait", ops.ArgsOf(map[string]string{"id": task.ID()}))
			if err != nil {
				t.Fatal(err)
			}
			r := out.(taskWaitResult)
			text := assistant.FormatResult(&assistant.Redactor{}, r)
			if time.Since(start) != time.Second || !r.Ended || r.TimedOut || r.Status != "failed" || r.Err == "" ||
				!strings.Contains(text, errhint.FromError(fs.ErrPermission)) || strings.Contains(text, "过程日志") {
				t.Fatalf("任务一结束就应返回失败原因和修复提示：%+v，耗时 %v", r, time.Since(start))
			}
		}
		ok, _ := mgr.Tasks.New("建服", nil)
		ok.AddWarning(tasks.Warning{Title: "部分模组未安装"})
		time.AfterFunc(time.Second, func() { ok.Finish("新服") })
		out, err := reg.Do(t.Context(), bot, "task.wait", ops.ArgsOf(map[string]string{"id": ok.ID()}))
		if err != nil {
			t.Fatal(err)
		}
		r := out.(taskWaitResult)
		if time.Since(start) != 2*time.Second || !r.Ended || r.TimedOut || r.Status != "done" || r.Result != "新服" || len(r.Warnings) != 1 {
			t.Fatalf("完成后应返回结果和告警：%+v", r)
		}
	})
}

func TestInstanceVerify(t *testing.T) {
	reg, props := newCatalog(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	if err := os.WriteFile(props, fmt.Appendf(nil, "server-port=%d\n", port), 0o644); err != nil {
		t.Fatal(err)
	}
	var r verification
	if err := do(t, reg, bot, "instance.verify", `{"inst":"生存服"}`, &r); err != nil {
		t.Fatal(err)
	}
	if r.Status != "stopped" || r.Port != port || !r.Listening || r.PortOwned || r.Ready || r.Tunnels == nil {
		t.Fatalf("其他进程的监听不能算本服已启动：%+v", r)
	}
	owners := []int{1, 2}
	if verifyInstance("服", "starting", port, 2, owners, nil).Ready ||
		verifyInstance("服", "running", port, 2, nil, nil).Ready ||
		verifyInstance("服", "running", port, 3, owners, nil).Ready {
		t.Fatal("启动中、没有监听或端口属于其他进程都不能通过验收")
	}
	tunnels := []tunnel.Status{
		{Tunnel: tunnel.Tunnel{Bound: "其他服"}},
		{Tunnel: tunnel.Tunnel{ID: "a", Bound: "服"}, Running: true, Online: true},
		{Tunnel: tunnel.Tunnel{ID: "b", Bound: "服", PublicAddr: "old.invalid"}, Running: true},
	}
	r = verifyInstance("服", "running", port, 2, owners, tunnels)
	if r.Ready || !r.PortOwned || len(r.Tunnels) != 2 || !r.Tunnels[0].Online || r.Tunnels[1].Online {
		t.Fatalf("旧地址不能代替本次连接状态：%+v", r)
	}
	tunnels[2].Online = true
	if !verifyInstance("服", "running", port, 2, owners, tunnels).Ready || !verifyInstance("服", "running", port, 2, owners, nil).Ready {
		t.Fatal("绑定隧道全部在线或未绑定隧道时应通过验收")
	}
}
