//go:build linux

package inst

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/errhint"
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

	// 3. 文件夹内部含嵌套挂载点时（无论直接路径还是经符号链接），checkAdoptDir 均应拦截
	parentWithNested := filepath.Join(user, "parent-with-nested")
	nestedMount := filepath.Join(parentWithNested, "mods")
	if err := os.MkdirAll(nestedMount, 0o755); err != nil {
		t.Fatal(err)
	}
	symToParent := filepath.Join(user, "link-to-nested-parent")
	if err := os.Symlink(parentWithNested, symToParent); err != nil {
		t.Fatal(err)
	}
	miNested := "91 27 8:1 /srv/mods " + strings.ReplaceAll(realPath(nestedMount), " ", `\040`) + " rw,relatime shared:1 - ext4 /dev/root rw\n"
	if err := os.WriteFile(miPath, []byte(miLine+miNested), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{parentWithNested, symToParent} {
		if _, err := m.checkAdoptDir(bad); err == nil || !strings.Contains(err.Error(), "内部包含系统挂载点") {
			t.Fatalf("包含嵌套挂载点的目录 %q 应被 checkAdoptDir 拦截，实际：%v", bad, err)
		}
	}
}

func TestHasNestedMountPointWith(t *testing.T) {
	miPath := filepath.Join(t.TempDir(), "mountinfo")
	miContent := strings.Join([]string{
		"27 1 8:1 / / rw,relatime shared:1 - ext4 /dev/root rw",
		"90 27 8:2 / /srv/mc/mods rw,relatime - ext4 /dev/sdb1 rw",
		`91 27 8:3 / /srv/mc/my\040world rw,relatime - ext4 /dev/sdc1 rw`,
		"92 27 8:4 / /srv/mc2/world rw,relatime - ext4 /dev/sdd1 rw",
	}, "\n")
	if err := os.WriteFile(miPath, []byte(miContent), 0o644); err != nil {
		t.Fatal(err)
	}

	if !hasNestedMountPointWith("/srv/mc", miPath) {
		t.Fatal("/srv/mc 含子挂载点 /srv/mc/mods 与 /srv/mc/my world，应返回 true")
	}
	if !hasNestedMountPointWith("/srv", miPath) {
		t.Fatal("/srv 含多层子挂载点，应返回 true")
	}
	if hasNestedMountPointWith("/srv/mc/mods", miPath) {
		t.Fatal("挂载点本身不应误判为包含嵌套挂载点")
	}
	if hasNestedMountPointWith("/srv/mc20", miPath) {
		t.Fatal("前缀相似的兄弟目录 /srv/mc20 不应误判")
	}
	if hasNestedMountPointWith("/srv/other", miPath) {
		t.Fatal("不含挂载点的目录应返回 false")
	}
}

func TestDeleteFilesRejectsMountpointAndNestedMountpoint(t *testing.T) {
	_, user := adoptEnv(t)

	srvDir := filepath.Join(app.ServersDir, "mnt-srv")
	nestedDir := filepath.Join(srvDir, "world")
	writeTree(t, srvDir, map[string]string{
		"instance.json":   `{"name":"挂载保护服","core":"vanilla","mc":"1.21.1","launchTarget":"jar:server.jar"}`,
		"world/level.dat": "keep-world-safe",
		"server.jar":      "keep-jar-safe",
	})

	m, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.ShutdownAll(0) })

	miPath := filepath.Join(t.TempDir(), "mountinfo")
	oldMI := procSelfMountinfo
	procSelfMountinfo = miPath
	t.Cleanup(func() { procSelfMountinfo = oldMI })

	// 1. 实例目录本身成为挂载点：连同文件删除前必须拦截，不删任何文件、不移出列表
	if err := os.WriteFile(miPath, []byte("90 27 8:1 / "+strings.ReplaceAll(realPath(srvDir), " ", `\040`)+" rw - ext4 /dev/sdb1 rw\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete("挂载保护服", true); err == nil || !strings.Contains(err.Error(), "挂载点") {
		t.Fatalf("挂载点目录删除应被拦截，实际：%v", err)
	}
	if _, err := os.Stat(filepath.Join(srvDir, "instance.json")); err != nil {
		t.Fatalf("拦截后 instance.json 不应被删：%v", err)
	}
	if _, err := os.Stat(filepath.Join(nestedDir, "level.dat")); err != nil {
		t.Fatalf("拦截后 world/level.dat 不应被删：%v", err)
	}
	if _, err := m.Get("挂载保护服"); err != nil {
		t.Fatalf("拦截后实例仍应留在列表里：%v", err)
	}

	// 2. 实例目录内部有嵌套挂载点：同样在动任何文件前拦截
	if err := os.WriteFile(miPath, []byte("91 27 8:1 / "+strings.ReplaceAll(realPath(nestedDir), " ", `\040`)+" rw - ext4 /dev/sdc1 rw\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete("挂载保护服", true); err == nil || !strings.Contains(err.Error(), "挂载点") {
		t.Fatalf("含嵌套挂载点的目录删除应被拦截，实际：%v", err)
	}
	if _, err := os.Stat(filepath.Join(srvDir, "server.jar")); err != nil {
		t.Fatalf("拦截嵌套挂载点后 server.jar 不应被删：%v", err)
	}
	if _, err := os.Stat(filepath.Join(srvDir, "instance.json")); err != nil {
		t.Fatalf("拦截嵌套挂载点后 instance.json 不应被删：%v", err)
	}

	// 3. 实例路径本身是符号链接时，只删链接本身而不跟进目标目录做挂载点拦截
	symTargetDir := filepath.Join(user, "sym-target-mnt")
	symNestedDir := filepath.Join(symTargetDir, "world")
	writeTree(t, symTargetDir, map[string]string{
		"instance.json":   `{"name":"符号链接服","core":"vanilla","mc":"1.21.1","launchTarget":"jar:server.jar"}`,
		"world/level.dat": "keep-sym-world-safe",
		"server.jar":      "keep-sym-jar-safe",
	})
	if err := os.WriteFile(miPath, []byte(
		"92 27 8:1 / "+strings.ReplaceAll(realPath(symTargetDir), " ", `\040`)+" rw - ext4 /dev/sdd1 rw\n"+
			"93 27 8:1 / "+strings.ReplaceAll(realPath(symNestedDir), " ", `\040`)+" rw - ext4 /dev/sde1 rw\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}
	symSrv := filepath.Join(user, "sym-mnt-srv")
	if err := os.Symlink(symTargetDir, symSrv); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.insts["符号链接服"] = &Instance{
		Settings: Settings{Name: "符号链接服"},
		Dir:      symSrv,
		Console:  newConsole(),
	}
	m.mu.Unlock()
	if err := m.Delete("符号链接服", true); err != nil {
		t.Fatalf("符号链接实例删除只应删链接本身，不应误拦，实际：%v", err)
	}
	if _, err := m.Get("符号链接服"); err == nil {
		t.Fatal("符号链接实例删除后应已移出列表")
	}
	if _, err := os.Lstat(symSrv); !os.IsNotExist(err) {
		t.Fatalf("符号链接本身应已被删除，实际 err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(symTargetDir, "instance.json")); err != nil {
		t.Fatalf("删除符号链接绝不能碰目标目录内的 instance.json：%v", err)
	}
	if _, err := os.Stat(filepath.Join(symTargetDir, "server.jar")); err != nil {
		t.Fatalf("删除符号链接绝不能碰目标目录内的 server.jar：%v", err)
	}
	if _, err := os.Stat(filepath.Join(symNestedDir, "level.dat")); err != nil {
		t.Fatalf("删除符号链接绝不能碰目标目录内的文件：%v", err)
	}
}

func TestInstEROFSIncludesReadWritePathsDetail(t *testing.T) {
	rawErr := &os.PathError{Op: "open", Path: "/mnt/ext/server/instance.json", Err: syscall.EROFS}
	wrapped := withReadOnlyFSSandboxDetail(rawErr)
	if !errors.Is(wrapped, syscall.EROFS) {
		t.Fatalf("withReadOnlyFSSandboxDetail 应保留 EROFS 错误链：%v", wrapped)
	}
	if !strings.Contains(wrapped.Error(), "sudo systemctl edit minedeck") || !strings.Contains(wrapped.Error(), "ReadWritePaths=/你的目录") {
		t.Fatalf("EROFS 原文应包含 ReadWritePaths 可复制命令：%v", wrapped)
	}
	// 再次包装不应重复拼接命令文本
	twice := withReadOnlyFSSandboxDetail(wrapped)
	if strings.Count(twice.Error(), "sudo systemctl edit minedeck") != 1 {
		t.Fatalf("不应重复拼接 ReadWritePaths 提示：%v", twice)
	}
	if hint := errhint.FromError(wrapped); !strings.Contains(hint, "ReadWritePaths") {
		t.Fatalf("errhint.FromError(EROFS) 提示不对：%q", hint)
	}
}
