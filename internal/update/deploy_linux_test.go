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

// installHarness 在临时目录里跑真的 install.sh：各安装路径由 MINEDECK_TEST_* 指过来，要 root 或 systemd 的命令换成桩。
type installHarness struct {
	bash            string
	script          string
	tmpDir          string
	unitDir         string
	unitPath        string
	dropinDir       string
	dropinPath      string
	dataDir         string
	publicBin       string
	readonlyDir     string
	readonlyProgram string
	resolvConf      string
	archive         string
	archiveSum      string
	program         []byte // 压缩包里的 minedeck
	chownLog        string
	runuserLog      string
	sysLog          string
	env             []string
}

func newInstallHarness(t *testing.T) *installHarness {
	t.Helper()
	tools := map[string]string{}
	for _, name := range []string{"bash", "tar", "sha256sum", "install"} {
		p, err := exec.LookPath(name)
		if err != nil {
			t.Skipf("缺少 %s，跳过 install.sh 行为测试: %v", name, err)
		}
		tools[name] = p
	}
	scriptPath, err := filepath.Abs(filepath.Join("..", "..", "deploy", "linux", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	serviceRaw, err := os.ReadFile(filepath.Join("..", "..", "deploy", "linux", "minedeck.service"))
	if err != nil {
		t.Fatal(err)
	}
	program := validFakeELF("install-harness", 64)
	archiveRaw := buildTarGz(t, []tarItem{
		{name: "minedeck", body: program, mode: 0o755},
		{name: "minedeck.service", body: serviceRaw, mode: 0o644},
		{name: "install.sh", body: []byte("#!/usr/bin/env bash\n"), mode: 0o755},
	})

	tmpDir := t.TempDir()
	mockBin := filepath.Join(tmpDir, "mocks")
	systemdRunDir := filepath.Join(tmpDir, "systemd-run")
	osRelease := filepath.Join(tmpDir, "os-release")
	unitDir := filepath.Join(tmpDir, "systemd-units")
	publicDir := filepath.Join(tmpDir, "bin")
	h := &installHarness{
		bash:        tools["bash"],
		script:      scriptPath,
		tmpDir:      tmpDir,
		unitDir:     unitDir,
		unitPath:    filepath.Join(unitDir, "minedeck.service"),
		dropinDir:   filepath.Join(unitDir, "minedeck.service.d"),
		dropinPath:  filepath.Join(unitDir, "minedeck.service.d", "10-dns-allow.conf"),
		dataDir:     filepath.Join(tmpDir, "data"),
		publicBin:   filepath.Join(publicDir, "minedeck"),
		readonlyDir: filepath.Join(tmpDir, "lib", "minedeck"),
		resolvConf:  filepath.Join(tmpDir, "resolv.conf"),
		archive:     filepath.Join(tmpDir, "minedeck-linux-amd64.tar.gz"),
		archiveSum:  sha256Hex(archiveRaw),
		program:     program,
		chownLog:    filepath.Join(tmpDir, "chown.log"),
		runuserLog:  filepath.Join(tmpDir, "runuser.log"),
		sysLog:      filepath.Join(tmpDir, "systemctl.log"),
	}
	h.readonlyProgram = filepath.Join(h.readonlyDir, "minedeck")

	for _, dir := range []string{mockBin, systemdRunDir, unitDir, publicDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(osRelease, []byte("ID=ubuntu\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.archive, archiveRaw, 0o644); err != nil {
		t.Fatal(err)
	}

	writeMock := func(name, body string) {
		p := filepath.Join(mockBin, name)
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeMock("id", "#!/usr/bin/env bash\nif [ \"${1:-}\" = \"-u\" ]; then echo 0; exit 0; fi\nexit 0\n")
	writeMock("getent", "#!/usr/bin/env bash\nif [ \"${1:-}\" = \"passwd\" ]; then echo \"minedeck:x:999:999::"+h.dataDir+":/usr/sbin/nologin\"; exit 0; fi\nif [ \"${1:-}\" = \"group\" ]; then echo \"minedeck:x:999:\"; exit 0; fi\nexit 1\n")
	writeMock("chown", "#!/usr/bin/env bash\nprintf '%s\\n' \"$*\" >> \""+h.chownLog+"\"\nexit 0\n")
	writeMock("install", "#!/usr/bin/env bash\nargs=()\nwhile [ \"$#\" -gt 0 ]; do\n  case \"$1\" in\n    -o|-g) shift 2 ;;\n    *) args+=(\"$1\"); shift ;;\n  esac\ndone\nexec \""+tools["install"]+"\" \"${args[@]}\"\n")
	writeMock("runuser", "#!/usr/bin/env bash\nprintf '%s ' \"${@:1:6}\" >> \""+h.runuserLog+"\"\nprintf '\\n' >> \""+h.runuserLog+"\"\nwhile [ \"$#\" -gt 0 ]; do\n  if [ \"$1\" = \"--\" ]; then shift; break; fi\n  shift\ndone\nexec \"$@\"\n")
	writeMock("systemctl", "#!/usr/bin/env bash\n"+
		"present=no\n"+
		"if [ -f \""+h.dropinPath+"\" ]; then present=yes; fi\n"+
		"printf '%s|dropin=%s\\n' \"$*\" \"$present\" >> \""+h.sysLog+"\"\n"+
		"case \"${1:-}\" in\n"+
		"  show) echo \"ActiveState=inactive\"; exit 0 ;;\n"+
		"  list-unit-files) exit 0 ;;\n"+
		"esac\n"+
		"exit 0\n")

	h.env = []string{
		"PATH=" + mockBin + ":" + os.Getenv("PATH"),
		"MINEDECK_TEST_SYSTEMD_RUNDIR=" + systemdRunDir,
		"MINEDECK_TEST_SYSTEMD_DIR=" + unitDir,
		"MINEDECK_TEST_DATA_DIR=" + h.dataDir,
		"MINEDECK_TEST_PUBLIC_BIN=" + h.publicBin,
		"MINEDECK_TEST_READONLY_DIR=" + h.readonlyDir,
		"MINEDECK_TEST_OS_RELEASE=" + osRelease,
		"MINEDECK_TEST_RESOLV_CONF=" + h.resolvConf,
		"LC_ALL=C",
	}
	return h
}

func (h *installHarness) run(args ...string) (string, error) {
	cmd := exec.Command(h.bash, append([]string{h.script}, args...)...)
	cmd.Env = h.env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// mustInstall 用正确的哈希装一遍压缩包，失败就结束用例。
func (h *installHarness) mustInstall(t *testing.T, extra ...string) string {
	t.Helper()
	out, err := h.run(append([]string{"--archive", h.archive, "--sha256", h.archiveSum}, extra...)...)
	if err != nil {
		t.Fatalf("install.sh %v 应成功，实际 err=%v\n输出:\n%s", extra, err, out)
	}
	return out
}

func TestInstallScriptResolvConfDnsDropin(t *testing.T) {
	newHarness := newInstallHarness
	runInstall := func(h *installHarness, args ...string) (string, error) { return h.run(args...) }

	extractAllowLines := func(t *testing.T, content string) []string {
		t.Helper()
		var got []string
		for _, line := range strings.Split(content, "\n") {
			if strings.HasPrefix(line, "IPAddressAllow=") {
				got = append(got, line)
			}
		}
		return got
	}

	t.Run("blocked_dns_169_254_169_254_writes_dropin_and_prints_notice", func(t *testing.T) {
		h := newHarness(t)
		if err := os.WriteFile(h.resolvConf, []byte("# cloud metadata dns\nnameserver 169.254.169.254 # gcp/oci\nnameserver 1.1.1.1\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		out, err := runInstall(h, "--archive", h.archive, "--sha256", h.archiveSum, "--readonly-bin")
		if err != nil {
			t.Fatalf("install.sh 应成功，实际 err=%v\n输出:\n%s", err, out)
		}

		dirInfo, err := os.Stat(h.dropinDir)
		if err != nil {
			t.Fatalf("应创建 drop-in 目录 %s: %v", h.dropinDir, err)
		}
		if dirInfo.Mode().Perm() != 0o755 {
			t.Fatalf("drop-in 目录权限应为 0755，实际 %04o", dirInfo.Mode().Perm())
		}

		fileInfo, err := os.Stat(h.dropinPath)
		if err != nil {
			t.Fatalf("应写入 drop-in 文件 %s: %v", h.dropinPath, err)
		}
		if fileInfo.Mode().Perm() != 0o644 {
			t.Fatalf("drop-in 文件权限应为 0644，实际 %04o", fileInfo.Mode().Perm())
		}

		raw, err := os.ReadFile(h.dropinPath)
		if err != nil {
			t.Fatal(err)
		}
		content := string(raw)
		if !strings.Contains(content, "[Service]\n") {
			t.Fatalf("drop-in 缺少 [Service] 段:\n%s", content)
		}
		allows := extractAllowLines(t, content)
		if len(allows) != 1 || allows[0] != "IPAddressAllow=169.254.169.254/32" {
			t.Fatalf("drop-in 应仅放行 169.254.169.254/32，实际: %v\n全文:\n%s", allows, content)
		}
		if strings.Contains(content, "1.1.1.1") || strings.Contains(content, "169.254.0.0/16") {
			t.Fatalf("drop-in 不应包含无关或整段放行:\n%s", content)
		}

		// 验证属主设置和 daemon-reload 时 drop-in 已就绪。
		chownRaw, err := os.ReadFile(h.chownLog)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(chownRaw), "root:root "+h.dropinDir) || !strings.Contains(string(chownRaw), "root:root "+h.dropinPath+".tmp.") {
			t.Fatalf("应对 drop-in 目录和临时文件执行 chown root:root，实际日志:\n%s", string(chownRaw))
		}
		sysRaw, err := os.ReadFile(h.sysLog)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(sysRaw), "daemon-reload|dropin=yes") {
			t.Fatalf("systemctl daemon-reload 必须在 drop-in 落盘后执行，实际日志:\n%s", string(sysRaw))
		}

		// 安装结束输出必须提示已写入放行配置及风险说明。
		if !strings.Contains(out, "169.254.169.254/32") || !strings.Contains(out, h.dropinPath) || !strings.Contains(out, "元数据接口也会一并放开") {
			t.Fatalf("安装结束输出缺少 DNS 放行提示:\n%s", out)
		}
	})

	t.Run("default_writable_mode_also_writes_dropin", func(t *testing.T) {
		h := newHarness(t)
		if err := os.WriteFile(h.resolvConf, []byte("nameserver 169.254.169.254\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		out, err := runInstall(h, "--archive", h.archive, "--sha256", h.archiveSum)
		if err != nil {
			t.Fatalf("默认模式 install.sh 应成功，实际 err=%v\n输出:\n%s", err, out)
		}
		raw, err := os.ReadFile(h.dropinPath)
		if err != nil {
			t.Fatalf("默认模式也应写入 drop-in: %v", err)
		}
		allows := extractAllowLines(t, string(raw))
		if len(allows) != 1 || allows[0] != "IPAddressAllow=169.254.169.254/32" {
			t.Fatalf("默认模式 drop-in 内容不对: %v", allows)
		}
	})

	t.Run("normal_dns_writes_no_dropin_and_reinstall_cleans_stale_preserving_override", func(t *testing.T) {
		h := newHarness(t)
		normalResolv := "# nameserver 169.254.169.254\n; nameserver 100.100.100.200\nnameserver 127.0.0.53\nnameserver 8.8.8.8\n"
		if err := os.WriteFile(h.resolvConf, []byte(normalResolv), 0o644); err != nil {
			t.Fatal(err)
		}

		out, err := runInstall(h, "--archive", h.archive, "--sha256", h.archiveSum, "--readonly-bin")
		if err != nil {
			t.Fatalf("常规 DNS 安装应成功: %v\n%s", err, out)
		}
		if _, err := os.Stat(h.dropinPath); !os.IsNotExist(err) {
			t.Fatalf("常规 DNS 不应创建 drop-in，实际 err=%v", err)
		}
		if _, err := os.Stat(h.dropinDir); !os.IsNotExist(err) {
			t.Fatalf("常规 DNS 不应创建空的 drop-in 目录，实际 err=%v", err)
		}
		if strings.Contains(out, "已写入") && strings.Contains(out, "10-dns-allow.conf") {
			t.Fatalf("常规 DNS 不应打印写入 DNS drop-in 提示:\n%s", out)
		}

		// 先按 169.254.169.254 安装生成 drop-in，并放一个用户自定义 override.conf。
		if err := os.WriteFile(h.resolvConf, []byte("nameserver 169.254.169.254\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := runInstall(h, "--archive", h.archive, "--sha256", h.archiveSum, "--readonly-bin"); err != nil {
			t.Fatalf("含受阻 DNS 重装失败: %v\n%s", err, out)
		}
		userOverride := filepath.Join(h.dropinDir, "override.conf")
		if err := os.WriteFile(userOverride, []byte("[Service]\nReadWritePaths=/srv/mc\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		// 切回常规 DNS 后重装：必须删掉旧的 10-dns-allow.conf，但保留用户 override.conf。
		if err := os.WriteFile(h.resolvConf, []byte(normalResolv), 0o644); err != nil {
			t.Fatal(err)
		}
		out, err = runInstall(h, "--archive", h.archive, "--sha256", h.archiveSum, "--readonly-bin")
		if err != nil {
			t.Fatalf("切回常规 DNS 重装失败: %v\n%s", err, out)
		}
		if _, err := os.Stat(h.dropinPath); !os.IsNotExist(err) {
			t.Fatalf("切回常规 DNS 重装应清理旧 drop-in，实际 err=%v", err)
		}
		if _, err := os.Stat(userOverride); err != nil {
			t.Fatalf("重装清理旧 DNS drop-in 时不得删除用户 override.conf: %v", err)
		}
		if !strings.Contains(out, "已自动清理旧放行配置") {
			t.Fatalf("重装清理旧 drop-in 后应给出提示:\n%s", out)
		}

		// 移走 override.conf 后再走一次「生成 -> 切回常规 DNS 清理」：空目录也应一并删掉。
		if err := os.Remove(userOverride); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(h.resolvConf, []byte("nameserver 169.254.169.254\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := runInstall(h, "--archive", h.archive, "--sha256", h.archiveSum, "--readonly-bin"); err != nil {
			t.Fatalf("再次生成 drop-in 失败: %v\n%s", err, out)
		}
		if err := os.WriteFile(h.resolvConf, []byte(normalResolv), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := runInstall(h, "--archive", h.archive, "--sha256", h.archiveSum, "--readonly-bin"); err != nil {
			t.Fatalf("再次清理 drop-in 失败: %v\n%s", err, out)
		}
		if _, err := os.Stat(h.dropinDir); !os.IsNotExist(err) {
			t.Fatalf("没有其他 drop-in 时应删除空的 %s 目录，实际 err=%v", h.dropinDir, err)
		}
	})

	t.Run("uninstall_removes_dropin_before_daemon_reload_and_preserves_override", func(t *testing.T) {
		h := newHarness(t)
		if err := os.WriteFile(h.resolvConf, []byte("nameserver 169.254.169.254\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := runInstall(h, "--archive", h.archive, "--sha256", h.archiveSum, "--readonly-bin"); err != nil {
			t.Fatalf("安装失败: %v\n%s", err, out)
		}
		userOverride := filepath.Join(h.dropinDir, "override.conf")
		if err := os.WriteFile(userOverride, []byte("[Service]\nReadWritePaths=/srv/mc\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(h.sysLog)

		if out, err := runInstall(h, "--uninstall"); err != nil {
			t.Fatalf("卸载失败: %v\n%s", err, out)
		}
		if _, err := os.Stat(h.unitPath); !os.IsNotExist(err) {
			t.Fatalf("卸载后应删除 unit 文件")
		}
		if _, err := os.Stat(h.dropinPath); !os.IsNotExist(err) {
			t.Fatalf("卸载后应删除 DNS drop-in 文件")
		}
		if _, err := os.Stat(userOverride); err != nil {
			t.Fatalf("卸载不应删除用户 override.conf: %v", err)
		}
		sysRaw, err := os.ReadFile(h.sysLog)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(sysRaw), "daemon-reload|dropin=no") {
			t.Fatalf("卸载时应在删完 drop-in 后再执行 daemon-reload，实际日志:\n%s", string(sysRaw))
		}

		// 没有用户 override.conf 时，卸载应把空的 minedeck.service.d 一并移除。
		if err := os.Remove(userOverride); err != nil {
			t.Fatal(err)
		}
		if out, err := runInstall(h, "--archive", h.archive, "--sha256", h.archiveSum, "--readonly-bin"); err != nil {
			t.Fatalf("重装失败: %v\n%s", err, out)
		}
		if out, err := runInstall(h, "--uninstall"); err != nil {
			t.Fatalf("第二次卸载失败: %v\n%s", err, out)
		}
		if _, err := os.Stat(h.dropinDir); !os.IsNotExist(err) {
			t.Fatalf("无其他文件时卸载应删除空目录 %s", h.dropinDir)
		}
	})

	t.Run("all_denied_ranges_dedup_and_reject_invalid_or_injection", func(t *testing.T) {
		h := newHarness(t)
		resolv := strings.Join([]string{
			"nameserver 169.254.169.254\r",
			"nameserver 169.254.169.254",
			"  nameserver\t169.254.169.253\t# aws dns",
			"nameserver 100.100.100.200;aliyun",
			"nameserver FD00:0EC2::0254",
			"nameserver fd00:ec2:0:0:0:0:0:254",
			"nameserver fd00:ec2::254%eth0",
			"nameserver 169.254.999.1",
			"nameserver 169.255.1.1",
			"nameserver 169.254.01.02",
			"nameserver 169.254.1.1/16",
			"nameserver 169.254.1.1%eth0",
			"nameserver 169.254.1.4$(id)",
			"search 169.254.169.254",
			"nameserver 169.254.1.2;ExecStart=/bin/evil",
		}, "\n") // 故意不带末尾换行，覆盖 EOF 无换行场景
		if err := os.WriteFile(h.resolvConf, []byte(resolv), 0o644); err != nil {
			t.Fatal(err)
		}

		out, err := runInstall(h, "--archive", h.archive, "--sha256", h.archiveSum, "--readonly-bin")
		if err != nil {
			t.Fatalf("安装失败: %v\n%s", err, out)
		}
		raw, err := os.ReadFile(h.dropinPath)
		if err != nil {
			t.Fatal(err)
		}
		content := string(raw)
		want := []string{
			"IPAddressAllow=169.254.169.254/32",
			"IPAddressAllow=169.254.169.253/32",
			"IPAddressAllow=100.100.100.200/32",
			"IPAddressAllow=fd00:ec2::254/128",
			"IPAddressAllow=169.254.1.2/32",
		}
		got := extractAllowLines(t, content)
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Fatalf("放行列表不符\n期望:\n%s\n实际:\n%s\n全文:\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"), content)
		}
		for _, forbidden := range []string{"ExecStart", "$(id)", "169.254.999.1", "169.255.1.1", "01.02", "/16"} {
			if strings.Contains(content, forbidden) {
				t.Fatalf("drop-in 不得包含非法或注入内容 %q:\n%s", forbidden, content)
			}
		}
	})

	t.Run("symlink_dropin_dir_and_file_rejected", func(t *testing.T) {
		// 1. drop-in 目录为符号链接时拒绝写入。
		h1 := newHarness(t)
		if err := os.WriteFile(h1.resolvConf, []byte("nameserver 169.254.169.254\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		targetDir := filepath.Join(h1.tmpDir, "outside-dir")
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(targetDir, h1.dropinDir); err != nil {
			t.Fatal(err)
		}
		out, err := runInstall(h1, "--archive", h1.archive, "--sha256", h1.archiveSum, "--readonly-bin")
		if err == nil || !strings.Contains(out, "安全检查失败") {
			t.Fatalf("符号链接 drop-in 目录应被拒绝，实际 err=%v\n%s", err, out)
		}
		if ents, err := os.ReadDir(targetDir); err != nil || len(ents) != 0 {
			t.Fatalf("不得穿透符号链接向目标目录写入文件: err=%v ents=%v", err, ents)
		}

		// 2. drop-in 文件为符号链接时，安装与卸载均必须拒绝，且不改写或删除目标文件。
		h2 := newHarness(t)
		if err := os.WriteFile(h2.resolvConf, []byte("nameserver 169.254.169.254\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(h2.dropinDir, 0o755); err != nil {
			t.Fatal(err)
		}
		victim := filepath.Join(h2.tmpDir, "victim.conf")
		if err := os.WriteFile(victim, []byte("untouched\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(victim, h2.dropinPath); err != nil {
			t.Fatal(err)
		}
		out, err = runInstall(h2, "--archive", h2.archive, "--sha256", h2.archiveSum, "--readonly-bin")
		if err == nil || !strings.Contains(out, "安全检查失败") {
			t.Fatalf("符号链接 drop-in 文件在安装时应被拒绝，实际 err=%v\n%s", err, out)
		}
		out, err = runInstall(h2, "--uninstall")
		if err == nil || !strings.Contains(out, "安全检查失败") {
			t.Fatalf("符号链接 drop-in 文件在卸载时应被拒绝，实际 err=%v\n%s", err, out)
		}
		gotVictim, err := os.ReadFile(victim)
		if err != nil || string(gotVictim) != "untouched\n" {
			t.Fatalf("目标文件应完好无损: err=%v content=%q", err, string(gotVictim))
		}
	})

	t.Run("missing_resolv_conf_succeeds_without_dropin", func(t *testing.T) {
		h := newHarness(t)
		// 不创建 h.resolvConf，确认缺失 /etc/resolv.conf 不会导致安装失败。
		out, err := runInstall(h, "--archive", h.archive, "--sha256", h.archiveSum, "--readonly-bin")
		if err != nil {
			t.Fatalf("缺失 resolv.conf 不应导致安装失败: %v\n%s", err, out)
		}
		if _, err := os.Stat(h.dropinPath); !os.IsNotExist(err) {
			t.Fatalf("缺失 resolv.conf 时不应创建 drop-in")
		}
	})
}
