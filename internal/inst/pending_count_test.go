package inst

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/dl"
	"minedeck/internal/modpack"
)

// TestImportPendingCountLifecycleAndCache 验证 ImportPendingCount 与 ImportPending 口径一致，
// 涵盖导入、跳过不变、local/trust 递减至清零、重新导入、重开 Manager，以及轮询命中缓存时不重复读盘解析 JSON。
func TestImportPendingCountLifecycleAndCache(t *testing.T) {
	dir, newMgr := restartEnv(t)

	var reads atomic.Int32
	oldHook := pendingReadHook
	pendingReadHook = func() { reads.Add(1) }
	t.Cleanup(func() { pendingReadHook = oldHook })

	m1 := newMgr()
	i1, err := m1.Get("整合包服")
	if err != nil {
		t.Fatal(err)
	}
	// 无清单：计数为 0，反复轮询不触发读盘解析
	reads.Store(0)
	for range 10 {
		if got := m1.ImportPendingCount(i1); got != 0 {
			t.Fatalf("无清单时应为 0，实际 %d", got)
		}
	}
	if got := reads.Load(); got != 0 {
		t.Fatalf("无清单轮询不应读盘解析，实际读盘 %d 次", got)
	}

	// 导入留 3 个没装上的文件：计数为 3，且缓存已同步，后续轮询 0 次读盘
	tk, _ := m1.Tasks.New("导入整合包 测试包", nil)
	trustData := []byte("trusted-jar")
	m1.finishImportPack(tk, i1, "测试包", []modpack.PendingFile{
		{Path: "mods/a.jar", Reason: modpack.ReasonNoHash},
		{Path: "mods/b.jar", Reason: modpack.ReasonHost, SHA1: sha1Of(t, trustData), URLs: []string{"https://93.184.216.34/b.jar"}},
		{Path: "config/c.toml", Reason: modpack.ReasonBadURL},
	}, nil)
	reads.Store(0)
	for range 10 {
		if got := m1.ImportPendingCount(i1); got != 3 {
			t.Fatalf("导入后应为 3，实际 %d", got)
		}
	}
	if got := reads.Load(); got != 0 {
		t.Fatalf("导入后轮询应命中缓存不读盘，实际读盘 %d 次", got)
	}

	// skip：仍在清单里（进 skipped），总数不变（仍为 3），轮询 0 次读盘
	if out, _, err := m1.ResolveImportPending(context.Background(), tk.ID(), []PendingAction{{ID: "p3", Act: "skip"}}); err != nil || !out[0].OK {
		t.Fatalf("skip 失败：%v %+v", err, out)
	}
	reads.Store(0)
	for range 10 {
		if got := m1.ImportPendingCount(i1); got != 3 {
			t.Fatalf("skip 后总数应仍为 3，实际 %d", got)
		}
	}
	if got := reads.Load(); got != 0 {
		t.Fatalf("skip 后轮询应命中缓存不读盘，实际读盘 %d 次", got)
	}
	if v, err := m1.ImportPending("整合包服"); err != nil || len(v.Pending)+len(v.Skipped) != 3 {
		t.Fatalf("与 ImportPending 口径不一致：%v %+v", err, v)
	}

	// local 解决 1 项：3 → 2
	srcA := filepath.Join(t.TempDir(), "a.jar")
	if err := os.WriteFile(srcA, []byte("local-a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _, err := m1.ResolveInstancePending(context.Background(), "整合包服", []PendingAction{{ID: "p1", Act: "local", Path: srcA}}); err != nil || !out[0].OK {
		t.Fatalf("local 处置失败：%v %+v", err, out)
	}
	reads.Store(0)
	for range 10 {
		if got := m1.ImportPendingCount(i1); got != 2 {
			t.Fatalf("local 解决 1 项后应为 2，实际 %d", got)
		}
	}
	if got := reads.Load(); got != 0 {
		t.Fatalf("local 后轮询应命中缓存不读盘，实际读盘 %d 次", got)
	}

	// 模拟重开程序（新建 Manager）：启动扫描时初始化缓存，读到 1 pending + 1 skipped = 2，之后轮询 0 次读盘
	reads.Store(0)
	m2 := newMgr()
	if got := reads.Load(); got != 1 {
		t.Fatalf("启动加载应只读盘初始化 1 次，实际 %d 次", got)
	}
	i2, err := m2.Get("整合包服")
	if err != nil {
		t.Fatal(err)
	}
	reads.Store(0)
	for range 10 {
		if got := m2.ImportPendingCount(i2); got != 2 {
			t.Fatalf("重开后应仍为 2，实际 %d", got)
		}
	}
	if got := reads.Load(); got != 0 {
		t.Fatalf("重开后轮询应命中缓存不读盘，实际读盘 %d 次", got)
	}

	// trust 解决 1 项：2 → 1
	oldHTTP := modpackHTTP
	modpackHTTP = func() *http.Client { return dl.GuardedClientWithTransport(fakeTransport{content: trustData}) }
	t.Cleanup(func() { modpackHTTP = oldHTTP })
	if out, _, err := m2.ResolveInstancePending(context.Background(), "整合包服", []PendingAction{
		{ID: "p2", Act: "trust", URL: "https://93.184.216.34/b.jar", Ack: true},
	}); err != nil || !out[0].OK {
		t.Fatalf("trust 处置失败：%v %+v", err, out)
	}
	reads.Store(0)
	for range 10 {
		if got := m2.ImportPendingCount(i2); got != 1 {
			t.Fatalf("trust 解决后应为 1，实际 %d", got)
		}
	}
	if got := reads.Load(); got != 0 {
		t.Fatalf("trust 后轮询应命中缓存不读盘，实际读盘 %d 次", got)
	}

	// 把跳过的最后 1 项用 local 解决掉：1 → 0，清零后两份文件删除
	srcC := filepath.Join(t.TempDir(), "c.toml")
	if err := os.WriteFile(srcC, []byte("k=v"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _, err := m2.ResolveInstancePending(context.Background(), "整合包服", []PendingAction{{ID: "p3", Act: "local", Path: srcC}}); err != nil || !out[0].OK {
		t.Fatalf("解决跳过项失败：%v %+v", err, out)
	}
	reads.Store(0)
	for range 10 {
		if got := m2.ImportPendingCount(i2); got != 0 {
			t.Fatalf("全部解决后应为 0，实际 %d", got)
		}
	}
	if got := reads.Load(); got != 0 {
		t.Fatalf("清零后轮询不应读盘，实际读盘 %d 次", got)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(PendingListFile))); !os.IsNotExist(err) {
		t.Fatalf("清零后清单文件应已删除：%v", err)
	}

	// 重新导入：先带 2 个没装上的文件，再重新导入带 0 个，计数应同步更新且轮询 0 次读盘
	tk2, _ := m2.Tasks.New("重新导入 1", nil)
	m2.finishImportPack(tk2, i2, "新整合包", []modpack.PendingFile{
		{Path: "mods/x.jar", Reason: modpack.ReasonNoHash},
		{Path: "mods/y.jar", Reason: modpack.ReasonBadURL},
	}, nil)
	reads.Store(0)
	if got := m2.ImportPendingCount(i2); got != 2 || reads.Load() != 0 {
		t.Fatalf("重新导入后应为 2 且 0 次读盘：got=%d reads=%d", got, reads.Load())
	}
	tk3, _ := m2.Tasks.New("重新导入 2", nil)
	m2.finishImportPack(tk3, i2, "干净整合包", nil, nil)
	reads.Store(0)
	if got := m2.ImportPendingCount(i2); got != 0 || reads.Load() != 0 {
		t.Fatalf("重新导入清零后应为 0 且 0 次读盘：got=%d reads=%d", got, reads.Load())
	}
	if m3 := newMgr(); func() int {
		i3, _ := m3.Get("整合包服")
		return m3.ImportPendingCount(i3)
	}() != 0 {
		t.Fatal("清零后重开应为 0")
	}
}

// TestImportPendingCountMemoryFallback 清单落盘失败时（磁盘上无文件、但本次运行里的导入任务仍记着待决项），
// ImportPendingCount 与 ImportPending 一样兜底取任务里的个数。
func TestImportPendingCountMemoryFallback(t *testing.T) {
	m, dir := importEnv(t)
	tk := newImportTask(m, "测试服", dir)
	i, err := m.Get("测试服")
	if err != nil {
		t.Fatal(err)
	}
	m.finishImportPack(tk, i, "包", []modpack.PendingFile{
		{Path: "mods/a.jar", Reason: modpack.ReasonNoHash},
		{Path: "mods/b.jar", Reason: modpack.ReasonNoHash},
	}, nil)
	// 模拟收尾时清单没写成（删掉磁盘上的文件，保留内存中的任务待决清单与关联）
	_ = os.Remove(filepath.Join(dir, filepath.FromSlash(PendingListFile)))
	_ = os.Remove(filepath.Join(dir, PendingReportFile))

	v, err := m.ImportPending("测试服")
	if err != nil || len(v.Pending) != 2 {
		t.Fatalf("内存兜底 ImportPending 应返回 2 项：%v %+v", err, v)
	}
	if got := m.ImportPendingCount(i); got != 2 {
		t.Fatalf("内存兜底 ImportPendingCount 应返回 2，实际 %d", got)
	}
	// 解决 1 项后同步更新
	src := filepath.Join(t.TempDir(), "a.jar")
	if err := os.WriteFile(src, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _, err := m.ResolveInstancePending(context.Background(), "测试服", []PendingAction{{ID: "p1", Act: "local", Path: src}}); err != nil || !out[0].OK {
		t.Fatalf("兜底状态下处置失败：%v %+v", err, out)
	}
	if got := m.ImportPendingCount(i); got != 1 {
		t.Fatalf("解决 1 项后应为 1，实际 %d", got)
	}
}

// TestImportPendingCountExternalChangeAndCorrupt 外部改动、损坏或删除清单文件时缓存能感知并在之后继续命中。
func TestImportPendingCountExternalChangeAndCorrupt(t *testing.T) {
	dir, newMgr := restartEnv(t)
	m := newMgr()
	i, _ := m.Get("整合包服")

	var reads atomic.Int32
	oldHook := pendingReadHook
	pendingReadHook = func() { reads.Add(1) }
	t.Cleanup(func() { pendingReadHook = oldHook })

	// 外部写入清单文件：首次读 1 次，后续 10 次命中缓存
	listPath := filepath.Join(dir, filepath.FromSlash(PendingListFile))
	if err := os.MkdirAll(filepath.Dir(listPath), 0o755); err != nil {
		t.Fatal(err)
	}
	validJSON := `{"version":1,"items":[{"id":"p1","path":"mods/a.jar","reason":"nohash"},{"id":"p2","path":"mods/b.jar","reason":"nohash","skipped":true}]}`
	if err := os.WriteFile(listPath, []byte(validJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := m.ImportPendingCount(i); got != 2 || reads.Load() != 1 {
		t.Fatalf("外部写入首次应读 1 次得 2：got=%d reads=%d", got, reads.Load())
	}
	reads.Store(0)
	for range 10 {
		if got := m.ImportPendingCount(i); got != 2 {
			t.Fatalf("缓存命中应仍为 2，实际 %d", got)
		}
	}
	if got := reads.Load(); got != 0 {
		t.Fatalf("后续轮询不应再读盘，实际 %d 次", got)
	}

	// 文件损坏：记为 0 并缓存，后续轮询也不反复解析坏文件
	if err := os.WriteFile(listPath, []byte("{bad-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(listPath, future, future)
	reads.Store(0)
	if got := m.ImportPendingCount(i); got != 0 || reads.Load() != 1 {
		t.Fatalf("坏清单首次应读 1 次得 0：got=%d reads=%d", got, reads.Load())
	}
	reads.Store(0)
	for range 10 {
		if got := m.ImportPendingCount(i); got != 0 {
			t.Fatalf("坏清单缓存应为 0，实际 %d", got)
		}
	}
	if got := reads.Load(); got != 0 {
		t.Fatalf("坏清单轮询不应重复解析，实际 %d 次", got)
	}

	// 删除文件：立即回 0
	if err := os.Remove(listPath); err != nil {
		t.Fatal(err)
	}
	if got := m.ImportPendingCount(i); got != 0 {
		t.Fatalf("删掉清单后应为 0，实际 %d", got)
	}
}
