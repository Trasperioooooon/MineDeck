package inst

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/launch"
	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
)

func TestBuildFailureRestoresScripts(t *testing.T) {
	for _, tc := range []struct {
		core         mcsrc.Core
		mc, from, to string
	}{
		{mcsrc.CoreForge, "1.20.1", "47.4.20", "47.4.29"},
		{mcsrc.CoreNeoForge, "1.21.1", "21.1.255", "21.1.268"},
	} {
		for _, stage := range []string{"没有装出启动文件", "保存设置失败"} {
			t.Run(string(tc.core)+stage, func(t *testing.T) {
				m, i := switchServer(t, tc.core, tc.mc, tc.from, func(build string) map[string]string {
					files := map[string]string{}
					if stage == "保存设置失败" {
						files = fakeInstallerFiles(tc.core, tc.mc, build)
					}
					for _, file := range []string{"run.bat", "run.sh", "user_jvm_args.txt"} {
						files[file] = "installer"
					}
					return files
				})
				writeTree(t, i.Dir, map[string]string{"user_jvm_args.txt": "saved arguments"})
				other := "run.bat"
				if runtime.GOOS == "windows" {
					other = "run.sh"
				}
				if stage == "保存设置失败" {
					if err := os.Mkdir(filepath.Join(i.Dir, "instance.json.tmp"), 0700); err != nil {
						t.Fatal(err)
					}
				}
				before := i.SettingsSnapshot()
				id, err := m.SwitchBuildAsync(i.Name, tc.to)
				if err != nil {
					t.Fatal(err)
				}
				snap := waitSwitch(t, m, id)
				if snap.Err == "" {
					t.Fatal("应当切换失败")
				}
				if after := i.SettingsSnapshot(); before.Build != after.Build || before.LaunchTarget != after.LaunchTarget {
					t.Errorf("构建和启动方式不应改变：%s %s", after.Build, after.LaunchTarget)
				}
				for file, want := range map[string]string{launch.ScriptName(runtime.GOOS): "old", "user_jvm_args.txt": "saved arguments"} {
					if got := mustRead(t, filepath.Join(i.Dir, file)); got != want {
						t.Errorf("%s 未恢复：%q", file, got)
					}
				}
				if _, err := os.Stat(filepath.Join(i.Dir, other)); !os.IsNotExist(err) {
					t.Errorf("不应留下安装器新增的 %s", other)
				}
			})
		}
	}
}

// 模拟安装器删除并重建了原来的只读文件。即使新构建保存成功，也不能因此接管用户保护的脚本。
func TestProtectedBuildScriptsSurviveInstaller(t *testing.T) {
	for _, fail := range []bool{true, false} {
		t.Run(map[bool]string{true: "安装器报错", false: "切换成功"}[fail], func(t *testing.T) {
			const build = "21.1.268"
			m, i := switchServer(t, mcsrc.CoreNeoForge, "1.21.1", "21.1.255", nil)
			script := launch.ScriptName(runtime.GOOS)
			protected := map[string]string{script: "old", "user_jvm_args.txt": "custom options"}
			writeTree(t, i.Dir, protected)
			for file := range protected {
				path := filepath.Join(i.Dir, file)
				if err := os.Chmod(path, 0444); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(path, 0600) })
			}
			switchBuildInstall = func(_ context.Context, _ *tasks.Task, inst *Instance, b string, _ bool, before func() error) (string, error) {
				if err := before(); err != nil {
					return "", err
				}
				for file := range protected {
					path := filepath.Join(inst.Dir, file)
					if err := os.Chmod(path, 0600); err != nil {
						return "", err
					}
					if err := os.Remove(path); err != nil {
						return "", err
					}
				}
				files := fakeInstallerFiles(inst.Core, inst.MC, b)
				files["user_jvm_args.txt"] = "installer"
				if err := putTree(inst.Dir, files); err != nil {
					return "", err
				}
				if fail {
					return "", errors.New("模拟安装器中断")
				}
				return "", nil
			}
			id, err := m.SwitchBuildAsync(i.Name, build)
			if err != nil {
				t.Fatal(err)
			}
			snap := waitSwitch(t, m, id)
			if fail {
				if !strings.Contains(snap.Err, "模拟安装器中断") || i.SettingsSnapshot().Build == build {
					t.Fatalf("安装器失败未保留旧构建：%v", snap.Err)
				}
			} else if snap.Err != "" || i.SettingsSnapshot().Build != build || len(snap.Warnings) != 1 || snap.Warnings[0].Kind != "launch-script" {
				t.Errorf("构建已保存，应单独报告脚本警告：%v %+v", snap.Err, snap.Warnings)
			}
			for file, want := range protected {
				path := filepath.Join(i.Dir, file)
				if got := mustRead(t, path); got != want {
					t.Errorf("只读的 %s 未恢复：%q", file, got)
				}
				if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0222 != 0 {
					t.Errorf("%s 未恢复只读权限：%v", file, err)
				}
			}
		})
	}
}

func TestInstallerRefusesLinkedScript(t *testing.T) {
	m, i := switchServer(t, mcsrc.CoreNeoForge, "1.21.1", "21.1.255", nil)
	target := t.TempDir()
	writeTree(t, target, map[string]string{"marker": "saved"})
	libDirLink(t, filepath.Join(i.Dir, "user_jvm_args.txt"), target)
	id, err := m.SwitchBuildAsync(i.Name, "21.1.268")
	if err != nil {
		t.Fatal(err)
	}
	sn := waitSwitch(t, m, id)
	if !strings.Contains(sn.Err, "不是普通文件") || i.SettingsSnapshot().Build != "21.1.255" || mustRead(t, filepath.Join(target, "marker")) != "saved" {
		t.Fatalf("不应改动链接或将链接误报为超大文件：%s", sn.Err)
	}
}
