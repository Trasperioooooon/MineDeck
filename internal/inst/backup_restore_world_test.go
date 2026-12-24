package inst

import (
	"os"
	"path/filepath"
	"testing"
)

// 还原备份只换世界：备份列表认得任何放进备份文件夹的 zip，包里可能还有 server.properties、名单、模组和配置。

// propsNow 还原前这台服务器自己的设置，和下面各个包里带的都不一样。
const propsNow = "level-name=world\nonline-mode=false\nview-distance=20\n"

// putBackup 在实例 s 的备份文件夹里放一份打好的包（路径 → 内容），返回文件名。
func putBackup(t *testing.T, entries map[string]string) string {
	t.Helper()
	const file = "20200101-000000.zip"
	b, err := os.ReadFile(zipOf(t, entries))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(backupDirOf("s"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backupDirOf("s"), file), b, 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

// restoredTree 服务器文件夹里的全部文件。instance.json 不算：还原以后要在里面记下世界从哪份备份来。
func restoredTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := treeOf(t, dir)
	delete(out, "instance.json")
	return out
}

// 整个服务器文件夹打成的包：还原以后世界是包里的，别的文件和还原前一字不差，包里的模组、配置、名单也没有放出来。
func TestRestoreWholeServerZipReplacesOnlyWorld(t *testing.T) {
	m, dir := tempInstance(t)
	writeTree(t, dir, map[string]string{
		"server.properties":       propsNow,
		"ops.json":                "现在的管理员",
		"world/stale.dat":         "只有现在的世界里有",
		"world_the_end/stale.dat": "只有现在的末地里有",
	})
	file := putBackup(t, map[string]string{
		"server.properties":                   "level-name=world\nonline-mode=true\nview-distance=10\n",
		"ops.json":                            "打包时的管理员",
		"whitelist.json":                      "[]",
		"mods/old.jar":                        "jar",
		"config/x.toml":                       "x=1",
		"world/level.dat":                     "backup",
		"world/region/r.0.0.mca":              "region",
		"world_nether/DIM-1/region/r.0.0.mca": "nether",
	})
	if err := m.RestoreBackup("s", file); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"server.properties":                   propsNow,
		"ops.json":                            "现在的管理员",
		"world/level.dat":                     "backup",
		"world/region/r.0.0.mca":              "region",
		"world_nether/DIM-1/region/r.0.0.mca": "nether",
	}
	if got := restoredTree(t, dir); !maps2Equal(got, want) {
		t.Errorf("还原以后服务器文件夹里是\n%q\n应为\n%q", got, want)
	}
	if !consoleHas(m.insts["s"], "5 个") {
		t.Errorf("控制台应说明有 5 个文件没有还原：%q", m.insts["s"].Console.Lines())
	}
}

// 备份以后改过 level-name：备份里的世界放进现在的世界名下面，不另起旧名字的文件夹，server.properties 不改。
func TestRestoreIntoCurrentLevelName(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"改了名字", "world", "survival"},
		{"打包时在子文件夹里", "worlds/main", "world"},
		{"现在在子文件夹里", "world", "worlds/main"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, dir := tempInstance(t)
			if err := os.RemoveAll(filepath.Join(dir, "world")); err != nil {
				t.Fatal(err)
			}
			props := "level-name=" + tc.to + "\nonline-mode=false\n"
			writeTree(t, dir, map[string]string{
				"server.properties":         props,
				tc.to + "/level.dat":        "current",
				tc.to + "/stale.dat":        "只有现在的世界里有",
				tc.to + "_nether/level.dat": "current nether",
				"unrelated/level.dat":       "不相干的另一个世界",
			})
			file := putBackup(t, map[string]string{
				tc.from + "/level.dat":         "backup",
				tc.from + "/region/r.0.0.mca":  "region",
				tc.from + "_nether/level.dat":  "backup nether",
				tc.from + "_the_end/level.dat": "backup end",
			})
			if err := m.RestoreBackup("s", file); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{
				"server.properties":          props,
				tc.to + "/level.dat":         "backup",
				tc.to + "/region/r.0.0.mca":  "region",
				tc.to + "_nether/level.dat":  "backup nether",
				tc.to + "_the_end/level.dat": "backup end",
				"unrelated/level.dat":        "不相干的另一个世界",
			}
			if got := restoredTree(t, dir); !maps2Equal(got, want) {
				t.Errorf("还原以后服务器文件夹里是\n%q\n应为\n%q", got, want)
			}
			if i := m.insts["s"]; !consoleHas(i, "「"+tc.from+"」") || !consoleHas(i, "「"+tc.to+"」") {
				t.Errorf("控制台应说明 %s 放进了 %s：%q", tc.from, tc.to, i.Console.Lines())
			}
		})
	}
}

// MineDeck 自己做的备份走完整的一遍：备份、改世界名、再还原。
func TestRestoreOwnBackupAfterRenamingWorld(t *testing.T) {
	m, dir := tempInstance(t)
	file, err := m.CreateBackup("s", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "world"), filepath.Join(dir, "survival")); err != nil {
		t.Fatal(err)
	}
	const props = "level-name=survival\n"
	writeTree(t, dir, map[string]string{"server.properties": props, "survival/level.dat": "之后又玩了一阵"})
	if err := m.RestoreBackup("s", file); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"server.properties": props, "survival/level.dat": "current"}
	if got := restoredTree(t, dir); !maps2Equal(got, want) {
		t.Errorf("还原以后服务器文件夹里是\n%q\n应为\n%q", got, want)
	}
}
