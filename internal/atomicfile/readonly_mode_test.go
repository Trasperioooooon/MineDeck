package atomicfile

import (
	"errors"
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

// Windows 的 os.Remove 会处理普通文件的只读属性。校验失败和发布失败
// 分别由 writeTemp 与 removeTempIfLeft 清理，两条路径都不应留下临时文件。
func TestReadOnlyTempCleanupOnFailure(t *testing.T) {
	for _, step := range []string{"校验", "发布"} {
		t.Run(step, func(t *testing.T) {
			dir := t.TempDir()
			dst := filepath.Join(dir, "script")
			if err := os.WriteFile(dst, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			if step == "校验" {
				rejected := errors.New("拒绝测试内容")
				err := WriteChecked(dst, []byte("new"), 0444, func(tmp string) error {
					if st, err := os.Stat(tmp); err != nil || st.Mode().Perm()&0222 != 0 {
						t.Fatalf("校验时临时文件应已只读：%v %v", st, err)
					}
					return rejected
				})
				if !errors.Is(err, rejected) {
					t.Fatalf("应保留校验错误：%v", err)
				}
			} else if err := WriteNew(dst, []byte("new"), 0444); !errors.Is(err, fs.ErrExist) {
				t.Fatalf("不应覆盖已有文件：%v", err)
			}
			if b, err := os.ReadFile(dst); err != nil || string(b) != "old" {
				t.Fatalf("原文件被改动：%q %v", b, err)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || entries[0].Name() != "script" {
				t.Fatalf("只读临时文件应已清理：%v %v", entries, err)
			}
		})
	}
}
