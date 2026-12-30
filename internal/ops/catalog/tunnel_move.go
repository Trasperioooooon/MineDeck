package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"minedeck/internal/frpacct"
	"minedeck/internal/msg"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
	"minedeck/internal/tunnel"
)

type moveTunnelStore interface {
	LoadErr() error
	List() []tunnel.Status
	Start(id string) error
	Stop(id string) error
	CheckDelete(id string) error
	Delete(id string) error
	BindActive(id, bound string, autoStart *bool) error
}

type movePlatformAcct interface {
	PlatformStatus(provider string) frpacct.PlatformStatus
	CreateTunnel(ctx context.Context, r frpacct.CreateRequest) (tunnel.Status, error)
	ImportTunnel(ctx context.Context, r frpacct.ImportRequest) (tunnel.Status, error)
	DeleteWithPlatform(ctx context.Context, id string) (frpacct.DeleteResult, error)
}

type tunnelMoveTiming struct {
	pollEvery     time.Duration
	onlineTimeout time.Duration
	stopTimeout   time.Duration
}

var (
	defaultMoveTiming = tunnelMoveTiming{
		pollEvery:     150 * time.Millisecond,
		onlineTimeout: 25 * time.Second,
		stopTimeout:   5 * time.Second,
	}
	tunnelMoveMu     sync.Mutex
	tunnelMovingKeys = map[string]bool{}
)

// 平台迁移和自建 frps 切换共用任务步骤。
var moveStepMessages = map[string]*msg.Message{
	"startTunnel":  msg.New("detail.address.start", nil, "启动隧道"),
	"createTunnel": msg.New("detail.move.create", nil, "创建新隧道"),
	"importTunnel": msg.New("detail.move.import", nil, "导入已有隧道"),
	"verifyTunnel": msg.New("detail.move.verify", nil, "启动并验证连接"),
	"switchTunnel": msg.New("detail.move.switch", nil, "切换并清理旧隧道"),
	"moveVoice":    msg.New("detail.move.voice", nil, "迁移语音隧道"),
}

func normalizeMoveProvider(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "openfrp":
		return frpacct.OpenFrp
	case "natfrp", "sakura":
		return frpacct.NatFrp
	default:
		return ""
	}
}

func moveProviderTitle(p string) string { return fmt.Sprint(moveProviderArg(p)) }

func (c *cat) newTunnelMoveTask(old tunnel.Status, provider string, stepIDs []string) (*tasks.Task, context.Context) {
	steps := make([]string, 0, len(stepIDs))
	for _, id := range stepIDs {
		steps = append(steps, moveStepMessages[id].Text)
	}
	target := moveProviderArg(provider)
	title := msg.Sprintf("detail.move.title", msg.Args{"tunnelName": old.Name, "provider": target}, "迁移隧道「%s」到 %s", old.Name, target)
	if old.Bound != "" {
		title = msg.Sprintf("detail.move.serverTitle", msg.Args{"name": old.Bound, "provider": target}, "迁移「%s」的隧道到 %s", old.Bound, target)
	}

	t, ctx := c.Mgr.Tasks.NewWithInfo(title.Text, steps, tasks.Info{
		TitleMsg: title, StepMessages: moveStepMessages,
		Kind: "tunnel-move", Inst: old.Bound, StepIDs: stepIDs,
	})
	t.EnableCancel()
	return t, ctx
}

// moveProviderArg 樱花穿透在外语界面另有名称，作为嵌套消息传。
// 首页的任务列表也显示标题，那里只加载 detail 词包，编号要取自这个包。
func moveProviderArg(p string) any {
	if p == "custom" {
		return "frps"
	}
	if p == frpacct.OpenFrp {
		return "OpenFrp"
	}
	return msg.New("detail.address.sakura", nil, "樱花穿透")
}

func findTunnelStatus(list []tunnel.Status, id string) (tunnel.Status, bool) {
	for _, st := range list {
		if st.ID == id {
			return st, true
		}
	}
	return tunnel.Status{}, false
}

func acquireMoveKeys(keys ...string) (func(), bool) {
	tunnelMoveMu.Lock()
	defer tunnelMoveMu.Unlock()
	for _, k := range keys {
		if k != "" && tunnelMovingKeys[k] {
			return nil, false
		}
	}
	for _, k := range keys {
		if k != "" {
			tunnelMovingKeys[k] = true
		}
	}
	return func() {
		tunnelMoveMu.Lock()
		for _, k := range keys {
			if k != "" {
				delete(tunnelMovingKeys, k)
			}
		}
		tunnelMoveMu.Unlock()
	}, true
}

type tunnelMoveArgs struct {
	ID                  string `json:"id"`
	Provider            string `json:"provider"`
	Mode                string `json:"mode"` // create（默认）| import
	Node                int    `json:"node"`
	ProxyID             string `json:"proxyId"`
	LocalPort           int    `json:"localPort"`
	NameHint            string `json:"nameHint"`
	PublicGame          bool   `json:"publicGame"`
	DeleteOldOnPlatform *bool  `json:"deleteOldOnPlatform"`
	MoveVoice           bool   `json:"moveVoice"`
	VoiceNode           int    `json:"voiceNode"`
	VoiceProxyID        string `json:"voiceProxyId"`
}

func (c *cat) registerTunnelMoveOp() {
	c.reg.Register(&ops.Op{
		Name:             "tunnel.move",
		Title:            "迁移隧道节点或平台",
		Level:            ops.HumanOnly,
		LocalOnly:        true,
		AllowRemoteAdmin: true,
		LocalMsg:         accountLocalMsg,
		Desc: "原子换节点或换平台：在保留旧隧道运行与绑定的前提下先创建/导入新隧道并验证连上，成功后再停止清理旧隧道并无中断切换绑定；" +
			"中途失败或取消则自动清理新隧道，原隧道保持不变。返回后台任务编号 taskId。",
		Params: ops.Object(map[string]*ops.Schema{
			"id":                  ops.String("要迁移的本机隧道编号").Len(1, 64),
			"provider":            ops.String("目标平台：openfrp 或 natfrp（支持 sakura 别名）").Len(1, 32),
			"mode":                ops.String("迁移方式：create 新建（默认）或 import 导入平台已有隧道").OneOf("", "create", "import"),
			"node":                ops.Integer("mode=create 时的目标节点 ID").Range(0, 1<<31-1),
			"proxyId":             ops.String("mode=import 时的平台隧道 ID").Len(0, 32),
			"localPort":           ops.Integer("本地端口（未绑定实例或需显式覆盖时填写）").Range(0, 65535),
			"nameHint":            ops.String("新建隧道名提示（可选）").Len(0, 64),
			"publicGame":          ops.Boolean("樱花穿透：公开招人的服务器"),
			"deleteOldOnPlatform": ops.Boolean("切换成功后是否同时删除原平台上的旧隧道（默认 true）"),
			"moveVoice":           ops.Boolean("是否同步迁移同一服务器绑定的语音隧道"),
			"voiceNode":           ops.Integer("同步迁移语音隧道时的目标节点 ID").Range(0, 1<<31-1),
			"voiceProxyId":        ops.String("同步迁移语音隧道时的平台隧道 ID").Len(0, 32),
		}, "id", "provider"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[tunnelMoveArgs](a)
			if err != nil {
				return nil, err
			}
			return c.startTunnelMoveWithCaller(caller, p, c.Tun, c.Accounts, defaultMoveTiming)
		},
	})
}

func (c *cat) startTunnelMove(p tunnelMoveArgs, tun moveTunnelStore, acct movePlatformAcct, timing tunnelMoveTiming) (map[string]any, error) {
	return c.startTunnelMoveWithCaller(ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}, p, tun, acct, timing)
}

func (c *cat) startTunnelMoveWithCaller(caller ops.Caller, p tunnelMoveArgs, tun moveTunnelStore, acct movePlatformAcct, timing tunnelMoveTiming) (map[string]any, error) {
	if tun == nil || acct == nil || c.Mgr == nil {
		return nil, ops.Errorf(500, "隧道或实例服务尚未就绪")
	}
	if err := tun.LoadErr(); err != nil {
		return nil, ops.Wrap(503, err)
	}
	provider := normalizeMoveProvider(p.Provider)
	if provider == "" {
		return nil, ops.Errorf(400, "不支持的目标平台：%s（仅支持 openfrp、natfrp）", p.Provider)
	}
	mode := strings.ToLower(strings.TrimSpace(p.Mode))
	if mode == "" {
		if strings.TrimSpace(p.ProxyID) != "" {
			mode = "import"
		} else {
			mode = "create"
		}
	}
	switch mode {
	case "create":
		if p.Node <= 0 {
			return nil, ops.Errorf(400, "请选择目标节点")
		}
	case "import":
		if strings.TrimSpace(p.ProxyID) == "" {
			return nil, ops.Errorf(400, "请选择要导入的平台隧道")
		}
	default:
		return nil, ops.Errorf(400, "未知的迁移方式：%s", p.Mode)
	}

	list := tun.List()
	old, ok := findTunnelStatus(list, p.ID)
	if !ok {
		return nil, ops.Errorf(404, "隧道不存在：%s", p.ID)
	}
	if old.SwitchFrom != "" {
		return nil, ops.Wrap(409, tunnel.ErrSwitchPending)
	}
	if acct.PlatformStatus(provider).State != "connected" {
		return nil, ops.Errorf(409, "%s 账户未连接，请先连接账户", moveProviderTitle(provider))
	}

	purpose := old.Purpose
	if purpose == "" {
		purpose = tunnel.PurposeGame
	}
	localPort, err := c.resolveMovePort(caller.Local, old, purpose, p.LocalPort)
	if err != nil {
		return nil, err
	}
	if !caller.Local {
		if err := c.checkNonLocalAllowedTunnelPort(localPort, purpose); err != nil {
			return nil, ops.Errorf(403, "%s", err.Error())
		}
	}

	// 检查是否同步迁移伴随的语音隧道
	var oldVoice *tunnel.Status
	var voicePort int
	if p.MoveVoice && purpose == tunnel.PurposeGame && old.Bound != "" && (p.VoiceNode > 0 || strings.TrimSpace(p.VoiceProxyID) != "") {
		for _, st := range list {
			if st.ID != old.ID && st.Bound == old.Bound && st.Purpose == tunnel.PurposeVoice && st.Provider == old.Provider {
				cp := st
				oldVoice = &cp
				break
			}
		}
		if oldVoice != nil {
			vp, err := c.resolveMovePort(caller.Local, *oldVoice, tunnel.PurposeVoice, 0)
			if err != nil {
				return nil, err
			}
			if !caller.Local {
				if err := c.checkNonLocalAllowedTunnelPort(vp, tunnel.PurposeVoice); err != nil {
					return nil, ops.Errorf(403, "%s", err.Error())
				}
			}
			voicePort = vp
		}
	}

	lockKeys := []string{"tun:" + old.ID}
	if old.Bound != "" {
		lockKeys = append(lockKeys, "inst:"+old.Bound)
	}
	if oldVoice != nil {
		lockKeys = append(lockKeys, "tun:"+oldVoice.ID)
	}
	release, ok := acquireMoveKeys(lockKeys...)
	if !ok {
		return nil, ops.Errorf(409, "当前隧道或服务器正在进行节点迁移，请等待完成")
	}

	deleteOld := true
	if p.DeleteOldOnPlatform != nil {
		deleteOld = *p.DeleteOldOnPlatform
	}
	nameHint := strings.TrimSpace(p.NameHint)
	if nameHint == "" {
		if old.Bound != "" {
			nameHint = old.Bound
		} else {
			nameHint = old.Name
		}
	}

	stepIDs := []string{"createTunnel", "verifyTunnel", "switchTunnel"}
	if mode == "import" {
		stepIDs[0] = "importTunnel"
	}
	if oldVoice != nil {
		stepIDs = append(stepIDs, "moveVoice")
	}
	t, ctx := c.newTunnelMoveTask(old, provider, stepIDs)

	var checkMainPort, checkVoicePort func(int) error
	if !caller.Local {
		checkMainPort = c.nonLocalPortChecker(purpose)
		checkVoicePort = c.nonLocalPortChecker(tunnel.PurposeVoice)
	}
	go func() {
		defer release()
		runTunnelMoveTask(ctx, t, tun, acct, timing, moveJob{
			old:            old,
			purpose:        purpose,
			provider:       provider,
			mode:           mode,
			node:           p.Node,
			proxyID:        strings.TrimSpace(p.ProxyID),
			localPort:      localPort,
			nameHint:       nameHint,
			publicGame:     p.PublicGame,
			deleteOld:      deleteOld,
			oldVoice:       oldVoice,
			voicePort:      voicePort,
			voiceNode:      p.VoiceNode,
			voiceProxy:     strings.TrimSpace(p.VoiceProxyID),
			nonLocal:       !caller.Local,
			checkMainPort:  checkMainPort,
			checkVoicePort: checkVoicePort,
		})
	}()

	return map[string]any{"taskId": t.ID()}, nil
}

func (c *cat) resolveMovePort(local bool, old tunnel.Status, purpose string, override int) (int, error) {
	port := override
	if port <= 0 && old.Bound != "" {
		instObj, err := c.Mgr.Get(old.Bound)
		if err != nil {
			return 0, ops.Wrap(404, err)
		}
		if purpose == tunnel.PurposeVoice {
			if c.Music != nil {
				if ms, merr := c.Music.Status(old.Bound); merr == nil && ms != nil {
					vp := ms.Voice.Port
					if vp == -1 {
						port = instObj.ConnectPort()
					} else if vp > 0 {
						port = vp
					}
				}
			}
			if port <= 0 {
				port = 24454
			}
		} else {
			port = instObj.ConnectPort()
			if port <= 0 {
				port = instObj.Port()
			}
		}
	}
	if port <= 0 && old.LocalPort > 0 {
		port = old.LocalPort
	}
	if port < 1 || port > 65535 {
		return 0, ops.Errorf(400, "无法确定本地端口，请填写 1–65535 的 localPort")
	}
	if c.Port > 0 && port == c.Port {
		code := 400
		if !local && isLinuxHeadless() {
			code = 403
		}
		return 0, ops.Errorf(code, "本地端口 %d 是 MineDeck 网页端口，不能映射到公网", port)
	}
	return port, nil
}

type moveJob struct {
	old            tunnel.Status
	purpose        string
	provider       string
	mode           string
	node           int
	proxyID        string
	localPort      int
	nameHint       string
	publicGame     bool
	deleteOld      bool
	oldVoice       *tunnel.Status
	voicePort      int
	voiceNode      int
	voiceProxy     string
	nonLocal       bool
	checkMainPort  func(int) error
	checkVoicePort func(int) error
}

// 只删除本次任务创建的平台隧道。导入的隧道和自建 frps 只清理本机记录。
func deleteMoveTarget(tun moveTunnelStore, acct movePlatformAcct, id string, created bool) error {
	if !created {
		return tun.Delete(id)
	}
	_, err := acct.DeleteWithPlatform(context.Background(), id)
	if err != nil {
		// 平台清理失败时仍尝试移除本机记录，任务必须报告清理失败。
		_ = tun.Delete(id)
	}
	return err
}

func runTunnelMoveTask(ctx context.Context, t *tasks.Task, tun moveTunnelStore, acct movePlatformAcct, timing tunnelMoveTiming, job moveJob) {
	if timing.pollEvery <= 0 {
		timing.pollEvery = defaultMoveTiming.pollEvery
	}
	if timing.onlineTimeout <= 0 {
		timing.onlineTimeout = defaultMoveTiming.onlineTimeout
	}
	if timing.stopTimeout <= 0 {
		timing.stopTimeout = defaultMoveTiming.stopTimeout
	}

	// 第 1 步：创建或导入新隧道（先不绑定实例，旧隧道保持原样运行）
	t.StartStep(0)
	var created tunnel.Status
	var err error
	if job.mode == "import" {
		t.Logf("正在从 %s 导入隧道 #%s（本地端口 %d）…", moveProviderTitle(job.provider), job.proxyID, job.localPort)
		created, err = acct.ImportTunnel(ctx, frpacct.ImportRequest{
			Provider:         job.provider,
			ProxyID:          job.proxyID,
			Purpose:          job.purpose,
			Bound:            "",
			LocalPort:        job.localPort,
			NonLocal:         job.nonLocal,
			CheckAllowedPort: job.checkMainPort,
		})
	} else {
		t.Logf("正在 %s 节点 #%d 创建新隧道（本地端口 %d）…", moveProviderTitle(job.provider), job.node, job.localPort)
		created, err = acct.CreateTunnel(ctx, frpacct.CreateRequest{
			Provider:         job.provider,
			Node:             job.node,
			LocalPort:        job.localPort,
			Purpose:          job.purpose,
			Bound:            "",
			NameHint:         job.nameHint,
			PublicGame:       job.publicGame,
			NonLocal:         job.nonLocal,
			CheckAllowedPort: job.checkMainPort,
		})
	}
	if err != nil {
		if t.Cancelled() {
			t.EndCancelled(errors.New("已取消迁移，原隧道保持不变"))
			return
		}
		t.Fail(fmt.Errorf("准备新隧道失败（原隧道未受影响）：%w", err))
		return
	}
	newID := created.ID
	t.Logf("新隧道已就绪（编号 %s），原隧道「%s」保持在线", newID, job.old.Name)

	rollbackNew := func(reason string) error {
		t.Logf("正在回滚并清理新隧道 %s（原因：%s）…", newID, reason)
		stopAndWaitTunnel(tun, newID, timing)
		cerr := deleteMoveTarget(tun, acct, newID, job.mode == "create")
		if cerr != nil {
			t.Logf("清理新隧道失败：%v", cerr)
			t.MarkCleanupFailed()
			return cerr
		}
		t.Logf("已清理新隧道，原隧道「%s」保持不变", job.old.Name)
		return nil
	}

	// 第 2 步：启动新隧道并等待连上（Online）
	t.StartStep(1)
	if err := tun.Start(newID); err != nil {
		_ = rollbackNew("启动失败")
		if t.Cancelled() {
			t.EndCancelled(errors.New("已取消迁移，原隧道保持不变"))
			return
		}
		t.Fail(fmt.Errorf("新隧道启动失败（原隧道未受影响）：%w", err))
		return
	}

	onlineSt, waitErr := waitTunnelOnline(ctx, tun, newID, timing)
	if waitErr != nil {
		cerr := rollbackNew(waitErr.Error())
		if t.Cancelled() && cerr == nil {
			t.EndCancelled(errors.New("已取消迁移，原隧道保持不变"))
			return
		}
		t.Fail(fmt.Errorf("新隧道未能成功上线（原隧道未受影响）：%w", waitErr))
		return
	}
	t.Logf("新隧道已上线（公网地址：%s）", onlineSt.PublicAddr)

	// 提交边界：从这里开始切换绑定并清理旧隧道，不再接受取消
	if !t.BeginCommit() {
		cerr := rollbackNew("用户已取消")
		if cerr == nil {
			t.EndCancelled(errors.New("已取消迁移，原隧道保持不变"))
		} else {
			t.Fail(fmt.Errorf("取消迁移后清理新隧道失败：%w", cerr))
		}
		return
	}

	// 第 3 步：停止并清理旧隧道，将新隧道无中断绑定到原服务器
	t.StartStep(2)
	stopAndWaitTunnel(tun, job.old.ID, timing)

	oldIsPlatform := job.old.Provider == frpacct.OpenFrp || job.old.Provider == frpacct.NatFrp
	if oldIsPlatform && job.deleteOld {
		t.Logf("正在删除旧隧道「%s」（连同原平台记录）…", job.old.Name)
		if _, derr := acct.DeleteWithPlatform(context.Background(), job.old.ID); derr != nil {
			t.Logf("原平台删除旧隧道失败（%v），改为仅移除本机记录", derr)
			if lerr := tun.Delete(job.old.ID); lerr != nil {
				t.Logf("移除旧隧道本机记录也失败：%v", lerr)
			}
			t.AddWarning(tasks.Warning{
				Kind:     "old-platform-kept",
				TitleMsg: msg.New("detail.move.platformKept", nil, "旧隧道已从本机移除，但未能从原平台删除"),
				NoteMsg:  msg.Sprintf("detail.move.platformKeptHelp", msg.Args{"tunnelName": job.old.Name, "error": msg.Cause(derr)}, "新隧道已接管并在线；原平台上的旧隧道「%s」请稍后在服务商后台手动清理（原因：%v）", job.old.Name, derr),
			})
		}
	} else {
		t.Logf("正在移除旧隧道「%s」的本机记录…", job.old.Name)
		if lerr := tun.Delete(job.old.ID); lerr != nil {
			t.Logf("移除旧隧道本机记录失败：%v", lerr)
			t.AddWarning(tasks.Warning{
				Kind:     "old-local-kept",
				TitleMsg: msg.New("detail.move.localKept", nil, "未能移除旧隧道的本机记录"),
				NoteMsg:  msg.Sprintf("detail.move.localKeptHelp", msg.Args{"tunnelName": job.old.Name, "error": msg.Cause(lerr)}, "新隧道已接管，请稍后手动删除旧隧道「%s」（%v）", job.old.Name, lerr),
			})
		}
	}

	autoStart := job.old.AutoStart
	if err := tun.BindActive(newID, job.old.Bound, &autoStart); err != nil {
		t.Fail(fmt.Errorf("新隧道已上线，但切换服务器绑定失败：%w", err))
		return
	}
	t.Logf("已完成切换：新隧道 %s 已接管「%s」", newID, job.old.Bound)

	// 可选第 4 步：同步迁移语音隧道（失败不影响已成功切换的游戏隧道）
	if job.oldVoice != nil {
		t.StartStep(3)
		moveVoiceTunnel(t, tun, acct, timing, job)
	}

	result := onlineSt.PublicAddr
	if result == "" {
		result = newID
	}
	t.Finish(result)
}

func moveVoiceTunnel(t *tasks.Task, tun moveTunnelStore, acct movePlatformAcct, timing tunnelMoveTiming, job moveJob) {
	ov := *job.oldVoice
	vMode := "create"
	if job.voiceProxy != "" {
		vMode = "import"
	}
	var created tunnel.Status
	var err error
	if vMode == "import" {
		t.Logf("正在导入语音隧道 #%s（UDP 端口 %d）…", job.voiceProxy, job.voicePort)
		created, err = acct.ImportTunnel(context.Background(), frpacct.ImportRequest{
			Provider:         job.provider,
			ProxyID:          job.voiceProxy,
			Purpose:          tunnel.PurposeVoice,
			Bound:            "",
			LocalPort:        job.voicePort,
			NonLocal:         job.nonLocal,
			CheckAllowedPort: job.checkVoicePort,
		})
	} else {
		t.Logf("正在 %s 节点 #%d 创建语音隧道（UDP 端口 %d）…", moveProviderTitle(job.provider), job.voiceNode, job.voicePort)
		created, err = acct.CreateTunnel(context.Background(), frpacct.CreateRequest{
			Provider:         job.provider,
			Node:             job.voiceNode,
			LocalPort:        job.voicePort,
			Purpose:          tunnel.PurposeVoice,
			Bound:            "",
			NameHint:         job.nameHint,
			PublicGame:       job.publicGame,
			NonLocal:         job.nonLocal,
			CheckAllowedPort: job.checkVoicePort,
		})
	}
	if err != nil {
		t.AddWarning(tasks.Warning{
			Kind:     "voice-move-failed",
			TitleMsg: msg.New("detail.move.voiceFailed", nil, "游戏隧道已迁移成功，但语音隧道迁移失败"),
			NoteMsg:  voiceKeptMessage(ov.Name, err),
		})
		return
	}
	vNewID := created.ID
	cleanupVoice := func() {
		stopAndWaitTunnel(tun, vNewID, timing)
		if vMode == "create" {
			if _, derr := acct.DeleteWithPlatform(context.Background(), vNewID); derr != nil {
				_ = tun.Delete(vNewID)
			}
		} else {
			_ = tun.Delete(vNewID)
		}
	}
	if err := tun.Start(vNewID); err != nil {
		cleanupVoice()
		t.AddWarning(tasks.Warning{
			Kind:     "voice-move-failed",
			TitleMsg: msg.New("detail.move.voiceStart", nil, "游戏隧道已迁移成功，但语音隧道启动失败"),
			NoteMsg:  voiceKeptMessage(ov.Name, err),
		})
		return
	}
	if _, err := waitTunnelOnline(context.Background(), tun, vNewID, timing); err != nil {
		cleanupVoice()
		t.AddWarning(tasks.Warning{
			Kind:     "voice-move-failed",
			TitleMsg: msg.New("detail.move.voiceOffline", nil, "游戏隧道已迁移成功，但语音隧道未能上线"),
			NoteMsg:  voiceKeptMessage(ov.Name, err),
		})
		return
	}
	stopAndWaitTunnel(tun, ov.ID, timing)
	if (ov.Provider == frpacct.OpenFrp || ov.Provider == frpacct.NatFrp) && job.deleteOld {
		if _, derr := acct.DeleteWithPlatform(context.Background(), ov.ID); derr != nil {
			_ = tun.Delete(ov.ID)
		}
	} else {
		_ = tun.Delete(ov.ID)
	}
	vAuto := ov.AutoStart
	if err := tun.BindActive(vNewID, ov.Bound, &vAuto); err != nil {
		t.AddWarning(tasks.Warning{
			Kind:     "voice-move-failed",
			TitleMsg: msg.New("detail.move.voiceBind", nil, "新语音隧道已上线，但未能绑定到服务器"),
			Note:     err.Error(),
			NoteMsg:  msg.FromError(err),
		})
		return
	}
	t.Logf("语音隧道已同步迁移至 %s", vNewID)
}

func voiceKeptMessage(name string, err error) *msg.Message {
	return msg.Sprintf("detail.move.voiceKept", msg.Args{"tunnelName": name, "error": msg.Cause(err)}, "原语音隧道「%s」保持不变：%v", name, err)
}

func waitTunnelOnline(ctx context.Context, tun moveTunnelStore, id string, timing tunnelMoveTiming) (tunnel.Status, error) {
	deadline := time.NewTimer(timing.onlineTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(timing.pollEvery)
	defer tick.Stop()
	for {
		st, ok := findTunnelStatus(tun.List(), id)
		if !ok {
			return tunnel.Status{}, msg.Errorf("detail.move.gone", nil, "新隧道记录已消失")
		}
		if st.Running && st.Online {
			return st, nil
		}
		if st.SwitchTask != "" && st.LastError != "" {
			return tunnel.Status{}, errors.New(st.LastError)
		}
		if !st.Running && (st.SwitchTask != "" || tun.CheckDelete(id) == nil) {
			if st.LastError != "" {
				return tunnel.Status{}, errors.New(st.LastError)
			}
			if st.Provider == "custom" && st.SwitchTask != "" {
				return tunnel.Status{}, msg.Errorf("detail.address.customInactive", nil, "自建 frps 隧道未运行")
			}
			return tunnel.Status{}, msg.Errorf("detail.move.exited", nil, "frpc 进程已提前退出")
		}
		select {
		case <-ctx.Done():
			return tunnel.Status{}, ctx.Err()
		case <-deadline.C:
			if st.Provider == "custom" && st.SwitchTask != "" {
				return tunnel.Status{}, msg.Errorf("detail.address.customTimeout", nil, "等待自建 frps 连接超时")
			}
			return tunnel.Status{}, msg.Errorf("detail.move.timeout", nil, "等待新隧道连接超时")
		case <-tick.C:
		}
	}
}

func stopAndWaitTunnel(tun moveTunnelStore, id string, timing tunnelMoveTiming) {
	if tun.CheckDelete(id) == nil {
		return
	}
	_ = tun.Stop(id)
	deadline := time.Now().Add(timing.stopTimeout)
	for time.Now().Before(deadline) {
		if tun.CheckDelete(id) == nil {
			return
		}
		time.Sleep(timing.pollEvery)
	}
}

// registerStage4TunnelAutoStartOp 登记运行中可即时生效的「跟随服务器启动」开关操作（基于 tunnel.Manager.SetAutoStart）。
func (c *cat) registerStage4TunnelAutoStartOp() {
	c.reg.Register(&ops.Op{
		Name:  "tunnel.autostart.set",
		Title: "设置隧道跟随服务器启动",
		Level: ops.HumanOnly,
		Desc:  "在不停止运行中隧道的前提下修改指定隧道的「跟随服务器启动」开关并立即落盘。",
		Params: ops.Object(map[string]*ops.Schema{
			"id":        ops.String("隧道编号").Len(1, 100),
			"autoStart": ops.Boolean("是否跟随绑定的服务器一起启动"),
		}, "id", "autoStart"),
		Preview: func(ctx context.Context, caller ops.Caller, a ops.Args) (*ops.Plan, error) {
			p, err := bind[struct {
				ID        string `json:"id"`
				AutoStart bool   `json:"autoStart"`
			}](a)
			if err != nil {
				return nil, err
			}
			st, ok := findTunnelStatus(c.Tun.List(), p.ID)
			if !ok {
				return nil, ops.Errorf(404, "隧道不存在：%s", p.ID)
			}
			if p.AutoStart {
				if err := c.checkNonLocalTunnelRunTarget(ctx, caller, st); err != nil {
					return nil, err
				}
			}
			act := "关闭"
			if p.AutoStart {
				act = "开启"
			}
			return &ops.Plan{
				Summary: fmt.Sprintf("%s隧道「%s」的跟随服务器启动", act, st.Name),
			}, nil
		},
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				ID        string `json:"id"`
				AutoStart bool   `json:"autoStart"`
			}](a)
			if err != nil {
				return nil, err
			}
			if c.Tun == nil {
				return nil, ops.Errorf(500, "隧道服务未就绪")
			}
			if err := c.Tun.LoadErr(); err != nil {
				return nil, ops.Wrap(503, err)
			}
			st, ok := findTunnelStatus(c.Tun.List(), p.ID)
			if !ok {
				return nil, ops.Errorf(404, "隧道不存在：%s", p.ID)
			}
			if p.AutoStart {
				if err := c.checkNonLocalTunnelRunTarget(ctx, caller, st); err != nil {
					return nil, err
				}
			}
			auto := p.AutoStart
			if err := c.Tun.SetAutoStart(p.ID, auto); err != nil {
				return nil, ops.Wrap(500, err)
			}
			return map[string]any{"id": p.ID, "autoStart": auto}, nil
		},
	})
}
