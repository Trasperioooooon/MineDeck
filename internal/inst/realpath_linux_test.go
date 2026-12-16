package inst

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestInsideRealLinux(t *testing.T) {
	cases := []struct {
		root, real string
		want       bool
	}{
		{"", "/srv/a", false},
		{"", "", false},
		{"/", "/srv/a", true},
		{"/", "/", true},
		{"/", "", false},
		{"/", "rel/a", false},
		{"/srv/a/Foo", "/srv/a/Foo", true},
		{"/srv/a/Foo/", "/srv/a/Foo/config/a.toml", true},
		{"/srv/a/Foo", "/srv/a/foo/config/a.toml", false},
		{"/srv/a/Foo", "/srv/a/FooBar/a.toml", false},
		{"/srv/a/Foo", "/srv/a", false},
	}
	for _, c := range cases {
		if got := InsideReal(c.root, c.real); got != c.want {
			t.Errorf("InsideReal(%q, %q) = %v, want %v", c.root, c.real, got, c.want)
		}
	}
}

func TestRealPathStrictAndOpenRealLinux(t *testing.T) {
	base := t.TempDir()
	// 先把 base 解成真实路径（例如 /tmp 若带符号链接）
	baseReal, err := RealPathStrict(base)
	if err != nil {
		t.Fatalf("RealPathStrict(base) 失败：%v", err)
	}
	root := filepath.Join(base, "srv")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(filepath.Join(root, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}

	// 普通文件与未创建的子路径
	target := filepath.Join(root, "config", "a.toml")
	if err := os.WriteFile(target, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := RealPathStrict(target)
	if err != nil || got != filepath.Join(baseReal, "srv", "config", "a.toml") {
		t.Fatalf("RealPathStrict(target) = %q, %v", got, err)
	}
	future := filepath.Join(root, "config", "missing", "new.toml")
	got, err = RealPathStrict(future)
	if err != nil || got != filepath.Join(baseReal, "srv", "config", "missing", "new.toml") {
		t.Fatalf("RealPathStrict(future) = %q, %v", got, err)
	}

	// 符号链接指向外部：RealPathStrict 与 OpenReal 必须解析出外部真实路径，OpenFileInside 必须报 ErrOutside
	outFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(outFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkOut := filepath.Join(root, "escape.txt")
	if err := os.Symlink(outFile, linkOut); err != nil {
		t.Fatal(err)
	}
	if got, err := RealPathStrict(linkOut); err != nil || got != filepath.Join(baseReal, "outside", "secret.txt") {
		t.Fatalf("RealPathStrict(linkOut) = %q, %v", got, err)
	}
	if f, err := OpenFileInside(linkOut, root); !errors.Is(err, ErrOutside) {
		if f != nil {
			f.Close()
		}
		t.Fatalf("OpenFileInside(linkOut) 应报 ErrOutside，实际：%v", err)
	}

	// 断链与自指循环：RealPathStrict 必须报 ErrRealPath，绝不当成不存在放行
	broken := filepath.Join(root, "broken")
	if err := os.Symlink(filepath.Join(outside, "no-such"), broken); err != nil {
		t.Fatal(err)
	}
	if _, err := RealPathStrict(broken); !errors.Is(err, ErrRealPath) {
		t.Fatalf("断链应报 ErrRealPath，实际：%v", err)
	}
	if _, err := RealPathStrict(filepath.Join(broken, "child.txt")); !errors.Is(err, ErrRealPath) {
		t.Fatalf("断链下的子路径也应报 ErrRealPath，实际：%v", err)
	}
	loop := filepath.Join(root, "loop")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	if _, err := RealPathStrict(loop); !errors.Is(err, ErrRealPath) {
		t.Fatalf("符号链接循环应报 ErrRealPath，实际：%v", err)
	}

	// 无读权限（0o000）文件：finalPath / RealPathStrict 仍能用 O_PATH 查清真实位置；OpenReal 按读权限拒绝
	noRead := filepath.Join(root, "secret-perm.txt")
	if err := os.WriteFile(noRead, []byte("x"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(noRead, 0o644) })
	if got, err := RealPathStrict(noRead); err != nil || got != filepath.Join(baseReal, "srv", "secret-perm.txt") {
		t.Fatalf("RealPathStrict(0000) = %q, %v", got, err)
	}
	if os.Geteuid() != 0 {
		if f, _, err := OpenReal(noRead); err == nil {
			f.Close()
			t.Fatal("非 root 下 OpenReal 对 0000 文件应失败")
		}
	}

	// 命名管道（FIFO）：finalPath 与 OpenReal 都绝不阻塞，OpenReal 拒绝非常规文件
	fifo := filepath.Join(root, "pipe.fifo")
	if err := unix.Mkfifo(fifo, 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if r, ok := finalPath(fifo); !ok || r != filepath.Join(baseReal, "srv", "pipe.fifo") {
			t.Errorf("finalPath(fifo) = %q, %v", r, ok)
		}
		if f, _, err := OpenReal(fifo); err == nil {
			f.Close()
			t.Errorf("OpenReal(fifo) 不该成功")
		}
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("FIFO 导致 finalPath 或 OpenReal 阻塞")
	}

	// 目录与设备文件：OpenReal 拒绝
	if f, _, err := OpenReal(root); err == nil {
		f.Close()
		t.Fatal("OpenReal 对目录不该成功")
	}
	if f, _, err := OpenReal("/dev/null"); err == nil {
		f.Close()
		t.Fatal("OpenReal 对设备文件 /dev/null 不该成功")
	}

	// 正常普通文件 OpenReal：清除了 O_NONBLOCK 后可读出全部内容
	f, real, err := OpenReal(target)
	if err != nil || real != filepath.Join(baseReal, "srv", "config", "a.toml") {
		t.Fatalf("OpenReal(target) = %q, %v", real, err)
	}
	b, err := io.ReadAll(f)
	f.Close()
	if err != nil || string(b) != "ok" {
		t.Fatalf("读取 OpenReal 返回的文件失败：%q %v", b, err)
	}
}

// 验证 /proc/self/fd 超过初始缓冲长度的长路径时动态扩容不截断，且 (Dev, Ino) 核对通过。
func TestFinalPathLongPathNoTruncation(t *testing.T) {
	base := t.TempDir()
	deep := base
	seg := strings.Repeat("a", 80)
	for len(deep) < 2200 {
		deep = filepath.Join(deep, seg)
	}
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(deep, "leaf.txt")
	if err := os.WriteFile(file, []byte("long"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := RealPathStrict(file)
	if err != nil {
		t.Fatalf("长路径 RealPathStrict 失败：%v", err)
	}
	if !strings.HasSuffix(got, "/"+seg+"/leaf.txt") || len(got) < 2200 {
		t.Fatalf("长路径疑似被截断：len=%d got=%q", len(got), got)
	}
	f, openReal, err := OpenReal(file)
	if err != nil {
		t.Fatalf("长路径 OpenReal 失败：%v", err)
	}
	f.Close()
	if openReal != got {
		t.Fatalf("OpenReal 路径 %q 与 RealPathStrict %q 不一致", openReal, got)
	}
}

// 验证 Linux " (deleted)" 伪造攻击、真实同名 "foo (deleted)" 文件、/proc 未挂载及被篡改时的表现。
func TestFDPathDeletedSpoofAndProcGuards(t *testing.T) {
	dir := t.TempDir()
	foo := filepath.Join(dir, "foo")
	if err := os.WriteFile(foo, []byte("orig"), 0o644); err != nil {
		t.Fatal(err)
	}
	fd, err := unix.Open(foo, unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)

	// 1. 删除 foo，并在磁盘上真建一个名叫 "foo (deleted)" 的伪造文件：
	//    /proc/self/fd/N 会读出 ".../foo (deleted)"，但 (Dev, Ino) 与 fd 不一致且 fd Nlink==0，必须拒绝！
	if err := os.Remove(foo); err != nil {
		t.Fatal(err)
	}
	spoof := filepath.Join(dir, "foo (deleted)")
	if err := os.WriteFile(spoof, []byte("spoof"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok := fdPath(fd); ok {
		t.Fatalf("已删除文件碰上磁盘同名 \"foo (deleted)\" 时绝不能误判通过：%q", got)
	}

	// 2. 磁盘上本来就存在、且未被删除的真实文件 "real (deleted)"：Fstat 与 Lstat 的 (Dev, Ino) 完全一致且 Nlink>0，应正常通过
	realDeleted := filepath.Join(dir, "real (deleted)")
	if err := os.WriteFile(realDeleted, []byte("legit"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := RealPathStrict(realDeleted)
	if err != nil || filepath.Base(got) != "real (deleted)" {
		t.Fatalf("未删除的真实文件 %q 应正常通过：%q %v", realDeleted, got, err)
	}
	f, openGot, err := OpenReal(realDeleted)
	if err != nil || openGot != got {
		if f != nil {
			f.Close()
		}
		t.Fatalf("OpenReal 真实同名文件失败：%q %v", openGot, err)
	}
	f.Close()

	// 3. 模拟 /proc 未挂载（procSelfFD 指向不存在的目录）：已存在文件的 RealPathStrict / OpenReal 一律报 ErrRealPath，绝不静默成功
	prevProc := procSelfFD
	procSelfFD = filepath.Join(dir, "no-proc")
	t.Cleanup(func() { procSelfFD = prevProc })
	if _, ok := finalPath(realDeleted); ok {
		t.Fatal("/proc 不可用时 finalPath 必须返回 false")
	}
	if _, err := RealPathStrict(realDeleted); !errors.Is(err, ErrRealPath) {
		t.Fatalf("/proc 不可用时 RealPathStrict 必须报 ErrRealPath，实际：%v", err)
	}
	if f, _, err := OpenReal(realDeleted); !errors.Is(err, ErrRealPath) {
		if f != nil {
			f.Close()
		}
		t.Fatalf("/proc 不可用时 OpenReal 必须报 ErrRealPath，实际：%v", err)
	}

	// 4. 模拟 /proc/self/fd/N 返回了另一个真实文件的路径（(Dev, Ino) 不一致）或相对路径：必须拒绝
	fakeProc := filepath.Join(dir, "fake-proc")
	if err := os.MkdirAll(fakeProc, 0o755); err != nil {
		t.Fatal(err)
	}
	procSelfFD = fakeProc
	other := filepath.Join(dir, "other.txt")
	if err := os.WriteFile(other, []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	fd2, err := unix.Open(realDeleted, unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd2)
	fakeLink := filepath.Join(fakeProc, strconv.Itoa(fd2))
	if err := os.Symlink(other, fakeLink); err != nil {
		t.Fatal(err)
	}
	if got, ok := fdPath(fd2); ok {
		t.Fatalf("(Dev, Ino) 不一致时 fdPath 必须拒绝，实际：%q", got)
	}
	_ = os.Remove(fakeLink)
	if err := os.Symlink("relative/path", fakeLink); err != nil {
		t.Fatal(err)
	}
	if got, ok := fdPath(fd2); ok {
		t.Fatalf("非绝对路径时 fdPath 必须拒绝，实际：%q", got)
	}
}
