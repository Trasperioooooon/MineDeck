package macpath

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/unix"
)

func hardlinkPair(t *testing.T) (string, string) {
	t.Helper()
	dir, err := RealPathStrict(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(dir, "forwarding.secret")
	second := filepath.Join(dir, "plugins", "fs.txt")
	if err := os.Mkdir(filepath.Dir(second), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(first, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(first, second); err != nil {
		t.Fatal(err)
	}
	return first, second
}

func checkHardlinkPath(t *testing.T, path, want string) {
	t.Helper()
	if got, err := RealPathStrict(path); err != nil || got != want {
		t.Fatalf("RealPathStrict(%q) = %q, %v，期望 %q", path, got, err, want)
	}
	if got := RealPath(path); got != want {
		t.Fatalf("RealPath(%q) = %q，期望 %q", path, got, want)
	}
	f, got, err := OpenReal(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if got != want {
		t.Fatalf("OpenReal(%q) = %q，期望 %q", path, got, want)
	}
}

func TestHardlinkConcurrentStat(t *testing.T) {
	first, second := hardlinkPair(t)
	for _, pair := range [][2]string{{first, second}, {second, first}} {
		path, other := pair[0], pair[1]
		t.Run(filepath.Base(path), func(t *testing.T) {
			ctx := t.Context()
			var wg sync.WaitGroup
			t.Cleanup(wg.Wait)
			for range 4 {
				wg.Go(func() {
					for ctx.Err() == nil {
						if _, err := os.Stat(other); err != nil {
							t.Error(err)
							return
						}
					}
				})
			}
			for range 256 {
				checkHardlinkPath(t, path, path)
			}
		})
	}
}

// 固定并发查询的顺序，确保另一个名字的查找发生在打开文件和读取路径之间。
func TestHardlinkLookupAfterOpen(t *testing.T) {
	first, second := hardlinkPair(t)
	for _, pair := range [][2]string{{first, second}, {second, first}} {
		path, other := pair[0], pair[1]
		t.Run(filepath.Base(path), func(t *testing.T) {
			fd, st, err := openPath(path, unix.O_RDONLY)
			if err != nil {
				t.Fatal(err)
			}
			defer unix.Close(fd)
			if _, err := os.Stat(other); err != nil {
				t.Fatal(err)
			}
			if got, ok := openedPath(path, fd, &st); !ok || got != path {
				t.Fatalf("查询 %q 后，%q 的路径变为 %q", other, path, got)
			}
		})
	}
}

func TestHardlinkChangedAfterOpen(t *testing.T) {
	_, path := hardlinkPair(t)
	fd, st, err := openPath(path, unix.O_RDONLY)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	if err := os.Rename(path, path+".moved"); err != nil {
		t.Fatal(err)
	}
	if got, ok := openedPath(path, fd, &st); ok || got != "" {
		t.Errorf("原目录项已改名，仍返回 %q", got)
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got, ok := openedPath(path, fd, &st); ok || got != "" {
		t.Errorf("原目录项已被另一个文件替换，仍返回 %q", got)
	}
}

func TestHardlinkDirectoryPermissions(t *testing.T) {
	_, link := hardlinkPair(t)
	dir := filepath.Dir(link)
	single := filepath.Join(dir, "single")
	child := filepath.Join(dir, "child")
	if err := os.WriteFile(single, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0100); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)

	// 父目录只有搜索权限时，解析单链接文件和子目录不需要列出父目录。
	checkHardlinkPath(t, single, single)
	if got, err := RealPathStrict(child); err != nil || got != child {
		t.Fatalf("RealPathStrict(%q) = %q, %v", child, got, err)
	}
	if _, err := os.ReadDir(dir); err == nil {
		t.Skip("当前进程仍有目录读取权限")
	} else if !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	if _, err := RealPathStrict(link); !errors.Is(err, ErrRealPath) {
		t.Errorf("无法读取硬链接的目录项时，RealPathStrict 返回 %v", err)
	}
	f, got, err := OpenReal(link)
	if f != nil {
		f.Close()
	}
	if f != nil || got != "" || !errors.Is(err, ErrRealPath) {
		t.Errorf("无法读取硬链接的目录项时，OpenReal 返回 %q, %v", got, err)
	}
}

func TestHardlinkAliases(t *testing.T) {
	first, second := hardlinkPair(t)
	dir := filepath.Dir(first)
	alias := filepath.Join(dir, "alias")
	if err := os.Symlink("plugins/fs.txt", alias); err != nil {
		t.Fatal(err)
	}
	chain := filepath.Join(dir, "plugins", "chain")
	if err := os.Symlink("../alias", chain); err != nil {
		t.Fatal(err)
	}
	checkHardlinkPath(t, chain, second)

	// 同一目录也可以有多个指向同一 inode 的名字。
	third := filepath.Join(dir, "World.dat")
	if err := os.Link(second, third); err != nil {
		t.Fatal(err)
	}
	checkHardlinkPath(t, third, third)
	checkHardlinkPath(t, first, first)
	t.Run("大小写", func(t *testing.T) {
		other := filepath.Join(dir, "world.DAT")
		if _, err := os.Stat(other); errors.Is(err, os.ErrNotExist) {
			// 区分大小写的卷可以同时保存这两个目录项，必须优先匹配完整文件名。
			if err := os.Link(third, other); err != nil {
				t.Fatal(err)
			}
			checkHardlinkPath(t, other, other)
			checkHardlinkPath(t, third, third)
		} else if err != nil {
			t.Fatal(err)
		} else {
			checkHardlinkPath(t, other, third)
			checkHardlinkPath(t, filepath.Join(dir, "PLUGINS", "FS.TXT"), second)
		}
	})
}
