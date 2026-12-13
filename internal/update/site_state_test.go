package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"minedeck/internal/app"
)

func setupUpdateTestEnv(t *testing.T) {
	t.Helper()
	oldBase, oldCache, oldVer := app.Base, app.CacheDir, currentVersion
	oldCfg := app.GetConfig()
	oldSite, oldGHWeb, oldAPI := siteBase, githubWebBase, apiBase
	oldTimeout, oldMinSize := siteChecksumTimeout, minUpdateExeSize
	oldSwap, oldExe := swapRunner, currentExePath

	app.Base = t.TempDir()
	app.CacheDir = ""
	ResetDownload()
	ClearStartupUpdate()

	t.Cleanup(func() {
		ResetDownload()
		ClearStartupUpdate()
		_, _ = app.UpdateConfig(func(c *app.Config) error { *c = oldCfg; return nil })
		app.Base, app.CacheDir, currentVersion = oldBase, oldCache, oldVer
		siteBase, githubWebBase, apiBase = oldSite, oldGHWeb, oldAPI
		siteChecksumTimeout, minUpdateExeSize = oldTimeout, oldMinSize
		swapRunner, currentExePath = oldSwap, oldExe
	})
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestSiteLatestCheckAndChecksumPolicy(t *testing.T) {
	setupUpdateTestEnv(t)
	exeBytes := []byte("fake-minedeck-binary-payload-v3.3.0")
	exeSum := sha256Hex(exeBytes)

	t.Run("latest 渠道在 stable 和 beta 间按 SemVer 取最大，且 dl 优先", func(t *testing.T) {
		wantAsset := platformAssetName()
		var ghSumHit atomic.Int32
		ghWeb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ghSumHit.Add(1)
			fmt.Fprintf(w, "%s  MineDeck.exe\n%s  %s\n", exeSum, exeSum, wantAsset)
		}))
		defer ghWeb.Close()
		githubWebBase = ghWeb.URL

		siteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/data/latest.json" {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stable": map[string]any{
					"tag":      "v3.3.0",
					"sha256":   exeSum,
					"size":     len(exeBytes),
					"download": "https://dl.minedeck.cn/releases/v3.3.0/MineDeck.exe",
					"github":   "https://github.com/Trasperioooooon/MineDeck/releases/download/v3.3.0/MineDeck.exe",
					"notes":    "正式版说明",
					"linux": map[string]any{
						runtime.GOARCH: map[string]any{
							"sha256":   exeSum,
							"size":     len(exeBytes),
							"download": "https://dl.minedeck.cn/releases/v3.3.0/" + wantAsset,
							"github":   "https://github.com/Trasperioooooon/MineDeck/releases/download/v3.3.0/" + wantAsset,
						},
					},
				},
				"beta": map[string]any{
					"tag":      "v3.3.0-beta.2",
					"sha256":   exeSum,
					"size":     len(exeBytes),
					"download": "https://dl.minedeck.cn/releases/v3.3.0-beta.2/MineDeck.exe",
					"github":   "https://github.com/Trasperioooooon/MineDeck/releases/download/v3.3.0-beta.2/MineDeck.exe",
					"notes":    "测试版说明",
					"linux": map[string]any{
						runtime.GOARCH: map[string]any{
							"sha256":   exeSum,
							"size":     len(exeBytes),
							"download": "https://dl.minedeck.cn/releases/v3.3.0-beta.2/" + wantAsset,
							"github":   "https://github.com/Trasperioooooon/MineDeck/releases/download/v3.3.0-beta.2/" + wantAsset,
						},
					},
				},
			})
		}))
		defer siteSrv.Close()
		siteBase = siteSrv.URL
		_, _ = app.UpdateConfig(func(c *app.Config) error { c.UpdateSource = app.UpdateSourceAuto; return nil })

		rel, has, err := check(context.Background(), app.DefaultUpdateRepo, app.UpdateLatest, "3.2.9")
		if err != nil {
			t.Fatal(err)
		}
		if !has || rel.Tag != "v3.3.0" || rel.Prerelease || rel.Notes != "正式版说明" {
			t.Fatalf("latest 渠道应选 SemVer 更大的 v3.3.0: %+v has=%v", rel, has)
		}
		if rel.SHA256 != exeSum || rel.SHA256Source != "github" || ghSumHit.Load() == 0 {
			t.Fatalf("应优先经 GitHub 直连核对 SHA256SUMS: %+v hits=%d", rel, ghSumHit.Load())
		}
		if len(rel.DownloadURLs) == 0 || rel.DownloadURLs[0] != "https://dl.minedeck.cn/releases/v3.3.0/"+wantAsset {
			t.Fatalf("dl.minedeck.cn 应排在第一位: %v", rel.DownloadURLs)
		}
		// 12-05 起不再用 ghfast.top（两份大陆实测一份很慢、一份超时）：官网下载站、gh-proxy.com、GitHub 直连
		if len(rel.DownloadURLs) != 3 || !strings.HasPrefix(rel.DownloadURLs[1], "https://gh-proxy.com/") || strings.Contains(strings.Join(rel.DownloadURLs, " "), "ghfast.top") {
			t.Fatalf("软件更新的备选应是官网下载站、gh-proxy.com、GitHub: %v", rel.DownloadURLs)
		}
	})

	t.Run("GitHub SHA256SUMS 404 时拒绝降级", func(t *testing.T) {
		ghWeb := httptest.NewServer(http.NotFoundHandler())
		defer ghWeb.Close()
		githubWebBase = ghWeb.URL

		siteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stable": map[string]any{
					"tag":      "v3.3.1",
					"sha256":   exeSum,
					"size":     len(exeBytes),
					"download": "https://dl.minedeck.cn/releases/v3.3.1/MineDeck.exe",
				},
			})
		}))
		defer siteSrv.Close()
		siteBase = siteSrv.URL
		_, _ = app.UpdateConfig(func(c *app.Config) error { c.UpdateSource = app.UpdateSourceSite; return nil })

		rel, has, err := check(context.Background(), app.DefaultUpdateRepo, app.UpdateStable, "3.2.9")
		if err != nil || !has {
			t.Fatalf("check err=%v has=%v", err, has)
		}
		if rel.SHA256 != "" {
			t.Fatalf("GitHub 404 不应降级信任 latest.json 的 sha256: %q", rel.SHA256)
		}
		if err := validateReleaseForDownload(rel); !errors.Is(err, errChecksumMissing) {
			t.Fatalf("应拒绝下载: %v", err)
		}
	})

	t.Run("GitHub SHA256SUMS 与官网不一致时直接拒绝且不静默回退", func(t *testing.T) {
		wantAsset := platformAssetName()
		otherSum := sha256Hex([]byte("different"))
		ghWeb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, "%s  MineDeck.exe\n%s  %s\n", otherSum, otherSum, wantAsset)
		}))
		defer ghWeb.Close()
		githubWebBase = ghWeb.URL

		siteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stable": map[string]any{
					"tag":      "v3.3.2",
					"sha256":   exeSum,
					"size":     len(exeBytes),
					"download": "https://dl.minedeck.cn/releases/v3.3.2/MineDeck.exe",
					"linux": map[string]any{
						runtime.GOARCH: map[string]any{
							"sha256":   exeSum,
							"size":     len(exeBytes),
							"download": "https://dl.minedeck.cn/releases/v3.3.2/" + wantAsset,
						},
					},
				},
			})
		}))
		defer siteSrv.Close()
		siteBase = siteSrv.URL
		_, _ = app.UpdateConfig(func(c *app.Config) error { c.UpdateSource = app.UpdateSourceAuto; return nil })

		_, _, err := check(context.Background(), app.DefaultUpdateRepo, app.UpdateStable, "3.2.9")
		if !errors.Is(err, errChecksumMismatch) {
			t.Fatalf("校验和冲突应直接拒绝: %v", err)
		}
	})

	t.Run("GitHub SHA256SUMS 不可达时降级使用官网 latest.json 的 sha256", func(t *testing.T) {
		wantAsset := platformAssetName()
		// 关闭后的监听地址必定 connection refused
		dead := httptest.NewServer(http.NotFoundHandler())
		deadURL := dead.URL
		dead.Close()
		githubWebBase = deadURL

		siteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stable": map[string]any{
					"tag":      "v3.3.3",
					"sha256":   exeSum,
					"size":     len(exeBytes),
					"download": "https://dl.minedeck.cn/releases/v3.3.3/MineDeck.exe",
					"summary":  "简短摘要",
					"linux": map[string]any{
						runtime.GOARCH: map[string]any{
							"sha256":   exeSum,
							"size":     len(exeBytes),
							"download": "https://dl.minedeck.cn/releases/v3.3.3/" + wantAsset,
						},
					},
				},
			})
		}))
		defer siteSrv.Close()
		siteBase = siteSrv.URL
		_, _ = app.UpdateConfig(func(c *app.Config) error { c.UpdateSource = app.UpdateSourceSite; return nil })

		rel, has, err := check(context.Background(), app.DefaultUpdateRepo, app.UpdateStable, "3.2.9")
		if err != nil || !has {
			t.Fatalf("err=%v has=%v", err, has)
		}
		if rel.SHA256 != exeSum || rel.SHA256Source != "site" || rel.Notes != "简短摘要" {
			t.Fatalf("GitHub 不可达应降级使用官网 sha256 与 summary: %+v", rel)
		}
	})

	t.Run("自动模式同时问官网与 GitHub，取较新的版本，一侧不可达用另一侧", func(t *testing.T) {
		wantAsset := platformAssetName()
		// 1. GitHub 比官网新时取 GitHub
		ghMux := http.NewServeMux()
		ghMux.HandleFunc("/repos/"+app.DefaultUpdateRepo+"/releases/latest", func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v3.3.5",
				"body":     "GitHub 最新说明",
				"assets": []map[string]any{
					{"name": "MineDeck.exe", "browser_download_url": "https://github.com/x/MineDeck.exe", "size": 100},
					{"name": wantAsset, "browser_download_url": "https://github.com/x/" + wantAsset, "size": 100},
				},
			})
		})
		ghAPI := httptest.NewServer(ghMux)
		defer ghAPI.Close()
		apiBase = ghAPI.URL

		ghWeb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, "%s  MineDeck.exe\n%s  %s\n", exeSum, exeSum, wantAsset)
		}))
		defer ghWeb.Close()
		githubWebBase = ghWeb.URL

		siteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stable": map[string]any{
					"tag":      "v3.3.4",
					"sha256":   exeSum,
					"size":     len(exeBytes),
					"download": "https://dl.minedeck.cn/releases/v3.3.4/MineDeck.exe",
					"linux": map[string]any{
						runtime.GOARCH: map[string]any{
							"sha256":   exeSum,
							"size":     len(exeBytes),
							"download": "https://dl.minedeck.cn/releases/v3.3.4/" + wantAsset,
						},
					},
				},
			})
		}))
		defer siteSrv.Close()
		siteBase = siteSrv.URL
		_, _ = app.UpdateConfig(func(c *app.Config) error { c.UpdateSource = app.UpdateSourceAuto; return nil })

		rel, has, err := check(context.Background(), app.DefaultUpdateRepo, app.UpdateStable, "3.2.9")
		if err != nil || !has || rel.Tag != "v3.3.5" || rel.Source != "github" {
			t.Fatalf("GitHub 版本更新时应取 GitHub: rel=%+v has=%v err=%v", rel, has, err)
		}

		// 2. GitHub 不可达时用官网
		dead := httptest.NewServer(http.NotFoundHandler())
		deadURL := dead.URL
		dead.Close()
		apiBase = deadURL
		githubWebBase = deadURL

		rel2, has2, err2 := check(context.Background(), app.DefaultUpdateRepo, app.UpdateStable, "3.2.9")
		if err2 != nil || !has2 || rel2.Tag != "v3.3.4" || rel2.Source != "site" || rel2.SHA256 != exeSum {
			t.Fatalf("GitHub 不可达时应回退官网: rel=%+v has=%v err=%v", rel2, has2, err2)
		}
	})

	t.Run("自定义 UpdateRepo 始终只走 GitHub", func(t *testing.T) {
		var siteHit atomic.Int32
		siteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			siteHit.Add(1)
			http.Error(w, "should not be called", 500)
		}))
		defer siteSrv.Close()
		siteBase = siteSrv.URL
		fakeGitHub(t, "v3.4.0", []fakeRel{{tag: "v3.4.0"}})
		_, _ = app.UpdateConfig(func(c *app.Config) error { c.UpdateSource = app.UpdateSourceSite; return nil })

		rel, has, err := check(context.Background(), "o/r", app.UpdateStable, "3.2.9")
		if err != nil || !has || rel.Tag != "v3.4.0" || rel.Source != "github" {
			t.Fatalf("自定义仓库应走 GitHub: rel=%+v has=%v err=%v", rel, has, err)
		}
		if siteHit.Load() != 0 {
			t.Fatalf("自定义仓库不应请求官网, hits=%d", siteHit.Load())
		}
	})
}

func TestTwoStepDownloadAndApplyReady(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("自更新两步状态机仅在 Windows 上执行")
	}
	setupUpdateTestEnv(t)
	minUpdateExeSize = 16
	currentVersion = "3.2.9"

	payload := []byte("minedeck-new-exe-binary-content-3.3.0")
	sum := sha256Hex(payload)

	var dlHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/data/latest.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"stable": map[string]any{
					"tag":      "v3.3.0",
					"sha256":   sum,
					"size":     len(payload),
					"download": "http://" + r.Host + "/dl/MineDeck.exe",
					"notes":    "两步更新测试说明",
				},
			})
		case "/dl/MineDeck.exe":
			dlHits.Add(1)
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
			_, _ = w.Write(payload)
		default:
			if strings.HasSuffix(r.URL.Path, "/SHA256SUMS") {
				fmt.Fprintf(w, "%s  MineDeck.exe\n", sum)
				return
			}
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	siteBase = srv.URL
	githubWebBase = srv.URL
	_, _ = app.UpdateConfig(func(c *app.Config) error {
		c.UpdateChannel = app.UpdateStable
		c.UpdateSource = app.UpdateSourceSite
		return nil
	})

	st, err := StartDownload(context.Background(), app.DefaultUpdateRepo)
	if err != nil {
		t.Fatal(err)
	}
	if st.Phase != "downloading" && st.Phase != "ready" {
		t.Fatalf("unexpected phase %+v", st)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st = Status()
		if st.Phase == "ready" || st.Phase == "error" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st.Phase != "ready" || st.Tag != "v3.3.0" || st.Done != int64(len(payload)) {
		t.Fatalf("应进入 ready 状态: %+v", st)
	}

	var swappedNew string
	swapRunner = func(dir, exe, newExe string, pid int) error {
		swappedNew = newExe
		return nil
	}
	currentExePath = func() (string, error) {
		return filepath.Join(app.Base, "MineDeck.exe"), nil
	}

	if err := ApplyReady(context.Background(), app.DefaultUpdateRepo); err != nil {
		t.Fatal(err)
	}
	if swappedNew != filepath.Join(app.Base, "MineDeck.new.exe") {
		t.Fatalf("unexpected swapped path: %q", swappedNew)
	}
	if dlHits.Load() != 1 {
		t.Fatalf("ApplyReady 不应重复下载，dlHits=%d", dlHits.Load())
	}

	// 磁盘文件被篡改时，ApplyReady 必须二次校验拒绝
	if err := os.WriteFile(filepath.Join(app.Base, "MineDeck.new.exe"), []byte("tampered-binary-bytes-here"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ApplyReady(context.Background(), app.DefaultUpdateRepo); err == nil {
		t.Fatalf("文件被篡改后 ApplyReady 必须拒绝")
	}
}

func TestResolveSiteAssetForPlatformsAndStrictLinuxMap(t *testing.T) {
	amdSum := sha256Hex([]byte("linux-amd64"))
	armSum := sha256Hex([]byte("linux-arm64"))
	winSum := sha256Hex([]byte("windows-exe"))

	chosen := &siteLatestEntry{
		Tag:      "v3.4.0",
		SHA256:   winSum,
		Size:     1000,
		Download: "https://dl.minedeck.cn/releases/v3.4.0/MineDeck.exe",
		GitHub:   "https://github.com/Trasperioooooon/MineDeck/releases/download/v3.4.0/MineDeck.exe",
		Linux: map[string]*siteAssetEntry{
			"amd64": {
				SHA256:   amdSum,
				Size:     2001,
				Download: "https://dl.minedeck.cn/releases/v3.4.0/minedeck-linux-amd64.tar.gz",
				GitHub:   "https://github.com/Trasperioooooon/MineDeck/releases/download/v3.4.0/minedeck-linux-amd64.tar.gz",
			},
			"arm64": {
				SHA256:   armSum,
				Size:     2002,
				Download: "https://dl.minedeck.cn/releases/v3.4.0/minedeck-linux-arm64.tar.gz",
				GitHub:   "https://github.com/Trasperioooooon/MineDeck/releases/download/v3.4.0/minedeck-linux-arm64.tar.gz",
			},
		},
	}

	cases := []struct {
		goos      string
		goarch    string
		wantAsset string
		wantSum   string
		wantSize  int64
		wantDL    string
	}{
		{"linux", "amd64", "minedeck-linux-amd64.tar.gz", amdSum, 2001, "https://dl.minedeck.cn/releases/v3.4.0/minedeck-linux-amd64.tar.gz"},
		{"linux", "arm64", "minedeck-linux-arm64.tar.gz", armSum, 2002, "https://dl.minedeck.cn/releases/v3.4.0/minedeck-linux-arm64.tar.gz"},
		{"linux", "386", "", "", 0, ""},
		{"windows", "amd64", "MineDeck.exe", winSum, 1000, "https://dl.minedeck.cn/releases/v3.4.0/MineDeck.exe"},
		{"darwin", "arm64", "MineDeck.exe", winSum, 1000, "https://dl.minedeck.cn/releases/v3.4.0/MineDeck.exe"},
	}
	for _, tc := range cases {
		t.Run(tc.goos+"/"+tc.goarch, func(t *testing.T) {
			dlURL, _, sum, sz, asset := resolveSiteAssetFor(chosen, tc.goos, tc.goarch)
			if asset != tc.wantAsset || sum != tc.wantSum || sz != tc.wantSize || dlURL != tc.wantDL {
				t.Fatalf("resolveSiteAssetFor(%q, %q) = (%q, %q, %d, %q), 期望 (%q, %q, %d, %q)",
					tc.goos, tc.goarch, dlURL, sum, sz, asset, tc.wantDL, tc.wantSum, tc.wantSize, tc.wantAsset)
			}
		})
	}

	// 仅保留唯一 linux[arch] 字段，旧版冗余写法（linux_amd64/linux_arm64/platforms/assets）不应再被解析。
	legacyJSON := `{
		"tag": "v3.4.0",
		"sha256": "` + winSum + `",
		"download": "https://dl.minedeck.cn/releases/v3.4.0/MineDeck.exe",
		"linux_amd64": {"sha256": "` + amdSum + `", "size": 2001},
		"linux_arm64": {"sha256": "` + armSum + `", "size": 2002},
		"platforms": {"linux-amd64": {"sha256": "` + amdSum + `"}},
		"assets": {"minedeck-linux-amd64.tar.gz": {"sha256": "` + amdSum + `"}}
	}`
	var parsed siteLatestEntry
	if err := json.Unmarshal([]byte(legacyJSON), &parsed); err != nil {
		t.Fatal(err)
	}
	if _, _, sum, _, _ := resolveSiteAssetFor(&parsed, "linux", "amd64"); sum != "" {
		t.Fatalf("冗余字段不应再被读取，实际得到 sum=%q", sum)
	}
}
