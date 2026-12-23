package inst

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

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
