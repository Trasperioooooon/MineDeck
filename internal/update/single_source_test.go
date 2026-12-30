package update

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
)

// 版本清单立即返回，只让请求校验文件的步骤等待。
func stalledChecksum(t *testing.T, tag string, onChecksum func()) {
	t.Helper()
	asset := platformAssetName()
	dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "api.example":
			return noticeResponse(r, fmt.Sprintf(`{"tag_name":%q,"assets":[{"name":%q,"browser_download_url":"https://file.example/package"},{"name":"SHA256SUMS","browser_download_url":"https://sums.example/selected"}]}`, tag, asset))
		case "site.example":
			return noticeResponse(r, noticeSiteDoc(tag, strings.Repeat("b", 64)))
		case "sums.example":
			onChecksum()
			return hang(r)
		default:
			t.Errorf("不应尝试下载：%s", r.URL.Host)
			return nil, errors.New("非预期请求")
		}
	})}
}

func TestSingleSourceChecksumTimeout(t *testing.T) {
	for _, tc := range []struct{ name, source, repo string }{
		{"GitHub", app.UpdateSourceGitHub, app.DefaultUpdateRepo},
		{"自定义仓库", app.UpdateSourceAuto, "example/custom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupNotice(t, tc.source)
			currentVersion = "98.0.0"
			synctest.Test(t, func(t *testing.T) {
				fetched := false
				stalledChecksum(t, "v98.1.0", func() { fetched = true })
				ctx, cancel := context.WithTimeout(t.Context(), 5*siteChecksumTimeout)
				defer cancel()
				start := time.Now()
				r, has, err := Check(ctx, tc.repo)
				if !fetched || err != nil || !has || r == nil || r.Tag != "v98.1.0" || time.Since(start) != siteChecksumTimeout || ctx.Err() != nil {
					t.Fatalf("校验文件应有单独的等待期限，版本结论应保留：耗时 %v，%+v %v %v", time.Since(start), r, has, err)
				}
				if err := validateReleaseForDownload(r); err == nil || !strings.Contains(err.Error(), "SHA256SUMS") || r.SHA256 != "" {
					t.Fatalf("缺少校验值不能下载：%+v，%v", r, err)
				}
			})
		})
	}
}

func TestSingleSourceChecksumCancellation(t *testing.T) {
	for _, src := range []struct{ name, source, repo string }{
		{"GitHub", app.UpdateSourceGitHub, app.DefaultUpdateRepo},
		{"自定义仓库", app.UpdateSourceAuto, "example/custom"},
		{"官网", app.UpdateSourceSite, app.DefaultUpdateRepo},
	} {
		for _, tc := range []struct {
			name, tag string
			deadline  bool
		}{
			{"同版取消", "v98.0.0", false},
			{"新版超时", "v98.1.0", true},
		} {
			t.Run(src.name+"/"+tc.name, func(t *testing.T) {
				setupNotice(t, src.source)
				currentVersion = "98.0.0"
				SetStartupUpdate(&Release{Channel: app.UpdateStable, Tag: "v99.0.0"})
				synctest.Test(t, func(t *testing.T) {
					ctx, cancel := context.WithTimeout(t.Context(), time.Second)
					defer cancel()
					fetched := false
					stalledChecksum(t, tc.tag, func() {
						fetched = true
						if !tc.deadline {
							cancel()
						}
					})
					r, has, err := Check(ctx, src.repo)
					want := context.Canceled
					if tc.deadline {
						want = context.DeadlineExceeded
					}
					if !fetched || !errors.Is(err, want) || r != nil || has {
						t.Errorf("未传回调用方的中止原因：%+v %v %v", r, has, err)
					}
					if notice := StartupUpdate(); notice == nil || notice.Tag != "v99.0.0" {
						t.Errorf("取消检查不应清除上次通知：%+v", notice)
					}
				})
			})
		}
	}
}

func TestStartDownloadCancelledAtChecksum(t *testing.T) {
	if err := ensureSelfUpdateSupported(); err != nil {
		t.Skip(err)
	}
	setupNotice(t, app.UpdateSourceGitHub)
	currentVersion = "98.0.0"
	exe := filepath.Join(t.TempDir(), "minedeck")
	if err := os.WriteFile(exe, []byte("fixture"), 0700); err != nil {
		t.Fatal(err)
	}
	currentExePath = func() (string, error) { return exe, nil }
	SetStartupUpdate(&Release{Channel: app.UpdateStable, Tag: "v99.0.0"})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stalledChecksum(t, "v98.1.0", cancel)
	state, err := StartDownload(ctx, app.DefaultUpdateRepo)
	if !errors.Is(err, context.Canceled) || state.Phase != "idle" || Status().Phase != "idle" {
		t.Fatalf("取消校验后不应启动下载或改报校验缺失：%+v %v", state, err)
	}
	if notice := StartupUpdate(); notice == nil || notice.Tag != "v99.0.0" {
		t.Errorf("取消下载不应改动原通知：%+v", notice)
	}
}
