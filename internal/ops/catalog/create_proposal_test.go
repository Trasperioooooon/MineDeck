package catalog

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/dl/dltest"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
)

func TestCreateRequiredParams(t *testing.T) {
	reg, _ := newCatalog(t)
	for name, want := range map[string][]string{
		"instance.create": {"name", "core", "mc"},
		"mc.versions":     {"core"},
		"mc.builds":       {"core", "mc"},
	} {
		var schema ops.Schema
		if err := json.Unmarshal(reg.Op(name).AISchema(), &schema); err != nil || !slices.Equal(schema.Required, want) {
			t.Fatalf("%s 的必填参数：%v，所需 %v，%v", name, schema.Required, want, err)
		}
		for _, key := range reg.Op(name).HumanParams {
			if schema.Properties[key] != nil {
				t.Fatalf("%s 不应向 AI 提供 %s", name, key)
			}
		}
		for _, missing := range want {
			args := map[string]string{"name": "新服", "core": "paper", "mc": "1.21.4"}
			delete(args, missing)
			if _, err := reg.Do(t.Context(), bot, name, ops.ArgsOf(args)); err == nil || !strings.Contains(err.Error(), "缺少参数 "+missing) {
				t.Errorf("%s 缺少 %s 时应在校验阶段拒绝：%v", name, missing, err)
			}
		}
	}
	for _, args := range []string{
		`{"name":"新服","core":"paper","mc":" "}`,
		`{"name":"新服","core":"other","mc":"1.21.4"}`,
		`{"name":"新服","core":"paper","mc":"1.21.4","WorldPlan":"越权"}`,
	} {
		if _, err := reg.Do(t.Context(), bot, "instance.create", ops.Args(args)); err == nil {
			t.Errorf("无效参数不应生成提案：%s", args)
		}
	}
}

func TestCreateProposalValuesAndConsent(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	withFakeMemProbe(t, 4096, 1300, 0)
	mcp := ops.Caller{Source: ops.SrcMCP, Local: true}
	for _, tc := range []struct {
		caller  ops.Caller
		args    string
		want    []string
		consent bool
	}{
		{bot, `{"name":"新服","core":"paper","mc":"1.21.4","eula":true,"icon":"图标","root":"目录","worldPlan":"计划","worldAck":true,"tunnel":{}}`,
			[]string{"开", "关", "25565", "1024 MB", "开"}, true},
		{mcp, `{"name":"新服","core":"fabric","mc":"1.21.4","onlineMode":false,"whitelist":true,"port":25585,"xmxMb":768,"lanBroadcast":false}`,
			[]string{"关", "开", "25585", "768 MB", "关"}, true},
		{mcp, `{"name":"新服","core":"vanilla","mc":"1.21.4","onlineMode":null,"port":65536,"xmxMb":10}`,
			[]string{"开", "关", "25565", "1024 MB", "开"}, true},
		{bot, `{"name":"代理","core":"velocity","mc":"3.4.0","port":12345}`,
			[]string{"由代理端配置", "不适用", "由代理端配置", "1024 MB", "开"}, false},
	} {
		out, err := reg.Do(t.Context(), tc.caller, "instance.create", ops.Args(tc.args))
		if err != nil {
			t.Fatal(err)
		}
		p := out.(*ops.Proposal)
		if p.Level != ops.Write || (p.Consent != nil) != tc.consent || len(p.Plan.Changes) != len(tc.want) {
			t.Fatalf("确认卡内容不完整：%+v", p)
		}
		for j, key := range []string{"正版验证", "白名单", "端口", "最大内存", "局域网广播"} {
			if ch := p.Plan.Changes[j]; ch.What != key || ch.After != tc.want[j] {
				t.Errorf("%s 应显示 %s，实际为 %+v", key, tc.want[j], ch)
			}
		}
		for _, key := range reg.Op(p.Op).HumanParams {
			if strings.Contains(string(p.Args), `"`+key+`"`) {
				t.Fatalf("提案不应包含人工参数 %s", key)
			}
		}
		if _, err := reg.ConfirmWith(t.Context(), tc.caller, p.ID, ops.ConfirmInput{Ack: true, Consent: true}); ops.CodeOf(err) != 403 {
			t.Fatalf("%s 不能自行确认提案：%v", tc.caller.Source, err)
		}
		if tc.consent {
			if _, err := reg.Confirm(t.Context(), human, p.ID, true); err == nil || !strings.Contains(err.Error(), "EULA") {
				t.Fatalf("未同意条款时不能执行：%v", err)
			}
		}
		if err := reg.Reject(human, p.ID, "取消"); err != nil || len(mgr.Tasks.List()) != 0 {
			t.Fatalf("确认前不能创建任务：%v", err)
		}
	}
}

func TestCreateConfirmedMemoryCannotDrift(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	withFakeMemProbe(t, 4096, 1300, 0)
	a := ops.Args(`{"name":"新服","core":"vanilla","mc":"1.21.4"}`)
	out, err := reg.Do(t.Context(), bot, "instance.create", a)
	if err != nil {
		t.Fatal(err)
	}
	p := out.(*ops.Proposal)
	if p.Plan.Pre["nameTaken"] != "false" || p.Plan.Pre["xmxMB"] != "1024" || len(p.Plan.Pre) != 2 {
		t.Fatalf("建服前置条件应使用机器键：%v", p.Plan.Pre)
	}
	taken, err := reg.Op(p.Op).Preview(t.Context(), bot, ops.Args(`{"name":" 生存服 ","core":"paper","mc":"1.21.4"}`))
	if err != nil || taken.Pre["nameTaken"] != "true" || taken.PreLabels["nameTaken"] != "服务器名称" {
		t.Fatalf("预览应识别已占用的名称：%+v %v", taken, err)
	}
	withFakeMemProbe(t, 4096, 3000, 0)
	if _, err := reg.ConfirmWith(t.Context(), human, p.ID, ops.ConfirmInput{Consent: true}); ops.CodeOf(err) != 409 || err.Error() != "提案作废：预览之后最大内存变了，请让 AI 重新预览" {
		t.Fatalf("默认内存已变化，应要求重新确认：%v", err)
	}
	// 复查与实际执行之间可用内存也可能变化。
	ctx := ops.WithConfirmedPre(t.Context(), p.Plan.Pre)
	if _, err := reg.Op(p.Op).Run(ctx, bot, a); ops.CodeOf(err) != 409 || len(mgr.Tasks.List()) != 0 {
		t.Fatalf("执行时不能套用未经确认的内存值：%v", err)
	}
}

func TestCreateOnlineModeAndRetry(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	withFakeMemProbe(t, 4096, 3000, 0)
	dltest.FastRetry(t)
	for n, tc := range []struct {
		caller ops.Caller
		extra  string
		want   bool
	}{
		{bot, "", true},
		{ops.Caller{Source: ops.SrcMCP, Local: true}, `,"onlineMode":false`, false},
		{human, "", false},
		{human, `,"onlineMode":true`, true},
	} {
		// 测试进程不访问外网。让建服在解析版本时失败，再核实交给重试的实际参数。
		args := ops.Args(fmt.Sprintf(`{"name":"新服%d","core":"vanilla","mc":"测试版本","eula":true%s}`, n, tc.extra))
		initial, err := (&cat{}).createRequest(tc.caller, args)
		if err != nil || initial.OnlineMode != tc.want {
			t.Fatalf("%s：首次建服时正版验证应为 %t，实际 %t，%v", tc.caller.Source, tc.want, initial.OnlineMode, err)
		}
		out, err := reg.Do(t.Context(), tc.caller, "instance.create", args)
		if err != nil {
			t.Fatal(err)
		}
		if tc.caller.Source.AI() {
			out, err = reg.ConfirmWith(t.Context(), human, out.(*ops.Proposal).ID, ops.ConfirmInput{Consent: true})
			if err != nil {
				t.Fatal(err)
			}
		}
		id := out.(map[string]string)["taskId"]
		if s := waitTaskEnded(t, mgr.Tasks, id); s.Err == "" {
			t.Fatal("测试版本不应安装成功")
		}
		spec, _, rollback, err := mgr.Tasks.BeginRetry(id, app.CacheDir)
		if err != nil {
			t.Fatal(err)
		}
		rollback()
		var req inst.CreateReq
		if err := json.Unmarshal(spec.Args, &req); err != nil || req.OnlineMode != tc.want || !req.EULA {
			t.Fatalf("%s：重试时正版验证应为 %t，实际 %t，%v", tc.caller.Source, tc.want, req.OnlineMode, err)
		}
		if tc.caller.Source.AI() && req.XmxMB != 2048 {
			t.Fatal("重试应沿用已确认的内存")
		}
	}
}
