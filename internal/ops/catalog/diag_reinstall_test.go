package catalog

import (
	"strings"
	"testing"

	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/procutil"
)

// 没有记下构建号的 Forge 不能重新安装核心：诊断里也不能这样建议，网页和 AI 得到的结论相同。
func TestDiagnoseReinstallAdvice(t *testing.T) {
	for build, want := range map[string]bool{"": false, "47.3.0": true} {
		i := &inst.Instance{Settings: inst.Settings{Name: "a", Core: mcsrc.CoreForge, MC: "1.20.1", Build: build}, Console: procutil.NewConsole()}
		i.Console.Append("Error: Invalid or corrupt jarfile server.jar")
		for _, web := range []bool{false, true} {
			rep := diagnoseFor(i, "", web)
			if len(rep.Findings) == 0 || rep.Findings[0].Rule != "core-broken" {
				t.Fatalf("未识别核心损坏：%+v", rep)
			}
			if got := strings.Contains(strings.Join(rep.Findings[0].Fixes, " "), "重新安装核心"); got != want {
				t.Errorf("构建号 %q、网页 %v：建议重装 %v，应为 %v", build, web, got, want)
			}
		}
	}
}
