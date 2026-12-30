package inst

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRestoreVolumeNameClash(t *testing.T) {
	for _, tc := range []struct{ a, b string }{
		{"data/Raids.dat", "data/raids.dat"},
		{"data/\u1fb4", "data/\u1fb3\u0301"},
		{"data/\u1fb3\u0301", "data/\u1fb4/item"},
		{"data/adım", "data/adim"},
		{"data/ß", "data/ẞ"},
		{"data/ϴ", "data/θ"},
		{"data/σ", "data/ς"},
		{"data/K", "data/K"},
		{"data/顔", "data/顔\u200d"},
		{"data/福", "data/福"},
		{"data/Ａ", "data/ａ"},
		{"data/μ", "data/µ"},
		{"data/が", "data/か\u3099"},
		{"data/Straße", "data/strasse"},
		{"data/café.dat", "data/cafe\u0301.dat"},
		{"a/b/é", "A/B/E\u0301/item"},
		{"données", "donne\u0301es/"},
	} {
		t.Run(tc.a, func(t *testing.T) {
			m, dir := tempInstance(t)
			// 用同卷的独立文件夹确认这两个名称在目标卷上确实相同。
			probe := filepath.Join(dir, "probe")
			writeTree(t, probe, map[string]string{tc.a: "probe"})
			// 部分外接盘列出的名称经过了规范化，直接用创建文件时的名称清理。
			defer os.Remove(filepath.Join(probe, tc.a))
			alt := strings.TrimSuffix(strings.TrimSuffix(tc.b, "/item"), "/")
			_, err := os.Stat(filepath.Join(probe, alt))
			distinct := os.IsNotExist(err)
			if !distinct && err != nil {
				t.Fatal(err)
			}
			file := putBackup(t, map[string]string{"world/level.dat": "backup", "world/" + tc.a: "first", "world/" + tc.b: ""})
			err = m.RestoreBackup("s", file)
			if distinct {
				defer os.Remove(filepath.Join(dir, "world", tc.a))
				defer os.Remove(filepath.Join(dir, "world", alt))
				if strings.HasSuffix(tc.b, "/item") {
					defer os.Remove(filepath.Join(dir, "world", tc.b))
				}
				if err != nil || readLevel(t, dir) != "backup" || mustRead(t, filepath.Join(dir, "world", tc.a)) != "first" {
					t.Fatalf("此卷应能保留两个文件：%v", err)
				}
				if _, err := os.Stat(filepath.Join(dir, "world", tc.b)); err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "同一个位置") || readLevel(t, dir) != "current" || len(backupFiles(t, m)) != 1 {
				t.Fatalf("应在备份与删除旧世界前拒绝，实际 %v", err)
			}
		})
	}
}

func TestRestoreVolumeRules(t *testing.T) {
	orig := restoreVolumeNames
	t.Cleanup(func() { restoreVolumeNames = orig })
	for _, tc := range []struct {
		name  string
		names restoreNames
		files map[string]string
		want  string
	}{
		{"FAT尾部点", restoreNames{fat: true}, map[string]string{"world/data./map": "file"}, "非法路径"},
		{"exFAT通配符", restoreNames{fat: true}, map[string]string{"world/data/a*.json": "file"}, "非法路径"},
		{"FAT文件", restoreNames{fat: true}, map[string]string{"world/data/12:34.json": "file"}, "12:34.json"},
		{"exFAT上级目录", restoreNames{fat: true}, map[string]string{"world_nether/dim:1/data": "file"}, "dim:1"},
		{"不区分大小写", restoreNames{fold: true}, map[string]string{"world/Map": "a", "world/map": "b"}, "同一个位置"},
		{"区分大小写的Mac卷", restoreNames{normalize: true}, map[string]string{"world/é": "a", "world/e\u0301": "b"}, "同一个位置"},
		{"希腊文组合标记顺序", restoreNames{fold: true, normalize: true}, map[string]string{"world/\u1fb4": "a", "world/\u1fb3\u0301": "b"}, "同一个位置"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, dir := tempInstance(t)
			restoreVolumeNames = func(dest string) (restoreNames, error) {
				if dest != dir {
					t.Fatalf("应查询服务器所在的卷，实际 %q", dest)
				}
				return tc.names, nil
			}
			tc.files["world/level.dat"] = "saved"
			file := putBackup(t, tc.files)
			err := m.RestoreBackup("s", file)
			if err == nil || !strings.Contains(err.Error(), tc.want) || readLevel(t, dir) != "current" || len(backupFiles(t, m)) != 1 {
				t.Fatalf("应在备份与删除旧世界前拒绝，实际 %v", err)
			}
		})
	}
}

func TestRestoreNormalizedWorld(t *testing.T) {
	files := map[string]string{"café/level.dat": "old", "cafe\u0301/region/map": "first", "cafe\u0301_nether/level.dat": "nether", "lobby/level.dat": "second", "server.properties": "level-name=caf\\u00e9\n"}
	rules := restoreNames{normalize: true, fold: true}
	w, err := planWorldRestore(packFiles(t, files), "survival", rules)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.entries) != 3 {
		t.Fatalf("不能漏掉另一种写法的区块或下界：%+v", w)
	}
	files["café/region/map"] = "conflict"
	if _, err := planWorldRestore(packFiles(t, files), "survival", rules); err == nil || !strings.Contains(err.Error(), "同一个位置") {
		t.Fatalf("应拦截世界名等价时的覆盖：%v", err)
	}
}

func TestRestoreDistinctNames(t *testing.T) {
	for _, tc := range []struct {
		name  string
		rules restoreNames
		paths []string
	}{
		{"Unix", restoreNames{}, []string{"Map", "map", "é", "e\u0301"}},
		{"区分大小写的Mac卷", restoreNames{normalize: true}, []string{"Map", "map"}},
		{"FAT", restoreNames{fold: true, fat: true}, []string{"é", "e\u0301"}},
		{"不区分大小写的Mac卷", restoreNames{normalize: true, fold: true}, []string{"file", "fıle"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{"world/level.dat": "data"}
			for _, name := range tc.paths {
				files["world/"+name] = name
			}
			w, err := planWorldRestore(packFiles(t, files), "survival", tc.rules)
			if err != nil || len(w.entries) != len(files) {
				t.Fatalf("应保留全部文件：%v %+v", err, w)
			}
		})
	}
}

// 检查实际挂载卷能否保存含冒号的文件，避免用待测的文件系统识别结果决定预期值。
func canSaveColonName(t *testing.T, dir string) bool {
	t.Helper()
	name := filepath.Join(dir, "colon:test")
	err := os.WriteFile(name, nil, 0600)
	if err != nil {
		other := filepath.Join(dir, "colon-test")
		if e := os.WriteFile(other, nil, 0o600); e != nil {
			t.Fatal(e)
		}
		if e := os.Remove(other); e != nil {
			t.Fatal(e)
		}
		return false
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	return true
}

func TestRestoreVolumeNameProbeCleanup(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		a, b string
		same bool
	}{
		{"data/点", "data/点", true}, {"data/甲", "data/乙", false}, {"data/甲/地图", "data/乙/地图", false},
		{"data/._甲", "data/._乙", false},
	} {
		r := restoreNames{probeDir: dir}
		same, err := r.samePath(tc.a, tc.b)
		if err != nil || same != tc.same {
			t.Errorf("比较 %s 和 %s：%v %v", tc.a, tc.b, same, err)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Errorf("留有临时目录：%v %v", files, err)
	}
}
