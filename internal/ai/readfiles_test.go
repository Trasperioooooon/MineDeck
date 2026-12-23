package ai

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadFilesModePersistenceAndSanitize(t *testing.T) {
	dir := t.TempDir()
	svc := NewService(Options{Dir: dir})

	if got := svc.ReadFiles(); got != ReadFilesAsk {
		t.Fatalf("默认档位应为 ask，实际 %q", got)
	}
	if v := svc.View(); v.ReadFiles != ReadFilesAsk {
		t.Fatalf("View.ReadFiles 默认应为 ask，实际 %q", v.ReadFiles)
	}
	revBefore := svc.View().Provider.Rev

	// 依次切到 always、never、ask，不改变 Provider.Rev，并持久化到 settings.json
	for _, want := range []ReadFilesMode{ReadFilesAlways, ReadFilesNever, ReadFilesAsk} {
		if err := svc.SetReadFiles(want); err != nil {
			t.Fatalf("SetReadFiles(%q) 失败：%v", want, err)
		}
		if got := svc.ReadFiles(); got != want {
			t.Fatalf("ReadFiles() = %q，期望 %q", got, want)
		}
		v := svc.View()
		if v.ReadFiles != want {
			t.Fatalf("View.ReadFiles = %q，期望 %q", v.ReadFiles, want)
		}
		if v.Provider.Rev != revBefore {
			t.Fatalf("改 readFiles 不应变动 Provider.Rev：%s -> %s", revBefore, v.Provider.Rev)
		}
	}

	// 非法档位报错
	if err := svc.SetReadFiles("root"); err == nil {
		t.Fatal("非法档位应报错")
	}

	// 重启后仍读回上次保存的档位
	if err := svc.SetReadFiles(ReadFilesAlways); err != nil {
		t.Fatal(err)
	}
	svc2 := NewService(Options{Dir: dir})
	if got := svc2.ReadFiles(); got != ReadFilesAlways {
		t.Fatalf("重启后应读回 always，实际 %q", got)
	}

	// 手工改坏 settings.json 里的 readFiles 时自动退回默认 ask
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"readFiles":"bogus"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	svc3 := NewService(Options{Dir: dir})
	if got := svc3.ReadFiles(); got != ReadFilesAsk {
		t.Fatalf("非法配置值应清洗回 ask，实际 %q", got)
	}
}
