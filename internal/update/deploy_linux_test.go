//go:build linux

package update

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallScriptArchiveCopyPreventsTOCTOU(t *testing.T) {
	realBash, err := exec.LookPath("bash")
	if err != nil {
		t.Skipf("缺少 bash，跳过 install.sh 行为测试: %v", err)
	}
	realSha256Sum, err := exec.LookPath("sha256sum")
	if err != nil {
		t.Skipf("缺少 sha256sum，跳过 install.sh 行为测试: %v", err)
	}
	realTar, err := exec.LookPath("tar")
	if err != nil {
		t.Skipf("缺少 tar，跳过 install.sh 行为测试: %v", err)
	}

	scriptPath, err := filepath.Abs(filepath.Join("..", "..", "deploy", "linux", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	serviceRaw, err := os.ReadFile(filepath.Join("..", "..", "deploy", "linux", "minedeck.service"))
	if err != nil {
		t.Fatal(err)
	}

	validArchive := buildTarGz(t, []tarItem{
		{name: "minedeck", body: validFakeELF("install-test", 64), mode: 0o755},
		{name: "minedeck.service", body: serviceRaw, mode: 0o644},
		{name: "install.sh", body: []byte("#!/usr/bin/env bash\n"), mode: 0o755},
	})
	validSum := sha256Hex(validArchive)

	evilArchive := buildTarGz(t, []tarItem{
		{name: "../escaped.txt", body: []byte("pwned"), mode: 0o644},
	})

	newHarness := func(t *testing.T, overwriteAfterCopy bool) (tmpDir, stagingParent, srcArchive, shaLog, tarLog, stopMarker string, env []string) {
		t.Helper()
		tmpDir = t.TempDir()
		mockBin := filepath.Join(tmpDir, "mocks")
		stagingParent = filepath.Join(tmpDir, "staging-parent")
		systemdRunDir := filepath.Join(tmpDir, "systemd-run")
		osRelease := filepath.Join(tmpDir, "os-release")
		srcArchive = filepath.Join(tmpDir, "external.tar.gz")
		evilPath := filepath.Join(tmpDir, "evil.tar.gz")
		shaLog = filepath.Join(tmpDir, "sha.log")
		tarLog = filepath.Join(tmpDir, "tar.log")
		stopMarker = filepath.Join(tmpDir, "reached_stop")

		for _, dir := range []string{mockBin, stagingParent, systemdRunDir} {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(osRelease, []byte("ID=ubuntu\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(srcArchive, validArchive, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(evilPath, evilArchive, 0o644); err != nil {
			t.Fatal(err)
		}

		writeMock := func(name, body string) {
			p := filepath.Join(mockBin, name)
			if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		writeMock("id", "#!/usr/bin/env bash\nif [ \"${1:-}\" = \"-u\" ]; then echo 0; exit 0; fi\nexit 0\n")
		writeMock("systemctl", "#!/usr/bin/env bash\ncase \"${1:-}\" in\n  show) echo \"ActiveState=active\"; exit 0 ;;\n  stop) : > \""+stopMarker+"\"; exit 86 ;;\nesac\nexit 0\n")

		shaScript := "#!/usr/bin/env bash\nset -euo pipefail\n" +
			"target=\"$1\"\n" +
			"mode=\"$(stat -c '%a' \"$(dirname \"$target\")\")\"\n" +
			"printf '%s|%s\\n' \"$target\" \"$mode\" >> \"" + shaLog + "\"\n"
		if overwriteAfterCopy {
			shaScript += "cp -f \"" + evilPath + "\" \"" + srcArchive + "\"\n"
		}
		shaScript += "exec \"" + realSha256Sum + "\" \"$@\"\n"
		writeMock("sha256sum", shaScript)

		tarScript := "#!/usr/bin/env bash\nset -euo pipefail\n" +
			"printf '%s\\n' \"$*\" >> \"" + tarLog + "\"\n" +
			"exec \"" + realTar + "\" \"$@\"\n"
		writeMock("tar", tarScript)

		env = []string{
			"PATH=" + mockBin + ":" + os.Getenv("PATH"),
			"TMPDIR=" + stagingParent,
			"MINEDECK_TEST_SYSTEMD_RUNDIR=" + systemdRunDir,
			"MINEDECK_TEST_OS_RELEASE=" + osRelease,
			"LC_ALL=C",
		}
		return
	}

	t.Run("copy_then_verify_and_extract_from_private_copy", func(t *testing.T) {
		_, stagingParent, srcArchive, shaLog, tarLog, stopMarker, env := newHarness(t, true)
		cmd := exec.Command(realBash, scriptPath, "--archive", srcArchive, "--sha256", validSum)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 86 {
			t.Fatalf("期望在停服桩处退出码 86，实际 err=%v\n输出:\n%s", err, string(out))
		}
		if _, err := os.Stat(stopMarker); err != nil {
			t.Fatalf("未走完 --archive 拷贝校验与解包流程到达停服阶段: %v", err)
		}

		shaRecBytes, err := os.ReadFile(shaLog)
		if err != nil {
			t.Fatal(err)
		}
		shaRec := strings.TrimSpace(string(shaRecBytes))
		parts := strings.Split(shaRec, "|")
		if len(parts) != 2 {
			t.Fatalf("sha 日志格式异常: %q", shaRec)
		}
		stagedCopy, dirPerm := parts[0], parts[1]
		if stagedCopy == srcArchive || !strings.HasPrefix(stagedCopy, stagingParent) || !strings.HasSuffix(stagedCopy, "/archive.tar.gz") {
			t.Fatalf("calc_sha256 必须只作用于私有副本 archive.tar.gz，实际: %q", stagedCopy)
		}
		if dirPerm != "700" {
			t.Fatalf("私有临时目录权限应为 0700，实际: %q", dirPerm)
		}

		tarRecBytes, err := os.ReadFile(tarLog)
		if err != nil {
			t.Fatal(err)
		}
		tarLines := strings.Split(strings.TrimSpace(string(tarRecBytes)), "\n")
		if len(tarLines) != 3 {
			t.Fatalf("tar 应仅调用 3 次（-ztf、-ztvf、-xzf），实际 %d 次:\n%s", len(tarLines), string(tarRecBytes))
		}
		for i, line := range tarLines {
			if strings.Contains(line, srcArchive) {
				t.Fatalf("第 %d 次 tar 调用仍直接读取外部路径 %s: %q", i+1, srcArchive, line)
			}
			if !strings.Contains(line, stagedCopy) {
				t.Fatalf("第 %d 次 tar 调用未使用私有副本 %s: %q", i+1, stagedCopy, line)
			}
		}
		if !strings.Contains(tarLines[2], "--no-same-owner --no-same-permissions -xzf") || !strings.Contains(tarLines[2], filepath.Join(filepath.Dir(stagedCopy), "extracted")) {
			t.Fatalf("解包调用参数或目标目录不对: %q", tarLines[2])
		}

		// EXIT trap 必须清理临时目录，不留残留文件
		ents, err := os.ReadDir(stagingParent)
		if err != nil {
			t.Fatal(err)
		}
		if len(ents) != 0 {
			t.Fatalf("退出后应清理 STAGING_DIR，仍有残留: %v", ents)
		}
	})

	t.Run("non_tty_without_sha256_refuses_before_copy", func(t *testing.T) {
		_, stagingParent, srcArchive, shaLog, tarLog, _, env := newHarness(t, false)
		cmd := exec.Command(realBash, scriptPath, "--archive", srcArchive)
		cmd.Env = env
		cmd.Stdin = strings.NewReader("")
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "非交互环境必须附带 --sha256") {
			t.Fatalf("非交互无 --sha256 应拒绝，实际 err=%v 输出:\n%s", err, string(out))
		}
		if _, err := os.Stat(shaLog); !os.IsNotExist(err) {
			t.Fatalf("拒绝前不应调用 sha256sum")
		}
		if _, err := os.Stat(tarLog); !os.IsNotExist(err) {
			t.Fatalf("拒绝前不应调用 tar")
		}
		if ents, err := os.ReadDir(stagingParent); err != nil || len(ents) != 0 {
			t.Fatalf("未确认前不应创建或遗留临时目录: err=%v ents=%v", err, ents)
		}
	})

	t.Run("bad_sha256_refuses_before_tar", func(t *testing.T) {
		_, stagingParent, srcArchive, shaLog, tarLog, _, env := newHarness(t, false)
		badSum := strings.Repeat("0", 64)
		cmd := exec.Command(realBash, scriptPath, "--archive", srcArchive, "--sha256", badSum)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "SHA-256 校验失败") {
			t.Fatalf("错误 SHA-256 应被拒绝，实际 err=%v 输出:\n%s", err, string(out))
		}
		if _, err := os.Stat(shaLog); err != nil {
			t.Fatalf("应先对私有副本计算 SHA-256: %v", err)
		}
		if _, err := os.Stat(tarLog); !os.IsNotExist(err) {
			t.Fatalf("校验失败后不应继续调用 tar")
		}
		if ents, err := os.ReadDir(stagingParent); err != nil || len(ents) != 0 {
			t.Fatalf("失败后应清理 STAGING_DIR: err=%v ents=%v", err, ents)
		}
	})
}
