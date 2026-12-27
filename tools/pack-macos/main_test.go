package main

import (
	"os"
	"path/filepath"
	"strings"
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

func TestResources(t *testing.T) {
	t.Chdir(filepath.Join("..", ".."))
	dir := filepath.Join(t.TempDir(), "Resources")
	if err := copyResources(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range resources {
		if st, err := os.Stat(filepath.Join(dir, name)); err != nil || st.Size() == 0 {
			t.Errorf("%s：%v", name, err)
		}
	}
	plist, err := os.ReadFile(filepath.Join("deploy", "macos", "Info.plist"))
	if err != nil || !strings.Contains(string(plist), "<key>CFBundleIconFile</key><string>MineDeck</string>") {
		t.Errorf("Info.plist 没有指定应用图标：%v", err)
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
