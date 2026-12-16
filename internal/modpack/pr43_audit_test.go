package modpack

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestPR43Audit_Verified_MrpackOverrides(t *testing.T) {
	const idx = `{"formatVersion":1,"name":"test-sentinel","dependencies":{"minecraft":"1.21.1"},"files":[]}`
	const data = "test-sentinel"
	src := zipRaw(t,
		rawEntry{name: "modrinth.index.json", data: idx, declared: uint64(len(idx))},
		rawEntry{name: "overrides/config/sentinel.txt", data: data, declared: uint64(len(data))},
		rawEntry{name: "overrides/config/link.txt", mode: os.ModeSymlink | 0777, data: "sentinel.txt", declared: 12},
	)
	path := filepath.Join(filepath.Dir(src), "test-sentinel.mrpack")
	if err := os.Rename(src, path); err != nil {
		t.Fatal(err)
	}
	p, err := Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	if p.Format != FormatMrpack {
		t.Fatalf("format=%v", p.Format)
	}
	got := overridesOf(t, p)
	if len(got) != 1 || got["config/sentinel.txt"] != data {
		t.Fatalf("overrides=%v", got)
	}
	old := overrideMaxBytes
	t.Cleanup(func() { overrideMaxBytes = old })
	overrideMaxBytes = int64(len(data) - 1)
	called := false
	err = ExtractOverrides(p, t.TempDir(), func(string, io.Reader) error { called = true; return nil })
	if err == nil || called {
		t.Fatalf("over-limit callback=%t err=%v", called, err)
	}
}
