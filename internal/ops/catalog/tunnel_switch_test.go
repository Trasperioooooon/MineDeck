package catalog

import (
	"errors"
	"strings"
	"testing"
	"time"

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
