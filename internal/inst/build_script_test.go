package inst

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"minedeck/internal/launch"
	"minedeck/internal/mcsrc"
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
