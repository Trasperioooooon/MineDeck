package diag

import (
	"strings"
	"testing"
)

func TestWebMemoryOnlyLowers(t *testing.T) {
	for _, tc := range []struct {
		xmx, free int
		value     bool
	}{{1024, 4096, false}, {1024, 2000, false}, {0, 4096, false}, {8192, 4096, true}} {
		in := Input{Lines: []string{"Could not reserve enough space for object heap"}, XmxMB: tc.xmx, AvailMB: tc.free}
		f := find(AnalyzeWeb(in, NoReinstall), "out-of-memory")
		if f == nil || len(f.Fixes) == 0 || strings.Contains(strings.Join(f.Fixes, " "), "调低至") != tc.value {
			t.Fatalf("%+v %+v", tc, f)
		}
		if !strings.Contains(find(Analyze(in), "out-of-memory").Fixes[0], "调低至") {
			t.Fatal("其他消费者的报告发生变化")
		}
	}
}
func TestWebCoreRepair(t *testing.T) {
	for _, mode := range []Reinstall{NoReinstall, RunInstaller, ReplaceFiles, ReplaceProxy} {
		f := find(AnalyzeWeb(Input{Lines: []string{"Error: Invalid or corrupt jarfile server.jar"}}, mode), "core-broken")
		if f == nil {
			t.Fatal("未识别核心损坏")
		}
		text := strings.Join(f.Fixes, " ")
		if (mode == NoReinstall) != (len(f.Fixes) == 0) || (mode == RunInstaller) != strings.Contains(text, "安装器") || mode == ReplaceProxy && strings.Contains(text, "存档") {
			t.Fatal(mode, text)
		}
	}
}
func TestWebMissingJavaOnMac(t *testing.T) {
	original := hostOS
	t.Cleanup(func() { hostOS = original })
	for _, path := range []string{"", "custom/bin/java"} {
		in := Input{Lines: []string{"Error occurred during initialization of VM", "Unable to load native library"}, JavaPath: path, JavaMajor: 21}
		hostOS = "linux"
		linux := find(AnalyzeWeb(in, NoReinstall), "java-broken")
		hostOS = "darwin"
		mac := find(AnalyzeWeb(in, NoReinstall), "java-broken")
		if linux == nil || mac == nil || mac.Summary != linux.Summary || strings.Contains(mac.Summary, "杀毒软件") {
			t.Fatal(linux, mac)
		}
	}
}
