package atomicfile

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestPublishReadOnlyMode(t *testing.T) {
	for _, tc := range []struct {
		name  string
		write func(string, []byte, fs.FileMode) error
	}{{"新增", WriteNew}, {"受保护的替换", WriteProtected}, {"替换", Write}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "script")
			if tc.name != "新增" {
				if err := os.WriteFile(file, []byte("old"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(func() { _ = os.Chmod(file, 0600) })
			if err := tc.write(file, []byte("saved"), 0444); err != nil {
				t.Fatal(err)
			}
			if info, err := os.Stat(file); err != nil || info.Mode().Perm()&0222 != 0 {
				t.Errorf("没有保留只读权限：%v %v", info, err)
			}
			if content, err := os.ReadFile(file); err != nil || string(content) != "saved" {
				t.Errorf("文件内容不符：%q %v", content, err)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
				t.Errorf("应只留下目标文件：%v %v", entries, err)
			}
		})
	}
}
