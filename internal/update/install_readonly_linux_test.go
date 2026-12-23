//go:build linux

package update

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func assertGone(t *testing.T, path, why string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("%s：%s 应不存在，实际 err=%v", why, path, err)
	}
}

// runPublicCommand 把装好的程序换成只会报告自己收到什么的脚本，再照用户的写法执行命令行入口。
func (h *installHarness) runPublicCommand(t *testing.T, program string, args ...string) string {
	t.Helper()
	probe := "#!/bin/sh\nprintf 'dir=%s args=%s\\n' \"${MINEDECK_DATA_DIR:-}\" \"$*\"\n"
	if err := os.WriteFile(program, []byte(probe), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(h.publicBin, args...)
	cmd.Env = h.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("执行 %s %v 失败: %v\n%s", h.publicBin, args, err, out)
	}
	return string(out)
}

// 只读安装的命令行入口必须带上服务的数据目录：没有带时，程序把自己所在的文件夹当数据目录，
// sudo minedeck passwd 会报告成功，服务的密码却没有变。
func TestInstallScriptReadonlyCommandUsesServiceDataDir(t *testing.T) {
	for _, tc := range []struct {
		name    string
		flags   []string
		program func(h *installHarness) string
	}{
		{"readonly", []string{"--readonly-bin"}, func(h *installHarness) string { return h.readonlyProgram }},
		{"default", nil, func(h *installHarness) string { return filepath.Join(h.dataDir, "bin", "minedeck") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newInstallHarness(t)
			out := h.mustInstall(t, tc.flags...)
			program := tc.program(h)

			if got := []byte(mustRead(t, program)); !bytes.Equal(got, h.program) {
				t.Fatalf("程序没有装到 %s，或内容和安装包里的不一致（%d 字节）", program, len(got))
			}
			if !strings.HasPrefix(mustRead(t, h.publicBin), "#!/bin/sh\n") {
				t.Fatalf("命令行入口 %s 应是包装脚本", h.publicBin)
			}
			if st, err := os.Stat(h.publicBin); err != nil || st.Mode().Perm() != 0o755 {
				t.Fatalf("包装脚本权限应为 0755，实际 %v err=%v", st.Mode().Perm(), err)
			}
			if !strings.Contains(out, "sudo minedeck passwd") || strings.Contains(out, "MINEDECK_DATA_DIR=") {
				t.Errorf("两种安装方式都应提示 sudo minedeck passwd，不用自己带数据目录:\n%s", out)
			}

			for _, args := range [][]string{{"passwd", "--password-stdin"}, {"setup"}, {"url"}, {"config", "-listen-mode", "local"}} {
				want := "dir=" + h.dataDir + " args=" + strings.Join(args, " ") + "\n"
				if got := h.runPublicCommand(t, program, args...); got != want {
					t.Errorf("minedeck %v 应落到服务的数据目录\n期望 %q\n实际 %q", args, want, got)
				}
			}
			if log := mustRead(t, h.runuserLog); !strings.Contains(log, "-u minedeck -g minedeck -- /usr/bin/env ") {
				t.Errorf("包装脚本应降权为 minedeck 再执行，实际 runuser 参数:\n%s", log)
			}
		})
	}
}

func TestInstallScriptReadonlyUnitRunsProgramItself(t *testing.T) {
	h := newInstallHarness(t)
	h.mustInstall(t, "--readonly-bin")
	want := "ExecStart=" + h.readonlyProgram + " -nogui -datadir " + h.dataDir + "\n"
	if unit := mustRead(t, h.unitPath); !strings.Contains(unit, want) {
		t.Fatalf("服务应直接运行只读位置的程序，期望包含 %q，实际:\n%s", want, unit)
	}
	chown := mustRead(t, h.chownLog)
	if !strings.Contains(chown, "root:root "+h.readonlyDir+"\n") {
		t.Errorf("只读程序所在的文件夹应归 root 所有，实际 chown 记录:\n%s", chown)
	}
	if st, err := os.Stat(h.readonlyDir); err != nil || st.Mode().Perm() != 0o755 {
		t.Errorf("只读程序所在的文件夹权限应为 0755，实际 %v err=%v", st, err)
	}
}

// 两种安装方式来回切换、卸载：另一处的程序要清掉，用户放在同一个文件夹里的东西要留下。
func TestInstallScriptSwitchBetweenReadonlyAndDefault(t *testing.T) {
	h := newInstallHarness(t)
	writable := filepath.Join(h.dataDir, "bin", "minedeck")

	h.mustInstall(t)
	h.mustInstall(t, "--readonly-bin")
	assertGone(t, writable, "切到只读安装")
	if mustRead(t, h.readonlyProgram) != string(h.program) {
		t.Fatal("切到只读安装后程序内容不对")
	}

	h.mustInstall(t)
	assertGone(t, h.readonlyDir, "切回普通安装")
	if mustRead(t, writable) != string(h.program) {
		t.Fatal("切回普通安装后程序内容不对")
	}

	h.mustInstall(t, "--readonly-bin")
	mine := filepath.Join(h.readonlyDir, "mine.txt")
	if err := os.WriteFile(mine, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := h.run("--uninstall"); err != nil {
		t.Fatalf("卸载失败: %v\n%s", err, out)
	}
	assertGone(t, h.publicBin, "卸载")
	assertGone(t, h.readonlyProgram, "卸载")
	if mustRead(t, mine) != "keep" {
		t.Error("卸载不应动同一个文件夹里别的文件")
	}

	if err := os.Remove(mine); err != nil {
		t.Fatal(err)
	}
	h.mustInstall(t, "--readonly-bin")
	if out, err := h.run("--uninstall"); err != nil {
		t.Fatalf("第二次卸载失败: %v\n%s", err, out)
	}
	assertGone(t, h.readonlyDir, "卸载后没有别的文件时")
}

// 旧版只读安装把程序直接放在命令行入口的位置，还可能在同一个文件夹里误写过数据：
// 升级要换成包装脚本，误写的数据只提示、一个都不删，不相干的文件不提。
func TestInstallScriptUpgradesOldReadonlyLayout(t *testing.T) {
	h := newInstallHarness(t)
	dir := filepath.Dir(h.publicBin)
	keep := map[string]string{
		h.publicBin + "-other":                    "unrelated",
		filepath.Join(dir, ".minedeck.lock"):      "",
		filepath.Join(dir, "config.json"):         `{"accessPasswordHash":"x"}`,
		filepath.Join(dir, "servers", "mine.txt"): "world",
	}
	if err := os.MkdirAll(filepath.Join(dir, "servers"), 0o755); err != nil {
		t.Fatal(err)
	}
	for p, body := range keep {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(h.publicBin, h.program, 0o755); err != nil {
		t.Fatal(err)
	}

	check := func(what, out string) {
		t.Helper()
		for _, name := range []string{".minedeck.lock", "config.json", "servers"} {
			if !strings.Contains(out, "\n  "+filepath.Join(dir, name)+"\n") {
				t.Errorf("%s应列出误写的 %s:\n%s", what, name, out)
			}
		}
		if strings.Contains(out, "minedeck-other") {
			t.Errorf("%s不应提到不相干的文件:\n%s", what, out)
		}
		for p, body := range keep {
			if got := mustRead(t, p); got != body {
				t.Errorf("%s不应改动 %s，实际 %q", what, p, got)
			}
		}
	}

	out := h.mustInstall(t, "--readonly-bin")
	check("升级", out)
	if !strings.Contains(out, "可能没有生效，请重新执行") {
		t.Errorf("升级应提醒重新设置密码:\n%s", out)
	}
	if !strings.HasPrefix(mustRead(t, h.publicBin), "#!/bin/sh\n") {
		t.Fatal("旧版放在命令行入口位置的程序应换成包装脚本")
	}
	out, err := h.run("--uninstall")
	if err != nil {
		t.Fatalf("卸载失败: %v\n%s", err, out)
	}
	check("卸载", out)
	if strings.Contains(out, "请重新执行") {
		t.Errorf("卸载时不应让用户重新执行命令:\n%s", out)
	}

	// 没有误写过的，不提这件事
	if out := newInstallHarness(t).mustInstall(t, "--readonly-bin"); strings.Contains(out, "误写") {
		t.Errorf("没有误写的数据时不应提示:\n%s", out)
	}
}

func TestInstallScriptReadonlyRejectsSymlinks(t *testing.T) {
	outsideFile := func(t *testing.T, h *installHarness) string {
		t.Helper()
		dir := filepath.Join(h.tmpDir, "outside")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		victim := filepath.Join(dir, "minedeck")
		if err := os.WriteFile(victim, []byte("untouched"), 0o644); err != nil {
			t.Fatal(err)
		}
		return victim
	}
	for name, link := range map[string]func(t *testing.T, h *installHarness, victim string){
		"文件夹是链接": func(t *testing.T, h *installHarness, victim string) {
			if err := os.MkdirAll(filepath.Dir(h.readonlyDir), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Dir(victim), h.readonlyDir); err != nil {
				t.Fatal(err)
			}
		},
		"程序是链接": func(t *testing.T, h *installHarness, victim string) {
			if err := os.MkdirAll(h.readonlyDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(victim, h.readonlyProgram); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newInstallHarness(t)
			victim := outsideFile(t, h)
			link(t, h, victim)
			for _, args := range [][]string{
				{"--archive", h.archive, "--sha256", h.archiveSum, "--readonly-bin"},
				{"--archive", h.archive, "--sha256", h.archiveSum},
				{"--uninstall"},
			} {
				if out, err := h.run(args...); err == nil || !strings.Contains(out, "安全检查失败") {
					t.Errorf("%v 应拒绝，实际 err=%v\n%s", args, err, out)
				}
			}
			if got := mustRead(t, victim); got != "untouched" {
				t.Errorf("链接指向的文件被改动: %q", got)
			}
		})
	}
}

// 命令行入口的位置是指向文件夹的链接时（早期版本用过链接）：换掉链接本身，不往它指的文件夹里写。
func TestInstallScriptReplacesPublicSymlink(t *testing.T) {
	h := newInstallHarness(t)
	target := filepath.Join(h.tmpDir, "elsewhere")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, h.publicBin); err != nil {
		t.Fatal(err)
	}
	h.mustInstall(t, "--readonly-bin")
	if st, err := os.Lstat(h.publicBin); err != nil || !st.Mode().IsRegular() {
		t.Fatalf("命令行入口应是普通文件，实际 %v err=%v", st, err)
	}
	if ents, err := os.ReadDir(target); err != nil || len(ents) != 0 {
		t.Fatalf("不应往链接指向的文件夹里写东西: %v err=%v", ents, err)
	}
}
