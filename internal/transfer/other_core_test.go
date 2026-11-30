package transfer

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
)

func TestOtherCoreRejectsSlimExportAndImport(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.servers, "other-srv")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s := inst.Settings{
		Name:         "混端测试",
		Core:         mcsrc.CoreOther,
		MC:           "1.20.1",
		JavaMajor:    17,
		JavaPath:     testJava17,
		XmxMB:        2048,
		XmsMB:        1024,
		LaunchTarget: "jar:server.jar",
	}
	b, _ := json.Marshal(s)
	if err := os.WriteFile(filepath.Join(dir, "instance.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := ExportAsync(m, ExportReq{Inst: "混端测试", Full: false}); err == nil || !strings.Contains(err.Error(), "完整模式") {
		t.Fatalf("CoreOther 瘦身导出应被拒绝并提示完整模式，got err=%v", err)
	}

	zp := filepath.Join(t.TempDir(), "slim-other.mdpack")
	f, err := os.Create(zp)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	mf := Manifest{
		FormatVersion: FormatVersion,
		Mode:          ModeHandover,
		Full:          false,
		Core:          CoreRef{Core: mcsrc.CoreOther, MC: "1.20.1", Kind: "game"},
		Instance:      s,
	}
	_ = json.NewEncoder(w).Encode(mf)
	_ = zw.Close()
	_ = f.Close()

	if _, err := ImportAsync(m, zp, ImportReq{Name: "混端导入", EULA: true}); err == nil || !strings.Contains(err.Error(), "瘦身导入") {
		t.Fatalf("CoreOther 瘦身导入应被拒绝，got err=%v", err)
	}
}
