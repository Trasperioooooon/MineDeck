package instfiles

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// lockLikeServer 照服务端的做法锁住一个文件：Java 的 FileChannel.tryLock() 用允许共享的方式打开，再给 0 到 Long.MAX_VALUE 加独占的区域锁。
// 别的程序照样打得开，一读就是 ERROR_LOCK_VIOLATION，和独占打开（打都打不开）不是一回事。
func lockLikeServer(t *testing.T, path string) {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { windows.CloseHandle(h) })
	if err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 0xFFFFFFFF, 0x7FFFFFFF, new(windows.Overlapped)); err != nil {
		t.Fatalf("没能锁住 %s：%v", path, err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("锁住以后应当还打得开：%v", err)
	}
	defer f.Close()
	if _, err := io.ReadAll(f); !errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		t.Fatalf("锁住以后应当读不了：%v", err)
	}
}

// 服务端锁着各个存档的 session.lock 时，存档照样能打包下载、压缩、复制；单独选中它读不了，要报出来。
func TestWorldOutWhileServerHoldsLock(t *testing.T) {
	dir := newServerDir(t, worldFiles())
	for _, w := range []string{"world", "world_nether", "world_the_end"} {
		lockLikeServer(t, filepath.Join(dir, w, "session.lock"))
	}
	checkWorldOut(t, dir)

	if _, err := openSpace(t, dir, true, false).Copy(context.Background(), []string{"world/session.lock"}, "backup", nil); err == nil {
		t.Fatal("单独复制锁着的 session.lock 应当报错")
	}
	if exists(filepath.Join(dir, "backup", "session.lock")) {
		t.Fatal("没读出来的不该留下副本")
	}
}
