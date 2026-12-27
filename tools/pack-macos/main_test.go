package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDestination(t *testing.T) {
	for _, out := range []string{"", filepath.Join(t.TempDir(), ".app"), "MineDeck", "MineDeck.app", filepath.Join("..", "pack-macos", "MineDeck.app")} {
		if _, err := destination(out); err == nil {
			t.Errorf("应拒绝 %q", out)
		}
	}
	if _, err := destination(filepath.Join(t.TempDir(), "MineDeck.app")); err != nil {
		t.Fatal(err)
	}
}

func TestRejectNestedOutput(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	if err := os.Mkdir("sub", 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := destination(filepath.Join("sub", "MineDeck.app")); err == nil {
		t.Fatal("仓库子目录不能用于打包")
	}
}
