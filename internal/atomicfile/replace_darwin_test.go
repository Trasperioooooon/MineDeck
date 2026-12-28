package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestMacProtectedWrites(t *testing.T) {
	for _, tc := range []struct {
		name  string
		write func(string, []byte, fs.FileMode) error
	}{
		{"WriteProtected", WriteProtected},
		{"WriteChecked", func(p string, b []byte, mode fs.FileMode) error {
			return WriteChecked(p, b, mode, func(string) error { return nil })
		}},
		{"WriteCheckedWith", func(p string, b []byte, mode fs.FileMode) error {
			return WriteCheckedWith(p, b, mode, nil, nil)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "run.sh")
			if err := tc.write(path, []byte("old"), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0555); err != nil {
				t.Fatal(err)
			}
			before, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			err = tc.write(path, []byte("new"), 0755)
			var hint interface{ Hint() string }
			if !errors.Is(err, fs.ErrPermission) || !errors.As(err, &hint) || hint.Hint() != "run.sh 是只读文件，请取消只读后再试" {
				t.Fatalf("应拒绝替换只读文件并说明是哪一个：%v", err)
			}
			after, err := os.Lstat(path)
			if err != nil || !os.SameFile(before, after) || after.Mode().Perm() != 0555 {
				t.Fatalf("原文件或其权限已改变：%v %v", after, err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != "old" {
				t.Fatalf("原内容已改变：%q %v", data, err)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
				t.Fatalf("目录中应只留原文件：%v %v", entries, err)
			}
			if err := os.Chmod(path, 0755); err != nil {
				t.Fatal(err)
			}
			if err := tc.write(path, []byte("new"), 0755); err != nil {
				t.Fatalf("恢复写权限后应能保存：%v", err)
			}
		})
	}
}

func TestMacReadOnlyReplacement(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings")
	if err := os.WriteFile(path, []byte("old"), 0444); err != nil {
		t.Fatal(err)
	}
	if err := Write(path, []byte("updated"), 0644); err != nil {
		t.Fatalf("普通 Write 应能替换原来的只读文件：%v", err)
	}
	// 写入开始时可写，刷盘后变成只读。不得用普通 Write 覆盖新设置的保护。
	oldHook := Hook
	t.Cleanup(func() { Hook = oldHook })
	Hook = func(target string) {
		if err := os.Chmod(target, 0444); err != nil {
			t.Fatal(err)
		}
	}
	if err := Write(path, []byte("late"), 0644); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("不应覆盖刚改成只读的目标：%v", err)
	}
	// 写入开始时是只读文件，替换前另一个只读文件占据了原名。
	Hook = func(target string) {
		if err := os.Rename(target, target+".old"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte("other"), 0444); err != nil {
			t.Fatal(err)
		}
	}
	if err := Write(path, []byte("late"), 0644); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("不应覆盖另一个只读文件：%v", err)
	}
	for file, want := range map[string]string{path: "other", path + ".old": "updated"} {
		if data, err := os.ReadFile(file); err != nil || string(data) != want {
			t.Errorf("只读文件内容改变：%q %v", data, err)
		}
	}
}

func TestMacProtectedWriteReplacesLinkOnly(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "original")
	link := filepath.Join(dir, "link")
	if err := os.WriteFile(file, []byte("original"), 0444); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	if err := WriteProtected(link, []byte("new"), 0644); err != nil {
		t.Fatalf("替换的是链接本身：%v", err)
	}
	for path, want := range map[string]string{file: "original", link: "new"} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Errorf("文件内容不符：%q %v", data, err)
		}
	}
}
