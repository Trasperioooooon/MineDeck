package assistant

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
)

func TestPR43Audit_Verified_FileReadPolicy(t *testing.T) {
	t.Cleanup(app.SetLinuxHeadlessForTest(true))
	if fileReadPlatformAllowed() {
		t.Error("file_read enabled on headless Linux")
	}
	t.Cleanup(app.SetLinuxHeadlessForTest(false))
	if !fileReadPlatformAllowed() {
		t.Error("desktop file_read unavailable")
	}
	f, dir, _, _ := newFileReadFixture(t)
	plain := filepath.Join(dir, "sentinel.txt")
	if err := os.WriteFile(plain, []byte("test-sentinel"), 0600); err != nil {
		t.Fatal(err)
	}
	if s, err := readHostForTest(f.as, plain); err != nil || !strings.Contains(s, "test-sentinel") {
		t.Fatalf("ordinary text not read: %v", err)
	}
	for _, name := range []string{"local.token", "SESSIONS.JSON", "auth-audit.jsonl", "local.sock", "secret.key"} {
		p := filepath.Join(dir, "data", name)
		if err := os.WriteFile(p, []byte("test-sentinel"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readHostForTest(f.as, p); !errors.Is(err, errSecretFile) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
