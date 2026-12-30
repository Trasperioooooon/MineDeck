package update

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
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

func TestStartDownloadLogsStagedPackage(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		t.Skip("仅 Windows、Linux 支持程序内更新")
	}
	setupNotice(t, app.UpdateSourceSite)
	// 下载前会探测程序目录的写权限，测试只在临时目录内执行。
	exe := filepath.Join(t.TempDir(), "minedeck")
	if err := os.WriteFile(exe, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	currentExePath = func() (string, error) { return exe, nil }
	currentVersion = "3.2.9"
	minUpdateExeSize = 1
	data := []byte("verified staged package")
	sum := sha256Hex(data)
	if err := os.WriteFile(stagedDownloadPath(), data, 0600); err != nil {
		t.Fatal(err)
	}
	dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "site.example":
			return noticeResponse(r, noticeSiteDoc("v99.0.0", sum))
		case "sums.example":
			return noticeResponse(r, sum+"  "+platformAssetName())
		default:
			return nil, fmt.Errorf("不应请求安装包：%s", r.URL)
		}
	})}
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(old) })
	st, err := StartDownload(t.Context(), app.DefaultUpdateRepo)
	if err != nil || st.Phase != "ready" {
		t.Fatalf("应当直接复用暂存文件：%+v，%v", st, err)
	}
	if got := buf.String(); !strings.Contains(got, "本地缓存") || !strings.Contains(got, "SHA-256 来源 GitHub") || strings.Contains(got, "file.example") {
		t.Fatalf("缓存来源错误：%q", got)
	}
}
