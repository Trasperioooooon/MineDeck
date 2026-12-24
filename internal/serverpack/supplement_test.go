package serverpack

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"minedeck/internal/modpack"
)

func TestSupplementVerifiedOnly(t *testing.T) {
	dir, stage := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.jar"), []byte("one"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unverified.jar"), []byte("two"), 0644); err != nil {
		t.Fatal(err)
	}
	p := &modpack.Pack{Pending: []modpack.PendingFile{{Path: "mods/a.jar", SHA1: sha1Hex([]byte("one"))}, {Path: "mods/unverified.jar"}}}
	list := []Missing{{Path: "mods/a.jar"}, {Path: "mods/unverified.jar"}}
	got, err := Supplement(context.Background(), p, list, dir, stage, StageOptions{})
	if err != nil || len(got) != 1 || got[0].Path != "mods/unverified.jar" {
		t.Fatalf("%v %v", err, got)
	}
	if _, err := os.Stat(filepath.Join(stage, "mods", "unverified.jar")); !os.IsNotExist(err) {
		t.Error("未校验文件不能直接补入")
	}
	if err := os.WriteFile(filepath.Join(dir, "a.jar"), []byte("changed"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Supplement(context.Background(), p, list, dir, t.TempDir(), StageOptions{}); err == nil {
		t.Error("校验不符应拒绝")
	}
}
