package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/errhint"
	"minedeck/internal/errhint/hintcheck"
)

type noticeTransport func(*http.Request) (*http.Response, error)

func (f noticeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func setupNotice(t *testing.T, source string) {
	t.Helper()
	setupUpdateTestEnv(t)
	if _, err := app.UpdateConfig(func(c *app.Config) error { c.UpdateSource = source; c.UpdateChannel = app.UpdateStable; return nil }); err != nil {
		t.Fatal(err)
	}
	apiBase, siteBase, githubWebBase = "https://api.example", "https://site.example", "https://sums.example"
	old := dl.Client
	t.Cleanup(func() { dl.Client = old })
}

func noticeSiteDoc(tag, sum string) string {
	return fmt.Sprintf(`{"stable":{"tag":%q,"download":"https://file.example/MineDeck.exe","sha256":"%s","linux":{"%s":{"sha256":"%s"}}}}`, tag, sum, runtime.GOARCH, sum)
}

func noticeResponse(r *http.Request, body string) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

// hang 一直不回，直到请求被取消。
func hang(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

// GitHub 不通时只等一轮：检查更新不取校验文件，下载前的完整检查照旧取。
func TestNoticeSkipsChecksumWhenGitHubIsDown(t *testing.T) {
	for source, want := range map[string]struct{ notice, full time.Duration }{
		app.UpdateSourceAuto: {siteChecksumTimeout, 2 * siteChecksumTimeout},
		app.UpdateSourceSite: {0, siteChecksumTimeout},
	} {
		t.Run(source, func(t *testing.T) {
			setupNotice(t, source)
			synctest.Test(t, func(t *testing.T) {
				sum := strings.Repeat("a", 64)
				dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) {
					if r.URL.Host != "site.example" {
						return hang(r)
					}
					return noticeResponse(r, noticeSiteDoc("v99.0.1", sum))
				})}
				start := time.Now()
				rel, has, err := CheckNotice(t.Context(), app.DefaultUpdateRepo)
				synctest.Wait()
				if err != nil || !has || rel.Tag != "v99.0.1" || time.Since(start) != want.notice || validateReleaseForDownload(rel) == nil {
					t.Fatalf("应等 %v、只返回版本信息：%v %+v %v", want.notice, time.Since(start), rel, err)
				}
				start = time.Now()
				rel, _, err = Check(t.Context(), app.DefaultUpdateRepo)
				synctest.Wait()
				if err != nil || time.Since(start) != want.full || rel.SHA256 != sum || rel.SHA256Source != "site" || validateReleaseForDownload(rel) != nil {
					t.Fatalf("下载前仍应完整检查：%v %+v %v", time.Since(start), rel, err)
				}
			})
		})
	}
}

// 官网清单可能还停在旧版本。上一次 GitHub 不通、这一次刚恢复又回得慢，也要等到，不能回「已是最新」。
func TestNoticeWaitsForSlowGitHubBeforeUpToDate(t *testing.T) {
	for _, delay := range []time.Duration{2 * time.Second, 3 * time.Second, 5 * time.Second} {
		t.Run(delay.String(), func(t *testing.T) {
			setupNotice(t, app.UpdateSourceAuto)
			currentVersion = "98.0.0"
			synctest.Test(t, func(t *testing.T) {
				var up atomic.Bool
				dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) {
					if r.URL.Host == "site.example" {
						return noticeResponse(r, noticeSiteDoc("v98.0.0", strings.Repeat("a", 64)))
					}
					if !up.Load() {
						return hang(r)
					}
					select {
					case <-r.Context().Done():
						return nil, r.Context().Err()
					case <-time.After(delay):
					}
					return noticeResponse(r, `{"tag_name":"v98.1.0"}`)
				})}
				if _, has, err := CheckNotice(t.Context(), app.DefaultUpdateRepo); err == nil || has || !strings.Contains(errhint.FromError(err), "无法确认是否最新") {
					t.Fatalf("GitHub 超时后不能断言已是最新：%v %v", has, err)
				}
				synctest.Wait()
				up.Store(true)
				rel, has, err := CheckNotice(t.Context(), app.DefaultUpdateRepo)
				synctest.Wait()
				if err != nil || !has || rel.Tag != "v98.1.0" {
					t.Fatalf("应等到 GitHub 上的新版本：%+v %v %v", rel, has, err)
				}
			})
		})
	}
}

// 官网比 GitHub 回得晚、版本更新时，不因为校验文件取不到而漏掉它。
func TestNoticeTakesLaterSiteResult(t *testing.T) {
	setupNotice(t, app.UpdateSourceAuto)
	synctest.Test(t, func(t *testing.T) {
		dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Host {
			case "api.example":
				return noticeResponse(r, `{"tag_name":"v99.1.0"}`)
			case "site.example":
				time.Sleep(150 * time.Millisecond)
				return noticeResponse(r, noticeSiteDoc("v99.2.0", strings.Repeat("a", 64)))
			}
			return hang(r)
		})}
		start := time.Now()
		rel, has, err := CheckNotice(t.Context(), app.DefaultUpdateRepo)
		synctest.Wait()
		if err != nil || !has || rel.Tag != "v99.2.0" || time.Since(start) != 150*time.Millisecond {
			t.Fatalf("应采用官网的较新版本：%v %+v %v", time.Since(start), rel, err)
		}
	})
}

func TestNoticeGitHubDoesNotDownloadUnusedChecksum(t *testing.T) {
	setupNotice(t, app.UpdateSourceGitHub)
	asset := platformAssetName()
	sum := strings.Repeat("b", 64)
	var checks atomic.Int32
	dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.example" {
			return noticeResponse(r, fmt.Sprintf(`{"tag_name":"v99.1.0","assets":[{"name":"%s","browser_download_url":"https://file.example/%s","size":56789},{"name":"SHA256SUMS","browser_download_url":"https://sums.example/SHA256SUMS"}]}`, asset, asset))
		}
		checks.Add(1)
		return noticeResponse(r, sum+"  "+asset)
	})}
	rel, ok, err := CheckNotice(t.Context(), app.DefaultUpdateRepo)
	if err != nil || !ok || rel.Size != 56789 || rel.SHA256 != "" || len(rel.DownloadURLs) != 0 || rel.AssetURL != "" {
		t.Fatalf("通知信息错误：%+v，%v", rel, err)
	}
	RunStartupCheck(t.Context(), "sample/other", nil)
	if checks.Load() != 0 {
		t.Fatalf("仅通知时不应下载无需使用的 GitHub 附件，实际 %d 次", checks.Load())
	}
	rel, _, err = Check(t.Context(), app.DefaultUpdateRepo)
	if err != nil || checks.Load() != 1 || rel.SHA256 != sum || validateReleaseForDownload(rel) != nil {
		t.Fatalf("完整检查必须获取附件校验值：%+v，%v", rel, err)
	}
}

// 检查更新时不比对校验值，下载前的完整检查必须拒绝两边不一致的版本。
func TestDownloadCheckRejectsSiteChecksumConflict(t *testing.T) {
	setupNotice(t, app.UpdateSourceAuto)
	synctest.Test(t, func(t *testing.T) {
		dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Host {
			case "api.example":
				return noticeResponse(r, `{"tag_name":"v99.1.0"}`)
			case "site.example":
				return noticeResponse(r, noticeSiteDoc("v99.2.0", strings.Repeat("a", 64)))
			default:
				return noticeResponse(r, strings.Repeat("b", 64)+"  "+platformAssetName())
			}
		})}
		if rel, has, err := CheckNotice(t.Context(), app.DefaultUpdateRepo); err != nil || !has || rel.Tag != "v99.2.0" {
			t.Fatalf("检查更新应给出版本：%+v %v %v", rel, has, err)
		}
		synctest.Wait()
		if _, _, err := Check(t.Context(), app.DefaultUpdateRepo); !errors.Is(err, errChecksumMismatch) {
			t.Fatalf("下载前应拒绝校验值冲突：%v", err)
		}
	})
}

func TestNoticeSiteAloneCannotConfirmLatest(t *testing.T) {
	for _, source := range []string{app.UpdateSourceAuto, app.UpdateSourceSite} {
		t.Run(source, func(t *testing.T) {
			setupNotice(t, source)
			currentVersion = "98.0.0"
			cause := errors.New("test offline")
			dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == "site.example" {
					return noticeResponse(r, noticeSiteDoc("v97.0.1", strings.Repeat("a", 64)))
				}
				return nil, cause
			})}
			SetStartupUpdate(&Release{Channel: app.UpdateStable, Tag: "v99.0.0"})
			t.Cleanup(ClearStartupUpdate)
			_, has, err := CheckNotice(t.Context(), app.DefaultUpdateRepo)
			if source == app.UpdateSourceSite {
				if err != nil || has || StartupUpdate() != nil {
					t.Fatalf("只查官网时应采用官网结果：%v %v", has, err)
				}
				return
			}
			if err == nil || has || StartupUpdate() == nil || !strings.Contains(errhint.FromError(err), "无法确认是否最新") || !strings.Contains(err.Error(), cause.Error()) {
				t.Fatalf("应保留上次更新提示，说明只查到官网并保留失败原因：%v %v", has, err)
			}
			if problem := hintcheck.CheckUIHint(errhint.FromError(err)); problem != nil {
				t.Fatal(problem)
			}
			var log string
			RunStartupCheck(t.Context(), app.DefaultUpdateRepo, func(format string, args ...any) { log += fmt.Sprintf(format, args...) })
			if strings.Contains(log, "已是最新") || !strings.Contains(log, "无法确认是否最新") || StartupUpdate() == nil {
				t.Fatalf("后台检查不应误报或清除更新提示：%s", log)
			}
		})
	}
}

// 官网版本落后时，GitHub 已答复版本号。完整检查还要单独下载校验文件，
// 这一步超时时仍需保留已经收到的版本信息。
func TestAutoCheckSeparatesVersionAndChecksum(t *testing.T) {
	for _, tc := range []struct {
		name, tag              string
		hang, has, cancelEarly bool
	}{
		{"新版校验稍慢", "v98.1.0", false, true, false},
		{"新版校验超时", "v98.1.0", true, true, false},
		{"同版校验超时", "v98.0.0", true, false, false},
		{"等待校验时取消", "v98.0.0", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupNotice(t, app.UpdateSourceAuto)
			currentVersion = "98.0.0"
			synctest.Test(t, func(t *testing.T) {
				asset := platformAssetName()
				sum := strings.Repeat("b", 64)
				delay := siteChecksumTimeout * 2 / 3
				dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) {
					switch {
					case r.URL.Host == "site.example":
						return noticeResponse(r, noticeSiteDoc("v98.0.0", sum))
					case r.URL.Host == "api.example":
						time.Sleep(delay)
						return noticeResponse(r, fmt.Sprintf(`{"tag_name":%q,"assets":[{"name":%q,"browser_download_url":"https://file.example/package"},{"name":"SHA256SUMS","browser_download_url":"https://sums.example/selected"}]}`, tc.tag, asset))
					case r.URL.Path == "/selected":
						if tc.hang {
							return hang(r)
						}
						select {
						case <-r.Context().Done():
							return nil, r.Context().Err()
						case <-time.After(delay):
						}
					}
					return noticeResponse(r, sum+"  "+asset)
				})}
				timeout := 30 * time.Second
				if tc.cancelEarly {
					SetStartupUpdate(&Release{Channel: app.UpdateStable, Tag: "v99.0.0"})
					timeout = delay + time.Second
				}
				ctx, cancel := context.WithTimeout(t.Context(), timeout)
				defer cancel()
				start := time.Now()
				rel, has, err := Check(ctx, app.DefaultUpdateRepo)
				synctest.Wait()
				if tc.cancelEarly {
					if !errors.Is(err, context.DeadlineExceeded) || StartupUpdate() == nil {
						t.Errorf("调用已取消，仍应保留上次通知：%v", err)
					}
					return
				}
				if err != nil || rel == nil || rel.Tag != tc.tag || has != tc.has || time.Since(start) > delay+siteChecksumTimeout {
					t.Fatalf("应保留 GitHub 版本，校验另计时：%+v %v %v 耗时 %v", rel, has, err, time.Since(start))
				}
				if tc.has {
					err = validateReleaseForDownload(rel)
					if tc.hang {
						if err == nil || !strings.Contains(err.Error(), "SHA256SUMS") || rel.SHA256 != "" {
							t.Fatalf("缺少校验时必须拒绝下载：%+v %v", rel, err)
						}
					} else if err != nil || rel.SHA256 != sum || rel.SHA256Source != "github" {
						t.Fatalf("应收到稍晚返回的官方校验：%+v %v", rel, err)
					}
				}
			})
		})
	}
}
