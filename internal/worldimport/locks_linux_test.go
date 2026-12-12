package worldimport

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"minedeck/internal/atomicfile"
)

// 别的程序占着文件、文件夹（见 locks_windows_test.go / locks_darwin_test.go）。
// 非 root Linux 下无法不依赖 root 给文件加不可更改标记：
// - lockDirExclusive：目录权限清零（0o000），阻断读目录；
// - lockFileExclusive：目标文件权限清零（0o000），阻断直接打开读写，同时保持父目录可写，避免误伤同目录兄弟文件夹移动；
// - lockFileNoWrite：保留文件读权限并去掉写位；若已在 atomicfile.Hook 中触发则立即去掉父目录写权限（0o500），
//   否则挂接 atomicfile.Hook，等到原子写入准备替换该目标文件那一刻再去掉父目录写权限，避免提前阻断同目录其他移动操作；
// root 用户不受权限位约束时跳过。

func lockDirExclusive(t *testing.T, dir string) (unlock func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root 用户不受文件权限位限制，无法模拟目录不可读")
	}
	st, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("没能占住 %s：%v", dir, err)
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatalf("没能占住 %s：%v", dir, err)
	}
	var once sync.Once
	undo := func() {
		once.Do(func() {
			_ = os.Chmod(dir, st.Mode().Perm())
		})
	}
	t.Cleanup(undo)
	return undo
}

func lockFileExclusive(t *testing.T, path string) (unlock func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root 用户不受文件权限位限制，无法模拟文件独占")
	}
	fst, err := os.Stat(path)
	if err != nil {
		t.Fatalf("没能占住 %s：%v", path, err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatalf("没能占住 %s：%v", path, err)
	}
	var once sync.Once
	undo := func() {
		once.Do(func() {
			_ = os.Chmod(path, fst.Mode().Perm())
		})
	}
	t.Cleanup(undo)
	return undo
}

// lockFileNoWrite 别人还能读它，但改不了、换不掉。
func lockFileNoWrite(t *testing.T, path string) (unlock func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root 用户不受文件权限位限制，无法模拟只读不可替换")
	}
	fst, err := os.Stat(path)
	if err != nil {
		t.Fatalf("没能占住 %s：%v", path, err)
	}
	dir := filepath.Dir(path)
	dst, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("没能占住 %s：%v", path, err)
	}
	if err := os.Chmod(path, fst.Mode().Perm()&^0o222); err != nil {
		t.Fatalf("没能占住 %s：%v", path, err)
	}
	var active atomic.Bool
	active.Store(true)
	hookInstalled := false
	prevHook := atomicfile.Hook
	if prevHook != nil {
		if err := os.Chmod(dir, 0o500); err != nil {
			_ = os.Chmod(path, fst.Mode().Perm())
			t.Fatalf("没能占住 %s：%v", path, err)
		}
	} else {
		cleanPath := filepath.Clean(path)
		hookInstalled = true
		atomicfile.Hook = func(target string) {
			if active.Load() && filepath.Clean(target) == cleanPath {
				_ = os.Chmod(dir, 0o500)
			}
		}
	}
	var once sync.Once
	undo := func() {
		once.Do(func() {
			active.Store(false)
			if hookInstalled {
				atomicfile.Hook = nil
			}
			_ = os.Chmod(dir, dst.Mode().Perm())
			_ = os.Chmod(path, fst.Mode().Perm())
		})
	}
	t.Cleanup(undo)
	return undo
}
