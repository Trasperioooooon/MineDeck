package serverpack

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"minedeck/internal/clientpack"
)

func TestStageClientFolderParents(t *testing.T) {
	root, stage := t.TempDir(), t.TempDir()
	files := map[string]string{
		"mods/main.jar":       "jar",
		"config/a.toml":       "root",
		"config/group/a.toml": "group",
		"config/group/b.toml": "same parent",
		"config/other/a.toml": "other",
		"config/z.toml":       "back to root",
	}
	writeFiles(t, root, files)
	cs, err := clientpack.Discover(t.Context(), root, true)
	if err != nil || len(cs) != 1 {
		t.Fatalf("识别客户端：%v %v", cs, err)
	}
	if _, err := StageClient(t.Context(), ClientSource{root, true, cs[0]}, stage, StageOptions{}); err != nil {
		t.Fatal(err)
	}
	for rel, want := range files {
		if b, err := os.ReadFile(filepath.Join(stage, rel)); err != nil || string(b) != want {
			t.Errorf("父目录切换后 %s 内容错误：%q %v", rel, b, err)
		}
	}
}

func BenchmarkStageClientFolder(b *testing.B) {
	root := b.TempDir()
	writeFiles(b, root, map[string]string{
		"X.json":     `{"patches":[{"id":"game","version":"1.20.1"},{"id":"forge","version":"47.4.29"}]}`,
		"mods/a.jar": "jar",
	})
	for i := range 100 {
		dir := filepath.Join(root, "config", "a", "b", "c", fmt.Sprint(i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		for j := range 200 {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprint(j)), []byte("x"), 0o644); err != nil {
				b.Fatal(err)
			}
		}
	}
	for b.Loop() {
		cs, err := clientpack.Discover(b.Context(), root, true)
		if err != nil || len(cs) != 1 {
			b.Fatalf("识别客户端：%v %v", cs, err)
		}
		if _, err := StageClient(b.Context(), ClientSource{root, true, cs[0]}, b.TempDir(), StageOptions{}); err != nil {
			b.Fatal(err)
		}
	}
}
