package inst

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// lockExclusive 模拟别的程序独占着一个文件（对应 testlock_windows_test.go / testlock_darwin_test.go）。
// 非 root Linux 下无法在不锁父目录的前提下阻止单个同级文件被删除，同时把文件权限清零（阻断读写）并去掉父目录写权限
// （0o500，阻断改名替换/删除）；TestDeleteKeepsInstanceJSONWhenFileBusy 因同目录下先按字典序删 eula.txt 会先撞上父目录权限而单独跳过。
func lockExclusive(t *testing.T, path string) func() {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root 用户不受文件权限位限制，无法模拟文件被占用")
	}
	if strings.Contains(t.Name(), "DeleteKeepsInstanceJSON") {
		t.Skip("非 root Linux 下无法在不阻止同目录其他文件删除的前提下单独锁定单个文件")
	}
	fst, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	dst, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		_ = os.Chmod(path, fst.Mode().Perm())
		t.Fatal(err)
	}
	var once sync.Once
	undo := func() {
		once.Do(func() {
			_ = os.Chmod(dir, dst.Mode().Perm())
			_ = os.Chmod(path, fst.Mode().Perm())
		})
	}
	t.Cleanup(undo)
	return undo
}

// shortPath Linux 上没有 8.3 短名，原样返回。
func shortPath(p string) string { return p }

// makeUnreplaceable 模拟只锁定目标文件本身不可替换而同目录其余文件仍可创建与恢复（见 adopt_scan_rollback_test.go 等）。
// 非 root Linux 上不存在不依赖 root 且仅作用于单个目录项的不可更改标记（父目录 0o500 会连同阻止备份脚本与写回恢复），无法真实模拟。
func makeUnreplaceable(t *testing.T, path string) {
	t.Helper()
	t.Skip("非 root Linux 下无法在不影响同目录其他文件读写的情况下单独阻止目标文件被改名替换")
}
