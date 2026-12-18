package java

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAttack_T14_JavaZipEscape 验证 JRE 运行时解压器 extractZip 对 ../canary.txt、顶层剥离后穿越
// jdk-21/../../canary.txt、反斜杠穿越、软链接条目及外部哨兵零触碰与 realpath 边界不变量。
func TestAttack_T14_JavaZipEscape(t *testing.T) {
	sandbox := t.TempDir()
	canaryPath := filepath.Join(sandbox, "canary.txt")
	const canaryText = "JAVA_OUTSIDE_CANARY_SAFE"
	if err := os.WriteFile(canaryPath, []byte(canaryText), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name      string
		entries   []string
		symlink   bool
		mustError bool
	}{
		{"NonUniformDotDot", []string{"bin/java", "../canary.txt"}, false, true},
		{"UniformTopDotDot_StrippedInsideDest", []string{"../canary.txt"}, false, false},
		{"UniformTopStripTraversal", []string{"jdk-21/bin/java", "jdk-21/../../canary.txt"}, false, true},
		{"BackslashTraversal", []string{"bin/java", `jdk-21\..\..\canary.txt`}, false, true},
		{"SymlinkEntry", []string{"jdk-21/bin/java"}, true, false},
	}

	for _, tc := range cases {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, e := range tc.entries {
			w, _ := zw.Create(e)
			_, _ = w.Write([]byte("OVERWRITE_BY_JAVA_ZIP"))
		}
		if tc.symlink {
			sh := &zip.FileHeader{Name: "jdk-21/sym_out"}
			sh.SetMode(fs.ModeSymlink | 0o777)
			sw, _ := zw.CreateHeader(sh)
			_, _ = sw.Write([]byte("../../canary.txt"))
		}
		_ = zw.Close()

		zp := filepath.Join(sandbox, tc.name+".zip")
		if err := os.WriteFile(zp, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(sandbox, "dest_"+tc.name)
		err := extractZip(zp, dest)

		got, rerr := os.ReadFile(canaryPath)
		if rerr != nil || string(got) != canaryText {
			t.Fatalf("Java extractZip %s 触碰了外部哨兵: err=%v got=%q", tc.name, rerr, string(got))
		}
		if tc.mustError && err == nil {
			t.Errorf("Java extractZip %s 含路径穿越条目却未报错", tc.name)
		}
		if st, serr := os.Stat(dest); serr == nil && st.IsDir() {
			realDest, _ := filepath.EvalSymlinks(dest)
			_ = filepath.WalkDir(dest, func(p string, d fs.DirEntry, werr error) error {
				if werr != nil || p == dest {
					return nil
				}
				if d.Type()&fs.ModeSymlink != 0 {
					t.Errorf("Java extractZip %s 解出了真实 OS 符号链接: %s", tc.name, p)
				}
				if rp, rerr := filepath.EvalSymlinks(p); rerr == nil && realDest != "" {
					if !strings.HasPrefix(strings.ToLower(rp), strings.ToLower(realDest)+string(os.PathSeparator)) {
						t.Errorf("Java extractZip %s 解出文件 realpath 逃逸出 dest: %s -> %s", tc.name, p, rp)
					}
				}
				return nil
			})
		}
	}
}
