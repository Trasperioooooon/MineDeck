package cases

import (
	"testing"
	"time"
)

func TestReattachInCurrentProcess(t *testing.T) {
	const name = "周末生存服"
	created := time.Date(2026, 12, 19, 1, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, key                string
		recovered, changed, want bool
	}{
		{"同一实例再次登记", "folder", false, false, true},
		{"原文件夹修复设置", "folder", true, true, true},
		{"同名的新文件夹", "new", true, true, false},
		{"同路径新建", "folder", false, true, false},
		{"旧记录缺少文件夹依据", "", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			b := benchWithInstances(t, dir, map[string]time.Time{name: created})
			b.set(func() { b.probe.FolderID = tc.key })
			b.crash("java-version", "旧记录")
			id := b.one().ID
			after := benchWithInstances(t, dir, map[string]time.Time{})
			after.none("未登记时应隐藏")
			now := created
			if tc.changed {
				now = now.Add(48 * time.Hour)
			}
			after.s.o.Current = func(inst string) (InstanceIdentity, bool) {
				return InstanceIdentity{CreatedAt: now, FolderID: "folder", Recovered: tc.recovered}, inst == name
			}
			if tc.want {
				if got := after.one(); got.ID != id {
					t.Fatal("没有恢复原记录")
				}
				if again := benchWithInstances(t, dir, map[string]time.Time{name: now}).one(); again.ID != id {
					t.Fatal("重启后再次丢失")
				}
			} else {
				after.none("不能把无法确定归属的记录交给另一台服务器")
			}
		})
	}
}
