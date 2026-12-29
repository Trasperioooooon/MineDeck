package diag

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMemoryOnlyLowers(t *testing.T) {
	for _, tc := range []struct {
		xmx, free int
		value     bool
	}{{1024, 4096, false}, {1024, 2000, false}, {0, 4096, false}, {8192, 4096, true}} {
		in := Input{Lines: []string{"Could not reserve enough space for object heap"}, XmxMB: tc.xmx, AvailMB: tc.free}
		f := find(Analyze(in), "out-of-memory")
		if f == nil || len(f.Fixes) == 0 || strings.Contains(strings.Join(f.Fixes, " "), "调低至") != tc.value {
			t.Fatalf("%+v %+v", tc, f)
		}
	}
}
func TestCoreRepair(t *testing.T) {
	lines := []string{"Error: Invalid or corrupt jarfile server.jar"}
	for _, tc := range []struct {
		in   Input
		want string // 空串表示没有建议
	}{
		{Input{Core: "forge"}, "安装器"}, {Input{Core: "neoforge"}, "安装器"},
		{Input{Core: "paper"}, "存档、模组、插件"}, {Input{Core: "vanilla"}, "存档、模组、插件"},
		{Input{Core: "velocity"}, "插件与配置"}, {Input{Core: "waterfall"}, "插件与配置"},
		{Input{Core: "forge", NoReinstall: true}, "手动将完整的核心文件放回"}, {Input{Core: "forge", Temp: true}, ""},
	} {
		tc.in.Lines = lines
		f := find(Analyze(tc.in), "core-broken")
		if f == nil {
			t.Fatal("未识别核心损坏")
		}
		text := strings.Join(f.Fixes, " ")
		if tc.want == "" && len(f.Fixes) > 0 || !strings.Contains(text, tc.want) {
			t.Errorf("%s（不能重装 %v，临时 %v）：%q", tc.in.Core, tc.in.NoReinstall, tc.in.Temp, text)
		}
		if tc.in.Core == "velocity" && strings.Contains(text, "存档") || tc.in.Core == "paper" && strings.Contains(text, "安装器") {
			t.Errorf("%s 的建议不符：%q", tc.in.Core, text)
		}
		if tc.in.NoReinstall && strings.Contains(text, "再重新安装") { // 装不了就不能叫人排除以后再装
			t.Errorf("%s 不能重装，却建议重装：%q", tc.in.Core, text)
		}
	}
}
func TestMissingJavaOnMac(t *testing.T) {
	original := hostOS
	t.Cleanup(func() { hostOS = original })
	for _, path := range []string{"", "custom/bin/java"} {
		in := Input{Lines: []string{"Error occurred during initialization of VM", "Unable to load native library"}, JavaPath: path, JavaMajor: 21}
		hostOS = "linux"
		linux := find(Analyze(in), "java-broken")
		hostOS = "darwin"
		mac := find(Analyze(in), "java-broken")
		if linux == nil || mac == nil || mac.Summary != linux.Summary || strings.Contains(mac.Summary, "杀毒软件") {
			t.Fatal(linux, mac)
		}
	}
}

func TestFindingMessageAlignment(t *testing.T) {
	in := Input{Lines: []string{"Mod demo is missing a feature it requires to run", "It requires Java 25 but Java 21 is available", "You need to agree to the EULA in order to run the server"}}
	web := AnalyzeWeb(in)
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
	// 去掉消息以后，两份报告应当逐字相同
	stripped := AnalyzeWeb(in)
	for i := range stripped.Findings {
		f := &stripped.Findings[i]
		f.TitleMsg, f.SummaryMsg, f.DetailsMsg, f.FixesMsg = nil, nil, nil, nil
	}
	if same, err := json.Marshal(stripped); err != nil || string(same) != string(raw) {
		t.Fatalf("两份报告的文字不同\n%s\n%s", same, raw)
	}
	wire, err := json.Marshal(web)
	if err != nil || !strings.Contains(string(wire), `"detailsMsg":[null]`) {
		t.Fatal(string(wire), err)
	}
}

func TestWebPortMessageType(t *testing.T) {
	in := Input{Lines: []string{"**** FAILED TO BIND TO PORT!"}, Port: 25565}
	got := find(AnalyzeWeb(in), "port-in-use")
	if got == nil || got.SummaryMsg.Args["port"] != "25565" || got.SummaryMsg.Text != got.Summary {
		t.Fatal(got)
	}
}
