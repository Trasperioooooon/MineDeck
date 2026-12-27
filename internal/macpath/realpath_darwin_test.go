package macpath

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// 接管目录时先按打开的文件取回磁盘路径，随后才逐字判断两个目录是否重叠。
func TestPathAliasesDarwin(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "Foo")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const name = "World.dat"
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
		t.Fatal(err)
	}
	real, err := RealPathStrict(dir)
	if err != nil || filepath.Base(real) != "Foo" {
		t.Fatalf("无法确认原目录的磁盘路径：%q %v", real, err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ label, alias, file string }{
		{"大小写", filepath.Join(root, "foo"), "world.dat"},
		{"firmlink", filepath.Join("/System/Volumes/Data", dir), name},
	} {
		t.Run(tc.label, func(t *testing.T) {
			other, err := os.Stat(tc.alias)
			if errors.Is(err, os.ErrNotExist) || err == nil && !os.SameFile(info, other) {
				t.Skip("当前卷不支持这种别名")
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := RealPathStrict(tc.alias)
			if err != nil || got != real {
				t.Fatalf("同一目录返回不同的路径：%q / %q，%v", got, real, err)
			}
			f, path, err := OpenReal(filepath.Join(tc.alias, tc.file))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if path != filepath.Join(real, name) || !InsideReal(real, path) {
				t.Errorf("打开的文件没有落在原目录：%q / %q", path, real)
			}
		})
	}
}
