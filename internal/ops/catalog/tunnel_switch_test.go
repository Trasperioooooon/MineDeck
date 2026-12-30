package catalog

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"minedeck/internal/frpacct"
	"minedeck/internal/ops"
	"minedeck/internal/tunnel"
)

func TestSwitchPlanPreservesIndependentVoice(t *testing.T) {
	game := tunnel.Status{Tunnel: tunnel.Tunnel{ID: "game", Provider: "custom", Bound: "s", RemotePort: 30001}}
	voice := func(id, server string, port int) tunnel.Status {
		return tunnel.Status{Tunnel: tunnel.Tunnel{ID: id, Provider: "custom", Bound: "s", Purpose: tunnel.PurposeVoice, ServerAddr: server, RemotePort: port}}
	}
	base := []tunnel.Status{game, voice("independent", "voice.example.com", 30001), voice("other-port", "", 30002), voice("linked", "", 30001)}
	p := switchArgs{ID: "game", Inst: "s", Provider: "openfrp", Node: 12}
	plan, err := planSwitch(base, p)
	if err != nil || len(plan.old) != 2 || plan.old[1].ID != "linked" {
		t.Fatalf("只应解绑同一服务端和公网端口的语音：%v %+v", err, plan)
	}
	base[0].ServerAddr = "own.example.com"
	plan, err = planSwitch(base, p)
	if err != nil || len(plan.old) != 1 {
		t.Fatalf("旧自建服务端不能带走全局语音：%v %+v", err, plan)
	}
	base[0] = game
	next := tunnel.Status{Tunnel: tunnel.Tunnel{ID: "ready", Provider: "openfrp", Bound: "s", SwitchFrom: "game"}}
	list := append(base, next)
	if _, err := planSwitch(list, p); ops.CodeOf(err) != 409 {
		t.Fatal("不能重复新建")
	}
	p.TargetID, p.Node = "ready", 0
	if plan, err = planSwitch(list, p); err != nil || plan.next == nil || plan.next.ID != "ready" {
		t.Fatal("刷新后应复用待切换记录", err)
	}
	list[len(list)-1].SwitchFrom = "other"
	if _, err = planSwitch(list, p); ops.CodeOf(err) != 409 {
		t.Fatal("不能替换另一条来源隧道")
	}
	p.Inst = "other"
	if _, err = planSwitch(list, p); ops.CodeOf(err) != 409 {
		t.Fatal("不能使用已改绑的原隧道")
	}
}

type trialTest struct {
	*fakeMoveEnv
	committed, aborted bool
}

func (x *trialTest) Start() error  { return x.fakeMoveEnv.Start("target") }
func (x *trialTest) Commit() error { x.committed = true; return nil }
func (x *trialTest) Abort() error  { x.aborted = true; return x.Stop("target") }

func TestSwitchWaitsForCurrentConnection(t *testing.T) {
	_, mgr := newCatalogMgr(t)
	for _, mode := range []string{"上线", "认证失败", "超时", "取消", "权限复查失败"} {
		t.Run(mode, func(t *testing.T) {
			x := &trialTest{fakeMoveEnv: newFakeMoveEnv()}
			x.tunnels["target"] = tunnel.Status{Tunnel: tunnel.Tunnel{ID: "target", PublicAddr: "last.example.com:25000"}, SwitchTask: "test"}
			x.startOutcome["target"] = "hang"
			task, ctx := mgr.Tasks.New("test", []string{"prepare", "connect", "commit"})
			task.EnableCancel()
			check := func() error {
				if mode == "权限复查失败" {
					return errors.New("refused")
				}
				return nil
			}
			timing := tunnelMoveTiming{pollEvery: time.Millisecond, onlineTimeout: 5 * time.Second}
			if mode == "超时" {
				timing.onlineTimeout = 80 * time.Millisecond
			}
			done := make(chan error, 1)
			go func() { _, err := trySwitch(ctx, task, x.fakeMoveEnv, "target", x, check, timing); done <- err }()
			if mode != "权限复查失败" {
				select {
				case <-x.startedWaitCh:
				case <-time.After(3 * time.Second):
					t.Fatal("没有启动试连")
				}
				if mode == "取消" {
					mgr.Tasks.Cancel(task.ID())
				}
				x.mu.Lock()
				st := x.tunnels["target"]
				if mode == "上线" {
					st.Online = true
				}
				if mode == "认证失败" {
					st.LastError = "login failed"
				}
				x.tunnels["target"] = st
				x.mu.Unlock()
			}
			err := <-done
			if mode == "上线" {
				if err != nil || !x.committed || x.aborted {
					t.Fatalf("上线后应提交：%v", err)
				}
				task.Finish("ok")
			} else {
				if err == nil || x.committed || !x.aborted || x.tunnels["target"].Running {
					t.Fatalf("不能凭历史地址或启动成功交接：%v", err)
				}
				if mode == "权限复查失败" && len(x.startedWaitCh) > 0 {
					t.Error("权限复查失败不应启动")
				}
				task.Fail(err)
			}
		})
	}
}

func TestSwitchEndpointRejectsStaleAndOverlappingRequests(t *testing.T) {
	reg, _ := newCatalogMgr(t)
	args := ops.ArgsOf(map[string]any{"id": "missing", "inst": "生存服", "provider": "custom", "remotePort": 30001})
	ui := ops.Caller{Source: ops.SrcUI, Local: true}
	if _, err := reg.Do(t.Context(), ui, "tunnel.switch", args); ops.CodeOf(err) != 409 {
		t.Fatalf("旧绑定应拒绝：%v", err)
	}
	release, ok := acquireMoveKeys("inst:生存服")
	if !ok {
		t.Fatal("实例已有任务")
	}
	defer release()
	if _, err := reg.Do(t.Context(), ui, "tunnel.switch", args); ops.CodeOf(err) != 409 || !strings.Contains(err.Error(), "等待完成") {
		t.Fatalf("同一实例操作应互斥：%v", err)
	}
}

func TestPendingSwitchCannotMoveSeparately(t *testing.T) {
	_, mgr := newCatalogMgr(t)
	c := &cat{Env: Env{Mgr: mgr, Port: 27333}}
	env := newFakeMoveEnv()
	env.tunnels["pending"] = tunnel.Status{Tunnel: tunnel.Tunnel{ID: "pending", Provider: "openfrp", Bound: "生存服", SwitchFrom: "custom", Purpose: tunnel.PurposeGame, ProxyID: "102"}}
	env.tunnels["custom"] = tunnel.Status{Tunnel: tunnel.Tunnel{ID: "custom", Provider: "custom", Bound: "生存服", Purpose: tunnel.PurposeGame}, Running: true}
	if task, err := c.startTunnelMove(tunnelMoveArgs{ID: "pending", Provider: "openfrp", Node: 32}, env, env, tunnelMoveTiming{pollEvery: time.Millisecond, onlineTimeout: time.Second, stopTimeout: time.Second}); ops.CodeOf(err) != 409 {
		if task != nil {
			waitTaskEnded(t, mgr.Tasks, task["taskId"].(string))
		}
		t.Errorf("待重试记录不能作为已接管平台隧道单独迁移：%v", err)
	}
}

func TestSwitchSelectsNewNodeAfterFailure(t *testing.T) {
	original := tunnel.Status{Tunnel: tunnel.Tunnel{ID: "original", Bound: "s", Provider: "custom", Purpose: tunnel.PurposeGame}}
	pending := tunnel.Status{Tunnel: tunnel.Tunnel{ID: "pending", Bound: "s", Provider: "openfrp", SwitchFrom: original.ID, Purpose: tunnel.PurposeGame}}
	list := []tunnel.Status{pending, original}
	p := switchArgs{ID: original.ID, Inst: "s", Node: 5, Provider: "natfrp", ReplaceID: pending.ID}
	plan, err := planSwitch(list, p)
	if err != nil || plan.replace == nil || plan.replace.ID != pending.ID || plan.next != nil || len(plan.old) != 1 || plan.old[0].ID != original.ID {
		t.Fatal("应从原自建隧道发起改选", err)
	}
	if game, _, _ := voiceTunnelsOf(list, "s"); game == nil || game.ID != original.ID {
		t.Fatal("待重试的隧道不能成为新语音的目标")
	}
	p.ReplaceID = "other"
	if _, err := planSwitch(list, p); ops.CodeOf(err) != 409 {
		t.Fatal("拒绝替换其他目标", err)
	}
	p.ReplaceID = pending.ID
	list[0].Running = true
	if _, err := planSwitch(list, p); ops.CodeOf(err) != 409 {
		t.Fatal("运行中的目标不能被替换", err)
	}
}

func TestSwitchTargetBeforeBinding(t *testing.T) {
	for _, mode := range []string{"新建", "导入"} {
		t.Run(mode, func(t *testing.T) {
			_, mgr := newCatalogMgr(t)
			tun := tunnel.NewManager()
			original, err := tun.Add(tunnel.Tunnel{Provider: "custom", Name: "original", Bound: "生存服", LocalPort: 25565, RemotePort: 31000})
			if err != nil {
				t.Fatal(err)
			}
			plat := &fakeSecNatFrp{tunnels: []map[string]any{{"id": 700002, "name": "existing", "type": "tcp", "node": 5, "local_ip": "localhost", "local_port": 25565, "remote": "42000"}}}
			account := frpacct.New(frpacct.Options{Keys: &acctKeys{m: map[string]string{}}, Tun: tun, HTTP: &http.Client{Transport: plat}, WebPort: 27333})
			t.Cleanup(account.Close)
			c := &cat{Env: Env{Mgr: mgr, Tun: tun, Accounts: account, Port: 27333}}
			caller := ops.Caller{Source: ops.SrcUI, Local: true}
			reg := New(c.Env)
			if _, err := reg.Do(t.Context(), caller, "account.natfrp.connect", ops.ArgsOf(map[string]string{"accessKey": acctFakeKey})); err != nil {
				t.Fatal(err)
			}
			p := switchArgs{ID: original.ID, Inst: "生存服", Provider: "natfrp", Node: 5}
			if mode == "导入" {
				p.Node = 0
				p.ProxyID = "700002"
			}
			plan, err := planSwitch(tun.List(), p)
			if err != nil {
				t.Fatal(err)
			}
			plan.port = 25565
			// 平台调用完成，尚未核对原隧道的这一刻，磁盘中的新记录不可作为普通绑定直接启动。
			next, err := c.switchTarget(t.Context(), caller, plan)
			if err != nil {
				t.Fatal(err)
			}
			if err := tun.BindActive(original.ID, "other", nil); err != nil {
				t.Fatal(err)
			}
			if _, err := tun.PrepareSwitch("late", plan.old, next, plan.port, 0, nil); err == nil {
				t.Fatal("不应覆盖另一窗口的改绑")
			}
			saved, ok := findTunnelStatus(tunnel.NewManager().List(), next.ID)
			if !ok || saved.Bound != "" || saved.SwitchFrom != "" || saved.AutoStart {
				t.Fatalf("应保留未绑定记录：%+v", saved)
			}
		})
	}
}

func TestSwitchTaskMessages(t *testing.T) {
	_, mgr := newCatalogMgr(t)
	c := &cat{Env: Env{Mgr: mgr}}
	for _, tc := range []struct {
		provider, proxy, target, first, title, warning string
	}{
		{"custom", "", "", "detail.move.create", "frps", "detail.address.voiceUnbound"},
		{"natfrp", "71", "", "detail.move.import", "樱花穿透", "detail.address.customVoiceStopped"},
		{"openfrp", "", "retry", "detail.address.start", "OpenFrp", "detail.address.customVoiceStopped"},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			old := tunnel.Status{Tunnel: tunnel.Tunnel{Bound: "生存服"}}
			plan := &switchPlan{switchArgs: switchArgs{Inst: old.Bound, Provider: tc.provider, ProxyID: tc.proxy}, old: []tunnel.Status{old}}
			if tc.target != "" {
				plan.next = &tunnel.Status{Tunnel: tunnel.Tunnel{ID: tc.target}}
			}
			task, _ := c.newSwitchTask(plan)
			addUnboundVoiceWarning(task, tc.provider)
			task.Finish("")
			snap := task.WebSnapshot()
			if snap.Kind != "tunnel-move" || snap.Inst != old.Bound || snap.TitleMsg == nil || snap.TitleMsg.ID != "detail.move.serverTitle" || snap.Title != "迁移「生存服」的隧道到 "+tc.title {
				t.Errorf("任务标题和归属：%q %q %q %#v", snap.Kind, snap.Inst, snap.Title, snap.TitleMsg)
			}
			for i, id := range []string{tc.first, "detail.move.verify", "detail.move.switch"} {
				if len(snap.Steps) <= i || snap.Steps[i].NameMsg == nil || snap.Steps[i].NameMsg.ID != id {
					t.Errorf("第 %d 步应带有 %s", i+1, id)
				}
			}
			if len(snap.Warnings) != 1 || snap.Warnings[0].TitleMsg == nil || snap.Warnings[0].TitleMsg.ID != tc.warning {
				t.Errorf("语音提示应带有 %s：%+v", tc.warning, snap.Warnings)
			}
			if task.Snapshot().TitleMsg != nil {
				t.Error("普通快照不应携带网页消息")
			}
		})
	}
}

func TestSwitchConnectionMessages(t *testing.T) {
	_, mgr := newCatalogMgr(t)
	for _, tc := range []struct{ outcome, id string }{
		{"hang", "detail.address.customTimeout"},
		{"stopped", "detail.address.customInactive"},
	} {
		t.Run(tc.outcome, func(t *testing.T) {
			x := &trialTest{fakeMoveEnv: newFakeMoveEnv()}
			x.tunnels["target"] = tunnel.Status{Tunnel: tunnel.Tunnel{ID: "target", Provider: "custom"}, SwitchTask: "test"}
			x.startOutcome["target"] = tc.outcome
			task, ctx := mgr.Tasks.New("test", []string{"prepare", "connect", "commit"})
			_, err := trySwitch(ctx, task, x.fakeMoveEnv, "target", x, func() error { return nil }, tunnelMoveTiming{pollEvery: time.Millisecond, onlineTimeout: 50 * time.Millisecond})
			if err == nil || !x.aborted {
				t.Fatal("试连应失败并回滚")
			}
			task.Fail(err)
			if got := task.WebSnapshot().ErrorMsg; got == nil || got.ID != tc.id {
				t.Errorf("试连失败应保留 %s，得到 %#v", tc.id, got)
			}
		})
	}
}
