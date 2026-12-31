package catalog

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"

	"minedeck/internal/inst"
)

// fakeHold 假服务器按 Paper 的样子占着文件：写权限，允许别人读、写、删除，不关，直到进程退出。
func fakeHold(path string) {
	if _, err := openLikePaper(path); err != nil {
		os.Exit(5)
	}
}

func openLikePaper(path string) (windows.Handle, error) {
	u, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(u, windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
}

// 直接编辑文件内容（文件页、AI 改配置）：server.properties 被服务器占着也存得进去；别的文件照旧拒绝，
// 换掉别的程序正开着写的文件，它之后写的东西就丢了。
func TestWriteAtomicReplacesOnlyHeldServerProperties(t *testing.T) {
	dir := t.TempDir()
	i := &inst.Instance{Dir: dir}
	if err := os.MkdirAll(filepath.Join(dir, "plugins", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"server.properties": "new", "plugin.yml": "old", "plugins/x/server.properties": "old"} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		h, err := openLikePaper(p)
		if err != nil {
			t.Fatal(err)
		}
		err = writeAtomic(i, p, []byte("new"))
		windows.CloseHandle(h)
		if (err == nil) != (want == "new") {
			t.Errorf("%s：%v", name, err)
		}
		if got, _ := os.ReadFile(p); string(got) != want {
			t.Errorf("%s：内容 %q，应当是 %q", name, got, want)
		}
	}
}
