package inst

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// OpenReal 只认普通文件：文件夹、备用数据流（「文件:流名」）都不返回，和 Mac 版一样；普通文件照常返回落点。
func TestOpenRealOnlyRegularFiles(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("main"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, real, err := OpenReal(file)
	if err != nil {
		t.Fatalf("普通文件应能打开：%v", err)
	}
	f.Close()
	if !strings.HasSuffix(strings.ToLower(real), `\a.txt`) {
		t.Errorf("落点应是这个文件：%q", real)
	}
	if f, _, err := OpenReal(dir); err == nil {
		f.Close()
		t.Error("文件夹不该打开成功")
	}
	if err := os.WriteFile(file+":note", []byte("stream"), 0o644); err != nil {
		t.Skipf("这个盘不支持备用数据流：%v", err)
	}
	if f, real, err := OpenReal(file + ":note"); err == nil {
		f.Close()
		t.Errorf("备用数据流不该打开成功：%q", real)
	}
}
