package inst

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"minedeck/internal/launch"
	"minedeck/internal/mcsrc"
)

func TestIsOurRunSh(t *testing.T) {
	dir := t.TempDir()
	s := launch.Spec{Dir: dir, Name: "demo", JavaPath: "java", Target: "args:libraries/net/neoforged/neoforge/21.1.265/unix_args.txt"}
	if err := launch.WriteScript(s, "linux"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "run.sh"))
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	if !isOurRunSh(raw) {
		t.Errorf("isOurRunSh 应识别自己生成的 run.sh：\n%s", script)
	}
	forgeOfficialSh := "#!/usr/bin/env sh\n# Forge requires a configured set of both JVM and program arguments.\njava @user_jvm_args.txt @libraries/net/minecraftforge/forge/1.20.1-47.3.0/unix_args.txt \"$@\"\n"
	if isOurRunSh([]byte(forgeOfficialSh)) {
		t.Fatal("isOurRunSh 绝不能把 Forge 官方安装器生成的 run.sh 误判为 MineDeck 自产脚本")
	}
}

func TestRunShExecutesProbeWithMetachars(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("run.sh 由 POSIX /bin/sh 执行，Windows 跳过实际执行")
	}
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Fatalf("非 Windows 环境缺少 /bin/sh：%v", err)
	}

	dir := t.TempDir()
	// 在实例目录放入普通文件以验证通配符（* ? [a]）不会被 shell 展开
	for _, dummy := range []string{"foo.jar", "a.jar"} {
		if err := os.WriteFile(filepath.Join(dir, dummy), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	selfExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fakeJavaDir := filepath.Join(t.TempDir(), "jdk '17' bin")
	if err := os.MkdirAll(fakeJavaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeJavaPath := filepath.Join(fakeJavaDir, "java")
	in, err := os.Open(selfExe)
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.OpenFile(fakeJavaPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		in.Close()
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		in.Close()
		t.Fatal(err)
	}
	out.Close()
	in.Close()

	i := &Instance{
		Settings: Settings{
			Name:         "probe\r\ntouch INJECTED_NAME\r\n# x",
			Core:         mcsrc.CorePaper,
			MC:           "1.20.1",
			JavaPath:     fakeJavaPath,
			XmxMB:        1024,
			XmsMB:        512,
			LaunchTarget: "jar:paper '1.20.1'.jar",
			ExtraJVM: []string{
				"-Dmd.single=it's 'quoted'",
				`-Dmd.dquote="hello world"`,
				"-Dmd.cmdsubst=$(touch INJECTED_SUB)",
				"-Dmd.backtick=`touch INJECTED_BT`",
				"-Dmd.var=$PATH:${IFS}:$HOME",
				"-Dmd.glob=*?[a]~/*.jar",
				"-Dmd.ops=x; touch INJECTED_SEMI & echo pwn | cat > INJECTED_OUT < /dev/null || true",
				`-Dmd.slash=a\b\\c`,
				"-Dmd.bang=!PATH!",
				"-Dmd.space=hello   world",
				"-leading-dash",
			},
		},
		Dir: dir,
	}
	if err := launch.WriteScript(launchSpec(i), "linux"); err != nil {
		t.Fatal(err)
	}

	otherCwd := t.TempDir()
	wantArgs := launchArgs(i)
	for _, invoke := range []struct {
		name string
		cmd  []string
	}{
		{"bin_sh", []string{"/bin/sh", filepath.Join(dir, "run.sh")}},
		{"direct_exec", []string{filepath.Join(dir, "run.sh")}},
	} {
		t.Run(invoke.name, func(t *testing.T) {
			probeOut := filepath.Join(t.TempDir(), "probe.json")
			t.Setenv("MINEDECK_RUNSH_PROBE_OUT", probeOut)
			cmd := exec.Command(invoke.cmd[0], invoke.cmd[1:]...)
			cmd.Dir = otherCwd
			combined, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("执行 run.sh 失败：%v\n输出：%s", err, combined)
			}
			if len(combined) != 0 {
				t.Fatalf("run.sh 不应有意外输出：%q", combined)
			}
			raw, err := os.ReadFile(probeOut)
			if err != nil {
				t.Fatalf("探针未写出结果：%v", err)
			}
			var got struct {
				Cwd  string   `json:"cwd"`
				Args []string `json:"args"`
			}
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if realPath(got.Cwd) != realPath(dir) {
				t.Errorf("run.sh 未切换工作目录到实例目录：got=%q want=%q", got.Cwd, dir)
			}
			if !slices.Equal(got.Args, wantArgs) {
				t.Errorf("探针收到的参数与 launchArgs 不一致：\ngot:  %q\nwant: %q", got.Args, wantArgs)
			}
			for _, mark := range []string{"INJECTED_NAME", "INJECTED_SUB", "INJECTED_BT", "INJECTED_SEMI", "INJECTED_OUT"} {
				for _, checkDir := range []string{dir, otherCwd} {
					if _, err := os.Stat(filepath.Join(checkDir, mark)); err == nil {
						t.Fatalf("发生命令注入，出现了文件 %s", filepath.Join(checkDir, mark))
					}
				}
			}
		})
	}
}
