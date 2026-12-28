package cases

import (
	"os"
	"path/filepath"
	"strings"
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
			after.wait(6 * 24 * time.Hour)
			now, ok := tc.current[name]
			if !ok {
				now = after.clock().Add(-time.Hour)
				after.set(func() { after.probe.CreatedAt = now })
			}
			after.crash("java-version", "新故障")
			got := after.one()
			if got.ID == old.ID {
				t.Fatal("不应把新故障追加到旧记录")
			}
			if again := benchWithInstances(t, dir, map[string]time.Time{name: now}).one(); again.ID != got.ID {
				t.Fatal("再次重启后应只保留本次新建服务器的故障")
			}
			replaced := benchWithInstances(t, dir, map[string]time.Time{name: now.Add(time.Minute)})
			replaced.none("再换一台同名服务器，不应沿用旧记录")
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

func TestFeedbackDoesNotAdoptRecreatedInstance(t *testing.T) {
	const name = "周末生存服"
	created := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		label        string
		old, current map[string]time.Time
		keep         bool
	}{
		{"同一服务器", map[string]time.Time{name: created}, map[string]time.Time{name: created}, true},
		{"同名重建的服务器", map[string]time.Time{name: created}, map[string]time.Time{name: created.Add(time.Hour)}, false},
		{"旧格式反馈", nil, map[string]time.Time{name: created.Add(5 * 24 * time.Hour)}, false},
		{"离线删除", map[string]time.Time{name: created}, map[string]time.Time{}, false},
	} {
		t.Run(tc.label, func(t *testing.T) {
			dir := t.TempDir()
			b := benchWithInstances(t, dir, tc.old)
			if err := b.s.DraftBug(name, "", "", BugEdit{Problem: ptr("无法打开")}); err != nil {
				t.Fatal(err)
			}
			id := b.s.Feedback()[0].ID
			after := benchWithInstances(t, dir, tc.current)
			list := after.s.Feedback()
			if len(list) != 1 || list[0].ID != id || list[0].Title != "无法打开" {
				t.Fatalf("反馈本身应保留：%+v", list)
			}
			if (list[0].Inst == name) != tc.keep {
				t.Errorf("反馈关联到错误的服务器：%+v", list[0])
			}
			report, err := after.s.Report(id, nil)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(report.Text, "核心：") != tc.keep || strings.Contains(report.Text, "Java：") != tc.keep {
				t.Fatalf("环境段不符合记录归属：%s", report.Text)
			}
		})
	}
}

func TestFeedbackRechecksInstanceAtPreview(t *testing.T) {
	b := newBugBench(t)
	b.set(func() { b.probe.CreatedAt = b.now.Add(-2 * time.Hour) })
	if err := b.s.DraftBug("周末生存服", "", "", BugEdit{Problem: ptr("反馈")}); err != nil {
		t.Fatal(err)
	}
	id := b.s.Feedback()[0].ID
	b.set(func() { b.probe.CreatedAt = b.now.Add(-time.Hour); b.probe.Env.Core = "paper"; b.probe.Env.Java = 21 })
	r, err := b.s.Report(id, nil)
	if err != nil || strings.Contains(r.Text, "核心：") || strings.Contains(r.Text, "Java：") {
		t.Fatalf("不得把同名新服务器的环境写入原反馈：%+v，%v", r, err)
	}
}
