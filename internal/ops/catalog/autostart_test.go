package catalog

import (
	"context"
	"slices"
	"testing"

	"minedeck/internal/inst"
	"minedeck/internal/ops"
)

// 随 MineDeck 启动（#47，作者 12-09 定和崩溃自动重启同一档）：界面、局域网能直接改；应用内助手、MCP 只生成提案，
// 预览里写「随 MineDeck 启动：关 → 开」，人确认以后才改；游戏内 AI 改不了。服务器列表里带着 autoStart。
func TestPoliciesAutoStart(t *testing.T) {
	reg, _ := newCatalog(t)
	ctx := context.Background()
	ui := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.9"}
	asst := ops.Caller{Source: ops.SrcAssistant, Actor: "本机", Session: "s1", Local: true}
	mcp := ops.Caller{Source: ops.SrcMCP, Actor: "某个客户端", Local: true}
	game := ops.Caller{Source: ops.SrcGameChat, Actor: "Steve"}
	get := func() inst.Policies {
		t.Helper()
		p, err := reg.Do(ctx, asst, "instance.policies.get", ops.Args(`{"inst":"生存服"}`)) // 读操作 AI 直接能读
		if err != nil {
			t.Fatal(err)
		}
		return p.(inst.Policies)
	}
	listed := func() bool {
		t.Helper()
		res, err := reg.Do(ctx, lan, "instance.list", nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range res.([]instSummary) {
			if s.Name == "生存服" {
				return s.AutoStart
			}
		}
		t.Fatal("列表里没有生存服")
		return false
	}

	// AI、MCP：只生成提案，预览写出改前改后，没确认前不改
	for _, c := range []ops.Caller{mcp, asst} { // MCP 的提案不确认（作废），助手的确认
		res, err := reg.Do(ctx, c, "instance.policies.set", ops.Args(`{"inst":"生存服","autoStart":true}`))
		if err != nil {
			t.Fatalf("%s：%v", c.Source, err)
		}
		p, ok := res.(*ops.Proposal)
		if !ok {
			t.Fatalf("%s 发起的应生成提案：%T", c.Source, res)
		}
		if want := []ops.Change{{What: "随 MineDeck 启动", Before: "关", After: "开"}}; !slices.Equal(p.Plan.Changes, want) {
			t.Errorf("%s 预览：%+v", c.Source, p.Plan.Changes)
		}
		if get().AutoStart || listed() {
			t.Fatalf("%s 的提案没确认就改了", c.Source)
		}
		if c.Source == ops.SrcAssistant {
			if _, err := reg.Confirm(ctx, ui, p.ID, false); err != nil {
				t.Fatal(err)
			}
			if !get().AutoStart || !listed() {
				t.Fatal("确认以后应开着，列表里也写着")
			}
		}
	}
	// 游戏内 AI 改不了
	if _, err := reg.Do(ctx, game, "instance.policies.set", ops.Args(`{"inst":"生存服","autoStart":false}`)); ops.CodeOf(err) != 403 {
		t.Errorf("游戏内 AI 应 403：%v", err)
	}
	// 局域网登录的人能直接改（同崩溃自动重启），只改这一项
	before := get()
	if _, err := reg.Do(ctx, lan, "instance.policies.set", ops.Args(`{"inst":"生存服","autoStart":false}`)); err != nil {
		t.Fatalf("局域网应能改：%v", err)
	}
	if got := get(); got.AutoStart || got.CrashRestart != before.CrashRestart || len(got.Schedules) != len(before.Schedules) || listed() {
		t.Errorf("局域网关掉以后应只动这一项：%+v", got)
	}
	// 参数说明里有这一项（给 AI 看的工具说明）
	if reg.Op("instance.policies.set").Params.Properties["autoStart"] == nil {
		t.Error("instance.policies.set 的参数说明里应有 autoStart")
	}
}
