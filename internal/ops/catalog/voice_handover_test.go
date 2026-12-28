package catalog

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/tunnel"
)

type failingVoiceStore struct {
	*fakeVoiceEnv
	reject string
}

var errVoiceHandover = errors.New("模拟语音隧道切换失败")

func (f *failingVoiceStore) Start(id string) error {
	if f.reject == "start-"+id {
		return errVoiceHandover
	}
	return f.fakeVoiceEnv.Start(id)
}

func (f *failingVoiceStore) Stop(id string) error {
	if f.reject == "stop-"+id {
		return errVoiceHandover
	}
	if err := f.fakeVoiceEnv.Stop(id); err != nil {
		return err
	}
	if id == "a" && f.reject == "during-stop" {
		return f.fakeVoiceEnv.BindActive("a", "别的服", nil)
	}
	return nil
}

func (f *failingVoiceStore) BindActive(id, bound string, auto *bool) error {
	if bound == "" && f.reject == "unbind-"+id {
		return errVoiceHandover
	}
	if id == "a" && bound == "" && f.reject == "rebind" {
		if err := f.fakeVoiceEnv.BindActive("b", "别的服", nil); err != nil {
			return err
		}
	}
	return f.fakeVoiceEnv.BindActive(id, bound, auto)
}

func TestVoiceHandoverRestoresOldTunnels(t *testing.T) {
	for _, reject := range []string{"start-p1", "stop-b", "unbind-b", "unbind-c"} {
		t.Run(reject, func(t *testing.T) {
			const name = "生存服"
			game := tunnel.Status{Tunnel: tunnel.Tunnel{ID: "game", Provider: "openfrp", Name: name, Bound: name, NodeID: 42, Purpose: tunnel.PurposeGame}}
			old := func(id string, running, follow bool) tunnel.Status {
				return tunnel.Status{Tunnel: tunnel.Tunnel{ID: id, Provider: "custom", Name: id, Bound: name, AutoStart: follow, Purpose: tunnel.PurposeVoice}, Running: running}
			}
			env := newFakeVoiceEnv(game, old("a", true, true), old("b", true, false), old("c", false, true))
			before := env.List()
			c, _ := voiceCat(t, env)
			res, err := c.startVoiceSetup(voiceSetupArgs{Inst: name}, &failingVoiceStore{env, reject}, env)
			if err != nil {
				t.Fatal(err)
			}
			snap := waitTaskEnded(t, c.Mgr.Tasks, res["taskId"].(string))
			if !strings.Contains(snap.Err, errVoiceHandover.Error()) || snap.Steps[2].Status == "done" {
				t.Fatalf("切换失败后仍然继续：%+v", snap)
			}
			after := env.List()
			if len(after) != len(before)+1 || !slices.Equal(before, after[:len(before)]) {
				t.Fatalf("原有语音隧道的运行、绑定或跟随改变了：%+v", after)
			}
			if reject == "start-p1" && len(env.stopped) > 0 {
				t.Fatalf("新隧道启动失败时不应停止旧隧道：%v", env.stopped)
			}
			if st := after[len(before)]; st.Running || st.ID != "p1" || st.Bound != name {
				t.Fatalf("本次启动的新隧道应停止并保留记录供重试：%+v", st)
			}
			// 失败后再来复用已创建的目标，不能再占用一个平台名额。
			res, err = c.startVoiceSetup(voiceSetupArgs{Inst: name}, env, env)
			if err != nil {
				t.Fatal(err)
			}
			if retry := waitTaskEnded(t, c.Mgr.Tasks, res["taskId"].(string)); retry.Err != "" || len(env.created) != 1 {
				t.Fatalf("重试没有复用新隧道：%+v", retry)
			}
			if slices.ContainsFunc(snap.Log, func(l string) bool { return strings.Contains(l, "已停止并解除绑定") }) {
				t.Fatalf("回滚后仍报告解绑成功：%v", snap.Log)
			}
		})
	}
}

func TestVoiceHandoverSkipsReboundTunnel(t *testing.T) {
	const name = "生存服"
	game := tunnel.Status{Tunnel: tunnel.Tunnel{ID: "game", Provider: "openfrp", Bound: name, Purpose: tunnel.PurposeGame, NodeID: 42}}
	voice := func(id, provider string) tunnel.Status {
		return tunnel.Status{Tunnel: tunnel.Tunnel{ID: id, Name: id, Provider: provider, Bound: name, Purpose: tunnel.PurposeVoice}, Running: true}
	}
	env := newFakeVoiceEnv(game, voice("a", "custom"), voice("b", "custom"), voice("current", "openfrp"))
	c, _ := voiceCat(t, env)
	res, err := c.startVoiceSetup(voiceSetupArgs{Inst: name}, &failingVoiceStore{env, "rebind"}, env)
	if err != nil {
		t.Fatal(err)
	}
	snap := waitTaskEnded(t, c.Mgr.Tasks, res["taskId"].(string))
	list := env.List()
	if snap.Err == "" || !slices.Equal(env.stopped, []string{"a"}) || !list[1].Running || list[1].Bound != name ||
		!list[2].Running || list[2].Bound != "别的服" || !list[3].Running {
		t.Fatalf("应恢复第一条，保留改绑的第二条及此前已启动的目标：%+v，停过 %v", list, env.stopped)
	}
}

func TestVoiceHandoverPreservesBindingChangedDuringStop(t *testing.T) {
	const name = "生存服"
	env := newFakeVoiceEnv(
		tunnel.Status{Tunnel: tunnel.Tunnel{ID: "game", Provider: "openfrp", Bound: name, Purpose: tunnel.PurposeGame, NodeID: 42}},
		tunnel.Status{Tunnel: tunnel.Tunnel{ID: "a", Name: "a", Provider: "custom", Bound: name, Purpose: tunnel.PurposeVoice}, Running: true},
	)
	c, _ := voiceCat(t, env)
	res, err := c.startVoiceSetup(voiceSetupArgs{Inst: name}, &failingVoiceStore{env, "during-stop"}, env)
	if err != nil {
		t.Fatal(err)
	}
	snap := waitTaskEnded(t, c.Mgr.Tasks, res["taskId"].(string))
	list := env.List()
	if snap.Err == "" || list[1].Bound != "别的服" || list[2].Running {
		t.Fatalf("停止期间的新绑定被覆盖或本次启动的隧道未停止：%+v", list)
	}
}
