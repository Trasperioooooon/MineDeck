package catalog

import (
	"minedeck/internal/diag"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"testing"
)

func TestReinstallMode(t *testing.T) {
	for _, tc := range []struct {
		core  mcsrc.Core
		build string
		want  diag.Reinstall
	}{
		{mcsrc.CoreOther, "", diag.NoReinstall}, {mcsrc.CoreForge, "", diag.NoReinstall}, {mcsrc.CoreForge, "example", diag.RunInstaller}, {mcsrc.CoreNeoForge, "example", diag.RunInstaller}, {mcsrc.CoreVanilla, "", diag.ReplaceFiles}, {mcsrc.CorePaper, "example", diag.ReplaceFiles}, {mcsrc.CoreVelocity, "example", diag.ReplaceProxy},
	} {
		if got := reinstallMode(inst.Settings{Core: tc.core, Build: tc.build, MC: "1.21.4"}); got != tc.want {
			t.Fatalf("%v %v", tc, got)
		}
	}
}
