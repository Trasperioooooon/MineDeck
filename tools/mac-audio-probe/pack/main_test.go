package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProbeDestination(t *testing.T) {
	root, external := t.TempDir(), t.TempDir()
	t.Chdir(root)
	if err := os.Mkdir("nested", 0700); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(external, "Existing.app")
	if err := os.Mkdir(existing, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "Probe.app", filepath.Join("nested", "Probe.app"), existing} {
		if _, err := destination(name); err == nil {
			t.Fatalf("不应允许 %q", name)
		}
	}
	if _, err := destination(filepath.Join(external, "Probe.app")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(external, "link")); err == nil {
		if _, err := destination(filepath.Join(external, "link", "Probe.app")); err == nil {
			t.Fatal("输出位于仓库内")
		}
	}
}
