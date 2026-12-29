package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"minedeck/internal/inst"
	"minedeck/internal/msg"
	"minedeck/internal/ops"
	"minedeck/internal/tasks"
)

func TestCartTaskSteps(t *testing.T) {
	cart := cartTarget{inst: &inst.Instance{Settings: inst.Settings{Name: "target"}}}
	task, _ := newCartTask(tasks.NewManager(), cart, 1)
	s := task.Snapshot()
	var got []string
	for _, st := range s.Steps {
		got = append(got, st.ID+":"+st.Name)
	}
	if s.Kind != "mods" || s.Inst != "target" || strings.Join(got, "|") != "resolveMods:挑版本、补前置|downloadFiles:下载文件|placeLocalFiles:放入本地文件|checkLocalDeps:核对本地依赖" {
		t.Fatal(s)
	}
}

func TestTaskMessagesOnlyForWeb(t *testing.T) {
	reg, mgr := newCatalogMgr(t)
	task, _ := mgr.Tasks.NewWithInfo("标题", []string{"步骤"}, tasks.Info{TitleMsg: msg.New("test.title", nil, "标题"), StepIDs: []string{"step"}, StepMessages: map[string]*msg.Message{"step": msg.New("test.step", nil, "步骤")}})
	task.StartStep(0)
	task.FileDownloadProgress("core.jar")(4, 5)
	task.LogWeb("旧日志", msg.New("test.log", nil, "更正日志"))
	task.AddWarning(tasks.Warning{TitleMsg: msg.New("test.title", nil, "标题"), Note: "旧说明", NoteMsg: msg.New("test.note", nil, "更正说明")})
	for _, op := range []string{"task.get", "task.list"} {
		var args ops.Args
		var want []byte
		if op == "task.get" {
			args = ops.ArgsOf(map[string]string{"id": task.ID()})
			want = []byte(`{"id":"` + task.ID() + `","title":"标题","steps":[{"stepId":"step","name":"步骤","status":"running"}],"log":["旧日志"],"label":"下载 core.jar","done":4,"total":5,"ended":false,"canCancel":false,"canRetry":false,"warnings":[{"kind":"","title":"标题","note":"旧说明"}],"progress":{"kind":"download","itemId":"file.core.jar"}}`)
		} else {
			want = []byte(`[{"id":"` + task.ID() + `","title":"标题","step":"步骤","label":"下载 core.jar","ended":false,"warnKinds":[""]}]`)
		}
		for _, source := range []ops.Source{ops.SrcUI, ops.SrcAssistant, ops.SrcGameChat, ops.SrcCompanion, ops.SrcMCP} {
			result, err := reg.Do(context.Background(), ops.Caller{Source: source, Local: true}, op, args)
			if source == ops.SrcGameChat || source == ops.SrcCompanion {
				if ops.CodeOf(err) != 403 || err.Error() != "游戏内不能调用「"+reg.Op(op).Title+"」" {
					t.Fatalf("%s %s %v", source, op, err)
				}
				continue
			}
			if err != nil {
				t.Fatalf("%s %s %v", source, op, err)
			}
			b, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			if source.Human() {
				if !bytes.Contains(b, []byte("titleMsg")) || !bytes.Contains(b, []byte("labelMsg")) || bytes.Contains(b, []byte("旧")) {
					t.Fatalf("%s %s", op, b)
				}
			} else if !bytes.Equal(b, want) {
				t.Errorf("%s %s 改变了结果 %s", source, op, b)
			}
		}
	}
}
