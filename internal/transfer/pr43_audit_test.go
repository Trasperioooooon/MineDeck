package transfer

import (
	"archive/zip"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPR43Audit_Verified_PackPreflight(t *testing.T) {
	for _, name := range []string{"../sentinel.txt", "/sentinel.txt", "C:/sentinel.txt", `\\test-sentinel\share\sentinel.txt`} {
		z := &zip.File{FileHeader: zip.FileHeader{Name: PayloadPrefix + name}}
		if _, _, err := payloadPath(z); err == nil {
			t.Errorf("expected non-local name rejection: %q", name)
		}
	}
	link := &zip.File{FileHeader: zip.FileHeader{Name: PayloadPrefix + "sentinel.txt"}}
	link.SetMode(os.ModeSymlink | 0777)
	if _, _, err := payloadPath(link); err == nil {
		t.Error("expected link rejection")
	}
	pack := rawPack(t, "", [][2]string{{"instance/sentinel.txt", "test-sentinel"}, {"instance/SENTINEL.txt", "test-second"}})
	dest := t.TempDir()
	_, err := extractPrefix(t.Context(), pack, dest, extractOpts{}, noProgress, noCount)
	if err == nil || len(treeOf(t, dest)) != 0 {
		t.Fatalf("conflicting names: err=%v files=%v", err, treeOf(t, dest))
	}
}

func TestPR43Audit_Verified_PackControlFilesAndSpace(t *testing.T) {
	pack := rawPack(t, "", [][2]string{
		{"instance/instance.json", "test-sentinel"},
		{"instance/user_jvm_args.txt", "test-sentinel"},
		{"instance/config/sentinel.txt", "test-sentinel"},
	})
	dest := t.TempDir()
	full := extractOpts{free: func() (uint64, error) { return 0, nil }}
	if _, err := extractPrefix(t.Context(), pack, dest, full, noProgress, noCount); err == nil || len(treeOf(t, dest)) != 0 {
		t.Fatalf("expected preflight to stop before writes: %v", err)
	}
	res, err := extractPrefix(t.Context(), pack, dest, extractOpts{}, noProgress, noCount)
	if err != nil || len(res.control) != 2 || !slices.Equal(treeOf(t, dest), []string{"config/sentinel.txt"}) {
		t.Fatalf("control files=%v files=%v err=%v", res.control, treeOf(t, dest), err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "config", "sentinel.txt")); err != nil || string(b) != "test-sentinel" {
		t.Fatalf("regular payload: %v", err)
	}
}
