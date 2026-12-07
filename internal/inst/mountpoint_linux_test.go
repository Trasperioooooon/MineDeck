//go:build linux

package inst

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnescapeMountinfoField(t *testing.T) {
	cases := map[string]string{
		"/mnt/data":              "/mnt/data",
		`/mnt/my\040disk`:        "/mnt/my disk",
		`/mnt/a\011b\012c\134d`:  "/mnt/a\tb\nc\\d",
		`/mnt/bad\999escape`:     `/mnt/bad\999escape`,
		`/mnt/trailing\04`:       `/mnt/trailing\04`,
	}
	for in, want := range cases {
		if got := unescapeMountinfoField(in); got != want {
			t.Errorf("unescapeMountinfoField(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsMountPointWithDevAndMountinfo(t *testing.T) {
	miPath := filepath.Join(t.TempDir(), "mountinfo")
	miContent := strings.Join([]string{
		"27 1 8:1 / / rw,relatime shared:1 - ext4 /dev/root rw",
		"45 27 0:35 / /tmp rw,nosuid,nodev shared:18 - tmpfs tmpfs rw",
		"88 27 8:1 /srv/raw /mnt/bind-srv rw,relatime shared:1 - ext4 /dev/root rw",
		`89 27 8:1 /srv/sp /mnt/my\040bind rw,relatime - ext4 /dev/root rw`,
		"bad line without separator",
	}, "\n")
	if err := os.WriteFile(miPath, []byte(miContent), 0o644); err != nil {
		t.Fatal(err)
	}

	sameDev := func(string) (uint64, bool) { return 100, true }
	diffDevOnMnt := func(p string) (uint64, bool) {
		if p == "/mnt/disk1" || strings.HasPrefix(p, "/mnt/disk1/") {
			return 200, true
		}
		return 100, true
	}

	if !isMountPointWith("/", miPath, sameDev) {
		t.Fatal("根目录 / 应始终识别为挂载点")
	}
	if !isMountPointWith("/mnt/disk1", miPath, diffDevOnMnt) {
		t.Fatal("Stat_t.Dev 与父目录不同时应识别为挂载点")
	}
	if !isMountPointWith("/mnt/bind-srv", miPath, sameDev) {
		t.Fatal("同设备 bind mount 应通过 /proc/self/mountinfo 识别为挂载点")
	}
	if !isMountPointWith("/mnt/my bind", miPath, sameDev) {
		t.Fatal("含 \\040 转义空格的 mountinfo 挂载点应识别")
	}
	if isMountPointWith("/mnt/bind-srv/server1", miPath, sameDev) {
		t.Fatal("挂载点内的子文件夹不应误判为挂载点")
	}
	if isMountPointWith("/mnt/disk1/server1", miPath, diffDevOnMnt) {
		t.Fatal("挂载盘内的子文件夹不应误判为挂载点")
	}
	if !isMountPointWith("/mnt/disk1", filepath.Join(t.TempDir(), "missing"), diffDevOnMnt) {
		t.Fatal("mountinfo 不可读时 Stat_t.Dev 差异仍应拦住挂载点")
	}
}

func TestCheckAdoptDirRejectsLinuxMountpoints(t *testing.T) {
	m, user := adoptEnv(t)

	// 1. 真实系统挂载点（如 /tmp 或 /proc）及指向它的符号链接均应被拦截
	for _, sysMount := range []string{"/tmp", "/proc"} {
		if isMountPoint(sysMount) {
			if _, err := m.checkAdoptDir(sysMount); err == nil || !strings.Contains(err.Error(), "不能选择整个磁盘或挂载点") {
				t.Fatalf("系统挂载点 %s 应被 checkAdoptDir 拦截，实际：%v", sysMount, err)
			}
			break
		}
	}

	// 2. 通过模拟 /proc/self/mountinfo 覆盖 bind mount、符号链接绕过、挂载点内正常子目录三类情形
	mntDir := filepath.Join(user, "mnt-bind")
	subDir := filepath.Join(mntDir, "mc-server")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	symToMnt := filepath.Join(user, "link-to-mnt")
	if err := os.Symlink(mntDir, symToMnt); err != nil {
		t.Fatal(err)
	}

	realMnt := realPath(mntDir)
	miPath := filepath.Join(t.TempDir(), "mountinfo")
	miLine := "90 27 8:1 /srv/data " + strings.ReplaceAll(realMnt, " ", `\040`) + " rw,relatime shared:1 - ext4 /dev/root rw\n"
	if err := os.WriteFile(miPath, []byte(miLine), 0o644); err != nil {
		t.Fatal(err)
	}
	oldMI := procSelfMountinfo
	procSelfMountinfo = miPath
	t.Cleanup(func() { procSelfMountinfo = oldMI })

	for _, bad := range []string{mntDir, mntDir + "/", symToMnt} {
		if _, err := m.checkAdoptDir(bad); err == nil || !strings.Contains(err.Error(), "不能选择整个磁盘或挂载点，请在里面新建一个子文件夹") {
			t.Fatalf("挂载点（或符号链接）%q 应被拦截并给出正确提示，实际：%v", bad, err)
		}
	}
	if got, err := m.checkAdoptDir(subDir); err != nil || got != subDir {
		t.Fatalf("挂载点内子文件夹 %q 应允许接管：%q %v", subDir, got, err)
	}
}
