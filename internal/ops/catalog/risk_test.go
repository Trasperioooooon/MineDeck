package catalog

import (
	"slices"
	"strings"
	"testing"

	"minedeck/internal/inst"
	"minedeck/internal/ops"
)

func TestCommandScheduleRisk(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	reg.Log = ops.NewLog(t.TempDir())
	const op = "instance.policies.set"
	const initial = `{"inst":"生存服","addSchedules":[{"type":"command","at":"8:05","args":"say 早安"}]}`
	if _, err := reg.Do(t.Context(), human, op, ops.Args(initial)); err != nil {
		t.Fatal(err)
	}
	records, err := reg.Log.Query(ops.Query{Op: op})
	if err != nil || len(records) != 1 || records[0].Level != "D" {
		t.Fatal("人工直接添加定时命令也要按实际风险记录")
	}
	for _, tc := range []struct {
		patch string
		want  ops.Level
	}{
		{`"addSchedules":[{"type":"command","every":60,"args":"say 报时"}]`, ops.Danger},
		{`"addSchedules":[{"type":"command","at":"08:05","args":"say 早安"}]`, ops.Danger},
		{`"schedules":[{"type":"command","at":"08:05","args":"say 修改"}]`, ops.Danger},
		{`"schedules":[{"type":"command","at":"08:06","args":"say 早安"}]`, ops.Danger},
		{`"schedules":[{"type":"command","every":15,"args":"say 早安"}]`, ops.Danger},
		{`"removeSchedules":[{"type":"command","at":"8:05","args":"say 早安"}],"addSchedules":[{"type":"command","at":"07:30","args":"say 早安"}]`, ops.Danger},
		{`"schedules":[{"type":"command","at":"8:05","args":"say 早安"},{"type":"backup","every":30}]`, ops.Write},
		{`"addSchedules":[{"type":"backup","at":"09:30"},{"type":"restart","every":60}]`, ops.Write},
		{`"crashRestart":true,"autoStart":false`, ops.Write},
		{`"removeSchedules":[{"type":"command","at":"08:05","args":"say 早安"}]`, ops.Write},
	} {
		for _, src := range []ops.Source{ops.SrcAssistant, ops.SrcMCP} {
			c := ops.Caller{Source: src, Local: true}
			out, err := reg.Do(t.Context(), c, op, ops.Args(`{"inst":"生存服",`+tc.patch+`}`))
			if err != nil {
				t.Fatal(err)
			}
			p := out.(*ops.Proposal)
			if p.Level != tc.want || (p.Plan.Warning != "") != (tc.want == ops.Danger) {
				t.Errorf("%s %s：等级 %s，应为 %s", src, tc.patch, p.Level, tc.want)
			}
			if err := reg.Reject(human, p.ID, "取消"); err != nil {
				t.Fatal(err)
			}
		}
	}
	command := "say " + strings.Repeat("完整命令", 300) + "结束"
	out, err := reg.Do(t.Context(), bot, op, ops.ArgsOf(map[string]any{
		"inst": "生存服", "addSchedules": []inst.Schedule{{Type: "command", Every: 45, Args: command}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	p := out.(*ops.Proposal)
	i, _ := mgr.Get("生存服")
	if p.Level != ops.Danger || len(p.Plan.Changes) != 1 || !strings.Contains(p.Plan.Changes[0].After, "每隔 45 分钟 command："+command) {
		t.Fatal("提案应完整显示实际时间和长命令")
	}
	if _, err := reg.Confirm(t.Context(), human, p.ID, false); err == nil || len(i.PoliciesSnapshot().Schedules) != 1 {
		t.Fatal("未额外确认前不能保存命令")
	}
	if _, err := reg.Confirm(t.Context(), human, p.ID, true); err != nil || i.PoliciesSnapshot().Schedules[1].Args != command {
		t.Fatalf("额外确认后应按原命令保存：%v", err)
	}
	records, err = reg.Log.Query(ops.Query{Op: op, Limit: 2})
	if err != nil || len(records) != 2 || records[0].Level != "D" || records[1].Level != "D" || records[0].Proposal != p.ID || records[1].Proposal != p.ID {
		t.Fatal("提出和执行记录应与确认卡上的等级相同")
	}
}

func TestPolicyRiskRecheckedBeforeSave(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	old := ops.Args(`{"inst":"生存服","schedules":[{"type":"command","args":"say 早安","at":"8:05"}]}`)
	const op = "instance.policies.set"
	if _, err := reg.Do(t.Context(), human, op, old); err != nil {
		t.Fatal(err)
	}
	out, err := reg.Do(t.Context(), bot, op, old)
	if err != nil {
		t.Fatal(err)
	}
	p := out.(*ops.Proposal)
	if p.Level != ops.Write {
		t.Fatal("原有命令未变化，不应提级")
	}
	if _, err := reg.Do(t.Context(), human, op, ops.Args(`{"inst":"生存服","schedules":[]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Confirm(t.Context(), human, p.ID, false); ops.CodeOf(err) != 409 {
		t.Fatal("其他窗口已经移除命令，不能用普通确认将它加回")
	}
	ctx := ops.WithConfirmedPre(t.Context(), p.Plan.Pre)
	if _, err := reg.Op(op).Run(ctx, bot, old); ops.CodeOf(err) != 409 {
		t.Fatal("即使在最后一次复查后发生变化，也必须在保存时拦下")
	}
	i, _ := mgr.Get("生存服")
	if len(i.PoliciesSnapshot().Schedules) != 0 {
		t.Fatal("未确认的命令不能落盘")
	}
}

func TestCartStageLogAndClearApproval(t *testing.T) {
	reg, _, _, cart := newCartCatalog(t)
	reg.Log = ops.NewLog(t.TempDir())
	stage := func(op, args string) {
		t.Helper()
		if _, err := reg.Do(t.Context(), bot, op, ops.Args(args)); err != nil || len(reg.Pending("")) != 0 {
			t.Fatalf("暂存应当直接执行：%s %v", op, err)
		}
	}
	stage("modcart.add", `{"projectIds":["aaa","fapi"]}`)
	stage("modcart.remove", `{"projectId":"fapi"}`)
	records, err := reg.Log.Query(ops.Query{Op: "modcart."})
	if err != nil || len(records) != 2 || records[0].Op != "modcart.remove" || records[1].Op != "modcart.add" ||
		records[0].Level != "S" || records[1].Level != "S" || records[0].Src != ops.SrcAssistant || !records[0].OK || !records[1].OK {
		t.Fatalf("清单增减必须留下暂存记录：%+v %v", records, err)
	}
	propose := func() *ops.Proposal {
		t.Helper()
		out, err := reg.Do(t.Context(), bot, "modcart.clear", nil)
		p, ok := out.(*ops.Proposal)
		if err != nil || !ok || p.Level != ops.Write || !slices.Equal(cartIDs(cart, ""), []string{"aaa"}) {
			t.Fatal("清空不能在用户确认前执行")
		}
		return p
	}
	if err := reg.Reject(human, propose().ID, "保留"); err != nil {
		t.Fatal(err)
	}
	p := propose()
	if _, err := reg.Do(t.Context(), human, "modcart.add", ops.Args(`{"projectIds":["fapi"]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Confirm(t.Context(), human, p.ID, false); ops.CodeOf(err) != 409 {
		t.Fatal("清单变化后原提案应作废")
	}
	ctx := ops.WithConfirmedPre(t.Context(), p.Plan.Pre)
	if _, err := reg.Op(p.Op).Run(ctx, bot, p.Args); ops.CodeOf(err) != 409 || len(cart.List("")) != 2 {
		t.Fatal("执行时不能清掉用户后来添加的项目")
	}
}
