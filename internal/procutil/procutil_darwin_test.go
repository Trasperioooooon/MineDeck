package procutil

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFinderCommand(t *testing.T) {
	root := t.TempDir()
	check := func(dir string, args ...string) {
		t.Helper()
		want := append([]string{"/usr/bin/open"}, args...)
		if got := finderCommand(dir).Args; !slices.Equal(got, want) {
			t.Errorf("访达参数 %q，期望 %q", got, want)
		}
	}
	check(root, root)
	pkg := filepath.Join(root, "server.ApP")
	if err := os.Mkdir(pkg, 0700); err != nil {
		t.Fatal(err)
	}
	check(pkg+"/", "-R", pkg)
	file := filepath.Join(pkg, "server.properties")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	check(pkg, "-R", file)
	link := filepath.Join(root, "server")
	if err := os.Symlink(pkg, link); err != nil {
		t.Fatal(err)
	}
	check(link, "-R", filepath.Join(link, "server.properties"))
}
