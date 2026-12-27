//go:build !windows

package worldimport

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUncertainSessionLockIsBusy(t *testing.T) {
	dir := t.TempDir()
	if held, err := sessionLockHeld(dir); err != nil || held {
		t.Fatal("未创建锁文件应放行")
	}
	p := filepath.Join(dir, "session.lock")
	if err := os.Symlink("missing", p); err != nil {
		t.Fatal(err)
	}
	if held, err := sessionLockHeld(dir); err != nil || !held {
		t.Fatal("损坏链接必须阻止操作")
	}
	other := t.TempDir()
	if err := os.Mkdir(filepath.Join(other, "session.lock"), 0700); err != nil {
		t.Fatal(err)
	}
	if held, err := sessionLockHeld(other); err != nil || !held {
		t.Fatal("非普通文件必须阻止操作")
	}
}
