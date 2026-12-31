package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
)

// 没有被占用时 WriteInUse 和 Write 一样：目标在不在都写得成，不改穿硬链接的另一份，不留临时文件。
func TestWriteInUseLikeWriteWhenFree(t *testing.T) {
	dir := t.TempDir()
	p, other := filepath.Join(dir, "server.properties"), filepath.Join(dir, "other")
	if err := WriteInUse(p, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	linked := os.Link(p, other) == nil // 有的卷不能建硬链接，那时只看内容
	if err := WriteInUse(p, []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != "two" {
		t.Errorf("内容：%q", got)
	}
	if got, _ := os.ReadFile(other); linked && string(got) != "one" {
		t.Errorf("硬链接的另一份被改了：%q", got)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".minedeck-write-*")); len(left) != 0 {
		t.Errorf("留下了临时文件：%v", left)
	}
}
