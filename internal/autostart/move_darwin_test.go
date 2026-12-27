//go:build darwin && cgo

package autostart

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// 只移动临时目录中的测试副本。进程不重启时，登录项也应记录移动后的路径。
func TestLoginItemWhileMovingApp(t *testing.T) {
	const marker = "MINEDECK_TEST_MOVING_APP"
	const bin = "Contents/MacOS/MineDeck"
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if root := os.Getenv(marker); root != "" {
		if self != filepath.Join(root, "Old.app", bin) {
			t.Fatal("未运行临时测试副本")
		}
		path := testLoginPath(t)
		if err := os.Rename(filepath.Join(root, "Old.app"), filepath.Join(root, "New.app")); err != nil {
			t.Fatal(err)
		}
		if err := Set(true); err != nil {
			t.Fatal(err)
		}
		checkLoginItem(t, path, filepath.Join(root, "New.app", bin))
		return
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(root, "Old.app", bin)
	if err := os.MkdirAll(filepath.Dir(copyPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copyPath, data, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(copyPath, "-test.run=^TestLoginItemWhileMovingApp$")
	cmd.Dir, cmd.Env = root, append(os.Environ(), marker+"="+root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("移动应用后的登录项检查失败：%v\n%s", err, out)
	}
}
