package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMacDataDir(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	bundle := filepath.Join(root, "MineDeck.app")
	exe := filepath.Join(bundle, "Contents", "MacOS", "MineDeck")
	if err := os.MkdirAll(filepath.Dir(exe), 0700); err != nil {
		t.Fatal(err)
	}
	flagDir, envDir := filepath.Join(root, "flag"), filepath.Join(root, "env")
	for _, c := range []struct{ exe, flag, env, want string }{
		{exe, flagDir, envDir, flagDir}, {exe, "", envDir, envDir},
		{exe, "", "", filepath.Join(root, "Library", "Application Support", "MineDeck")},
		{filepath.Join(root, "MineDeck"), "", "", root},
	} {
		got, source, err := resolveMacDataDir(c.exe, c.flag, c.env)
		if err != nil || source == "" || got != c.want {
			t.Errorf("%q: %q %q %v", c.want, got, source, err)
		}
	}
	alias := filepath.Join(root, "link")
	if err := os.Symlink(filepath.Dir(exe), alias); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{bundle, filepath.Join(bundle, "data"), filepath.Join(alias, "new", "nested")} {
		if _, _, err := resolveMacDataDir(exe, bad, ""); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "Library")); !os.IsNotExist(err) {
		t.Fatal("解析路径时不应写入文件")
	}
}
