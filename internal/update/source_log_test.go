package update

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/dl"
)

func TestUpdateSourceLog(t *testing.T) {
	setupUpdateTestEnv(t)
	if _, err := app.UpdateConfig(func(c *app.Config) error { c.UpdateSource = app.UpdateSourceSite; return nil }); err != nil {
		t.Fatal(err)
	}
	minUpdateExeSize = 1
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(old) })
	const body = "sample"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/package" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()
	rel := &Release{Tag: "v1.0.0", DownloadURLs: []string{srv.URL + "/unavailable", srv.URL + "/package?part=123#fragment"}, SHA256: sha256Hex([]byte(body)), SHA256Source: "github"}
	dest := filepath.Join(t.TempDir(), "package")
	if err := dl.Fetch(t.Context(), releaseRequest(rel, dest), nil); err != nil {
		t.Fatal(err)
	}
	if s := buf.String(); !strings.Contains(s, srv.URL+"/package") || !strings.Contains(s, "SHA-256 来源 GitHub") || strings.Contains(s, "unavailable") || strings.Contains(s, "part=123") || strings.Contains(s, "fragment") {
		t.Fatalf("应只记录实际来源和校验值来源：%q", s)
	}
	buf.Reset()
	rel.SHA256Source = "site"
	if err := dl.Fetch(t.Context(), releaseRequest(rel, dest), nil); err != nil {
		t.Fatal(err)
	}
	if s := buf.String(); !strings.Contains(s, "本地缓存") || !strings.Contains(s, "官网版本清单") || strings.Contains(s, "package") {
		t.Fatalf("缓存命中不能记成网络下载：%q", s)
	}
}

func TestUpdateLogURL(t *testing.T) {
	for raw, want := range map[string]string{
		"https://example@files.example/v1/app?q=test#section":     "https://files.example/v1/app",
		"https://proxy.example/https://up.example/v1/app":         "https://proxy.example/https://up.example/v1/app",
		"https://proxy.example/https://example@up.example/v1/app": "https://proxy.example",
		"https://files.example/p%3Fq%3Dxx":                        "https://files.example",
		"bad input":                                               "未知",
	} {
		if got := updateLogURL(raw); got != want {
			t.Errorf("%s：%q，应为 %q", raw, got, want)
		}
	}
}
