package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
)

func TestSnapshotProgress(t *testing.T) {
	task, _ := NewManager().NewWithInfo("标题", []string{"A", "B"}, Info{
		Kind: "server-in", Inst: "服（a b）", Core: "paper", MC: "1.21.4", SourceName: "包",
		StepIDs: []string{"downloadCore", "installCore"},
	})
	task.StartStep(0)
	task.JavaDownloadProgress(21)(1, 4)
	first := task.Snapshot()
	if first.Progress == nil || first.Progress.Kind != "download" || first.Progress.ItemID != "java.21" ||
		first.Label != "下载 Java 21" || first.Done != 1 || first.Total != 4 || first.Steps[0].ID != "downloadCore" {
		t.Fatalf("进度或原字段不完整：%+v", first)
	}
	first.Progress.Kind = "changed"
	first.Steps[0].ID = "changed"
	if s := task.Snapshot(); s.Progress.Kind != "download" || s.Steps[0].ID != "downloadCore" {
		t.Fatal("快照与任务共用可修改的字段")
	}
	task.StartStep(1)
	if s := task.Snapshot(); s.Progress != nil || s.Label != "" || s.Done != 0 || s.Total != 0 {
		t.Fatal("换步骤后仍有上一项进度")
	}
	task.ProgressWith("完整标签", Progress{Kind: "other", ItemID: "files", Detail: "1/2"})(2, 5)
	if s := task.Snapshot(); s.Label != "完整标签" || s.Progress == nil || s.Progress.Detail != "1/2" {
		t.Errorf("未保留补充内容：%+v", s)
	}
	task.ProgressFn("")(0, 0)
	if s := task.Snapshot(); s.Progress != nil || s.Label != "" {
		t.Fatal("清空标签后仍有进度描述")
	}
}

func TestConcurrentProgressSnapshot(t *testing.T) {
	task, _ := NewManager().New("任务", nil)
	var wg sync.WaitGroup
	for i := 1; i <= 4; i++ {
		wg.Go(func() {
			name := fmt.Sprintf("file-%d.jar", i)
			update := task.FileDownloadProgress(name)
			for range 100 {
				update(int64(i), 10)
				s := task.Snapshot()
				want := fmt.Sprintf("file-%d.jar", s.Done)
				if s.Label != "下载 "+want || s.Progress == nil || s.Progress.ItemID != "file."+want {
					t.Errorf("标签和进度不对应：%+v", s)
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestFailedMetadataRoundTrip(t *testing.T) {
	dir := t.TempDir()
	task, _ := NewManagerAt(dir).NewWithInfo("标题", []string{"完整步骤名"}, Info{
		Kind: "modpack", Inst: "目标", SourceName: "来源", Core: "fabric", MC: "1.21.4", StepIDs: []string{"downloadPack"},
	})
	task.SetRetry(RetrySpec{Op: "instance.import", Args: json.RawMessage("{}"), Persist: true})
	task.StartStep(0)
	for n := 0; n < logMax+2; n++ {
		task.Logf("line %d", n)
	}
	task.Fail(errors.New("失败"))
	before := task.Snapshot()
	data, err := os.ReadFile(filepath.Join(dir, failedFileName))
	if err != nil {
		t.Fatal(err)
	}
	var old []struct {
		Title string
		Log   []string
	}
	if err := json.Unmarshal(data, &old); err != nil || len(old) != 1 || old[0].Title != "标题" || !slices.Equal(old[0].Log, before.Log) {
		t.Fatal("旧版读取失败记录时应看到相同的标题和完整日志")
	}
	after := NewManagerAt(dir).Get(task.ID()).Snapshot()
	if after.Inst != "目标" || after.SourceName != "来源" || after.Core != "fabric" || after.MC != "1.21.4" ||
		after.Steps[0].ID != "downloadPack" || after.Steps[0].Name != "完整步骤名" || !after.CanRetry {
		t.Fatalf("恢复后元数据丢失：%q %+v", after.Inst, after.Steps)
	}
	want := []LogMeta{{Index: logHead, Kind: "cut", OmittedCount: 3}}
	if !slices.Equal(before.Log, after.Log) || !slices.Equal(before.LogMeta, want) || !slices.Equal(after.LogMeta, want) ||
		after.Log[logHead] != "……（中间的 3 行太多，没有保留）……" || after.Log[logHead+1] != "line 43" {
		t.Errorf("省略行与事件应一同恢复：%v，%v", before.LogMeta, after.LogMeta)
	}
}
