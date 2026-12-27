package cases

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecreatedInstanceDoesNotInheritCases(t *testing.T) {
	const name = "周末生存服"
	created := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name         string
		old, current map[string]time.Time
	}{
		{"同名但日期不同", map[string]time.Time{name: created}, map[string]time.Time{name: created.Add(time.Hour)}},
		{"旧格式", nil, map[string]time.Time{name: created.Add(5 * 24 * time.Hour)}},
		{"程序重启后才新建", nil, map[string]time.Time{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			before := benchWithInstances(t, dir, tc.old)
			before.crash("java-version", "旧故障")
			old := before.one()
			if again := benchWithInstances(t, dir, tc.old).one(); again.ID != old.ID {
				t.Fatal("同一服务器重开时应保留故障")
			}
			after := benchWithInstances(t, dir, tc.current)
			after.none("同名新服务器不应显示旧的故障")
			after.crash("java-version", "新故障")
			if got := after.one(); got.ID == old.ID {
				t.Fatal("不应把新故障追加到旧记录")
			}
			if _, err := os.Stat(filepath.Join(dir, old.ID+".json")); err != nil {
				t.Fatalf("不得删除旧文件：%v", err)
			}
		})
	}
}

func TestExistingInstanceKeepsLegacyCasesAndFeedback(t *testing.T) {
	const name = "周末生存服"
	b := newBench(t, t.TempDir())
	b.crash("java-version", "原记录")
	id := b.one().ID
	if err := b.s.DraftBug(name, "", "", BugEdit{Problem: ptr("问题")}); err != nil {
		t.Fatal(err)
	}
	current := benchWithInstances(t, b.dir, map[string]time.Time{name: b.clock().Add(-time.Hour)})
	if current.one().ID != id {
		t.Fatal("同一实例的原记录应保留")
	}
	removed := benchWithInstances(t, b.dir, map[string]time.Time{})
	if len(removed.s.Feedback()) != 1 {
		t.Fatal("反馈不应随服务器消失")
	}
}
