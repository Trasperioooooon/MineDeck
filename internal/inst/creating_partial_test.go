package inst

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/msg"
)

// 让 RemoveAll 可以删掉记号，却删不完存档。恢复写入权限以后从首页重试。
func TestPartialDiscardStillListed(t *testing.T) {
	m, _ := adoptEnv(t)
	dir := newCreatingLeftover(t, app.ServersDir, "partial")
	world := filepath.Join(dir, "world")
	id := leftoverID(app.ServersDir, "partial")
	var release func() error
	if runtime.GOOS == "windows" {
		f, err := os.Open(filepath.Join(world, "level.dat"))
		if err != nil {
			t.Fatal(err)
		}
		release = f.Close
	} else {
		if os.Geteuid() == 0 {
			t.Skip("管理员可删除只读文件夹中的文件")
		}
		if err := os.Chmod(world, 0555); err != nil {
			t.Fatal(err)
		}
		release = func() error { return os.Chmod(world, 0755) }
	}
	t.Cleanup(func() {
		if release != nil {
			_ = release()
		}
	})
	var pe *fs.PathError
	if err := m.DiscardCreatingLeftover(id, true); !errors.As(err, &pe) {
		t.Fatalf("缺少原始删除错误 %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	release = nil
	if !creatingMarkerOwned(dir) || leftoverIDIn(t, m.CreatingLeftovers(), filepath.Base(app.ServersDir)) != id {
		t.Fatal("部分删除后丢失创建记号或编号")
	}
	if err := m.DiscardCreatingLeftover(id, true); err != nil || pathExists(dir) {
		t.Fatalf("未能重试 %v", err)
	}
}

func TestRestoreMarkerOnlyOnOriginalUnregisteredDir(t *testing.T) {
	for _, file := range []string{"instance.json", settingsBackup, "instance.json.tmp", CreatingMarker, "replacement"} {
		t.Run(file, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "old")
			if err := os.Mkdir(dir, 0755); err != nil {
				t.Fatal(err)
			}
			original, err := os.Lstat(dir)
			if err != nil {
				t.Fatal(err)
			}
			err = removeMarkedDir(dir, "partial", original, func(path string) error {
				if file == "replacement" {
					if err := os.Rename(path, dir+"-moved"); err != nil {
						t.Fatal(err)
					}
					if err := os.Mkdir(path, 0755); err != nil {
						t.Fatal(err)
					}
				} else {
					writeTree(t, path, map[string]string{file: "keep"})
				}

				return fs.ErrPermission
			})
			if !errors.Is(err, fs.ErrPermission) {
				t.Fatal("原始错误丢失")
			}
			b, err := os.ReadFile(filepath.Join(dir, CreatingMarker))
			if file == CreatingMarker {
				if err != nil || string(b) != "keep" {
					t.Fatal("覆盖了原文件")
				}
			} else if !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("不应补写记号 %v", err)
			}
		})
	}
}

// 没有创建记号的文件夹只删得掉空的。里面有东西时要说清不是这次建的，别的原因删不掉时不能这样断言。
func TestDiscardUnmarkedDirReason(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "taken")
	keep := filepath.Join(dir, "keep.txt")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keep, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := discardCreatingDir(dir, "taken")
	if m := msg.FromError(err); m == nil || m.ID != "install.cleanup.foreign" || !strings.Contains(err.Error(), "不是这次建的东西") {
		t.Fatalf("里面有别人的文件：%v", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("别人的文件不能动：%v", err)
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return // 下面靠上级文件夹不可写来造成失败
	}
	parent := filepath.Join(t.TempDir(), "locked")
	empty := filepath.Join(parent, "empty")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(parent, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o755) })
	err = discardCreatingDir(empty, "empty")
	if m := msg.FromError(err); m == nil || m.ID != "install.cleanup.unremoved" || strings.Contains(err.Error(), "不是这次建的") {
		t.Fatalf("没有权限：%v", err)
	}
}
