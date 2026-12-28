package diag

import (
	"encoding/json"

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

func TestFindingMessageAlignment(t *testing.T) {
	in := Input{Lines: []string{"Mod demo is missing a feature it requires to run", "It requires Java 25 but Java 21 is available", "You need to agree to the EULA in order to run the server"}}
	web := AnalyzeWeb(in, NoReinstall)
	feature := find(web, "java-version")
	eula := find(web, "eula")
	if feature == nil || feature.TitleMsg == nil || len(feature.DetailsMsg) != 1 || feature.DetailsMsg[0] != nil || len(feature.FixesMsg) != len(feature.Fixes) || feature.FixesMsg[0] != nil {
		t.Fatalf("详情与原文错位 %+v", feature)
	}
	if eula == nil || eula.TitleMsg.ID != "diagnostic.eulaLicense" || eula.SummaryMsg.Text != eula.Summary || len(eula.FixesMsg) != 2 || eula.FixesMsg[1].Text != eula.Fixes[1] {
		t.Fatal(eula)
	}
	raw, err := json.Marshal(Analyze(in))
	if err != nil || strings.Contains(string(raw), "Msg") {
		t.Fatalf("非网页报告含消息 %s %v", raw, err)
	}
	wire, err := json.Marshal(web)
	if err != nil || !strings.Contains(string(wire), `"detailsMsg":[null]`) {
		t.Fatal(string(wire), err)
	}
}

func TestWebPortMessageType(t *testing.T) {
	in := Input{Lines: []string{"**** FAILED TO BIND TO PORT!"}, Port: 25565}
	got := find(AnalyzeWeb(in, NoReinstall), "port-in-use")
	if got == nil || got.SummaryMsg.Args["port"] != "25565" || got.SummaryMsg.Text != got.Summary {
		t.Fatal(got)
	}
}
