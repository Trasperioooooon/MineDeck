package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// 别的程序写完文件不关句柄、但允许别人删除（Paper 对 server.properties 就是这样）：Write 一直换不掉，WriteInUse 当场换上，
// 不用重试。对方再往手里的句柄写，进不了新文件；它按路径重新打开的，写的是新的这一份。
func TestWriteInUseReplacesTargetHeldForWriting(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "server.properties")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := hold(t, p, windows.GENERIC_WRITE, shareAll, 0)
	n := setRetry(t, ms(3), nil)
	if err := Write(p, []byte("plain"), 0o644); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("Write 应当换不掉被占着的文件：%v", err)
	}
	*n = 0
	if err := WriteInUse(p, []byte("new"), 0o644); err != nil {
		t.Fatalf("应当换得上：%v", err)
	}
	if *n != 0 {
		t.Errorf("不该重试，实际重试了 %d 次", *n)
	}
	var wrote uint32
	if err := windows.WriteFile(o.h, []byte("from the old handle"), &wrote, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != "new" {
		t.Errorf("内容：%q", got)
	}
	if err := WriteInUse(p, []byte("again"), 0o644); err != nil { // 旧句柄还没关，再存一次照样行
		t.Fatal(err)
	}
	o.release()
	if got, _ := os.ReadFile(p); string(got) != "again" {
		t.Errorf("对方关掉旧句柄以后的内容：%q", got)
	}
	assertNoTemps(t, dir)
}

// 对方不许别人删除时换不掉，和 Write 一样重试：中途放开就换上，一直不放就报错、原文件不动。
func TestWriteInUseRetriesWhenHolderForbidsDelete(t *testing.T) {
	for _, release := range []bool{true, false} {
		dir := t.TempDir()
		p := filepath.Join(dir, "server.properties")
		if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		o := hold(t, p, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, 0)
		n := setRetry(t, ms(4), func(attempt int) {
			if release && attempt == 2 {
				o.release()
			}
		})
		err := WriteInUse(p, []byte("new"), 0o644)
		o.release()
		want, tries := "old", 4
		if release {
			want, tries = "new", 2
		}
		if release != (err == nil) || !release && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			t.Errorf("中途放开 %v：%v", release, err)
		}
		if *n != tries {
			t.Errorf("中途放开 %v：重试了 %d 次，应当是 %d 次", release, *n, tries)
		}
		if got, _ := os.ReadFile(p); string(got) != want {
			t.Errorf("中途放开 %v：内容 %q，应当是 %q", release, got, want)
		}
		assertNoTemps(t, dir)
	}
}

// 准备换的时候目标刚变成只读：不能借扩展改名盖过去，和 Write 一样拒绝。被占着的同样。
func TestWriteInUseDoesNotOverrideFreshReadOnly(t *testing.T) {
	for _, held := range []bool{false, true} {
		dir := t.TempDir()
		p := filepath.Join(dir, "server.properties")
		if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(p, 0o644) })
		if held {
			hold(t, p, windows.GENERIC_WRITE, shareAll, 0)
		}
		setRetry(t, ms(3), nil)
		Hook = func(string) { os.Chmod(p, 0o444) }
		err := WriteInUse(p, []byte("new"), 0o644)
		Hook = nil
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			t.Errorf("被占着 %v：应当拒绝，得到 %v", held, err)
		}
		if got, _ := os.ReadFile(p); string(got) != "old" {
			t.Errorf("被占着 %v：只读文件被换掉了：%q", held, got)
		}
		assertNoTemps(t, dir)
	}
}

// 判断完「不是只读」到真正改名之间目标变成只读，也不会被盖掉：扩展改名没有带「忽略只读」。
func TestRenameExWithoutIgnoreReadOnlyRefuses(t *testing.T) {
	dir := t.TempDir()
	p, tmp := filepath.Join(dir, "server.properties"), filepath.Join(dir, "next")
	if err := os.WriteFile(p, []byte("old"), 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(p, 0o644) })
	if err := os.WriteFile(tmp, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	moved, err := renameEx(tmp, p, windows.FILE_RENAME_REPLACE_IF_EXISTS|windows.FILE_RENAME_POSIX_SEMANTICS)
	if moved || err == nil {
		t.Errorf("应当拒绝：%v %v", moved, err)
	}
	if got, _ := os.ReadFile(p); string(got) != "old" {
		t.Errorf("只读文件被换掉了：%q", got)
	}
}
