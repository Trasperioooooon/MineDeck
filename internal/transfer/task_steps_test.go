package transfer

import (
	"minedeck/internal/inst"
	"minedeck/internal/tasks"
	"strings"
	"testing"
)

func TestTransferTaskSteps(t *testing.T) {
	m := &inst.Manager{Tasks: tasks.NewManager()}
	mf := &Manifest{}
	mf.Instance.Name = "source"
	in, _ := newImportTask(m, ImportReq{Name: "target"}, mf)
	out, _ := newExportTask(m, &inst.Instance{Settings: inst.Settings{Name: "target"}})
	for _, tc := range []struct {
		task        *tasks.Task
		kind, steps string
	}{
		{in, "transfer-in", "verifyPack:校验交接包|prepareJava:准备 Java 运行时|downloadCore:下载服务端核心|installCore:安装服务端|unpackFiles:解包服务器文件|writeScripts:生成启动脚本"},
		{out, "transfer-out", "collectFiles:收集清单|packFiles:打包交接包|finish:收尾"},
	} {
		s := tc.task.Snapshot()
		var got []string
		for _, st := range s.Steps {
			got = append(got, st.ID+":"+st.Name)
		}
		if s.Kind != tc.kind || s.Inst != "target" || strings.Join(got, "|") != tc.steps {
			t.Fatal(s)
		}
	}
}
