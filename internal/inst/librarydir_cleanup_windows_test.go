package inst

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// 双击 run.bat 开着的服务器，开着的时候改过端口（还没重启，端口对不上）：靠世界里锁着的 session.lock 认出来，不清；停了以后照常清掉。
// 锁法和 Java 一样：打开时允许别人读写，锁住整个文件的内容。
func TestLibraryDirKeptWhileWorldLocked(t *testing.T) {
	root := libDirEnv(t)
	dir := filepath.Join(root, "srv")
	libDirServer(t, dir, "外面开着", "1.20.1", "", map[string]string{libDirJar: "多余的一份", "worlds/main/session.lock": "☃",
		"server.properties": "level-name=worlds/main\nserver-port=25571\n"})
	before := libDirTree(t, dir)

	p, err := windows.UTF16PtrFromString(filepath.Join(dir, "worlds", "main", "session.lock"))
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, ^uint32(0), ^uint32(0), new(windows.Overlapped)); err != nil {
		windows.CloseHandle(h)
		t.Fatal(err)
	}
	out := libDirLog(func() { loadManager(t) })
	windows.CloseHandle(h) // 关上句柄，锁跟着放掉
	libDirUnchanged(t, "世界锁着", dir, before)
	if strings.Count(out, libDirKeptLog+"（世界正在使用") != 1 {
		t.Errorf("没清应记一行日志，说明世界正在使用：%q", out)
	}
	loadManager(t)
	libDirCleaned(t, "停了以后", dir, before)
}

// 里面有一层文件夹这会儿列不出来（被别的程序独占着打开）：不知道里面有什么，这次就整个留着。
// 占用是一阵子的：核对时列不出来却照删的话，删除那一步会隔一会儿再试，等到占用放开就把里面用户的文件也删了。
func TestLibraryDirUnreadableKept(t *testing.T) {
	root := libDirEnv(t)
	dir := filepath.Join(root, "srv")
	const at = "{LIBRARY_DIR}/net/minecraft/server/1.20.1/"
	libDirServer(t, dir, "列不出来", "1.20.1", "", map[string]string{libDirJar: "多余的一份", at + "我的存档.zip": "用户的"})
	before := libDirTree(t, dir)

	p, err := windows.UTF16PtrFromString(filepath.Join(dir, filepath.FromSlash(at)))
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	if extra, err := libraryDirExtra(filepath.Join(dir, libDirName), "1.20.1"); err == nil {
		t.Errorf("列不出来应报错，不能当成里面没有别的东西：%q", extra)
	}
	released := make(chan struct{})
	go func() { // 比核对晚、比删除的重试（约半秒）早放开
		defer close(released)
		time.Sleep(150 * time.Millisecond)
		windows.CloseHandle(h)
	}()
	out := libDirLog(func() { loadManager(t) })
	<-released
	libDirUnchanged(t, "列不出来", dir, before)
	if strings.Count(out, libDirKeptLog) != 1 {
		t.Errorf("没清掉应记一行日志：%q", out)
	}
}
