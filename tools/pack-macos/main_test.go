package main

import (
	"path/filepath"
	"testing"
)

func TestDestination(t *testing.T) {
	for _, out := range []string{"", "MineDeck", "MineDeck.app", filepath.Join("..", "pack-macos", "MineDeck.app")} {
		if _, err := destination(out); err == nil {
			t.Errorf("应拒绝 %q", out)
		}
	}
	if _, err := destination(filepath.Join(t.TempDir(), "MineDeck.app")); err != nil {
		t.Fatal(err)
	}
}
