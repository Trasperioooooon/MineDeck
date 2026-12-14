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
			wantSub: `lib\server\libjvm.so`,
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
			if got := cachedCheck(exe21); got == nil || got.OK {
				t.Fatalf("明确失败应记入检查缓存：%+v", got)
			}
		})
	}
}
