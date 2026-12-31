package serverprops

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// 服务器写完 server.properties 一直不关句柄（Paper 等）：三种写法都要存得进去，服务器再按路径写也写得到新的这一份。
func TestSaveWhileServerKeepsFileOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.properties")
	if err := os.WriteFile(path, []byte("motd=old\nmax-players=20\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	holdLikePaper := func() {
		u, err := windows.UTF16PtrFromString(path)
		if err != nil {
			t.Fatal(err)
		}
		h, err := windows.CreateFile(u, windows.GENERIC_WRITE,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { windows.CloseHandle(h) })
	}
	want := func(what, motd, players string) {
		t.Helper()
		if got := JavaPropsOf(path); got["motd"] != motd || got["max-players"] != players {
			t.Errorf("%s：%v", what, got)
		}
	}

	holdLikePaper()
	p, err := LoadProps(path)
	if err != nil {
		t.Fatal(err)
	}
	p.Set("motd", "saved")
	if err := p.Save(path); err != nil {
		t.Fatalf("Props.Save：%v", err)
	}
	want("Props.Save", "saved", "20")

	holdLikePaper()
	if err := ForceProp(path, "max-players", "31"); err != nil {
		t.Fatalf("ForceProp：%v", err)
	}
	want("ForceProp", "saved", "31")

	holdLikePaper()
	if err := WriteFile(path, []byte("motd=edited\nmax-players=5\n")); err != nil {
		t.Fatalf("WriteFile：%v", err)
	}
	want("WriteFile", "edited", "5")

	if err := os.WriteFile(path, []byte("motd=server\nmax-players=5\n"), 0o644); err != nil { // 服务器再写一次
		t.Fatal(err)
	}
	want("服务器再写一次", "server", "5")
}
