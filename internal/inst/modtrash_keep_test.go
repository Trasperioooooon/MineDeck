package inst

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestModTrashKeepsLatestFive(t *testing.T) {
	dir := t.TempDir()
	modsDir := filepath.Join(dir, "mods")
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	mgr := &Manager{
		insts: map[string]*Instance{
			"s1": {
				Settings: Settings{Name: "s1", Core: "fabric", MC: "1.20.1"},
				Dir:      dir,
				state:    "stopped",
			},
		},
	}

	// 准备 7 个 jar，刻意让越晚删的文件原本的 ModTime 越老，验证按「移入时刻」而非原文件时间裁剪。
	baseOld := time.Date(2024, 1, 10, 0, 0, 0, 0, time.UTC)
	for k := 1; k <= 7; k++ {
		p := filepath.Join(modsDir, fmt.Sprintf("mod-%d.jar", k))
		if err := os.WriteFile(p, []byte("PK\x03\x04"), 0o644); err != nil {
			t.Fatal(err)
		}
		mt := baseOld.Add(-time.Duration(k*24) * time.Hour)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}

	trashDir := filepath.Join(dir, filepath.FromSlash(ModTrashDir), "mods")
	if err := os.MkdirAll(filepath.Join(trashDir, "keep-subdir"), 0o755); err != nil {
		t.Fatal(err)
	}

	origNow := modTrashNow
	defer func() { modTrashNow = origNow }()
	tick := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	modTrashNow = func() time.Time {
		tick = tick.Add(time.Second)
		return tick
	}

	for k := 1; k <= 7; k++ {
		if _, err := mgr.TrashMod("s1", "mods", fmt.Sprintf("mod-%d.jar", k)); err != nil {
			t.Fatalf("TrashMod mod-%d.jar: %v", k, err)
		}
	}

	ents, err := os.ReadDir(trashDir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, e := range ents {
		if e.Type().IsRegular() {
			got[e.Name()] = true
		}
	}
	if len(got) != ModTrashMaxKeep {
		t.Fatalf("期望保留 %d 份普通文件，实际 %d 份：%v", ModTrashMaxKeep, len(got), got)
	}
	for k := 1; k <= 2; k++ {
		name := fmt.Sprintf("mod-%d.jar", k)
		if got[name] {
			t.Fatalf("最旧的 %s 应被自动清理", name)
		}
	}
	for k := 3; k <= 7; k++ {
		name := fmt.Sprintf("mod-%d.jar", k)
		if !got[name] {
			t.Fatalf("最近移入的 %s 应保留", name)
		}
	}
	if st, err := os.Stat(filepath.Join(trashDir, "keep-subdir")); err != nil || !st.IsDir() {
		t.Fatalf("子目录不应被清理")
	}
}

func TestModTrashKeepsLatestFiveBatchesOfTwenty(t *testing.T) {
	dir := t.TempDir()
	modsDir := filepath.Join(dir, "mods")
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	instObj := &Instance{
		Settings: Settings{Name: "s1", Core: "fabric", MC: "1.20.1"},
		Dir:      dir,
		state:    "stopped",
	}
	mgr := &Manager{insts: map[string]*Instance{"s1": instObj}}

	trashDir := filepath.Join(dir, filepath.FromSlash(ModTrashDir), "mods")
	if err := os.MkdirAll(filepath.Join(trashDir, "keep-subdir"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 一次换下 20 个旧包，连做 6 次
	for batch := 1; batch <= 6; batch++ {
		batchID := fmt.Sprintf("upd-batch-%d", batch)
		for k := 1; k <= 20; k++ {
			name := fmt.Sprintf("b%d-mod-%02d.jar", batch, k)
			p := filepath.Join(modsDir, name)
			if err := os.WriteFile(p, []byte("PK\x03\x04"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := mgr.TrashModBatchInLocked(instObj, "mods", name, batchID); err != nil {
				t.Fatalf("batch %d file %s: %v", batch, name, err)
			}
		}
	}

	ents, err := os.ReadDir(trashDir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, e := range ents {
		if e.Type().IsRegular() {
			got[e.Name()] = true
		}
	}
	if len(got) != 100 {
		t.Fatalf("期望保留最近 5 次共 100 个普通文件，实际 %d 个", len(got))
	}
	for k := 1; k <= 20; k++ {
		name := fmt.Sprintf("b1-mod-%02d.jar", k)
		if got[name] {
			t.Fatalf("最早第 1 批的 %s 应整批清理", name)
		}
	}
	for batch := 2; batch <= 6; batch++ {
		for k := 1; k <= 20; k++ {
			name := fmt.Sprintf("b%d-mod-%02d.jar", batch, k)
			if !got[name] {
				t.Fatalf("最近 5 次内的 %s 应完整保留", name)
			}
		}
	}
	if st, err := os.Lstat(filepath.Join(trashDir, "keep-subdir")); err != nil || !st.IsDir() {
		t.Fatalf("非常规文件（子目录）不应被清理")
	}
}

func TestModTrashLegacyLooseFilesCountAsOldestBatch(t *testing.T) {
	dir := t.TempDir()
	modsDir := filepath.Join(dir, "mods")
	trashDir := filepath.Join(dir, filepath.FromSlash(ModTrashDir), "mods")
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(trashDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 预先放 3 个老版本留下的未登记散文件
	for k := 1; k <= 3; k++ {
		if err := os.WriteFile(filepath.Join(trashDir, fmt.Sprintf("legacy-%d.jar", k)), []byte("PK\x03\x04"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mgr := &Manager{
		insts: map[string]*Instance{
			"s1": {
				Settings: Settings{Name: "s1", Core: "fabric", MC: "1.20.1"},
				Dir:      dir,
				state:    "stopped",
			},
		},
	}

	// 新删 4 次：连同老散文件共 5 次，老散文件应全部仍在
	for k := 1; k <= 4; k++ {
		name := fmt.Sprintf("new-%d.jar", k)
		if err := os.WriteFile(filepath.Join(modsDir, name), []byte("PK\x03\x04"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := mgr.TrashMod("s1", "mods", name); err != nil {
			t.Fatal(err)
		}
	}
	for k := 1; k <= 3; k++ {
		if _, err := os.Lstat(filepath.Join(trashDir, fmt.Sprintf("legacy-%d.jar", k))); err != nil {
			t.Fatalf("满 5 次前老散文件 legacy-%d.jar 应保留：%v", k, err)
		}
	}

	// 第 5 次新删：超过 5 次，最早的整批老散文件一起清理
	if err := os.WriteFile(filepath.Join(modsDir, "new-5.jar"), []byte("PK\x03\x04"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.TrashMod("s1", "mods", "new-5.jar"); err != nil {
		t.Fatal(err)
	}
	for k := 1; k <= 3; k++ {
		if _, err := os.Lstat(filepath.Join(trashDir, fmt.Sprintf("legacy-%d.jar", k))); !os.IsNotExist(err) {
			t.Fatalf("第 6 次后老散文件 legacy-%d.jar 应整批删除", k)
		}
	}
	for k := 1; k <= 5; k++ {
		if _, err := os.Lstat(filepath.Join(trashDir, fmt.Sprintf("new-%d.jar", k))); err != nil {
			t.Fatalf("最近 5 次的 new-%d.jar 应保留：%v", k, err)
		}
	}
}

func TestModTrashBatchesCorruptAndOversizedDegradeSafely(t *testing.T) {
	runCase := func(t *testing.T, badContent []byte) {
		t.Helper()
		dir := t.TempDir()
		modsDir := filepath.Join(dir, "mods")
		trashRoot := filepath.Join(dir, filepath.FromSlash(ModTrashDir))
		trashDir := filepath.Join(trashRoot, "mods")
		if err := os.MkdirAll(modsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(trashDir, "keep-subdir"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(trashDir, "old-1.jar"), []byte("PK\x03\x04"), 0o644); err != nil {
			t.Fatal(err)
		}
		batchesPath := filepath.Join(trashRoot, modTrashBatchesFile)
		if err := os.WriteFile(batchesPath, badContent, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(modsDir, "fresh-1.jar"), []byte("PK\x03\x04"), 0o644); err != nil {
			t.Fatal(err)
		}

		mgr := &Manager{
			insts: map[string]*Instance{
				"s1": {
					Settings: Settings{Name: "s1", Core: "fabric", MC: "1.20.1"},
					Dir:      dir,
					state:    "stopped",
				},
			},
		}
		if _, err := mgr.TrashMod("s1", "mods", "fresh-1.jar"); err != nil {
			t.Fatalf("batches.json 异常时 TrashMod 应安全退化：%v", err)
		}
		for _, keepName := range []string{"old-1.jar", "fresh-1.jar"} {
			if _, err := os.Lstat(filepath.Join(trashDir, keepName)); err != nil {
				t.Fatalf("安全退化后应保留 %s：%v", keepName, err)
			}
		}
		if st, err := os.Lstat(filepath.Join(trashDir, "keep-subdir")); err != nil || !st.IsDir() {
			t.Fatalf("非普通文件（子目录）不应被误删")
		}
		b, err := os.ReadFile(batchesPath)
		if err != nil {
			t.Fatal(err)
		}
		if len(b) > modTrashBatchesMaxBytes {
			t.Fatalf("重写后的 batches.json 不应超限：%d", len(b))
		}
		var store modTrashBatchStore
		if err := json.Unmarshal(b, &store); err != nil {
			t.Fatalf("重写后的 batches.json 应为合法 JSON：%v", err)
		}
	}

	t.Run("损坏JSON安全退化", func(t *testing.T) {
		runCase(t, []byte("{corrupt-json"))
	})
	t.Run("超过1MB安全退化", func(t *testing.T) {
		huge := []byte(`{"subs":{"mods":[{"id":"b1","files":["` + strings.Repeat("a", modTrashBatchesMaxBytes+128) + `"]}]}}`)
		runCase(t, huge)
	})
}
