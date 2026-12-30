//go:build linux

package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/errhint"
	"minedeck/internal/errhint/hintcheck"
)

const (
	updateHelperEnv      = "MINEDECK_UPDATE_TEST_HELPER"
	updateHelperLockEnv  = "MINEDECK_UPDATE_TEST_LOCK"
	updateHelperOutEnv   = "MINEDECK_UPDATE_TEST_OUT"
	updateHelperExeEnv   = "MINEDECK_UPDATE_TEST_EXE"
	updateHelperArgsEnv  = "MINEDECK_UPDATE_TEST_ARGS"
	updateHelperStdioEnv = "MINEDECK_UPDATE_TEST_STDIO"
)

func maybeRunUpdateTestHelper() {
	switch os.Getenv(updateHelperEnv) {
	case "old-hold":
		runUpdateOldHoldHelper()
	case "new-marker":
		runUpdateNewMarkerHelper()
	case "spawn-relay-and-exit":
		runSpawnRelayAndExitHelper()
	}
}

func runUpdateOldHoldHelper() {
	lockPath := os.Getenv(updateHelperLockEnv)
	fd, err := unix.Open(lockPath, unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC, 0o644)
	if err != nil {
		os.Exit(2)
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		os.Exit(3)
	}
	fmt.Println("locked")
	_, _ = io.ReadAll(os.Stdin)
	_ = unix.Flock(fd, unix.LOCK_UN)
	_ = unix.Close(fd)
	os.Exit(0)
}

func runUpdateNewMarkerHelper() {
	// 脚本用 exec 换成这个进程，退出码没有人收，失败的原因只能写进用例的输出
	fail := func(code int, what string, err error) {
		fmt.Fprintf(os.Stderr, "新进程%s失败：%v\n", what, err)
		os.Exit(code)
	}
	lockPath := os.Getenv(updateHelperLockEnv)
	if lockPath != "" {
		fd, err := unix.Open(lockPath, unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC, 0o644)
		if err != nil {
			fail(11, "打开锁文件", err)
		}
		if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
			fail(12, "加锁", err)
		}
		defer func() {
			_ = unix.Flock(fd, unix.LOCK_UN)
			_ = unix.Close(fd)
		}()
	}
	outPath := os.Getenv(updateHelperOutEnv)
	body := fmt.Sprintf("pid=%d\nargs=%s\n", os.Getpid(), strings.Join(os.Args[1:], "|"))
	if os.Getenv(updateHelperStdioEnv) == "1" {
		fmt.Fprintln(os.Stdout, "relay-inherited-stdout")
		fmt.Fprintln(os.Stderr, "relay-inherited-stderr")
	}
	if err := os.WriteFile(outPath, []byte(body), 0o644); err != nil {
		fail(13, "写标记文件", err)
	}
	os.Exit(0)
}

func runSpawnRelayAndExitHelper() {
	lockPath := os.Getenv(updateHelperLockEnv)
	fd, err := unix.Open(lockPath, unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC, 0o644)
	if err != nil {
		os.Exit(21)
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		os.Exit(22)
	}
	realExe := os.Getenv(updateHelperExeEnv)
	var args []string
	if raw := os.Getenv(updateHelperArgsEnv); raw != "" {
		args = strings.Split(raw, "|")
	}
	// 故意不设环境变量里的 helper 标记再拉起：newExe 用自己的名字判断，这里保留 out/lock 环境变量，清除 spawn 模式。
	_ = os.Setenv(updateHelperEnv, "new-marker")
	if err := startLinuxRelay(realExe, lockPath, os.Getpid(), args); err != nil {
		os.Exit(23)
	}
	time.Sleep(150 * time.Millisecond)
	// 直接退出并让内核释放锁与进程，验证 relay 子进程不会因 Pdeathsig 被带走。
	os.Exit(0)
}

type tarItem struct {
	name     string
	body     []byte
	typeflag byte
	mode     int64
	linkname string
}

func buildTarGz(t *testing.T, items []tarItem) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, it := range items {
		tf := it.typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		mode := it.mode
		if mode == 0 {
			mode = 0o755
		}
		hdr := &tar.Header{
			Name:     it.name,
			Mode:     mode,
			Size:     int64(len(it.body)),
			Typeflag: tf,
			Linkname: it.linkname,
		}
		if tf == tar.TypeSymlink || tf == tar.TypeLink || tf == tar.TypeDir {
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if tf == tar.TypeReg && len(it.body) > 0 {
			if _, err := tw.Write(it.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func validFakeELF(tag string, pad int) []byte {
	head := []byte("\x7fELF" + tag)
	if len(head) < pad {
		head = append(head, bytes.Repeat([]byte{'A'}, pad-len(head))...)
	}
	return head
}

func setupLinuxMockUpdate(t *testing.T, targetBinary, archiveBytes []byte, archiveSum string, useTwoStep bool) {
	t.Helper()
	setupUpdateTestEnv(t)
	minUpdateExeSize = 16
	currentVersion = "3.3.1"

	wantAsset := platformAssetName()
	if wantAsset == "" {
		t.Skipf("当前测试架构 %s 不在双架构清单内", runtime.GOARCH)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/data/latest.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stable": map[string]any{
					"tag":      "v3.4.0",
					"sha256":   sha256Hex([]byte("windows-exe-different")),
					"size":     999,
					"download": "http://" + r.Host + "/dl/MineDeck.exe",
					"github":   "http://" + r.Host + "/gh/MineDeck.exe",
					"notes":    "Linux 更新说明",
				},
			})
		case "/dl/" + wantAsset, "/gh/" + wantAsset:
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(archiveBytes)))
			_, _ = w.Write(archiveBytes)
		default:
			if strings.HasSuffix(r.URL.Path, "/SHA256SUMS") {
				fmt.Fprintf(w, "%s  MineDeck.exe\n%s  %s\n", sha256Hex([]byte("windows-exe-different")), archiveSum, wantAsset)
				return
			}
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	siteBase = srv.URL
	githubWebBase = srv.URL
	_, _ = app.UpdateConfig(func(c *app.Config) error {
		c.UpdateChannel = app.UpdateStable
		c.UpdateSource = app.UpdateSourceSite
		return nil
	})
	_ = useTwoStep
	_ = targetBinary
}

func TestLinuxSiteManifestFallsBackToDerivedTarballAndRefusesExeSHA(t *testing.T) {
	setupUpdateTestEnv(t)
	wantAsset := platformAssetName()
	if wantAsset == "" {
		t.Skip()
	}
	tarSum := sha256Hex([]byte("linux-archive"))
	exeSum := sha256Hex([]byte("windows-exe"))

	// 1. 官网清单只有 Windows 顶层字段时：不误用 Windows exe 的 sha256，但推导同名 tar.gz 地址并从 GitHub SHA256SUMS 拿校验值
	ghWeb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  MineDeck.exe\n%s  %s\n", exeSum, tarSum, wantAsset)
	}))
	defer ghWeb.Close()
	githubWebBase = ghWeb.URL

	siteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"stable": map[string]any{
				"tag":      "v3.4.0",
				"sha256":   exeSum,
				"size":     1234,
				"download": "https://dl.minedeck.cn/releases/v3.4.0/MineDeck.exe",
				"github":   "https://github.com/Trasperioooooon/MineDeck/releases/download/v3.4.0/MineDeck.exe",
			},
		})
	}))
	defer siteSrv.Close()
	siteBase = siteSrv.URL
	_, _ = app.UpdateConfig(func(c *app.Config) error { c.UpdateSource = app.UpdateSourceAuto; return nil })

	rel, has, err := check(context.Background(), app.DefaultUpdateRepo, app.UpdateStable, "3.3.1")
	if err != nil || !has {
		t.Fatalf("check 失败: err=%v has=%v", err, has)
	}
	if rel.SHA256 != tarSum {
		t.Fatalf("Linux 应拿到 tar.gz 的校验值 %q，不能错拿 exe 的 %q", tarSum, rel.SHA256)
	}
	if len(rel.DownloadURLs) == 0 || rel.DownloadURLs[0] != "https://dl.minedeck.cn/releases/v3.4.0/"+wantAsset {
		t.Fatalf("Linux 下载地址未切换为 tar.gz: %v", rel.DownloadURLs)
	}

	// 2. GitHub SHA256SUMS 不可达且官网清单未提供 Linux sha256 时，严禁把 Windows exe 的 sha256 当成 Linux 的放行
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	githubWebBase = deadURL

	rel2, _, err := check(context.Background(), app.DefaultUpdateRepo, app.UpdateStable, "3.3.1")
	if err != nil {
		t.Fatalf("check 不应因无 Linux sha256 提前报错：%v", err)
	}
	if rel2.SHA256 != "" {
		t.Fatalf("缺失 Linux sha256 时不应降级信任 Windows exe 的 sha256: %q", rel2.SHA256)
	}
	if err := validateReleaseForDownload(rel2); err == nil {
		t.Fatal("缺少 Linux 校验和时必须拒绝下载")
	}
}

func TestLinuxSelfUpdateSymlinkResolveAtomicReplaceAndSystemdExit42(t *testing.T) {
	setupUpdateTestEnv(t)
	minUpdateExeSize = 16
	currentVersion = "3.3.1"

	oldRestart := linuxRestartRunner
	t.Cleanup(func() { linuxRestartRunner = oldRestart })
	var relayCalled atomic.Int32
	linuxRestartRunner = func(string, string, int, []string) error {
		relayCalled.Add(1)
		return nil
	}

	root := t.TempDir()
	binDir := filepath.Join(root, "var", "lib", "minedeck", "bin")
	linkDir := filepath.Join(root, "usr", "local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	realBin := filepath.Join(binDir, "minedeck")
	symlinkBin := filepath.Join(linkDir, "minedeck")
	oldBytes := validFakeELF("old-v3.3.1", 64)
	if err := os.WriteFile(realBin, oldBytes, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realBin, symlinkBin); err != nil {
		t.Fatal(err)
	}

	newBytes := validFakeELF("new-v3.4.0", 128)
	archive := buildTarGz(t, []tarItem{
		{name: "minedeck", body: newBytes, mode: 0o755},
		{name: "install.sh", body: []byte("#!/bin/sh\n"), mode: 0o755},
		{name: "minedeck.service", body: []byte("[Unit]\n"), mode: 0o644},
	})
	archiveSum := sha256Hex(archive)
	setupLinuxMockUpdate(t, oldBytes, archive, archiveSum, false)
	app.CacheDir = filepath.Join(app.Base, "cache")

	// os.Executable() 返回符号链接路径，必须解析到真实落点替换并保持符号链接不断。
	currentExePath = func() (string, error) { return symlinkBin, nil }
	t.Setenv("INVOCATION_ID", "test-systemd-invocation")

	rel, has, err := Check(context.Background(), app.DefaultUpdateRepo)
	if err != nil || !has {
		t.Fatalf("Check 失败: err=%v has=%v", err, has)
	}
	if err := Apply(context.Background(), rel); err != nil {
		t.Fatalf("Apply 失败: %v", err)
	}
	if got := ExitCode(); got != 42 {
		t.Fatalf("systemd 下更新后应设置退出码 42，实际 %d", got)
	}
	if relayCalled.Load() != 0 {
		t.Fatalf("systemd 下不应启动手动接棒子进程")
	}
	lst, err := os.Lstat(symlinkBin)
	if err != nil || lst.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("符号链接不应被直接覆盖破坏: %v", err)
	}
	gotBytes, err := os.ReadFile(realBin)
	if err != nil || !bytes.Equal(gotBytes, newBytes) {
		t.Fatalf("真实二进制未替换成新版: err=%v len=%d", err, len(gotBytes))
	}
	st, err := os.Stat(realBin)
	if err != nil || st.Mode().Perm() != 0o755 {
		t.Fatalf("新版二进制权限应为 0755，实际 %v (%v)", st.Mode().Perm(), err)
	}
	if ents, _ := os.ReadDir(binDir); len(ents) != 2 {
		t.Fatalf("更新完成后目录里只应有 minedeck 与 minedeck.prev: %v", ents)
	} else {
		names := []string{ents[0].Name(), ents[1].Name()}
		if !(names[0] == "minedeck" && names[1] == "minedeck.prev") && !(names[0] == "minedeck.prev" && names[1] == "minedeck") {
			t.Fatalf("更新完成后目录里不应残留临时文件: %v", names)
		}
	}
	if gotPrev, err := os.ReadFile(realBin + ".prev"); err != nil || !bytes.Equal(gotPrev, oldBytes) {
		t.Fatalf("更新后应保留旧版备份 minedeck.prev: err=%v len=%d", err, len(gotPrev))
	}
	if _, err := os.Stat(filepath.Join(app.CacheDir, platformAssetName())); !os.IsNotExist(err) {
		t.Fatalf("替换完成后暂存压缩包应已清理: %v", err)
	}
}

func TestLinuxSelfUpdateTwoStepStartDownloadAndApplyReady(t *testing.T) {
	setupUpdateTestEnv(t)
	minUpdateExeSize = 16
	currentVersion = "3.3.1"

	oldRestart := linuxRestartRunner
	t.Cleanup(func() { linuxRestartRunner = oldRestart })
	linuxRestartRunner = func(string, string, int, []string) error { return nil }

	binDir := t.TempDir()
	realBin := filepath.Join(binDir, "minedeck")
	if err := os.WriteFile(realBin, validFakeELF("old", 64), 0o755); err != nil {
		t.Fatal(err)
	}

	newBytes := validFakeELF("two-step-new", 96)
	archive := buildTarGz(t, []tarItem{{name: "minedeck", body: newBytes, mode: 0o755}})
	setupLinuxMockUpdate(t, nil, archive, sha256Hex(archive), true)
	currentExePath = func() (string, error) { return realBin, nil }
	t.Setenv("INVOCATION_ID", "two-step-systemd")

	st, err := StartDownload(context.Background(), app.DefaultUpdateRepo)
	if err != nil {
		t.Fatalf("StartDownload 失败: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st = Status()
		if st.Phase == "ready" || st.Phase == "error" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st.Phase != "ready" {
		t.Fatalf("两步下载应进入 ready 状态: %+v", st)
	}
	if err := ApplyReady(context.Background(), app.DefaultUpdateRepo); err != nil {
		t.Fatalf("ApplyReady 失败: %v", err)
	}
	got, _ := os.ReadFile(realBin)
	if !bytes.Equal(got, newBytes) || ExitCode() != 42 {
		t.Fatalf("两步更新未正确替换或未设退出码 42: exit=%d len=%d", ExitCode(), len(got))
	}

	// 验证磁盘暂存包被篡改后 ApplyReady 必须二次校验拒绝，绝不进入替换阶段。
	ResetDownload()
	st2, err := StartDownload(context.Background(), app.DefaultUpdateRepo)
	if err != nil {
		t.Fatalf("第二次 StartDownload 失败: %v", err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st2 = Status()
		if st2.Phase == "ready" || st2.Phase == "error" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st2.Phase != "ready" {
		t.Fatalf("第二次两步下载应进入 ready 状态: %+v", st2)
	}
	staged := stagedDownloadPath()
	if err := os.WriteFile(staged, bytes.Repeat([]byte("tampered"), 8), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ApplyReady(context.Background(), app.DefaultUpdateRepo); err == nil || !strings.Contains(err.Error(), "校验未通过") {
		t.Fatalf("暂存包被篡改后 ApplyReady 必须拒绝，实际：%v", err)
	}
	if ExitCode() != 0 {
		t.Fatalf("篡改被拒后退出码应保持为 0，实际 %d", ExitCode())
	}

	// 验证下载完成后目标程序目录变为只读时，ApplyReady 报错、清暂存包且记录 error/errHint。
	if os.Geteuid() != 0 {
		ResetDownload()
		roDir := filepath.Join(t.TempDir(), "ro-twostep")
		if err := os.MkdirAll(roDir, 0o755); err != nil {
			t.Fatal(err)
		}
		roBin := filepath.Join(roDir, "minedeck")
		origRO := validFakeELF("orig-ro", 64)
		if err := os.WriteFile(roBin, origRO, 0o755); err != nil {
			t.Fatal(err)
		}
		currentExePath = func() (string, error) { return roBin, nil }

		if _, err := StartDownload(context.Background(), app.DefaultUpdateRepo); err != nil {
			t.Fatal(err)
		}
		deadline = time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			st2 = Status()
			if st2.Phase == "ready" || st2.Phase == "error" {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if st2.Phase != "ready" {
			t.Fatalf("目录变为只读前下载应进入 ready 状态: %+v", st2)
		}
		if err := os.Chmod(roDir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(roDir, 0o755) })
		err = ApplyReady(context.Background(), app.DefaultUpdateRepo)
		if err == nil || !strings.Contains(err.Error(), "只读目录") {
			t.Fatalf("只读目录 ApplyReady 应干净报错，实际：%v", err)
		}
		if _, statErr := os.Stat(stagedDownloadPath()); !os.IsNotExist(statErr) {
			t.Fatalf("只读目录失败后应清理暂存更新包: %v", statErr)
		}
		if finalSt := Status(); finalSt.Phase != "error" || finalSt.ErrHint == "" || ExitCode() != 0 {
			t.Fatalf("只读目录失败后状态应切为 error 且退出码为 0: %+v exit=%d", finalSt, ExitCode())
		}
		if gotRO, _ := os.ReadFile(roBin); !bytes.Equal(gotRO, origRO) {
			t.Fatal("只读目录报错时原二进制不应被改动")
		}
	}
}

func TestLinuxSelfUpdateReadOnlyDirRejectedBeforeReplace(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 用户不受普通目录 0555 权限位限制")
	}
	setupUpdateTestEnv(t)
	minUpdateExeSize = 16

	roDir := filepath.Join(t.TempDir(), "readonly-bin")
	if err := os.MkdirAll(roDir, 0o755); err != nil {
		t.Fatal(err)
	}
	realBin := filepath.Join(roDir, "minedeck")
	orig := validFakeELF("orig-readonly", 64)
	if err := os.WriteFile(realBin, orig, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(roDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(roDir, 0o755) })

	archive := buildTarGz(t, []tarItem{{name: "minedeck", body: validFakeELF("new", 64)}})
	archivePath := filepath.Join(t.TempDir(), "pkg.tar.gz")
	if err := os.WriteFile(archivePath, archive, 0o644); err != nil {
		t.Fatal(err)
	}

	currentExePath = func() (string, error) { return realBin, nil }
	if err := CheckInstallLocation(); err == nil || !strings.Contains(err.Error(), "只读目录") {
		t.Fatalf("停服前应识别只读安装：%v", err)
	}
	err := applyLinuxArchive(archivePath)
	if err == nil || !strings.Contains(err.Error(), "只读目录") || !strings.Contains(err.Error(), "安装脚本") {
		t.Fatalf("只读目录应提前干净报错提示重跑安装脚本，实际：%v", err)
	}
	got, _ := os.ReadFile(realBin)
	if !bytes.Equal(got, orig) {
		t.Fatal("只读目录报错时原二进制不应被改动")
	}
	if ExitCode() != 0 {
		t.Fatalf("失败时退出码必须保持为 0，实际 %d", ExitCode())
	}

	// 验证 EROFS（对应 ProtectSystem=strict 下内核返回 Read-only file system）同样被识别为只读提示，且非普通文件会被拦截。
	if !isReadOnlyOrPermErr(unix.EROFS) || !isReadOnlyOrPermErr(unix.EACCES) {
		t.Fatal("isReadOnlyOrPermErr 应识别 EROFS 与 EACCES")
	}
	fifoDir := t.TempDir()
	fifoPath := filepath.Join(fifoDir, "minedeck")
	if err := unix.Mkfifo(fifoPath, 0o644); err != nil {
		t.Fatal(err)
	}
	currentExePath = func() (string, error) { return fifoPath, nil }
	if err := applyLinuxArchive(archivePath); err == nil || !strings.Contains(err.Error(), "普通文件") {
		t.Fatalf("非普通文件应被提前拦截，实际：%v", err)
	}
}

func TestLinuxManualModePassesArgsAndLockPathToRelay(t *testing.T) {
	setupUpdateTestEnv(t)
	minUpdateExeSize = 16
	t.Setenv("INVOCATION_ID", "")
	t.Setenv("MINEDECK_SYSTEMD", "")

	oldArgs := os.Args
	os.Args = []string{"minedeck", "-nogui", "-datadir", app.Base, "-port", "28123"}
	t.Cleanup(func() { os.Args = oldArgs })

	oldRestart := linuxRestartRunner
	t.Cleanup(func() { linuxRestartRunner = oldRestart })
	var gotExe, gotLock string
	var gotPID int
	var gotArgs []string
	linuxRestartRunner = func(realExe, lockPath string, pid int, args []string) error {
		gotExe, gotLock, gotPID, gotArgs = realExe, lockPath, pid, args
		return nil
	}

	binDir := t.TempDir()
	realBin := filepath.Join(binDir, "minedeck")
	_ = os.WriteFile(realBin, validFakeELF("old", 64), 0o755)
	currentExePath = func() (string, error) { return realBin, nil }

	archivePath := filepath.Join(t.TempDir(), "ok.tar.gz")
	_ = os.WriteFile(archivePath, buildTarGz(t, []tarItem{{name: "minedeck", body: validFakeELF("new", 64)}}), 0o644)

	if err := applyLinuxArchive(archivePath); err != nil {
		t.Fatalf("applyLinuxArchive 失败: %v", err)
	}
	if ExitCode() != 0 {
		t.Fatalf("非 systemd 手动模式退出码应为 0，实际 %d", ExitCode())
	}
	if gotExe != realBin || gotLock != filepath.Join(app.Base, ".minedeck.lock") || gotPID != os.Getpid() {
		t.Fatalf("传递给接棒进程参数有误: exe=%q lock=%q pid=%d", gotExe, gotLock, gotPID)
	}
	if strings.Join(gotArgs, "|") != "-nogui|-datadir|"+app.Base+"|-port|28123" {
		t.Fatalf("启动参数未完整透传: %v", gotArgs)
	}
}

func TestLinuxSelfUpdateRejectsAdversarialArchives(t *testing.T) {
	setupUpdateTestEnv(t)
	minUpdateExeSize = 64

	oldRestart := linuxRestartRunner
	t.Cleanup(func() { linuxRestartRunner = oldRestart })
	linuxRestartRunner = func(string, string, int, []string) error { return nil }

	orig := validFakeELF("orig-safe", 96)

	cases := []struct {
		name    string
		prepare func(t *testing.T) string
		wantErr string
	}{
		{
			name: "非 ELF 可执行文件",
			prepare: func(t *testing.T) string {
				p := filepath.Join(t.TempDir(), "bad-elf.tar.gz")
				_ = os.WriteFile(p, buildTarGz(t, []tarItem{{name: "minedeck", body: []byte("#!/bin/sh\n" + strings.Repeat("echo hi\n", 16))}}), 0o644)
				return p
			},
			wantErr: "ELF",
		},
		{
			name: "体积低于 minUpdateExeSize",
			prepare: func(t *testing.T) string {
				p := filepath.Join(t.TempDir(), "tiny.tar.gz")
				_ = os.WriteFile(p, buildTarGz(t, []tarItem{{name: "minedeck", body: []byte("\x7fELFtiny")}}), 0o644)
				return p
			},
			wantErr: "体积过小",
		},
		{
			name: "路径穿越条目",
			prepare: func(t *testing.T) string {
				p := filepath.Join(t.TempDir(), "traversal.tar.gz")
				_ = os.WriteFile(p, buildTarGz(t, []tarItem{
					{name: "minedeck", body: validFakeELF("ok", 96)},
					{name: "../evil", body: []byte("bad")},
				}), 0o644)
				return p
			},
			wantErr: "路径穿越",
		},
		{
			name: "绝对路径条目",
			prepare: func(t *testing.T) string {
				p := filepath.Join(t.TempDir(), "abs.tar.gz")
				_ = os.WriteFile(p, buildTarGz(t, []tarItem{{name: "/etc/cron.d/x", body: []byte("bad")}}), 0o644)
				return p
			},
			wantErr: "非法路径",
		},
		{
			name: "符号链接条目",
			prepare: func(t *testing.T) string {
				p := filepath.Join(t.TempDir(), "symlink.tar.gz")
				_ = os.WriteFile(p, buildTarGz(t, []tarItem{
					{name: "minedeck", typeflag: tar.TypeSymlink, linkname: "/bin/sh"},
				}), 0o644)
				return p
			},
			wantErr: "链接条目",
		},
		{
			name: "硬链接条目",
			prepare: func(t *testing.T) string {
				p := filepath.Join(t.TempDir(), "hardlink.tar.gz")
				_ = os.WriteFile(p, buildTarGz(t, []tarItem{
					{name: "minedeck", body: validFakeELF("ok", 96)},
					{name: "other", typeflag: tar.TypeLink, linkname: "minedeck"},
				}), 0o644)
				return p
			},
			wantErr: "链接条目",
		},
		{
			name: "重复 minedeck 条目",
			prepare: func(t *testing.T) string {
				p := filepath.Join(t.TempDir(), "dup.tar.gz")
				_ = os.WriteFile(p, buildTarGz(t, []tarItem{
					{name: "minedeck", body: validFakeELF("one", 96)},
					{name: "./minedeck", body: validFakeELF("two", 96)},
				}), 0o644)
				return p
			},
			wantErr: "重复的程序条目",
		},
		{
			name: "缺少 minedeck 条目",
			prepare: func(t *testing.T) string {
				p := filepath.Join(t.TempDir(), "missing.tar.gz")
				_ = os.WriteFile(p, buildTarGz(t, []tarItem{{name: "install.sh", body: []byte("#!/bin/sh\n")}}), 0o644)
				return p
			},
			wantErr: "缺少 minedeck",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			binDir := t.TempDir()
			realBin := filepath.Join(binDir, "minedeck")
			if err := os.WriteFile(realBin, orig, 0o755); err != nil {
				t.Fatal(err)
			}
			currentExePath = func() (string, error) { return realBin, nil }
			archivePath := tc.prepare(t)

			err := applyLinuxArchive(archivePath)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("期望拦截 (%s)，实际：%v", tc.wantErr, err)
			}
			got, _ := os.ReadFile(realBin)
			if !bytes.Equal(got, orig) {
				t.Fatal("拒绝恶意包后原二进制不得改变")
			}
			if ents, _ := os.ReadDir(binDir); len(ents) != 1 || ents[0].Name() != "minedeck" {
				t.Fatalf("失败后不应在程序目录残留临时文件: %v", ents)
			}
		})
	}

	t.Run("哈希校验不符拦截下载", func(t *testing.T) {
		binDir := t.TempDir()
		realBin := filepath.Join(binDir, "minedeck")
		_ = os.WriteFile(realBin, orig, 0o755)
		currentExePath = func() (string, error) { return realBin, nil }

		tampered := buildTarGz(t, []tarItem{{name: "minedeck", body: validFakeELF("evil", 96)}})
		goodSum := sha256Hex(buildTarGz(t, []tarItem{{name: "minedeck", body: validFakeELF("good", 96)}}))
		setupLinuxMockUpdate(t, orig, tampered, goodSum, false)

		rel, _, err := Check(context.Background(), app.DefaultUpdateRepo)
		if err != nil {
			t.Fatal(err)
		}
		if err := Apply(context.Background(), rel); err == nil {
			t.Fatal("SHA-256 不匹配的压缩包必须被拒绝")
		}
		got, _ := os.ReadFile(realBin)
		if !bytes.Equal(got, orig) {
			t.Fatal("校验失败后原二进制不得改变")
		}
	})

	if _, err := validateArchiveEntry(&tar.Header{Name: "minedeck/", Typeflag: tar.TypeReg}); err == nil || !strings.Contains(err.Error(), "非法文件路径") {
		t.Fatalf("普通文件带末尾斜杠条目必须被拦截，实际：%v", err)
	}
}

func TestLinuxSelfUpdateRejectsDecompressionBomb(t *testing.T) {
	setupUpdateTestEnv(t)
	minUpdateExeSize = 16

	binDir := t.TempDir()
	realBin := filepath.Join(binDir, "minedeck")
	orig := validFakeELF("orig-bomb", 64)
	if err := os.WriteFile(realBin, orig, 0o755); err != nil {
		t.Fatal(err)
	}
	currentExePath = func() (string, error) { return realBin, nil }

	// 造一个声明正常大小但总解压内容超过 maxArchiveDecompressedBytes（正常 256 MiB，通过打包大填充流测试不落盘）的流？
	// 注意：为了测试快速且不占内存，直接在大 tar 的其余文本文件条目写入超过 maxArchiveDecompressedBytes 即可？
	// 为了 0.1 秒内触发 256 MiB 限制而不改代码里常量，利用高压缩比全零流仅几百 KB！
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	tw := tar.NewWriter(gw)
	bin := validFakeELF("good", 64)
	_ = tw.WriteHeader(&tar.Header{Name: "minedeck", Mode: 0o755, Size: int64(len(bin)), Typeflag: tar.TypeReg})
	_, _ = tw.Write(bin)
	bombSize := maxArchiveDecompressedBytes + (1 << 20)
	_ = tw.WriteHeader(&tar.Header{Name: "bomb.txt", Mode: 0o644, Size: bombSize, Typeflag: tar.TypeReg})
	zeroChunk := make([]byte, 1<<20)
	for rem := bombSize; rem > 0; {
		n := int64(len(zeroChunk))
		if rem < n {
			n = rem
		}
		if _, err := tw.Write(zeroChunk[:n]); err != nil {
			t.Fatal(err)
		}
		rem -= n
	}
	_ = tw.Close()
	_ = gw.Close()

	bombPath := filepath.Join(t.TempDir(), "bomb.tar.gz")
	if err := os.WriteFile(bombPath, gzBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	err := applyLinuxArchive(bombPath)
	if err == nil || !strings.Contains(err.Error(), "安全上限") {
		t.Fatalf("解压炸弹应被拒绝并提示超过安全上限，实际：%v", err)
	}
	got, _ := os.ReadFile(realBin)
	if !bytes.Equal(got, orig) {
		t.Fatal("解压炸弹拦截后原二进制不得被替换")
	}
	if ents, _ := os.ReadDir(binDir); len(ents) != 1 {
		t.Fatalf("失败后不应留下临时文件: %v", ents)
	}
}

func TestLinuxManualRelayWaitsExitReleasesLockForwardsArgsAndNoPdeathsig(t *testing.T) {
	testExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	binDir := t.TempDir()
	realExe := filepath.Join(binDir, "minedeck")
	lockPath := filepath.Join(dataDir, ".minedeck.lock")
	outPath := filepath.Join(t.TempDir(), "restarted.txt")

	exeBytes, err := os.ReadFile(testExe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(realExe, exeBytes, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. 实测等待旧进程持锁期间绝不提前启动，旧进程退出且释放锁后立刻拉起新版并透传参数。
	oldCmd := exec.Command(realExe)
	oldCmd.Env = append(os.Environ(), updateHelperEnv+"=old-hold", updateHelperLockEnv+"="+lockPath)
	stdinPipe, err := oldCmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdoutPipe, err := oldCmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := oldCmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdinPipe.Close()
		_ = oldCmd.Process.Kill()
		_ = oldCmd.Wait()
	})
	var lineBuf [32]byte
	n, err := stdoutPipe.Read(lineBuf[:])
	if err != nil || !strings.Contains(string(lineBuf[:n]), "locked") {
		t.Fatalf("等待旧进程加锁失败: %q err=%v", string(lineBuf[:n]), err)
	}

	t.Setenv(updateHelperEnv, "new-marker")
	t.Setenv(updateHelperLockEnv, lockPath)
	t.Setenv(updateHelperOutEnv, outPath)

	wantArgs := []string{"-nogui", "-datadir", dataDir, "-port", "28444"}
	if err := startLinuxRelay(realExe, lockPath, oldCmd.Process.Pid, wantArgs); err != nil {
		t.Fatalf("启动接棒子进程失败: %v", err)
	}
	time.Sleep(350 * time.Millisecond)
	if _, err := os.Stat(outPath); !os.IsNotExist(err) {
		t.Fatal("旧进程仍在持锁运行期间，接棒进程不得提前拉起新版")
	}

	// 在旧进程仍在运行时直接验证原子替换运行中的文件本身不会失败
	if err := os.WriteFile(realExe+".new", exeBytes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(realExe+".new", realExe); err != nil {
		t.Fatal(err)
	}

	// 关闭 stdin 让旧进程退出并释放 flock
	_ = stdinPipe.Close()
	if err := oldCmd.Wait(); err != nil {
		t.Fatalf("旧进程退出异常: %v", err)
	}

	deadline := time.Now().Add(8 * time.Second)
	var marker []byte
	for time.Now().Before(deadline) {
		marker, err = os.ReadFile(outPath)
		if err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("旧进程退出并释放锁后，新版未被拉起: %v", err)
	}
	if !strings.Contains(string(marker), "args="+strings.Join(wantArgs, "|")) {
		t.Fatalf("未原样透传启动参数：%q", string(marker))
	}

	// 2. 专门验证直接父进程死掉后 relay 绝不因 Pdeathsig 被带走：
	// 让一个子进程在自己体内调用 startLinuxRelay 后立刻退出，确认它派生的 relay 仍能拉起新版。
	outPath2 := filepath.Join(t.TempDir(), "restarted-after-parent-exit.txt")
	lockPath2 := filepath.Join(t.TempDir(), ".minedeck.lock")
	parent := exec.Command(realExe)
	parent.Env = append(os.Environ(),
		updateHelperEnv+"=spawn-relay-and-exit",
		updateHelperLockEnv+"="+lockPath2,
		updateHelperOutEnv+"="+outPath2,
		updateHelperExeEnv+"="+realExe,
		updateHelperArgsEnv+"=-nogui|-port|28555",
	)
	if err := parent.Run(); err != nil {
		t.Fatalf("父进程 helper 失败: %v", err)
	}
	deadline = time.Now().Add(8 * time.Second)
	var marker2 []byte
	for time.Now().Before(deadline) {
		marker2, err = os.ReadFile(outPath2)
		if err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("直接父进程退出后 relay 子进程疑似被 Pdeathsig 带走，新版未启动: %v", err)
	}
	if !strings.Contains(string(marker2), "args=-nogui|-port|28555") {
		t.Fatalf("直接父进程退出后透传参数不对: %q", string(marker2))
	}
}

func TestLinuxManualRelayInheritsStdoutAndStderr(t *testing.T) {
	testExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	realExe := filepath.Join(binDir, "minedeck")
	exeBytes, err := os.ReadFile(testExe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(realExe, exeBytes, 0o755); err != nil {
		t.Fatal(err)
	}

	tmpDir := t.TempDir()
	stdoutFilePath := filepath.Join(tmpDir, "stdout.log")
	stderrFilePath := filepath.Join(tmpDir, "stderr.log")
	outMarker := filepath.Join(tmpDir, "done.txt")
	lockPath := filepath.Join(tmpDir, ".minedeck.lock")

	stdoutFile, err := os.Create(stdoutFilePath)
	if err != nil {
		t.Fatal(err)
	}
	stderrFile, err := os.Create(stderrFilePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdoutFile.Close()
		_ = stderrFile.Close()
	})

	parent := exec.Command(realExe)
	parent.Stdout = stdoutFile
	parent.Stderr = stderrFile
	parent.Env = append(os.Environ(),
		updateHelperEnv+"=spawn-relay-and-exit",
		updateHelperLockEnv+"="+lockPath,
		updateHelperOutEnv+"="+outMarker,
		updateHelperExeEnv+"="+realExe,
		updateHelperArgsEnv+"=-nogui",
		updateHelperStdioEnv+"=1",
	)
	if err := parent.Run(); err != nil {
		t.Fatalf("父进程 helper 失败: %v", err)
	}
	_ = stdoutFile.Close()
	_ = stderrFile.Close()

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(outMarker); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := os.Stat(outMarker); err != nil {
		t.Fatalf("接棒进程未成功运行新程序: %v", err)
	}

	// 等新进程写完并退出
	deadline = time.Now().Add(3 * time.Second)
	var gotOut, gotErr []byte
	for time.Now().Before(deadline) {
		gotOut, _ = os.ReadFile(stdoutFilePath)
		gotErr, _ = os.ReadFile(stderrFilePath)
		if strings.Contains(string(gotOut), "relay-inherited-stdout") && strings.Contains(string(gotErr), "relay-inherited-stderr") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(string(gotOut), "relay-inherited-stdout") {
		t.Fatalf("手动接棒新进程未继承父进程标准输出，stdout=%q", string(gotOut))
	}
	if !strings.Contains(string(gotErr), "relay-inherited-stderr") {
		t.Fatalf("手动接棒新进程未继承父进程标准错误，stderr=%q", string(gotErr))
	}
}

func TestLinuxSelfUpdatePrevBinaryBackup(t *testing.T) {
	setupUpdateTestEnv(t)
	minUpdateExeSize = 16

	binDir := t.TempDir()
	realBin := filepath.Join(binDir, "minedeck")
	prevBin := realBin + ".prev"

	v1 := validFakeELF("version-one", 64)
	v2 := validFakeELF("version-two", 64)
	v3 := validFakeELF("version-three", 64)
	if err := os.WriteFile(realBin, v1, 0o755); err != nil {
		t.Fatal(err)
	}

	writeArchive := func(name string, content []byte) string {
		p := filepath.Join(t.TempDir(), name+".tar.gz")
		if err := os.WriteFile(p, buildTarGz(t, []tarItem{{name: "minedeck", body: content, mode: 0o755}}), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 1. 首次更新（v1 -> v2）：生成 minedeck.prev 且内容等于 v1
	if err := extractAndReplaceLinuxBinary(writeArchive("v2", v2), realBin, binDir); err != nil {
		t.Fatalf("首次替换失败: %v", err)
	}
	if got, _ := os.ReadFile(realBin); !bytes.Equal(got, v2) {
		t.Fatalf("首次更新后 minedeck 应为 v2")
	}
	if gotPrev, _ := os.ReadFile(prevBin); !bytes.Equal(gotPrev, v1) {
		t.Fatalf("首次更新后 minedeck.prev 应等于 v1")
	}

	// 2. 二次更新（v2 -> v3）：原子覆盖旧 minedeck.prev 为 v2
	if err := extractAndReplaceLinuxBinary(writeArchive("v3", v3), realBin, binDir); err != nil {
		t.Fatalf("二次替换失败: %v", err)
	}
	if got, _ := os.ReadFile(realBin); !bytes.Equal(got, v3) {
		t.Fatalf("二次更新后 minedeck 应为 v3")
	}
	if gotPrev, _ := os.ReadFile(prevBin); !bytes.Equal(gotPrev, v2) {
		t.Fatalf("二次更新后 minedeck.prev 应覆盖为 v2")
	}

	// 3. minedeck.prev 预先是指向外部敏感文件的恶意软链：必须原子替换软链本身，绝不跟随改写外部目标
	victimPath := filepath.Join(t.TempDir(), "victim.txt")
	victimOrig := []byte("sensitive-do-not-overwrite")
	if err := os.WriteFile(victimPath, victimOrig, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(prevBin); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victimPath, prevBin); err != nil {
		t.Fatal(err)
	}
	v4 := validFakeELF("version-four", 64)
	if err := extractAndReplaceLinuxBinary(writeArchive("v4", v4), realBin, binDir); err != nil {
		t.Fatalf("存在恶意 .prev 软链时替换失败: %v", err)
	}
	if lst, err := os.Lstat(prevBin); err != nil || lst.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("minedeck.prev 应被原子替换为普通文件而非保留软链: err=%v mode=%v", err, lst)
	}
	if gotPrev, _ := os.ReadFile(prevBin); !bytes.Equal(gotPrev, v3) {
		t.Fatalf("原子替换软链后 minedeck.prev 内容应等于 v3")
	}
	if gotVictim, _ := os.ReadFile(victimPath); !bytes.Equal(gotVictim, victimOrig) {
		t.Fatalf("绝不能跟随 minedeck.prev 软链改写外部目标文件")
	}

	// 4. 跨文件系统不支持硬链接时回退复制到 0755 普通文件并原子替换
	if err := backupLinuxPrevBinaryWith(realBin, binDir, func(string, string) error { return unix.EXDEV }); err != nil {
		t.Fatalf("EXDEV 回退复制失败: %v", err)
	}
	if st, err := os.Stat(prevBin); err != nil || st.Mode().Perm() != 0o755 {
		t.Fatalf("回退复制的 minedeck.prev 权限应为 0755: err=%v mode=%v", err, st.Mode().Perm())
	}
	if gotPrev, _ := os.ReadFile(prevBin); !bytes.Equal(gotPrev, v4) {
		t.Fatalf("回退复制的 minedeck.prev 内容应等于 v4")
	}
}

func TestSystemdEnvWarningAndRestartLog(t *testing.T) {
	setupUpdateTestEnv(t)

	t.Setenv("INVOCATION_ID", "")
	t.Setenv("MINEDECK_SYSTEMD", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_CTYPE", "")
	t.Setenv("LANG", "")
	if w := SystemdEnvWarning(); w != "" {
		t.Fatalf("非 systemd 环境不应返回告警: %q", w)
	}

	t.Setenv("INVOCATION_ID", "unit-test-invocation")
	if w := SystemdEnvWarning(); !strings.Contains(w, "LANG=C.UTF-8") || !strings.Contains(w, "安装脚本") {
		t.Fatalf("systemd 缺少 UTF-8 locale 应给出明确告警: %q", w)
	}

	t.Setenv("LANG", "C")
	if w := SystemdEnvWarning(); w == "" {
		t.Fatal("LANG=C 应触发 systemd UTF-8 环境告警")
	}

	t.Setenv("LANG", "C.UTF-8")
	if w := SystemdEnvWarning(); w != "" {
		t.Fatalf("LANG=C.UTF-8 不应触发告警: %q", w)
	}

	t.Setenv("LANG", "C")
	t.Setenv("LC_CTYPE", "en_US.utf8@euro")
	if w := SystemdEnvWarning(); w != "" {
		t.Fatalf("LC_CTYPE=en_US.utf8@euro 应覆盖 LANG=C 且不告警: %q", w)
	}

	t.Setenv("LC_ALL", "C")
	t.Setenv("LANG", "zh_CN.UTF-8")
	if w := SystemdEnvWarning(); w == "" {
		t.Fatal("LC_ALL=C 优先级高于 LANG，应触发告警")
	}

	var buf bytes.Buffer
	oldLog := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(oldLog) })
	if err := triggerLinuxRestart("/var/lib/minedeck/bin/minedeck"); err != nil {
		t.Fatalf("triggerLinuxRestart 失败: %v", err)
	}
	if ExitCode() != 42 || !strings.Contains(buf.String(), "42") || !strings.Contains(buf.String(), "RestartForceExitStatus=42") {
		t.Fatalf("systemd 重启日志或退出码不对: code=%d log=%q", ExitCode(), buf.String())
	}
}

func TestReadOnlyUpgradeHint(t *testing.T) {
	err := readOnlyDirUpdateErr("readonly")
	if problem := hintcheck.CheckUIHint(errhint.FromError(err)); problem != nil {
		t.Fatal(problem)
	}
	for _, message := range []string{err.Error(), errhint.FromError(err)} {
		if !strings.Contains(message, "--readonly-bin") || !strings.Contains(message, "保持只读") || !strings.Contains(message, "安装脚本") {
			t.Errorf("应说明如何保持只读安装：%s", message)
		}
	}
}

func TestReadOnlyInstallationStopsBeforeDownload(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 用户不受普通目录 0555 权限位限制")
	}
	setupNotice(t, app.UpdateSourceAuto)
	dir := t.TempDir()
	exe := filepath.Join(dir, "minedeck")
	if err := os.WriteFile(exe, validFakeELF("previous", 64), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	currentExePath = func() (string, error) { return exe, nil }
	var hits atomic.Int32
	dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) {
		hits.Add(1)
		return nil, fmt.Errorf("不应在只读安装中下载")
	})}
	st, err := StartDownload(t.Context(), app.DefaultUpdateRepo)
	if err == nil || !strings.Contains(errhint.FromError(err), "--readonly-bin") || hits.Load() != 0 || st.Phase != "idle" || ExitCode() != 0 {
		t.Fatalf("只读安装应在联网前提示升级方法：%+v %v 请求数 %d", st, err, hits.Load())
	}
	if _, err := os.Stat(stagedDownloadPath()); !os.IsNotExist(err) {
		t.Errorf("不应生成下载包：%v", err)
	}
}
