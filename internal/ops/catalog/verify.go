package catalog

import (
	"context"
	"slices"
	"time"

	"minedeck/internal/ops"
	"minedeck/internal/portprobe"
	"minedeck/internal/tasks"
	"minedeck/internal/tunnel"
)

const maxTaskWait = 120 // 秒

func (c *cat) verifyOps() {
	c.reg.Register(&ops.Op{
		Name: "task.wait", Title: "等待后台任务结束", Level: ops.Read,
		Desc: "用返回的 taskId 作为 id。status 为 done、failed 或 cancelled 时任务才结束；失败时查看 error 和 errHint。" +
			"超时只结束本次等待，可继续等待；详细进度和日志用 task_get 查看。",
		Params: ops.Object(map[string]*ops.Schema{
			"id":   ops.String("任务编号").Len(1, 64),
			"wait": ops.Integer("最长等待秒数，默认 30 秒").Range(1, maxTaskWait),
		}, "id"),
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				ID   string `json:"id"`
				Wait int    `json:"wait"`
			}](a)
			if err != nil {
				return nil, err
			}
			task := c.Mgr.Tasks.Get(p.ID)
			if task == nil {
				return nil, ops.Errorf(404, "任务不存在")
			}
			if p.Wait < 1 {
				p.Wait = 30
			}
			timer := time.NewTimer(time.Duration(min(p.Wait, maxTaskWait)) * time.Second)
			defer timer.Stop()
			select {
			case <-ctx.Done():
			case <-task.Done():
			case <-timer.C:
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			// 计时器与结束通知可能同时到达，以同一份快照为准。长日志不随结果返回，以免挤掉报错。
			s := task.Snapshot()
			r := taskWaitResult{ID: s.ID, Ended: s.Ended, TimedOut: !s.Ended, Result: s.Result, Err: s.Err,
				ErrHint: s.ErrHint, CleanupFailed: s.CleanupFailed, Warnings: s.Warnings, PendingCount: len(s.Pending)}
			switch {
			case s.Cancelling:
				r.Status, r.Note = "cancelling", "等待超时，任务仍在清理，尚未取消完毕。"
			case !s.Ended:
				r.Status, r.Note = "running", "等待超时，任务仍在进行。"
			case s.Cancelled:
				r.Status = "cancelled"
			case s.Err != "":
				r.Status = "failed"
			default:
				r.Status = "done"
			}
			return r, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "instance.verify", Title: "验收服务器运行状态", Level: ops.Read, Params: withInst(nil),
		Desc: "检查当前状态、玩家连接端口的 TCP 监听和每条绑定隧道的 online。仅当状态为 running、确认本实例监听该端口且绑定隧道均在线时 ready 才为真。" +
			"隧道列表为空表示没有绑定隧道。此检查不代表外网玩家一定能连入。",
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[instArgs](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			if c.Tun == nil {
				return nil, ops.Errorf(503, "无法读取隧道状态")
			}
			if err := c.Tun.LoadErr(); err != nil {
				return nil, ops.Wrap(503, err)
			}
			port := i.ConnectPort()
			owners := portprobe.PortOwners(port, false)
			return verifyInstance(i.Name, i.Status(), port, i.PID(), owners, c.Tun.List()), nil
		},
	})
}

type taskWaitResult struct {
	ID            string          `json:"id"`
	Status        string          `json:"status"`
	Ended         bool            `json:"ended"`
	TimedOut      bool            `json:"timedOut"`
	Note          string          `json:"note,omitempty"`
	Result        string          `json:"result,omitempty"`
	Err           string          `json:"error,omitempty"`
	ErrHint       string          `json:"errHint,omitempty"`
	CleanupFailed bool            `json:"cleanupFailed,omitempty"`
	Warnings      []tasks.Warning `json:"warnings,omitempty"`
	PendingCount  int             `json:"pendingCount,omitempty"`
}

type verification struct {
	Inst      string        `json:"inst"`
	Status    string        `json:"status"`
	Port      int           `json:"port"`
	Listening bool          `json:"listening"`
	PortOwned bool          `json:"portOwned"`
	Tunnels   []tunnelCheck `json:"tunnels"`
	Ready     bool          `json:"ready"`
}

type tunnelCheck struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Purpose   string `json:"purpose"`
	Running   bool   `json:"running"`
	Online    bool   `json:"online"`
	LastError string `json:"lastError,omitempty"`
}

func verifyInstance(name, status string, port, pid int, owners []int, tunnels []tunnel.Status) verification {
	v := verification{Inst: name, Status: status, Port: port, Listening: len(owners) != 0,
		PortOwned: pid > 0 && slices.Contains(owners, pid), Tunnels: []tunnelCheck{}}
	v.Ready = status == "running" && v.PortOwned
	for _, t := range tunnels {
		if t.Bound != name {
			continue
		}
		// 公网地址跨次保存；进程已启动也不表示本次连接已建立。
		v.Tunnels = append(v.Tunnels, tunnelCheck{ID: t.ID, Name: t.Name, Purpose: t.Purpose,
			Running: t.Running, Online: t.Online, LastError: t.LastError})
		v.Ready = v.Ready && t.Online
	}
	return v
}
