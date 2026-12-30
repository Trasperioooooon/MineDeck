package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"minedeck/internal/frpacct"
	"minedeck/internal/msg"
	"minedeck/internal/tasks"
	"minedeck/internal/tunnel"
)

// failingMoveEnv 让迁移过程中指定的一步失败，其余照 fakeMoveEnv。
type failingMoveEnv struct {
	*fakeMoveEnv
	voiceCreate, localDelete error
	start, bind              map[string]error
}

func (f *failingMoveEnv) CreateTunnel(ctx context.Context, r frpacct.CreateRequest) (tunnel.Status, error) {
	if r.Purpose == tunnel.PurposeVoice && f.voiceCreate != nil {
		return tunnel.Status{}, f.voiceCreate
	}
	return f.fakeMoveEnv.CreateTunnel(ctx, r)
}

func (f *failingMoveEnv) Delete(id string) error {
	if f.localDelete != nil {
		return f.localDelete
	}
	return f.fakeMoveEnv.Delete(id)
}

func (f *failingMoveEnv) Start(id string) error {
	if err := f.start[id]; err != nil {
		return err
	}
	return f.fakeMoveEnv.Start(id)
}

func (f *failingMoveEnv) BindActive(id, bound string, autoStart *bool) error {
	if err := f.bind[id]; err != nil {
		return err
	}
	return f.fakeMoveEnv.BindActive(id, bound, autoStart)
}

// 联机页的主键跟着步骤名走，完成后显示告警。两处都要带消息，中文原文不变。
func TestTunnelMoveMessages(t *testing.T) {
	_, mgr := newCatalogMgr(t)
	c := &cat{Env: Env{Mgr: mgr, Port: 27333}}
	fast := tunnelMoveTiming{pollEvery: 5 * time.Millisecond, onlineTimeout: 100 * time.Millisecond, stopTimeout: 50 * time.Millisecond}
	known := msg.Errorf("test.cause", nil, "平台没有回应")
	const serverTitle = "迁移「生存服」的隧道到 "

	for _, tc := range []struct {
		name     string
		provider string // 原隧道的平台
		unbound  bool   // 原隧道没有绑定服务器
		voice    bool
		args     tunnelMoveArgs
		fail     func(*failingMoveEnv)

		title, titleID string
		steps, stepIDs []string
		kind           string
		warn, warnIDs  [2]string // 标题、说明
		cause          string    // 说明里的 error 参数，消息写编号
	}{
		{name: "创建", provider: frpacct.OpenFrp, args: tunnelMoveArgs{Provider: "openfrp", Node: 4},
			title: serverTitle + "OpenFrp", titleID: "detail.move.serverTitle",
			steps: []string{"创建新隧道", "启动并验证连接", "切换并清理旧隧道"}, stepIDs: []string{"detail.move.create", "detail.move.verify", "detail.move.switch"}},
		{name: "导入，未绑定服务器", provider: "custom", unbound: true, args: tunnelMoveArgs{Provider: "sakura", ProxyID: "77", LocalPort: 25565},
			title: "迁移隧道「旧隧道」到 樱花穿透", titleID: "detail.move.title",
			steps: []string{"导入已有隧道", "启动并验证连接", "切换并清理旧隧道"}, stepIDs: []string{"detail.move.import", "detail.move.verify", "detail.move.switch"}},
		{name: "原平台没删掉", provider: frpacct.OpenFrp, args: tunnelMoveArgs{Provider: "openfrp", Node: 4},
			fail:  func(f *failingMoveEnv) { f.deletePlatErr = known },
			title: serverTitle + "OpenFrp", titleID: "detail.move.serverTitle", kind: "old-platform-kept",
			warn:    [2]string{"旧隧道已从本机移除，但未能从原平台删除", "新隧道已接管并在线；原平台上的旧隧道「旧隧道」请稍后在服务商后台手动清理（原因：平台没有回应）"},
			warnIDs: [2]string{"detail.move.platformKept", "detail.move.platformKeptHelp"}, cause: "test.cause"},
		{name: "本机记录没删掉", provider: "custom", args: tunnelMoveArgs{Provider: "openfrp", Node: 4},
			fail:  func(f *failingMoveEnv) { f.localDelete = errors.New("disk full") },
			title: serverTitle + "OpenFrp", titleID: "detail.move.serverTitle", kind: "old-local-kept",
			warn:    [2]string{"未能移除旧隧道的本机记录", "新隧道已接管，请稍后手动删除旧隧道「旧隧道」（disk full）"},
			warnIDs: [2]string{"detail.move.localKept", "detail.move.localKeptHelp"}, cause: "disk full"},
		{name: "语音没建成", provider: frpacct.OpenFrp, voice: true, args: tunnelMoveArgs{Provider: "openfrp", Node: 4, MoveVoice: true, VoiceNode: 4},
			fail:  func(f *failingMoveEnv) { f.voiceCreate = known },
			title: serverTitle + "OpenFrp", titleID: "detail.move.serverTitle",
			steps:   []string{"创建新隧道", "启动并验证连接", "切换并清理旧隧道", "迁移语音隧道"},
			stepIDs: []string{"detail.move.create", "detail.move.verify", "detail.move.switch", "detail.move.voice"}, kind: "voice-move-failed",
			warn:    [2]string{"游戏隧道已迁移成功，但语音隧道迁移失败", "原语音隧道「旧语音」保持不变：平台没有回应"},
			warnIDs: [2]string{"detail.move.voiceFailed", "detail.move.voiceKept"}, cause: "test.cause"},
		{name: "语音没启动", provider: frpacct.OpenFrp, voice: true, args: tunnelMoveArgs{Provider: "openfrp", Node: 4, MoveVoice: true, VoiceNode: 4},
			fail:  func(f *failingMoveEnv) { f.start["new2"] = known },
			title: serverTitle + "OpenFrp", titleID: "detail.move.serverTitle", kind: "voice-move-failed",
			warn:    [2]string{"游戏隧道已迁移成功，但语音隧道启动失败", "原语音隧道「旧语音」保持不变：平台没有回应"},
			warnIDs: [2]string{"detail.move.voiceStart", "detail.move.voiceKept"}, cause: "test.cause"},
		{name: "语音没连上", provider: frpacct.OpenFrp, voice: true, args: tunnelMoveArgs{Provider: "openfrp", Node: 4, MoveVoice: true, VoiceNode: 4},
			fail:  func(f *failingMoveEnv) { f.startOutcome["new2"] = "hang" },
			title: serverTitle + "OpenFrp", titleID: "detail.move.serverTitle", kind: "voice-move-failed",
			warn:    [2]string{"游戏隧道已迁移成功，但语音隧道未能上线", "原语音隧道「旧语音」保持不变：等待新隧道连接超时"},
			warnIDs: [2]string{"detail.move.voiceOffline", "detail.move.voiceKept"}, cause: "detail.move.timeout"},
		{name: "语音没绑上", provider: frpacct.OpenFrp, voice: true, args: tunnelMoveArgs{Provider: "openfrp", Node: 4, MoveVoice: true, VoiceNode: 4},
			fail:  func(f *failingMoveEnv) { f.bind["new2"] = known },
			title: serverTitle + "OpenFrp", titleID: "detail.move.serverTitle", kind: "voice-move-failed",
			warn: [2]string{"新语音隧道已上线，但未能绑定到服务器", "平台没有回应"}, warnIDs: [2]string{"detail.move.voiceBind", "test.cause"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := &failingMoveEnv{fakeMoveEnv: newFakeMoveEnv(), start: map[string]error{}, bind: map[string]error{}}
			bound := "生存服"
			if tc.unbound {
				bound = ""
			}
			env.tunnels["old"] = tunnel.Status{Tunnel: tunnel.Tunnel{ID: "old", Provider: tc.provider, Name: "旧隧道", Bound: bound, LocalPort: 25565, Purpose: tunnel.PurposeGame}, Running: true, Online: true}
			if tc.voice {
				env.tunnels["voice"] = tunnel.Status{Tunnel: tunnel.Tunnel{ID: "voice", Provider: tc.provider, Name: "旧语音", Bound: bound, LocalPort: 24454, Purpose: tunnel.PurposeVoice}, Running: true, Online: true}
			}
			if tc.fail != nil {
				tc.fail(env)
			}
			tc.args.ID = "old"
			res, err := c.startTunnelMove(tc.args, env, env, fast)
			if err != nil {
				t.Fatal(err)
			}
			id := res["taskId"].(string)
			plain := waitTaskEnded(t, mgr.Tasks, id)
			web := mgr.Tasks.Get(id).WebSnapshot()
			if plain.Err != "" || plain.Kind != "tunnel-move" || plain.Inst != bound {
				t.Fatalf("任务应成功：%+v", plain)
			}
			if b, _ := json.Marshal(plain); strings.Contains(string(b), "Msg") {
				t.Fatalf("普通快照混入消息：%s", b)
			}
			if plain.Title != tc.title || web.TitleMsg == nil || web.TitleMsg.ID != tc.titleID {
				t.Errorf("标题 %q，消息 %#v", plain.Title, web.TitleMsg)
			}
			if tc.steps != nil {
				var names, ids []string
				for _, s := range web.Steps {
					names, ids = append(names, s.Name), append(ids, s.NameMsg.ID)
				}
				if !slices.Equal(names, tc.steps) || !slices.Equal(ids, tc.stepIDs) {
					t.Errorf("步骤 %q，消息 %q", names, ids)
				}
			}
			if tc.kind == "" {
				if len(web.Warnings) > 0 {
					t.Errorf("不应有告警：%+v", web.Warnings)
				}
				return
			}
			checkMoveWarning(t, web.Warnings, tc.kind, tc.warn, tc.warnIDs, tc.cause)
		})
	}
}

func checkMoveWarning(t *testing.T, warnings []tasks.Warning, kind string, text, ids [2]string, cause string) {
	t.Helper()
	if len(warnings) != 1 {
		t.Fatalf("告警应为一条：%+v", warnings)
	}
	w := warnings[0]
	if w.Kind != kind || w.Title != text[0] || w.Note != text[1] {
		t.Errorf("告警原文：%s %q %q", w.Kind, w.Title, w.Note)
	}
	if w.TitleMsg == nil || w.TitleMsg.ID != ids[0] || w.NoteMsg == nil || w.NoteMsg.ID != ids[1] {
		t.Fatalf("告警的消息：%#v %#v", w.TitleMsg, w.NoteMsg)
	}
	if cause == "" {
		return
	}
	got, _ := w.NoteMsg.Args["error"].(string)
	if m, ok := w.NoteMsg.Args["error"].(*msg.Message); ok {
		got = m.ID
	}
	if got != cause {
		t.Errorf("告警的原因为 %#v，应为 %s", w.NoteMsg.Args["error"], cause)
	}
}
