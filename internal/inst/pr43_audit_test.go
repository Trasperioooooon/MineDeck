package inst

import (
	"slices"
	"testing"
)

func TestPR43Audit_Verified_JVMSettingsAndImport(t *testing.T) {
	dir := t.TempDir()
	base := Settings{Name: "test-sentinel", MC: "1.21.1", Core: "vanilla", LaunchTarget: "jar:server.jar", XmxMB: 2048, XmsMB: 1024}
	for _, a := range []string{"test\nsentinel", "test\tsentinel", "test\"sentinel", "-Xmx1024m"} {
		if _, _, err := computeSettingsUpdate(base, dir, 0, 0, "", &[]string{a}); err == nil {
			t.Errorf("unexpected new setting: %q", a)
		}
	}
	ordinary := []string{"-XX:+UseG1GC"}
	next, view, err := computeSettingsUpdate(base, dir, 2048, 1024, "utf-8", &ordinary)
	if err != nil || !slices.Equal(next.ExtraJVM, view.ExtraJVM) || !slices.Contains(view.ExtraJVM, ordinary[0]) || next.LaunchTarget != base.LaunchTarget {
		t.Fatalf("settings/preview mismatch: %v", err)
	}
	sj := filterScriptJVM([]string{ordinary[0], ordinary[0], "-Xmx1024m", "test-sentinel"})
	if !slices.Equal(sj.carried, ordinary) || len(sj.memory) != 1 || len(sj.dropped) != 1 {
		t.Fatalf("unexpected script classification: %+v", sj)
	}
}
