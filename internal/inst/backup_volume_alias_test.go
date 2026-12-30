package inst

import (
	"archive/zip"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 单独按实际卷的查找结果决定预期。不同目录里的区块不能混进所选世界，
// 但同一目录的不同 Unicode 表示都要带上，包括使用同一别名的下界。
func TestRestoreWorldDirectoryAliases(t *testing.T) {
	for _, tc := range []struct{ a, b string }{
		{"a", "a\u200d"}, {"a\u200d", "a"},
		{"顔", "顔\u200d"}, {"福", "福"}, {"K", "K"}, {"σ", "ς"}, {"fıle", "file"}, {"café", "cafe\u0301"}, {"é", "É"}, {"µ", "μ"}, {"ß", "ẞ"},
	} {
		t.Run(tc.a, func(t *testing.T) {
			dir := t.TempDir()
			same := volumeAlias(t, tc.a, tc.b) || volumeAlias(t, tc.b, tc.a)
			names, err := volumeNames(dir)
			if err != nil {
				t.Fatal(err)
			}
			pack := map[string]string{tc.a + "/level.dat": "main", tc.b + "/region/r.0.0.mca": "chunk", tc.b + "_nether/level.dat": "nether"}
			w, err := planWorldRestore(packFiles(t, pack), tc.a, names)
			if err != nil {
				t.Fatal(err)
			}
			want := 1
			if same {
				want = 3
			}
			if len(w.entries) != want {
				t.Errorf("卷上 %q 与 %q 同名=%v，应选 %d 个文件，实际 %d", tc.a, tc.b, same, want, len(w.entries))
			}
		})
	}
}

// 目标盘落点按完整折叠检查，压缩包内的世界名不展开为多个字母。
func TestRestoreWorldNameDoesNotExpandLetters(t *testing.T) {
	files := map[string]string{"server.properties": "level-name=Stra\\u00dfe\n", "Straße/level.dat": "wanted", "strasse/custom.dat": "other"}
	for _, saved := range []bool{false, true} {
		if saved {
			files["strasse/level.dat"] = "another"
		}
		w, err := planWorldRestore(packFiles(t, files), "survival", restoreNames{normalize: true, fold: true})
		if err != nil || len(w.entries) != 1 || w.entries[0].f.Name != "Straße/level.dat" {
			t.Fatalf("应只选 server.properties 指定的世界：%v %+v", err, w)
		}
	}
}

func TestRestoreUnicodePathExtra(t *testing.T) {
	const raw = "world/cafe.dat"
	makeFile := func(decoded string) *zip.File {
		extra := make([]byte, 9)
		binary.LittleEndian.PutUint16(extra, 0x7075)
		binary.LittleEndian.PutUint16(extra[2:], uint16(5+len(decoded)))
		extra[4] = 1
		binary.LittleEndian.PutUint32(extra[5:], crc32.ChecksumIEEE([]byte(raw)))
		return &zip.File{FileHeader: zip.FileHeader{Name: raw, Extra: append(extra, decoded...)}}
	}
	entries := append(packFiles(t, map[string]string{"world/level.dat": "saved"}), makeFile("world/café.dat"), makeFile("world/cafe\u0301.dat"))
	names := restoreNames{normalize: true}
	if _, err := planWorldRestore(entries, "world", names); err == nil || !strings.Contains(err.Error(), "同一个位置") {
		t.Fatalf("回退名相同，解码后不同的文件不可相互覆盖：%v", err)
	}
	entries[2] = makeFile("world/café.dat")
	if _, err := planWorldRestore(entries, "world", names); err != nil {
		t.Fatalf("同一条目写了两次应保留原有处理：%v", err)
	}
}

func TestRestoreVolumeForbiddenCharacters(t *testing.T) {
	for _, r := range []restoreNames{{fat: true}, {windows: true}} {
		for _, c := range "*?\"<>|\\\u0001" {
			if err := r.checkName("world/not-yet-created/a" + string(c) + ".json"); err == nil {
				t.Errorf("不应允许 %q，规则 %+v", c, r)
			}
		}
	}
}

// 不存在的中间目录会让路径查询停在父级。不能等解压时才发现末级名称非法。
func TestRestoreWindowsMissingParent(t *testing.T) {
	old := restoreVolumeNames
	t.Cleanup(func() { restoreVolumeNames = old })
	restoreVolumeNames = func(dir string) (restoreNames, error) {
		return restoreNames{windows: true, fold: true, probeDir: dir}, nil
	}
	for _, c := range "*?\"<>|\x01" {
		m, dir := tempInstance(t)
		file := putBackup(t, map[string]string{"world/level.dat": "backup", "world/data/missing/a" + string(c) + ".json": "bad"})
		err := m.RestoreBackup("s", file)
		if err == nil || !strings.Contains(err.Error(), "非法路径") || readLevel(t, dir) != "current" || len(backupFiles(t, m)) != 1 {
			t.Fatalf("应在删除和自动备份前拒绝 %q：%v", c, err)
		}
	}
}

// 使用独立目录测量指定创建顺序下的实际查找结果。
func volumeAlias(t *testing.T, a, b string) bool {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, a), 0o700); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(filepath.Join(dir, a))
	_, err := os.Stat(filepath.Join(dir, b))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return err == nil
}

func TestRestoreVolumeShortNames(t *testing.T) {
	for _, pair := range [][2]string{{"é.dat", "É.dat"}, {"long-name-café.dat", "long-name-cafÉ.dat"}} {
		a, b := pair[0], pair[1]
		clash := volumeAlias(t, a, b) || volumeAlias(t, b, a)
		names, err := volumeNames(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			files := packFiles(t, map[string]string{"world/level.dat": "saved"})
			for _, n := range []string{a, b} {
				files = append(files, &zip.File{FileHeader: zip.FileHeader{Name: "world/data/" + n}})
			}
			_, err := planWorldRestore(files, "world", names)
			if (err != nil) != clash || err != nil && !strings.Contains(err.Error(), "同一个位置") {
				t.Errorf("%s 与 %s 可能发生覆盖=%v，预检结果 %v", a, b, clash, err)
			}
			a, b = b, a
		}
	}
}
