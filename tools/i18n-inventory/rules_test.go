package main

import "testing"

func expectClass(t *testing.T, got []literal, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatal(got)
	}
	for i, l := range got {
		cat, why := classify(l)
		if cat != want[i] || why == "" || translation[cat] == "" {
			t.Errorf("%q 归为 %s，预期 %s，依据 %s", l.value, cat, want[i], why)
		}
		if n := phaseOf(l, cat); n < 1 || n > 5 {
			t.Fatal(n)
		}
	}
}

func TestJSRules(t *testing.T) {
	got := mustScan(t, "internal/web/ui/js/pages/new/index.js", `
 if(x === /* 略 */ "判定" || "逆序" !== y || y.includes("包含") || z.startsWith("开始")) toastErr("失败")
 switch(a){case "选项": return h("a",{text:"可见",placeholder:"示例"})}
 const re = /规则/; const SAMPLE_LINE = "输入";`,
		"判定", "逆序", "包含", "开始", "失败", "选项", "可见", "示例", "/规则/", "输入")
	expectClass(t, got, check, check, check, check, userErr, check, ui, ui, check, example)
}

func TestGoRules(t *testing.T) {
	got := mustScan(t, "internal/ops/catalog/example.go", `package example
 func register(){
 _=ops.Op{Title:"标题",Desc:"说明"+"续文",Run:func(){t.Logf("日志"); t.AddWarning(tasks.Warning{Title:"告警"});log.Printf("内部");_=fmt.Errorf("报错")}}
 _=ops.Plan{Summary:fmt.Sprintf("确认%s",s)}
 _=ops.String("说明")
 if strings.Contains(msg,"占用") || e=="错误" || bytes.Contains(buf,[]byte("记号")){f("其他")}
 switch name{case "条件":print("输出")}
 }`, "标题", "说明", "续文", "日志", "告警", "内部", "报错", "确认%s", "说明", "占用", "错误", "记号", "其他", "条件", "输出")
	expectClass(t, got, plan, model, model, task, task, logText, userErr, plan, model, check, check, check, pending, check, pending)
	expectClass(t, mustScan(t, "internal/diag/rules.go", `package d
 var r=regexp.MustCompile("外部")
 var f=Finding{Title:"原因"}`, "外部", "原因"), external, diag)
	expectClass(t, mustScan(t, "cmd/minedeck/cli_subcmd.go", `package main
 func usage(){print("帮助")}`, "帮助"), cli)
}

func TestOperationTable(t *testing.T) {
	got := mustScan(t, "internal/ops/catalog/example.go", `package example
 func ops(){lifecycle:=[]struct{name,title string;level int;desc string}{{"start","启动。",1,"操作说明"}}}`, "启动。", "操作说明")
	expectClass(t, got, plan, model)
}
func TestGoRegularExpression(t *testing.T) {
	got := mustScan(t, "x.go", `package p
 var r=regexp.MustCompile("占用%d")`, "占用%d")
	if got[0].kind != "Go regexp" || got[0].params != "" {
		t.Fatal(got)
	}
}
