package app

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestDiskFreeLinux(t *testing.T) {
	dir := t.TempDir()
	free, err := DiskFree(dir)
	if err != nil {
		t.Fatalf("DiskFree(%q) 失败: %v", dir, err)
	}
	if free == 0 {
		t.Fatalf("临时目录剩余磁盘空间不应为 0")
	}
	if _, err := DiskFree(filepath.Join(dir, "does-not-exist")); err == nil {
		t.Fatal("不存在的路径应返回错误")
	}
}

func TestRAMLinuxLiveAndFallback(t *testing.T) {
	total := TotalRAMMB()
	avail := AvailRAMMB()
	if total <= 0 {
		t.Fatalf("TotalRAMMB() = %d，应大于 0", total)
	}
	if avail < 0 || avail > total {
		t.Fatalf("AvailRAMMB() = %d，TotalRAMMB() = %d，范围不合理", avail, total)
	}

	t.Run("proc_meminfo", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "meminfo")
		content := "MemTotal:       16777216 kB\nMemFree:         2097152 kB\nMemAvailable:   10485760 kB\n"
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		oldPath, oldSysinfo := procMeminfoPath, sysinfoCall
		t.Cleanup(func() { procMeminfoPath, sysinfoCall = oldPath, oldSysinfo })
		procMeminfoPath = p
		sysinfoCall = func(*unix.Sysinfo_t) error {
			t.Fatal("meminfo 正常时不应走到 sysinfo 兜底")
			return nil
		}
		if got := TotalRAMMB(); got != 16384 {
			t.Fatalf("TotalRAMMB() = %d, want 16384", got)
		}
		if got := AvailRAMMB(); got != 10240 {
			t.Fatalf("AvailRAMMB() = %d, want 10240", got)
		}
	})

	t.Run("sysinfo_fallback_when_meminfo_missing_or_incomplete", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "meminfo-no-avail")
		if err := os.WriteFile(p, []byte("MemTotal:       8388608 kB\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		oldPath, oldSysinfo := procMeminfoPath, sysinfoCall
		t.Cleanup(func() { procMeminfoPath, sysinfoCall = oldPath, oldSysinfo })

		// 有 MemTotal 但缺 MemAvailable（例如旧内核或受限容器）：Total 走 meminfo，Avail 走 sysinfo（带 Unit=4096）
		procMeminfoPath = p
		sysinfoCall = func(si *unix.Sysinfo_t) error {
			si.Totalram = 1048576 // 4 GiB @ Unit=4096
			si.Freeram = 262144   // 1 GiB
			si.Bufferram = 131072 // 0.5 GiB
			si.Unit = 4096
			return nil
		}
		if got := TotalRAMMB(); got != 8192 {
			t.Fatalf("TotalRAMMB() = %d, want 8192", got)
		}
		if got := AvailRAMMB(); got != 1536 {
			t.Fatalf("AvailRAMMB() = %d, want 1536", got)
		}

		// /proc/meminfo 完全不可读：两个都走 sysinfo
		procMeminfoPath = filepath.Join(t.TempDir(), "missing")
		if got := TotalRAMMB(); got != 4096 {
			t.Fatalf("TotalRAMMB() fallback = %d, want 4096", got)
		}
		if got := AvailRAMMB(); got != 1536 {
			t.Fatalf("AvailRAMMB() fallback = %d, want 1536", got)
		}

		// sysinfo 也失败：Total 返回保守值 8192，Avail 返回 0 表示未知
		sysinfoCall = func(*unix.Sysinfo_t) error { return errors.New("enosys") }
		if got := TotalRAMMB(); got != 8192 {
			t.Fatalf("TotalRAMMB() double-fallback = %d, want 8192", got)
		}
		if got := AvailRAMMB(); got != 0 {
			t.Fatalf("AvailRAMMB() double-fallback = %d, want 0", got)
		}
	})
}

func TestOSVersionLinux(t *testing.T) {
	got := OSVersion()
	if got == "" || !strings.Contains(got, runtime.GOARCH) {
		t.Fatalf("OSVersion() = %q，应包含架构 %s", got, runtime.GOARCH)
	}

	dir := t.TempDir()
	relPath := filepath.Join(dir, "os-release")
	content := "# comment\nNAME=\"Debian GNU/Linux\"\nVERSION=\"12 (bookworm)\"\nPRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\n"
	if err := os.WriteFile(relPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	oldPaths, oldUname := osReleasePaths, unameCall
	t.Cleanup(func() { osReleasePaths, unameCall = oldPaths, oldUname })

	osReleasePaths = []string{filepath.Join(dir, "absent"), relPath}
	unameCall = func(u *unix.Utsname) error {
		copy(u.Release[:], "6.8.0-test")
		return nil
	}
	got = OSVersion()
	want := "Debian GNU/Linux 12 (bookworm)（内核 6.8.0-test，" + runtime.GOARCH + "）"
	if got != want {
		t.Fatalf("OSVersion() = %q, want %q", got, want)
	}

	// 缺少 PRETTY_NAME 时退回 NAME + VERSION，且 Uname 失败仍返回系统名与架构
	if err := os.WriteFile(relPath, []byte("NAME='Alpine Linux'\nVERSION_ID=3.20\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	unameCall = func(*unix.Utsname) error { return errors.New("fail") }
	got = OSVersion()
	if got != "Alpine Linux 3.20（"+runtime.GOARCH+"）" {
		t.Fatalf("OSVersion() fallback = %q", got)
	}

	// os-release 都不存在时兜底 Linux
	osReleasePaths = []string{filepath.Join(dir, "absent")}
	if got := OSVersion(); got != "Linux（"+runtime.GOARCH+"）" {
		t.Fatalf("OSVersion() empty fallback = %q", got)
	}
}
