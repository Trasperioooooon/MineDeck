package ops

import (
	"context"
	"strings"
	"testing"
)

func TestRiskPreviewOnlyRaises(t *testing.T) {
	f := newFixture(t)
	var force bool
	var runs int
	preview := func(_ context.Context, _ Caller, a Args) (*Plan, bool, error) {
		var p struct{ Command bool }
		err := a.Bind(&p)
		return &Plan{Summary: "预览"}, p.Command || force, err
	}
	run := func(context.Context, Caller, Args) (any, error) {
		runs++
		return "完成", nil
	}
	f.reg.Register(&Op{Name: "test.risk", Level: Write, RiskPreview: preview, Run: run})
	f.reg.Register(&Op{Name: "test.fixed", Level: Danger, RiskPreview: preview, Run: run})
	propose := func(name string, command bool) *Proposal {
		t.Helper()
		out, err := f.reg.Do(t.Context(), aiLocal, name, ArgsOf(map[string]bool{"command": command}))
		if err != nil {
			t.Fatal(err)
		}
		return out.(*Proposal)
	}
	for _, p := range []*Proposal{propose("test.risk", true), propose("test.fixed", false)} {
		if p.Level != Danger {
			t.Fatal("提级后的写操作和原有危险操作都必须为危险")
		}
		p.Level = Write // 调用者拿到的是副本，改它不能取消复核。
		if _, err := f.reg.Confirm(t.Context(), ui, p.ID, false); err == nil || CodeOf(err) != 400 || f.reg.Proposal(p.ID) == nil {
			t.Fatal("没有危险确认时不能执行或消费提案")
		}
		if _, err := f.reg.Confirm(t.Context(), ui, p.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	if runs != 2 || f.reg.Op("test.risk").Level != Write {
		t.Fatal("提级只能影响本次调用，不能改共享定义")
	}
	for _, r := range f.records(t) {
		if r.Level != "D" {
			t.Fatalf("提案和执行必须都记录实际等级：%+v", r)
		}
	}
	ordinary := propose("test.risk", false)
	force = true
	if _, err := f.reg.Confirm(t.Context(), ui, ordinary.ID, true); CodeOf(err) != 409 || !strings.Contains(err.Error(), "风险等级") || runs != 2 {
		t.Fatal("复查时等级变了，即使传了额外确认也不能执行旧提案")
	}
	danger := propose("test.risk", false)
	force = false
	if _, err := f.reg.Confirm(t.Context(), ui, danger.ID, true); CodeOf(err) != 409 || runs != 2 {
		t.Fatal("复查时不能静默降级执行")
	}
	if err := f.reg.Reject(ui, propose("test.risk", true).ID, "不执行"); err != nil {
		t.Fatal(err)
	}
	recs := f.records(t)
	if recs[0].Event != EvReject || recs[0].Level != "D" || recs[2].Event != EvVoid || recs[2].Level != "D" ||
		recs[4].Event != EvVoid || recs[4].Level != "W" {
		t.Fatalf("拒绝和作废记录应保留原提案等级：%+v", recs)
	}
}

func TestStageIsNotReadOrWrite(t *testing.T) {
	f := newFixture(t)
	runs := 0
	f.reg.Register(&Op{Name: "test.stage", Level: Stage, InGame: true, Run: func(context.Context, Caller, Args) (any, error) {
		runs++
		return "已暂存", nil
	}})
	for _, c := range []Caller{gamechat, companion} {
		if _, err := f.reg.Do(t.Context(), c, "test.stage", nil); CodeOf(err) != 403 {
			t.Fatal("暂存不是读操作，即使标了游戏内可用也应拒绝")
		}
	}
	for _, c := range []Caller{aiLocal, mcp, ui} {
		if got, err := f.reg.Do(t.Context(), c, "test.stage", nil); err != nil || got != "已暂存" {
			t.Fatalf("暂存应直接执行：%v %v", got, err)
		}
	}
	if runs != 3 || len(f.reg.Pending("")) != 0 || len(f.records(t)) != 3 {
		t.Fatal("暂存不生成提案，每次都要记录")
	}
}

func TestRiskPreviewSnapshot(t *testing.T) {
	f := newFixture(t)
	state := "原状态"
	f.reg.Register(&Op{
		Name: "test.snapshot", Level: Write,
		RiskPreview: func(context.Context, Caller, Args) (*Plan, bool, error) {
			return &Plan{Pre: map[string]string{"现状": state}, Changes: []Change{{After: "原命令"}}}, true, nil
		},
		Run: func(context.Context, Caller, Args) (any, error) {
			t.Fatal("状态变化后不能执行")
			return nil, nil
		},
	})
	out, err := f.reg.Do(t.Context(), aiLocal, "test.snapshot", nil)
	if err != nil {
		t.Fatal(err)
	}
	p := out.(*Proposal)
	state = "后来改过"
	p.Plan.Pre["现状"] = state
	p.Plan.Changes[0].After = "另一条命令"
	if got := f.reg.Proposal(p.ID); got.Plan.Changes[0].After != "原命令" || got.Plan.Pre["现状"] != "原状态" {
		t.Fatal("外部拿到的副本不能改写确认卡或待复查的前置条件")
	}
	if _, err := f.reg.Confirm(t.Context(), ui, p.ID, true); CodeOf(err) != 409 {
		t.Fatal("同等级的提案也必须复查原来的现状")
	}
}
