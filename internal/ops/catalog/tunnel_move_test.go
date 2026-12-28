package catalog

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"minedeck/internal/frpacct"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
	"minedeck/internal/tunnel"
)

type fakeMoveEnv struct {
	mu              sync.Mutex
	seq             int
	tunnels         map[string]tunnel.Status
	connected       map[string]bool
	platformDeleted []string
	localDeleted    []string
	startOutcome    map[string]string // "online" | "exit" | "hang"
	startErr        error
	deletePlatErr   error
	startedWaitCh   chan string
}

func newFakeMoveEnv() *fakeMoveEnv {
	return &fakeMoveEnv{
		tunnels:       map[string]tunnel.Status{},
		connected:     map[string]bool{frpacct.OpenFrp: true, frpacct.NatFrp: true},
		startOutcome:  map[string]string{},
		startedWaitCh: make(chan string, 8),
	}
}

func (f *fakeMoveEnv) LoadErr() error { return nil }

func (f *fakeMoveEnv) List() []tunnel.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]tunnel.Status, 0, len(f.tunnels))
	for _, st := range f.tunnels {
		out = append(out, st)
	}
	return out
}

func (f *fakeMoveEnv) Start(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return f.startErr
	}
	st, ok := f.tunnels[id]
	if !ok {
		return errors.New("隧道不存在")
	}
	outcome := f.startOutcome[id]
	if outcome == "" {
		outcome = "online"
	}
	switch outcome {
	case "online":
		st.Running = true
		st.Online = true
		if st.PublicAddr == "" {
			st.PublicAddr = fmt.Sprintf("node-%d.example.com:30001", st.NodeID)
		}
	case "exit":
		st.Running = false
		st.Online = false
		st.LastError = "认证失败或节点离线"
	case "hang":
		st.Running = true
		st.Online = false
	}
	f.tunnels[id] = st
	select {
	case f.startedWaitCh <- id:
	default:
	}
	return nil
}

func (f *fakeMoveEnv) Stop(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if st, ok := f.tunnels[id]; ok {
		st.Running = false
		st.Online = false
		f.tunnels[id] = st
	}
	return nil
}

func (f *fakeMoveEnv) CheckDelete(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if st, ok := f.tunnels[id]; ok && st.Running {
		return errors.New("请先停止隧道再删除")
	}
	return nil
}

func (f *fakeMoveEnv) Delete(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if st, ok := f.tunnels[id]; ok && st.Running {
		return errors.New("请先停止隧道再删除")
	}
	delete(f.tunnels, id)
	f.localDeleted = append(f.localDeleted, id)
	return nil
}

func (f *fakeMoveEnv) BindActive(id, bound string, autoStart *bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	st, ok := f.tunnels[id]
	if !ok {
		return errors.New("隧道不存在")
	}
	st.Bound = bound
	if autoStart != nil {
		st.AutoStart = *autoStart
	}
	f.tunnels[id] = st
	return nil
}

func (f *fakeMoveEnv) PlatformStatus(provider string) frpacct.PlatformStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := "none"
	if f.connected[provider] {
		st = "connected"
	}
	return frpacct.PlatformStatus{State: st}
}

func (f *fakeMoveEnv) CreateTunnel(_ context.Context, r frpacct.CreateRequest) (tunnel.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	id := fmt.Sprintf("new%d", f.seq)
	st := tunnel.Status{
		Tunnel: tunnel.Tunnel{
			ID:         id,
			Provider:   r.Provider,
			Name:       fmt.Sprintf("%s-%d", r.Provider, r.Node),
			ProxyID:    fmt.Sprintf("%d", 1000+f.seq),
			Bound:      r.Bound,
			Purpose:    r.Purpose,
			NodeID:     r.Node,
			PublicAddr: fmt.Sprintf("%s-n%d.example.com:25565", r.Provider, r.Node),
		},
	}
	f.tunnels[id] = st
	return st, nil
}

func (f *fakeMoveEnv) ImportTunnel(_ context.Context, r frpacct.ImportRequest) (tunnel.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	id := fmt.Sprintf("imp%d", f.seq)
	st := tunnel.Status{
		Tunnel: tunnel.Tunnel{
			ID:         id,
			Provider:   r.Provider,
			Name:       "导入-" + r.ProxyID,
			ProxyID:    r.ProxyID,
			Bound:      r.Bound,
			Purpose:    r.Purpose,
			PublicAddr: fmt.Sprintf("%s-p%s.example.com:25565", r.Provider, r.ProxyID),
		},
	}
	f.tunnels[id] = st
	return st, nil
}

func (f *fakeMoveEnv) DeleteWithPlatform(_ context.Context, id string) (frpacct.DeleteResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if st, ok := f.tunnels[id]; ok && st.Running {
		return frpacct.DeleteResult{}, errors.New("请先停止隧道再删除")
	}
	if f.deletePlatErr != nil {
		return frpacct.DeleteResult{}, f.deletePlatErr
	}
	delete(f.tunnels, id)
	f.platformDeleted = append(f.platformDeleted, id)
	return frpacct.DeleteResult{Platform: "deleted"}, nil
}

func waitTaskEnded(t *testing.T, mgr *tasks.Manager, id string) tasks.Snapshot {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		snap := mgr.Get(id).Snapshot()
		// 任务先标成结束、紧接着才放开「正在迁移」的占用：等它也放开，不然下一条用例开同名的服务器会撞上（12-22 CI 上碰到过）
		tunnelMoveMu.Lock()
		held := len(tunnelMovingKeys)
		tunnelMoveMu.Unlock()
		if snap.Ended && held == 0 {
			return snap
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等待任务 %s 结束超时", id)
	return tasks.Snapshot{}
}

func TestStage4TunnelMoveScenarios(t *testing.T) {
	_, mgr := newCatalogMgr(t)
	c := &cat{Env: Env{Mgr: mgr, Port: 27333}}
	fast := tunnelMoveTiming{
		pollEvery:     10 * time.Millisecond,
		onlineTimeout: 500 * time.Millisecond,
		stopTimeout:   200 * time.Millisecond,
	}

	// 1. 同平台换节点：新隧道上线后删旧平台隧道，并继承绑定与 AutoStart
	t.Run("same-platform-move", func(t *testing.T) {
		env := newFakeMoveEnv()
		env.tunnels["old1"] = tunnel.Status{
			Tunnel:  tunnel.Tunnel{ID: "old1", Provider: frpacct.OpenFrp, Name: "旧节点", ProxyID: "101", Bound: "生存服", AutoStart: true, Purpose: tunnel.PurposeGame},
			Running: true,
			Online:  true,
		}
		res, err := c.startTunnelMove(tunnelMoveArgs{ID: "old1", Provider: "openfrp", Node: 42}, env, env, fast)
		if err != nil {
			t.Fatal(err)
		}
		snap := waitTaskEnded(t, mgr.Tasks, res["taskId"].(string))
		if snap.Err != "" || snap.Kind != "tunnel-move" || snap.Inst != "生存服" {
			t.Fatalf("任务应成功: %+v", snap)
		}
		if _, exists := env.tunnels["old1"]; exists {
			t.Fatal("旧隧道应已被删除")
		}
		if len(env.platformDeleted) != 1 || env.platformDeleted[0] != "old1" {
			t.Fatalf("旧隧道应连平台一起删除: %v", env.platformDeleted)
		}
		st := env.tunnels["new1"]
		if !st.Online || st.Bound != "生存服" || !st.AutoStart || st.NodeID != 42 {
			t.Fatalf("新隧道状态不对: %+v", st)
		}
	})

	// 2. 跨平台换平台（支持 sakura 别名）：openfrp -> natfrp
	t.Run("cross-platform-move", func(t *testing.T) {
		env := newFakeMoveEnv()
		env.tunnels["old2"] = tunnel.Status{
			Tunnel:  tunnel.Tunnel{ID: "old2", Provider: frpacct.OpenFrp, Name: "旧OF", ProxyID: "202", Bound: "生存服", AutoStart: true, Purpose: tunnel.PurposeGame},
			Running: true,
			Online:  true,
		}
		res, err := c.startTunnelMove(tunnelMoveArgs{ID: "old2", Provider: "sakura", Node: 8}, env, env, fast)
		if err != nil {
			t.Fatal(err)
		}
		snap := waitTaskEnded(t, mgr.Tasks, res["taskId"].(string))
		if snap.Err != "" {
			t.Fatalf("跨平台迁移应成功: %+v", snap)
		}
		st := env.tunnels["new1"]
		if st.Provider != frpacct.NatFrp || st.Bound != "生存服" || !st.Online {
			t.Fatalf("跨平台目标隧道状态不对: %+v", st)
		}
	})

	// 3. 自建 frps -> 平台：旧自建隧道仅删本机，不调平台删除
	t.Run("custom-to-platform", func(t *testing.T) {
		env := newFakeMoveEnv()
		env.tunnels["cus1"] = tunnel.Status{
			Tunnel:  tunnel.Tunnel{ID: "cus1", Provider: "custom", Name: "自建", ServerAddr: "frp.example.com", LocalPort: 25565, Bound: "生存服", AutoStart: false},
			Running: true,
			Online:  true,
		}
		res, err := c.startTunnelMove(tunnelMoveArgs{ID: "cus1", Provider: "openfrp", Node: 9}, env, env, fast)
		if err != nil {
			t.Fatal(err)
		}
		snap := waitTaskEnded(t, mgr.Tasks, res["taskId"].(string))
		if snap.Err != "" {
			t.Fatalf("自建迁平台应成功: %+v", snap)
		}
		if len(env.platformDeleted) != 0 || len(env.localDeleted) != 1 || env.localDeleted[0] != "cus1" {
			t.Fatalf("自建旧隧道只应本机删除: plat=%v local=%v", env.platformDeleted, env.localDeleted)
		}
	})

	// 4. 新隧道上线失败自动回滚：清理新隧道，原隧道保持在线与原绑定不动
	t.Run("rollback-preserves-old-tunnel", func(t *testing.T) {
		env := newFakeMoveEnv()
		env.tunnels["old4"] = tunnel.Status{
			Tunnel:  tunnel.Tunnel{ID: "old4", Provider: frpacct.OpenFrp, Name: "原线上隧道", ProxyID: "404", Bound: "生存服", AutoStart: true},
			Running: true,
			Online:  true,
		}
		env.startOutcome["new1"] = "exit"
		res, err := c.startTunnelMove(tunnelMoveArgs{ID: "old4", Provider: "openfrp", Node: 99}, env, env, fast)
		if err != nil {
			t.Fatal(err)
		}
		snap := waitTaskEnded(t, mgr.Tasks, res["taskId"].(string))
		if snap.Err == "" {
			t.Fatal("新隧道失败时任务应报错")
		}
		if _, exists := env.tunnels["new1"]; exists {
			t.Fatal("失败的新隧道应已被回滚清理")
		}
		if len(env.platformDeleted) != 1 || env.platformDeleted[0] != "new1" {
			t.Fatalf("新建的失败隧道应连平台清理: %v", env.platformDeleted)
		}
		old := env.tunnels["old4"]
		if !old.Online || !old.Running || old.Bound != "生存服" || !old.AutoStart {
			t.Fatalf("回滚后原隧道应完好无损: %+v", old)
		}
	})

	// 5. 第 2 步等待上线时用户取消：清理新隧道、任务标 Cancelled，原隧道不动，并测试并发迁移 409
	t.Run("cancel-and-concurrent-409", func(t *testing.T) {
		env := newFakeMoveEnv()
		env.tunnels["old5"] = tunnel.Status{
			Tunnel:  tunnel.Tunnel{ID: "old5", Provider: frpacct.OpenFrp, Name: "原隧道5", ProxyID: "505", Bound: "生存服", AutoStart: true},
			Running: true,
			Online:  true,
		}
		env.startOutcome["new1"] = "hang"
		res, err := c.startTunnelMove(tunnelMoveArgs{ID: "old5", Provider: "openfrp", Node: 12}, env, env, fast)
		if err != nil {
			t.Fatal(err)
		}
		tid := res["taskId"].(string)
		<-env.startedWaitCh

		// 迁移进行中再次提交同一隧道应回 409
		if _, err := c.startTunnelMove(tunnelMoveArgs{ID: "old5", Provider: "openfrp", Node: 13}, env, env, fast); ops.CodeOf(err) != 409 {
			t.Fatalf("并发迁移应返回 409，实际 %v", err)
		}

		if !mgr.Tasks.Cancel(tid) {
			t.Fatal("第 2 步应允许取消任务")
		}
		snap := waitTaskEnded(t, mgr.Tasks, tid)
		if !snap.Cancelled {
			t.Fatalf("取消后应标 Cancelled=true: %+v", snap)
		}
		if _, exists := env.tunnels["new1"]; exists {
			t.Fatal("取消后新隧道应被清理")
		}
		if old := env.tunnels["old5"]; !old.Online || old.Bound != "生存服" {
			t.Fatalf("取消后原隧道应保持不动: %+v", old)
		}
	})
}
