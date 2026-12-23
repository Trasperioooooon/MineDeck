package tasks

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRetryPersistenceAcrossRestartAndStash(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data", "tasks")
	cacheDir := filepath.Join(t.TempDir(), "cache")

	// 新建管理器时若没有 failed.json，不建任何目录
	mg := NewManagerAt(dir)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("没有失败任务时不该建目录：%v", err)
	}

	// 1. 不可重试的任务（如换地图）：失败后 canRetry=false，也不写盘
	worldT, _ := mg.New("导入地图到 生存服", []string{"核对地图"})
	worldT.SetKind("world")
	worldT.StartStep(0)
	worldT.Fail(errors.New("存档损坏"))
	if sn := worldT.Snapshot(); sn.CanRetry {
		t.Fatalf("未登记 RetrySpec 的任务不应可重试：%+v", sn)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("不可重试任务失败不该建目录：%v", err)
	}

	// 2. 带上传文件的失败任务：先暂存、再删原文件，失败后持久化，重启后仍在列表且能恢复文件
	uploadPath := filepath.Join(cacheDir, "import", "pack-1.mrpack")
	if err := os.MkdirAll(filepath.Dir(uploadPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(uploadPath, []byte("mock-modpack-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	stash, err := mg.StashUpload(uploadPath)
	if err != nil || stash == "" {
		t.Fatalf("StashUpload 失败：stash=%q err=%v", stash, err)
	}
	// 模拟异步导入失败后立即清掉 cache/import 下的原上传文件
	_ = os.Remove(uploadPath)

	failT, _ := mg.New("导入整合包 测试包", []string{"准备环境", "下载模组"})
	failT.SetRetry(RetrySpec{
		Op:         "instance.import",
		Args:       json.RawMessage(`{"name":"测试服","file":"placeholder"}`),
		StashFile:  stash,
		RestoreRel: "import/pack-1.mrpack",
		Persist:    true,
	})
	failT.StartStep(1)
	failT.Fail(errors.New("下载超时"))
	if sn := failT.Snapshot(); !sn.CanRetry {
		t.Fatalf("失败后应可重试：%+v", sn)
	}

	// 3. 取消的任务不可重试，且应清理它的暂存文件
	up2 := filepath.Join(cacheDir, "import", "pack-2.mrpack")
	_ = os.WriteFile(up2, []byte("cancel-pack"), 0o644)
	stash2, err := mg.StashUpload(up2)
	if err != nil {
		t.Fatal(err)
	}
	cancelT, _ := mg.New("导入整合包 取消测试", []string{"下载"})
	cancelT.EnableCancel()
	cancelT.SetRetry(RetrySpec{Op: "instance.import", Args: json.RawMessage(`{}`), StashFile: stash2, RestoreRel: "import/pack-2.mrpack", Persist: true})
	mg.Cancel(cancelT.ID())
	cancelT.EndCancelled(errors.New("已取消"))
	if sn := cancelT.Snapshot(); sn.CanRetry {
		t.Fatalf("已取消任务不应可重试：%+v", sn)
	}
	if _, err := os.Stat(filepath.Join(dir, "files", stash2)); !os.IsNotExist(err) {
		t.Fatalf("取消后暂存文件应被清理：%v", err)
	}

	// 4. 模拟程序重启：重新加载 failed.json
	mg2 := NewManagerAt(dir)
	list := mg2.List()
	if len(list) != 1 || list[0].ID != failT.ID() {
		t.Fatalf("重启后列表应只含持久化的失败任务：%+v", list)
	}
	reloaded := mg2.Get(failT.ID())
	if reloaded == nil || !reloaded.Snapshot().CanRetry {
		t.Fatalf("重启后失败任务应可重试：%+v", reloaded)
	}
	// 新建任务编号必须排在已加载编号之后，不撞号
	nextT, _ := mg2.New("后续任务", []string{"步"})
	if nextT.ID() == failT.ID() {
		t.Fatalf("新任务编号撞号：%s", nextT.ID())
	}

	// 5. BeginRetry + rollback（同步失败保持原任务可重试、清掉临时恢复的文件）
	spec, commit, rollback, err := mg2.BeginRetry(failT.ID(), cacheDir)
	if err != nil || spec.Op != "instance.import" {
		t.Fatalf("BeginRetry 失败：spec=%+v err=%v", spec, err)
	}
	if b, err := os.ReadFile(uploadPath); err != nil || string(b) != "mock-modpack-bytes" {
		t.Fatalf("重试应把暂存包恢复到 cacheDir：%q %v", b, err)
	}
	rollback()
	if _, err := os.Stat(uploadPath); !os.IsNotExist(err) {
		t.Fatalf("rollback 后应清掉恢复的临时缓存文件：%v", err)
	}
	if !reloaded.Snapshot().CanRetry {
		t.Fatal("rollback 后原任务应仍可重试")
	}

	// 6. BeginRetry + commit（成功后退役原重试项、删暂存、清 failed.json）
	_, commit, _, err = mg2.BeginRetry(failT.ID(), cacheDir)
	if err != nil {
		t.Fatalf("第二次 BeginRetry 失败：%v", err)
	}
	commit()
	if reloaded.Snapshot().CanRetry {
		t.Fatal("commit 后原任务不应再标 canRetry")
	}
	if _, err := os.Stat(filepath.Join(dir, "files", stash)); !os.IsNotExist(err) {
		t.Fatalf("commit 后暂存文件应被删除：%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "failed.json")); !os.IsNotExist(err) {
		t.Fatalf("最后一个失败任务消费完后 failed.json 应移除：%v", err)
	}
	// 再次重试同一个任务应返回 ErrCannotRetry
	if _, _, _, err := mg2.BeginRetry(failT.ID(), cacheDir); !errors.Is(err, ErrCannotRetry) {
		t.Fatalf("已消费任务再重试应返回 ErrCannotRetry，实际：%v", err)
	}
	if _, _, _, err := mg2.BeginRetry("t999", cacheDir); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("不存在任务应返回 ErrTaskNotFound，实际：%v", err)
	}
}
