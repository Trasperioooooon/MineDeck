package tunnel

import (
	"archive/tar"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPR43Audit_Verified_TarRegularFilesAndLimits(t *testing.T) {
	raw := tarGz(t,
		tarEntry{name: "package/sentinel.txt", body: "test-sentinel"},
		tarEntry{name: "package/soft.txt", typ: tar.TypeSymlink, link: "sentinel.txt"},
		tarEntry{name: "package/hard.txt", typ: tar.TypeLink, link: "package/sentinel.txt"},
	)
	p := writeTarGz(t, raw)
	dir := t.TempDir()
	names, err := extractFlat(p, dir)
	if err != nil || !slices.Equal(names, []string{"sentinel.txt"}) {
		t.Fatalf("names=%v err=%v", names, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "sentinel.txt")); err != nil || string(b) != "test-sentinel" {
		t.Fatalf("regular file: %v", err)
	}
	if items, err := os.ReadDir(dir); err != nil || len(items) != 1 {
		t.Fatalf("items=%d err=%v", len(items), err)
	}
	old := frpcArchiveEntries
	t.Cleanup(func() { frpcArchiveEntries = old })
	frpcArchiveEntries = 2
	dest := t.TempDir()
	if _, err := extractFlat(p, dest); !errors.Is(err, errArchiveTooLarge) {
		t.Fatalf("expected entry limit: %v", err)
	}
	if items, err := os.ReadDir(dest); err != nil || len(items) != 0 {
		t.Fatalf("failed extract left %d items: %v", len(items), err)
	}
}
