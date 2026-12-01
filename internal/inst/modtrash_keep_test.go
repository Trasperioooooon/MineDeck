package inst

import (
	"fmt"
	"os"
	"path/filepath"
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
