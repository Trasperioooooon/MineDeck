package serverprops

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"minedeck/internal/atomicfile"
)

// tmpFiles dir 里名字以 .tmp 结尾的文件。
func tmpFiles(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".tmp") {
			out = append(out, e.Name())
		}
	}
	return out
}

// 两个保存同时写同一份 server.properties：各用各的临时文件，最后留下的是其中一份完整的，不会是两份混在一起。
// 以前临时文件名是固定的，两个保存打开的是同一个文件（2026-11-14 Codex 第二轮复审阻挡项 3）。
func TestTwoSavesNeverMix(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.properties")
	if err := os.WriteFile(path, []byte("level-name=mymap\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mk := func(val string) (*Props, string) {
		p, err := LoadProps(path)
		if err != nil {
			t.Fatal(err)
		}
		p.Set("motd", val)
		return p, "level-name=mymap\nmotd=" + val + "\n"
	}
	a, wantA := mk(strings.Repeat("A", 8000)) // 一长一短：混在一起的话，短的那份后面会拖着长的那份的尾巴
	b, wantB := mk(strings.Repeat("B", 50))

	// A 的临时文件写好、还没换上去的时候停住，让 B 从头到尾存完，再放 A 走
	started, proceed := make(chan struct{}), make(chan struct{})
	var once sync.Once
	atomicfile.Hook = func(string) {
		first := false
		once.Do(func() { first = true })
		if first {
			close(started)
			<-proceed
		}
	}
	t.Cleanup(func() { atomicfile.Hook = nil })
	errA := make(chan error, 1)
	go func() { errA <- a.Save(path) }()
	<-started
	if err := b.Save(path); err != nil {
		t.Fatalf("B 保存：%v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != wantB {
		t.Fatalf("B 存完以后应当是 B 的那一份（%d 字节），实际 %d 字节", len(wantB), len(got))
	}
	close(proceed)
	if err := <-errA; err != nil {
		t.Fatalf("A 保存：%v", err)
	}
	atomicfile.Hook = nil
	got, _ := os.ReadFile(path)
	if string(got) != wantA && string(got) != wantB {
		t.Errorf("最后留下的应当是其中一份完整的，实际 %d 字节，开头 %q", len(got), string(got[:min(len(got), 60)]))
	}
	if left := tmpFiles(t, dir); len(left) != 0 {
		t.Errorf("都存完以后不该留下临时文件：%v", left)
	}
}
