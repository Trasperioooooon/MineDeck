package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// 一个任务都没有时列表是空数组：JSON 里是 []，不是 null（界面直接拿去 .map）。
func TestListEmpty(t *testing.T) {
	got := NewManager().List()
	if got == nil || len(got) != 0 {
		t.Fatalf("没有任务时应是空切片：%#v", got)
	}
	if b, _ := json.Marshal(got); string(b) != "[]" {
		t.Fatalf("JSON 应为 []：%s", b)
	}
}

// 列表里有本次建过的全部任务，新建的在前；每项只带认出任务、看出状态的几样，不带步骤、日志、告警的内容。
func TestListStatesAndOrder(t *testing.T) {
	mg := NewManager()

	done, _ := mg.New("创建服务器 空岛（purpur 1.21.4）", []string{"下载服务端核心", "写入配置文件"})
	done.StartStep(0)
	done.ProgressFn("下载 purpur-1.21.4.jar")(10, 20)
	done.Logf("服务器创建完成")
	done.Finish("空岛")

	failed, _ := mg.New("创建服务器 测试服（paper 1.21.4）", []string{"下载服务端核心"})
	failed.StartStep(0)
	failed.MarkCleanupFailed()
	failed.Fail(errors.New("多次尝试后仍下载失败"))

	cancelled, _ := mg.New("创建服务器 红石教学（leaves 1.21.4）", []string{"准备 Java 运行时"})
	cancelled.EnableCancel()
	cancelled.StartStep(0)
	if !mg.Cancel(cancelled.ID()) {
		t.Fatal("应收下取消")
	}
	cancelled.EndCancelled(errors.New("已取消，没有创建服务器"))

	partial, _ := mg.New("导入整合包 匠魂整合（neoforge 1.21.1）", []string{"下载整合包文件"})
	partial.SetPending([]PendingItem{{ID: "p1", Path: "mods/a.jar", Reason: "cf"}, {ID: "p2", Path: "mods/b.jar", Reason: "nohash"}})
	partial.AddWarning(Warning{Kind: "cf-unresolved", Title: "1 个文件需手动补装"})
	partial.AddWarning(Warning{Kind: "import-pending", Title: "2 个文件待处理"})
	partial.AddWarning(Warning{Kind: "cf-unresolved", Title: "同一类又来一条"})
	partial.AddWarning(Warning{Title: "没写类别的一条"}) // 记成一个空串
	partial.AddWarning(Warning{Title: "没写类别的又一条"})
	partial.Finish("匠魂整合")

	cancelling, _ := mg.New("导入服务端 空岛服务端", []string{"解压"})
	cancelling.EnableCancel()
	cancelling.StartStep(0)
	mg.Cancel(cancelling.ID())

	running, _ := mg.New("导入地图到 生存服", []string{"核对地图", "复制到暂存区"})
	running.SetKind("world")
	running.SetInst("生存服")
	running.StartStep(1)
	running.ProgressFn("复制地图文件")(5, 50)

	installing, _ := mg.New("创建服务器 Forge 服（forge 1.20.1）", []string{"下载服务端核心", "安装服务端"})
	installing.StartStep(1) // 官方安装器在跑：这一步没有下载进度，label 是空的

	list := mg.List()
	var ids []string
	for _, s := range list {
		ids = append(ids, s.ID)
	}
	if want := []string{installing.ID(), running.ID(), cancelling.ID(), partial.ID(), cancelled.ID(), failed.ID(), done.ID()}; !slices.Equal(ids, want) {
		t.Fatalf("顺序应是新建的在前：%v，想要 %v", ids, want)
	}
	at := func(id string) Summary {
		for _, s := range list {
			if s.ID == id {
				return s
			}
		}
		t.Fatalf("列表里没有 %s", id)
		return Summary{}
	}

	if s := at(installing.ID()); s.Ended || s.Step != "安装服务端" || s.Label != "" {
		t.Errorf("没有下载进度的那一步：要有步骤名、没有 label：%+v", s)
	}
	if s := at(running.ID()); s.Ended || s.Step != "复制到暂存区" || s.Label != "复制地图文件" || s.Kind != "world" || s.Inst != "生存服" ||
		s.Title != "导入地图到 生存服" || s.Err != "" || s.Cancelling || s.Cancelled {
		t.Errorf("进行中：%+v", s)
	}
	if s := at(cancelling.ID()); s.Ended || !s.Cancelling || s.Cancelled || s.Step != "解压" {
		t.Errorf("收下取消、还在清理：%+v", s)
	}
	if s := at(partial.ID()); !s.Ended || s.Err != "" || s.PendingCount != 2 || !slices.Equal(s.WarnKinds, []string{"cf-unresolved", "import-pending", ""}) {
		t.Errorf("做完、有待决文件和告警（告警的类别同一类只写一次，没写类别的记成一个空串）：%+v", s)
	}
	if s := at(cancelled.ID()); !s.Ended || !s.Cancelled || s.Cancelling || s.Err != "已取消，没有创建服务器" {
		t.Errorf("已取消：%+v", s)
	}
	if s := at(failed.ID()); !s.Ended || s.Cancelled || s.Err != "多次尝试后仍下载失败" || s.Step != "" || s.Label != "" {
		t.Errorf("失败（结束了的不带步骤和 label）：%+v", s)
	}
	if s := at(done.ID()); !s.Ended || s.Err != "" || s.Step != "" || s.Label != "" || s.PendingCount != 0 || s.WarnKinds != nil {
		t.Errorf("顺利做完（结束了的不带上一次的 label）：%+v", s)
	}

	// 明细不进列表：步骤、日志、告警内容、待决清单、进度数字、结果、cleanupFailed 都按编号查快照
	b, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"steps"`, `"log"`, `"warnings"`, `"pending"`, `"done"`, `"total"`, `"result"`, `"cleanupFailed"`, `"errHint"`, `"canCancel"`, `"net"`} {
		if strings.Contains(string(b), key) {
			t.Errorf("列表里不该有 %s：%s", key, b)
		}
	}
	// 没有的项不写：顺利做完的那一项只有编号、标题和 ended
	if b, _ := json.Marshal(at(done.ID())); string(b) != fmt.Sprintf(`{"id":%q,"title":"创建服务器 空岛（purpur 1.21.4）","ended":true}`, done.ID()) {
		t.Errorf("顺利做完的那一项：%s", b)
	}
}

// 列表始终按创建先后排列，与编号无关。
func TestListOrderBeyondNine(t *testing.T) {
	mg := NewManager()
	var ids []string
	for n := 0; n < 12; n++ {
		tk, _ := mg.New(fmt.Sprintf("任务 %d", n), nil)
		ids = append(ids, tk.ID())
	}
	list := mg.List()
	if len(list) != 12 {
		t.Fatalf("应有 12 项：%d", len(list))
	}
	for i, s := range list {
		if want := ids[len(ids)-1-i]; s.ID != want {
			t.Fatalf("第 %d 项应是 %s，实际 %s", i, want, s.ID)
		}
	}
}

// 只有没写类别的告警：列表里照样看得出这个任务有提示（warnKinds 是一个空串），不会像没有提示的任务那样什么都不写。
func TestListUntypedWarning(t *testing.T) {
	mg := NewManager()
	tk, _ := mg.New("创建服务器 x", nil)
	tk.AddWarning(Warning{Title: "只有标题"})
	tk.Finish("x")
	if s := mg.List()[0]; !slices.Equal(s.WarnKinds, []string{""}) {
		t.Fatalf("没写类别的告警应记成一个空串：%+v", s)
	}
	if b, _ := json.Marshal(mg.List()); !strings.Contains(string(b), `"warnKinds":[""]`) {
		t.Fatalf("JSON 里应有 warnKinds：%s", b)
	}
}

// 列表跟着任务变：待决文件处理掉以后条数跟着少，告警去掉以后类别里也没有了。
func TestListFollowsTask(t *testing.T) {
	mg := NewManager()
	tk, _ := mg.New("导入整合包 x", nil)
	tk.SetPending([]PendingItem{{ID: "p1"}, {ID: "p2"}})
	tk.SetWarning(Warning{Kind: "import-pending", Title: "2 个文件待处理"})
	tk.Finish("x")
	tk.ResolvePending([]string{"p1"})
	if s := mg.List()[0]; s.PendingCount != 1 || !slices.Equal(s.WarnKinds, []string{"import-pending"}) {
		t.Fatalf("处理掉一个以后：%+v", s)
	}
	tk.ResolvePending([]string{"p2"})
	tk.RemoveWarning("import-pending")
	if s := mg.List()[0]; s.PendingCount != 0 || s.WarnKinds != nil {
		t.Fatalf("都处理完以后：%+v", s)
	}
}
