package tasks

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRestartDoesNotReuseTaskIDs(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tasks")
	before := NewManagerAt(dir)
	done, _ := before.New("完成", nil)
	done.Finish("server")
	running, _ := before.New("未结束", nil)
	after := NewManagerAt(dir)
	for range 3 {
		after.New("新任务", nil)
	}
	for _, old := range []*Task{done, running} {
		if after.Get(old.ID()) != nil {
			t.Fatalf("旧地址 %q 指向了新任务", old.ID())
		}
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("仅分配编号不应提前落盘：%v", err)
	}
}

func TestLegacyFailedIDSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, failedFileName), []byte(`[{"id":"t1","title":"旧任务","error":"失败","retry":{"op":"instance.create","args":{}}}]`), 0600); err != nil {
		t.Fatal(err)
	}
	m := NewManagerAt(dir)
	newTask, _ := m.New("新任务", nil)
	old := m.Get("t1")
	if old == nil || !old.Snapshot().CanRetry || newTask.ID() == "t1" {
		t.Fatal("应保留旧编号及重试信息")
	}
}
