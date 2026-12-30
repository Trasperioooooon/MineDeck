package catalog

import (
	"context"
	"errors"
	"fmt"

	"minedeck/internal/frpacct"
	"minedeck/internal/msg"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
	"minedeck/internal/tunnel"
)

type switchArgs struct {
	ID         string `json:"id"`
	Inst       string `json:"inst"`
	Provider   string `json:"provider"`
	TargetID   string `json:"targetId"`
	ReplaceID  string `json:"replaceId"`
	Node       int    `json:"node"`
	ProxyID    string `json:"proxyId"`
	PublicGame bool   `json:"publicGame"`
	RemotePort int    `json:"remotePort"`
}

func (c *cat) registerTunnelSwitchOp() {
	c.reg.Register(&ops.Op{
		Name: "tunnel.switch", Title: "切换游戏隧道", Level: ops.HumanOnly,
		Desc: "在自建 frps 和平台之间切换。新映射上线后才停止并解绑原隧道，不删除平台记录。返回后台任务编号 taskId。",
		Params: ops.Object(map[string]*ops.Schema{
			"id":         ops.String("原游戏隧道编号").Len(1, 64),
			"inst":       ops.String("原绑定实例名").Len(1, 100),
			"provider":   ops.String("目标服务商").OneOf("custom", "openfrp", "natfrp"),
			"targetId":   ops.String("重试时使用的目标隧道编号").Len(0, 64),
			"replaceId":  ops.String("改选节点或平台时，之前未接管的目标隧道编号").Len(0, 64),
			"node":       ops.Integer("新建隧道的节点编号").Range(0, 1<<31-1),
			"proxyId":    ops.String("从平台导入的隧道编号").Len(0, 20),
			"publicGame": ops.Boolean("樱花穿透公开招人"),
			"remotePort": ops.Integer("自建 frps 的公网端口").Range(0, 65535),
		}, "id", "inst", "provider"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[switchArgs](a)
			if err != nil {
				return nil, err
			}
			return c.startSwitch(caller, p)
		},
	})
}

type switchPlan struct {
	switchArgs
	old     []tunnel.Status
	next    *tunnel.Status
	replace *tunnel.Status
	voice   *tunnel.Status
	port    int
}

func planSwitch(list []tunnel.Status, p switchArgs) (*switchPlan, error) {
	changed := ops.Errorf(409, "无法确定原隧道的绑定关系，已拒绝切换，请刷新后重试")
	old, ok := findTunnelStatus(list, p.ID)
	toCustom := p.Provider == "custom"
	if !ok || old.Bound != p.Inst || p.Inst == "" || old.IsVoice() || old.SwitchFrom != "" || old.SwitchTask != "" || toCustom == (old.Provider == "custom") {
		return nil, changed
	}
	plan := &switchPlan{switchArgs: p, old: []tunnel.Status{old}}
	for _, st := range list {
		if st.Bound != p.Inst || st.ID == old.ID {
			continue
		}
		if !st.IsVoice() {
			// 切换失败后可以另选节点。只有页面明确指定的那次失败才可被替换。
			if !toCustom && st.ID == p.ReplaceID && st.SwitchFrom == old.ID && !st.Running && st.SwitchTask == "" {
				plan.replace = &st
				continue
			}
			// 只复用页面明确选中的记录，不能根据旧页面重复创建或替换另一窗口的新绑定。
			if st.ID != p.TargetID || st.Provider != p.Provider || plan.next != nil || st.Running || st.SwitchTask != "" {
				return nil, changed
			}
			if !toCustom && st.SwitchFrom != old.ID {
				return nil, changed
			}
			plan.next = &st
			continue
		}
		if st.Provider == old.Provider {
			// 单独填写服务端或使用另一公网端口的语音隧道不随游戏隧道解绑。
			if !toCustom && (!old.UsesGlobalFrps() || !st.UsesGlobalFrps() || st.RemotePort != old.RemotePort) {
				continue
			}
			plan.old = append(plan.old, st)
		} else if toCustom && st.UsesGlobalFrps() && plan.voice == nil {
			plan.voice = &st
		}
	}
	if p.ReplaceID != "" && (plan.replace == nil || p.TargetID != "") {
		return nil, changed
	}
	if plan.next != nil && (p.Node != 0 || p.ProxyID != "") {
		return nil, changed
	}
	if p.TargetID != "" && plan.next == nil {
		return nil, changed
	}
	switch {
	case toCustom:
		if p.RemotePort < 1 || p.RemotePort > 65535 || p.Node != 0 || p.ProxyID != "" {
			return nil, ops.Errorf(400, "公网端口需在 1–65535 之间")
		}
	case normalizeMoveProvider(p.Provider) == "":
		return nil, ops.Errorf(400, "未知服务商: %s", p.Provider)
	case plan.next == nil && (p.Node > 0) == (p.ProxyID != ""):
		return nil, ops.Errorf(400, "请选择目标节点")
	}
	return plan, nil
}

func (c *cat) startSwitch(caller ops.Caller, p switchArgs) (map[string]any, error) {
	// 只有切到平台才需要操作平台账户。局域网会话可以像手动增改一样切到自建 frps。
	if p.Provider != "custom" && !caller.Local && !caller.RemoteAdmin {
		return nil, ops.Errorf(403, "%s", accountLocalMsg)
	}
	if c.Tun == nil || c.Mgr == nil || c.Accounts == nil {
		return nil, ops.Errorf(500, "隧道或实例服务尚未就绪")
	}
	if err := c.Tun.LoadErr(); err != nil {
		return nil, ops.Wrap(503, err)
	}
	release, ok := acquireMoveKeys("inst:"+p.Inst, "tun:"+p.ID)
	if !ok {
		return nil, ops.Errorf(409, "当前隧道或服务器正在切换隧道，请等待完成")
	}
	plan, err := planSwitch(c.Tun.List(), p)
	if err == nil {
		plan.port, err = c.resolveMovePort(caller.Local, plan.old[0], tunnel.PurposeGame, 0)
	}
	if err == nil && !caller.Local {
		if p.Provider == "custom" {
			// 与手动增改相同，复用记录时在改写端口前核对原有地址。
			ip := ""
			if plan.next != nil {
				ip = plan.next.LocalIP
			}
			err = checkNonLocalTunnelTarget(c, caller, p.Provider, "", ip, plan.port, tunnel.PurposeGame, false)
		} else if e := c.checkNonLocalAllowedTunnelPort(plan.port, tunnel.PurposeGame); e != nil {
			err = ops.Wrap(403, e)
		}
	}
	if err != nil {
		release()
		return nil, err
	}
	task, ctx := c.newSwitchTask(plan)
	go func() {
		defer release()
		task.StartStep(0)
		c.runSwitch(ctx, caller, task, plan)
	}()
	return map[string]any{"taskId": task.ID()}, nil
}

func (c *cat) newSwitchTask(plan *switchPlan) (*tasks.Task, context.Context) {
	first := "createTunnel"
	if plan.next != nil {
		first = "startTunnel"
	} else if plan.ProxyID != "" {
		first = "importTunnel"
	}
	return c.newTunnelMoveTask(plan.old[0], plan.Provider, []string{first, "verifyTunnel", "switchTunnel"})
}

func (c *cat) switchTarget(ctx context.Context, caller ops.Caller, p *switchPlan) (tunnel.Status, error) {
	if p.next != nil {
		return *p.next, nil
	}
	if p.Provider == "custom" {
		added, err := c.Tun.Add(tunnel.Tunnel{Provider: "custom", Name: freeTunnelName(p.Inst, "-frps", c.Tun.List()), LocalPort: p.port, RemotePort: p.RemotePort, Purpose: tunnel.PurposeGame, Proto: "tcp"})
		if err != nil {
			return tunnel.Status{}, err
		}
		return tunnel.Status{Tunnel: *added}, nil
	}
	var check func(int) error
	if !caller.Local {
		check = c.nonLocalPortChecker(tunnel.PurposeGame)
	}
	if p.ProxyID != "" {
		return c.Accounts.ImportTunnel(ctx, frpacct.ImportRequest{Provider: p.Provider, ProxyID: p.ProxyID, LocalPort: p.port, Purpose: tunnel.PurposeGame, NonLocal: !caller.Local, CheckAllowedPort: check})
	}
	return c.Accounts.CreateTunnel(ctx, frpacct.CreateRequest{Provider: p.Provider, Node: p.Node, LocalPort: p.port, Purpose: tunnel.PurposeGame, NameHint: p.Inst, PublicGame: p.PublicGame, NonLocal: !caller.Local, CheckAllowedPort: check})
}

func (c *cat) runSwitch(ctx context.Context, caller ops.Caller, t *tasks.Task, p *switchPlan) {
	next, err := c.switchTarget(ctx, caller, p)
	if err != nil {
		err = fmt.Errorf("准备新隧道失败，已保留原隧道：%w", err)
	} else {
		err = c.switchGame(ctx, caller, t, p, next)
	}
	if err == nil {
		return
	}
	// 失败和取消可能同时发生。先关闭取消入口，再决定是否保留本次目标供重试。
	if !t.BeginCommit() {
		var pending *frpacct.OnPlatformError
		if errors.As(err, &pending) {
			// 平台可能已创建，但本机没有可安全删除的记录。
			t.MarkCleanupFailed()
		} else if p.next == nil && next.ID != "" && !t.Snapshot().CleanupFailed {
			created := p.Provider != "custom" && p.ProxyID == ""
			if cleanup := deleteMoveTarget(c.Tun, c.Accounts, next.ID, created); cleanup != nil {
				t.MarkCleanupFailed()
				err = errors.Join(err, cleanup)
			}
		}
		if !t.Snapshot().CleanupFailed {
			t.EndCancelled(errors.New("已取消切换，原隧道保持不变"))
			return
		}
	}
	t.Fail(err)
}

func (c *cat) switchGame(ctx context.Context, caller ops.Caller, t *tasks.Task, p *switchPlan, next tunnel.Status) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// 平台答复可能晚于改绑或停服。新记录必须和本次重试关系一起绑定。
	trial, err := c.Tun.PrepareSwitch(t.ID(), p.old, next, p.port, p.RemotePort, p.replace)
	if err != nil {
		return err
	}
	next.Bound = p.Inst
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if next.Provider == "custom" {
			next.LocalPort = p.port
		}
		return c.checkNonLocalTunnelRunTarget(ctx, caller, next)
	}
	online, err := trySwitch(ctx, t, c.Tun, next.ID, trial, check, defaultMoveTiming)
	if err != nil {
		return err
	}
	pending := trial.PendingStops()
	for _, name := range pending {
		t.AddWarning(tasks.Warning{Kind: "switch-cleanup", Title: "新隧道已启用，但原隧道清理未完成", Note: fmt.Sprintf("新隧道已接管并在线，原隧道「%s」未能自动停止或清理，请稍后手动处理", name)})
	}
	if len(p.old) > 1 && len(pending) == 0 {
		addUnboundVoiceWarning(t, p.Provider)
	}
	if p.voice != nil && next.UsesGlobalFrps() && !p.voice.Running && p.voice.RemotePort == next.RemotePort {
		if err := c.resumeSwitchVoice(ctx, caller, p, t.ID()); err != nil {
			t.AddWarning(tasks.Warning{Kind: "voice-move-failed", TitleMsg: msg.New("detail.address.voiceStartFailed", nil, "自建 frps 隧道已启动，但语音隧道未能一起启动"), Note: err.Error(), NoteMsg: msg.FromError(err)})
		}
	}
	t.Finish(online.PublicAddr)
	return nil
}

func addUnboundVoiceWarning(t *tasks.Task, provider string) {
	note := msg.New("detail.address.customVoiceStopped", nil, "原自建 frps 的语音隧道已停止并解除绑定，如需语音请在此处重新开启。")
	if provider == "custom" {
		note = msg.New("detail.address.voiceUnbound", nil, "原平台语音隧道已停止并解除本机绑定，如需语音请在下方重新开启")
	}
	t.AddWarning(tasks.Warning{Kind: "voice-unbound", TitleMsg: note})
}

type switchTrial interface {
	Start() error
	Commit() error
	Abort() error
}

func trySwitch(ctx context.Context, t *tasks.Task, tun moveTunnelStore, id string, trial switchTrial, check func() error, timing tunnelMoveTiming) (online tunnel.Status, err error) {
	defer func() {
		if err != nil {
			if cleanup := trial.Abort(); cleanup != nil {
				t.MarkCleanupFailed()
				err = errors.Join(err, cleanup)
			}
		}
	}()
	if err = check(); err != nil {
		return online, err
	}
	t.StartStep(1)
	if err = trial.Start(); err != nil {
		return online, fmt.Errorf("新隧道启动失败，已保留原隧道：%w", err)
	}
	online, err = waitTunnelOnline(ctx, tun, id, timing)
	if err != nil {
		if cause := msg.FromError(err); cause != nil {
			return online, msg.Wrapf(cause, "新隧道未能上线，已保留原隧道：%w", err)
		}
		return online, fmt.Errorf("新隧道未能上线，已保留原隧道：%w", err)
	}
	if !t.BeginCommit() {
		return online, context.Canceled
	}
	t.StartStep(2)
	return online, trial.Commit()
}

// 游戏已经切换。只恢复与自建游戏隧道共用端口、当前未运行的语音隧道。
func (c *cat) resumeSwitchVoice(ctx context.Context, caller ops.Caller, p *switchPlan, taskID string) error {
	v := *p.voice
	if err := c.checkNonLocalTunnelRunTarget(ctx, caller, v); err != nil {
		return err
	}
	if err := c.Tun.ResumeSwitchVoice(taskID, v, p.RemotePort); err != nil {
		return err
	}
	if v.RemotePort == p.RemotePort && c.Music != nil {
		_, _ = c.Music.ApplyVoiceHost(p.Inst)
	}
	return nil
}
