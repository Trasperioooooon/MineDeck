package diag

import "testing"

func TestOtherCoreSkipsWrongLoaderRule(t *testing.T) {
	lines := []string{
		"[main/ERROR]: File foo.jar is a Fabric mod and cannot be loaded",
		"[Server thread/ERROR]: Could not load 'bar.jar' in folder 'plugins'",
		"org.bukkit.plugin.InvalidDescriptionException: Invalid plugin.yml",
	}
	repOther := Analyze(Input{Lines: lines, Core: "other", MC: "1.20.1"})
	for _, f := range repOther.Findings {
		if f.Rule == "wrong-loader" {
			t.Fatalf("other 核心不应触发 wrong-loader 诊断规则：%#v", f)
		}
	}
	repPaper := Analyze(Input{Lines: lines, Core: "paper", MC: "1.20.1"})
	found := false
	for _, f := range repPaper.Findings {
		if f.Rule == "wrong-loader" {
			found = true
		}
	}
	if !found {
		t.Fatalf("paper 核心应照常触发 wrong-loader 规则")
	}
}
