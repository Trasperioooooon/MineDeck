package tunnel

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"minedeck/internal/msg"
)

// 失败记录可以从卡片重试，但不能绕过切换，和原隧道同时启动。
func TestPendingSwitchCannotStartSeparately(t *testing.T) {
	m, x := switchFixture(t)
	if err := x.Abort(); err != nil {
		t.Fatal(err)
	}
	m = NewManager()
	useSelfAsFrpc(t, lineConnected)
	writeFile(t, filepath.Join(frpcDir("openfrp"), "test-frpc.exe"), fakeFrpcExe())
	t.Cleanup(m.StopAll)
	id := m.List()[2].ID
	on := true
	for _, change := range []func() error{
		func() error { return m.SetAutoStart(id, true) },
		func() error { return m.BindActive(id, "s", &on) },
		func() error { return m.PatchOpt(id, Patch{AutoStart: &on}, UpdateOpts{}) },
	} {
		if err := change(); err == nil {
			t.Error("待重试的隧道不能直接开启跟随")
		}
	}
	if err := m.Start(id); err == nil {
		t.Error("不能跳过原隧道的切换收尾直接启动")
	}
	if m.List()[2].Running || m.List()[2].AutoStart || NewManager().List()[2].AutoStart {
		t.Error("不能落盘或直接拉起待重试的隧道")
	}
	m.mu.Lock()
	m.get(id).AutoStart = true // 旧配置中可能已经打开了跟随。
	m.mu.Unlock()
	if slices.Contains(m.bound("s"), id) {
		t.Error("开服时不能直接启动尚未接管的隧道")
	}
}

func TestSwitchSourceDetached(t *testing.T) {
	for _, mode := range []string{"删除", "解绑", "改绑后恢复"} {
		t.Run(mode, func(t *testing.T) {
			m, x := switchFixture(t)
			if err := x.Abort(); err != nil {
				t.Fatal(err)
			}
			m = NewManager()
			list := m.List()
			source, target := list[0].ID, list[2].ID
			restore := blockSave(t)
			err := m.BindActive(source, "other", nil)
			restore()
			if err == nil || m.List()[2].SwitchFrom != source {
				t.Fatal("改绑没保存，不能丢失原来的重试关系")
			}
			if mode == "删除" {
				if err := m.Delete(source); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := m.BindActive(source, "", nil); err != nil {
					t.Fatal(err)
				}
				if mode == "改绑后恢复" {
					if err := m.BindActive(source, "s", nil); err != nil {
						t.Fatal(err)
					}
				}
			}
			m = NewManager()
			if m.get(target).SwitchFrom != "" {
				t.Error("重开后旧的重试标记仍然存在")
			}
			if mode == "改绑后恢复" {
				return
			}
			if _, err := m.Add(Tunnel{Name: "again", Provider: "custom", Bound: "s", LocalPort: 25565, RemotePort: 30090}); err != nil {
				t.Fatal(err)
			}
			list = m.List()
			end := len(list) - 1
			if _, err := m.PrepareSwitch("return", list[end-1:end], list[end], 25565, 30091, nil); err != nil {
				t.Fatalf("旧来源失效后应能重新切换：%v", err)
			}
		})
	}
}

func TestSwitchOriginalExited(t *testing.T) {
	for _, which := range []int{0, 1} {
		m, x := switchFixture(t)
		id := x.old[which].saved.ID
		delete(m.running, id)
		x.run = &runState{cmd: &exec.Cmd{}, online: true}
		m.running[x.before.ID] = x.run
		if err := x.Commit(); err != nil || !m.List()[2].Online || m.get(id).Bound != "" {
			t.Errorf("原进程退出不应阻止接管：%s %v", id, err)
		}
	}
}

func TestSwitchBindsOnlyAfterPreparation(t *testing.T) {
	tempBase(t)
	m := NewManager()
	original, err := m.Add(Tunnel{Name: "original", Provider: "custom", Bound: "s", LocalPort: 25565, RemotePort: 30001, AutoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	m.running[original.ID] = &runState{cmd: &exec.Cmd{}, online: true}
	old := m.List()
	if _, err := m.Add(openfrpTunnel("imported")); err != nil {
		t.Fatal(err)
	}
	target := m.List()[1]
	if err := m.BindActive(original.ID, "other", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := m.PrepareSwitch("changed", old, target, 25565, 0, nil); err == nil {
		t.Fatal("不应接管已改绑的隧道")
	} else if got := msg.FromError(err); got == nil || got.ID != "detail.address.changed" {
		t.Errorf("改绑应向网页返回状态变化提示：%#v", got)
	}
	if st := NewManager().List()[1]; st.Bound != "" || st.SwitchFrom != "" {
		t.Fatal("新记录不应变成额外绑定")
	}
	if err := m.BindActive(original.ID, "s", nil); err != nil {
		t.Fatal(err)
	}
	restore := blockSave(t)
	_, err = m.PrepareSwitch("blocked", old, target, 25565, 0, nil)
	restore()
	if err == nil || m.List()[1].Bound != "" {
		t.Fatal("写入失败不应留下半份绑定")
	}
	// 等平台答复期间原进程退出，配置没有变化，仍能正常发起试连。
	delete(m.running, original.ID)
	trial, err := m.PrepareSwitch("retry", old, target, 25565, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := trial.Abort(); err != nil {
		t.Fatal(err)
	}
	if st := NewManager().List()[1]; st.Bound != "s" || st.SwitchFrom != original.ID {
		t.Fatalf("绑定与重试关系应同时保存：%+v", st)
	}
}

func TestSwitchReplacesPendingRecord(t *testing.T) {
	m, x := switchFixture(t)
	if err := x.Abort(); err != nil {
		t.Fatal(err)
	}
	m = NewManager()
	other := openfrpTunnel("second")
	other.ProxyID = "52"
	if _, err := m.Add(other); err != nil {
		t.Fatal(err)
	}
	list := m.List()
	prepare := func() (*Switch, error) { return m.PrepareSwitch("replace", list[:2], list[3], 25565, 0, &list[2]) }
	restore := blockSave(t)
	_, err := prepare()
	restore()
	if err == nil || m.List()[2].SwitchFrom != list[0].ID || m.List()[3].Bound != "" {
		t.Fatal("保存失败应保留前一次重试关系")
	}
	if err := m.BindActive(list[2].ID, "other", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := prepare(); err == nil || m.List()[2].Bound != "other" {
		t.Fatal("不得替换另一窗口已改绑的记录")
	}
	// 重新从原快照准备，模拟用户没有改绑的正常切换。
	if err := m.BindActive(list[2].ID, "", nil); err != nil {
		t.Fatal(err)
	}
	list = m.List()
	retry, err := m.PrepareSwitch("first", list[:2], list[2], 25565, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := retry.Abort(); err != nil {
		t.Fatal(err)
	}
	list = m.List()
	trial, err := prepare()
	if err != nil {
		t.Fatal(err)
	}
	if err := trial.Abort(); err != nil {
		t.Fatal(err)
	}
	disk := NewManager().List()
	if len(disk) != 4 || disk[0].Bound != "s" || !disk[0].AutoStart || disk[2].SwitchFrom != "" || disk[2].Bound != "" || disk[2].AutoStart || disk[3].Bound != "s" || disk[3].SwitchFrom != disk[0].ID {
		t.Fatalf("只保留本次目标的重试关系，不删除前一条：%+v", disk)
	}
}

func TestSwitchClearsStaleSourceOnLoad(t *testing.T) {
	m, x := switchFixture(t)
	if err := x.Abort(); err != nil {
		t.Fatal(err)
	}
	// 模拟早先版本留下的记录，磁盘中原自建隧道已被移除。
	raw, err := encodeTunnels(m.seq, m.tunnels[1:])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ListFile(), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	m = NewManager()
	if old := m.get(x.before.ID); old == nil || old.SwitchFrom != "" {
		t.Fatal("失效的来源必须在加载时清除")
	}
}
