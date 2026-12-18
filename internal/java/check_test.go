package java

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCheckKeyCaseSensitivityByOS(t *testing.T) {
	p1 := filepath.Join("opt", "Java", "bin", "java")
	p2 := filepath.Join("opt", "java", "bin", "java")
	if runtime.GOOS == "linux" {
		if checkKey(p1) == checkKey(p2) {
			t.Fatalf("Linux 上 checkKey 应区分大小写: %q vs %q", checkKey(p1), checkKey(p2))
		}
		return
	}
	if checkKey(p1) != checkKey(p2) {
		t.Fatalf("%s 上 checkKey 应忽略大小写: %q vs %q", runtime.GOOS, checkKey(p1), checkKey(p2))
	}
}

func TestCheckForStartRecognizesLinuxMissingCoreFiles(t *testing.T) {
	setupJavaTestEnv(t)
	exe21 := Exe(21)
	if err := os.MkdirAll(filepath.Dir(exe21), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe21, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}

	oldRun := runJavaVersion
	t.Cleanup(func() { runJavaVersion = oldRun })

	cases := []struct {
		name    string
		out     string
		wantSub string
	}{
		{
			name:    "missing_server_jvm_so",
			out:     "Error: missing `server' JVM at `/opt/runtimes/java-21/lib/server/libjvm.so'.",
			wantSub: "lib/server/libjvm.so",
		},
		{
			name:    "missing_custom_jvm_so_no_anchor",
			out:     "Error: missing `server' JVM at `/opt/custom-jvm/server/libjvm.so'.",
			wantSub: "缺少 libjvm.so",
		},
		{
			name:    "dl_failure_server_libjvm",
			out:     "Error: dl failure on line 542: /opt/runtimes/java-21/lib/server/libjvm.so: cannot open shared object file",
			wantSub: "lib/server/libjvm.so",
		},
		{
			name:    "lib_libjvm_so",
			out:     "Error: failed /opt/runtimes/java-21/lib/libjvm.so, because not found",
			wantSub: "lib/libjvm.so",
		},
		{
			name:    "lib_libjava_so",
			out:     "Error: failed to load /opt/runtimes/java-21/lib/libjava.so",
			wantSub: "lib/libjava.so",
		},
		{
			name:    "lib_jspawnhelper",
			out:     "Error: missing helper /opt/runtimes/java-21/lib/jspawnhelper",
			wantSub: "lib/jspawnhelper",
		},
		{
			name:    "bare_libjvm_so",
			out:     "error while loading shared libraries: libjvm.so: cannot open shared object file",
			wantSub: "libjvm.so",
		},
		{
			name:    "bare_libjava_so",
			out:     "Error: could not find libjava.so",
			wantSub: "libjava.so",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearCheck(exe21)
			runJavaVersion = func(_ context.Context, _ string) ([]byte, error) {
				return []byte(tc.out), errors.New("exit status 1")
			}
			r := CheckForStart(context.Background(), exe21, 21)
			if r.OK || r.TimedOut || r.Inconclusive {
				t.Fatalf("应识别为明确损坏：%s -> %+v", tc.name, r)
			}
			if !strings.Contains(r.Reason, tc.wantSub) {
				t.Fatalf("Reason 应包含 %q，实际：%q", tc.wantSub, r.Reason)
			}
			if tc.name == "missing_custom_jvm_so_no_anchor" && (strings.Contains(r.Reason, "custom-jvm") || strings.Contains(r.Reason, `\`)) {
				t.Fatalf("无 /bin/ 或 /lib/ 锚点时不应泄露整条路径或反斜杠：%q", r.Reason)
			}
			if got := cachedCheck(exe21); got == nil || got.OK {
				t.Fatalf("明确失败应记入检查缓存：%+v", got)
			}
		})
	}
}

func TestExtractMissingRel(t *testing.T) {
	cases := []struct {
		name string
		full string
		want string
	}{
		{
			name: "unix_lib_anchor",
			full: "/opt/runtimes/java-21/lib/server/libjvm.so",
			want: "lib/server/libjvm.so",
		},
		{
			name: "unix_bin_anchor",
			full: "/opt/runtimes/java-21/bin/server/jvm.dll",
			want: "bin/server/jvm.dll",
		},
		{
			name: "windows_bin_anchor",
			full: `Z:\runtimes\java-21\bin\server\jvm.dll`,
			want: `bin\server\jvm.dll`,
		},
		{
			name: "unicode_dir_anchor",
			full: "/opt/İdir/java-21/lib/server/libjvm.so",
			want: "lib/server/libjvm.so",
		},
		{
			name: "unix_no_anchor_basename",
			full: "/opt/custom-jvm/server/libjvm.so",
			want: "libjvm.so",
		},
		{
			name: "windows_no_anchor_basename",
			full: `Z:\custom-jvm\server\jvm.dll`,
			want: "jvm.dll",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractMissingRel(tc.full); got != tc.want {
				t.Fatalf("extractMissingRel(%q) = %q, want %q", tc.full, got, tc.want)
			}
		})
	}
}

// 缺文件时的原因按系统：Windows 上照旧说杀毒软件；Linux 上没有这回事，只说误删或磁盘异常。
func TestFormatJavaCheckErrLostWhyByOS(t *testing.T) {
	old := javaPlat
	t.Cleanup(func() { javaPlat = old })
	out := []byte("Error: missing `server' JVM at `/opt/runtimes/java-21/lib/server/libjvm.so'.")
	for _, c := range []struct{ goos, want string }{
		{"windows", "运行 java -version 失败：缺少 lib/server/libjvm.so（文件可能已被杀毒软件删除或磁盘异常）"},
		{"linux", "运行 java -version 失败：缺少 lib/server/libjvm.so（文件可能被误删或磁盘异常）"},
	} {
		javaPlat = javaPlatform{c.goos, "amd64"}
		if got := formatJavaCheckErr(out, errors.New("exit status 1")); got != c.want {
			t.Errorf("%s：%q，应为 %q", c.goos, got, c.want)
		}
	}
}
