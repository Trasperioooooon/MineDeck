package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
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
	t.Cleanup(func() {
		dl.Client = old
		apiRoute.last.Store(nil)
		siteRoute.last.Store(nil)
		sumsRoute.last.Store(nil)
	})
}

func TestNoticeRemembersSlowRoutes(t *testing.T) {
	for _, source := range []string{app.UpdateSourceAuto, app.UpdateSourceSite} {
		t.Run(source, func(t *testing.T) {
			setupNotice(t, source)
			synctest.Test(t, func(t *testing.T) {
				n := 0
				sum := strings.Repeat("a", 64)
				dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) {
					if r.URL.Host != "site.example" {
						<-r.Context().Done()
						return nil, r.Context().Err()
					}
					n++
					return noticeResponse(r, noticeSiteDoc(fmt.Sprintf("v99.0.%d", n), sum))
				})}
				first := 6 * time.Second
				if source == app.UpdateSourceAuto {
					first *= 2
				}
				for i, d := range []time.Duration{first, first / 6, first / 6, first} {
					if i == 3 {
						time.Sleep(time.Minute)
					}
					start := time.Now()
					rel, has, err := CheckNotice(t.Context(), app.DefaultUpdateRepo)
					synctest.Wait()
					if err != nil || !has || rel.Tag != fmt.Sprintf("v99.0.%d", i+1) || time.Since(start) != d || validateReleaseForDownload(rel) == nil {
						t.Fatalf("第 %d 次应等 %v、只返回最新的版本信息：%v %+v %v", i+1, d, time.Since(start), rel, err)
					}
				}
				start := time.Now()
				rel, _, err := Check(t.Context(), app.DefaultUpdateRepo)
				synctest.Wait()
				if err != nil || time.Since(start) != first || rel.SHA256 != sum || rel.SHA256Source != "site" || validateReleaseForDownload(rel) != nil {
					t.Fatalf("下载前仍应完整检查：%v %+v %v", time.Since(start), rel, err)
				}
			})
		})
	}
}

func TestNoticeRouteScope(t *testing.T) {
	var route checkRoute
	ctx := context.WithValue(t.Context(), noticeKey{}, true)
	const base = "https://a.example"
	done, cancel := context.WithCancel(ctx)
	cancel()
	route.timeout(done, base, siteChecksumTimeout)
	if route.wait(ctx, base) != siteChecksumTimeout {
		t.Fatal("取消不记超时")
	}
	route.timeout(ctx, base, siteChecksumTimeout)
	if route.wait(ctx, base) >= siteChecksumTimeout || route.wait(ctx, "https://b.example") != siteChecksumTimeout || route.wait(t.Context(), base) != siteChecksumTimeout {
		t.Fatal("只应缩短同站点通知查询的等待")
	}
	route.reachable(base)
	if route.wait(ctx, base) != siteChecksumTimeout {
		t.Fatal("恢复后应立即清除记录")
	}
}

func noticeSiteDoc(tag, sum string) string {
	return fmt.Sprintf(`{"stable":{"tag":%q,"download":"https://file.example/MineDeck.exe","sha256":"%s","linux":{"%s":{"sha256":"%s"}}}}`, tag, sum, runtime.GOARCH, sum)
}

func noticeResponse(r *http.Request, body string) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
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

func TestNoticeSeparatesSlowSiteAndChecksum(t *testing.T) {
	for _, slowSite := range []bool{true, false} {
		t.Run(fmt.Sprintf("slowSite=%v", slowSite), func(t *testing.T) {
			setupNotice(t, app.UpdateSourceAuto)
			synctest.Test(t, func(t *testing.T) {
				var pending atomic.Int32
				dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) {
					switch r.URL.Host {
					case "api.example":
						return noticeResponse(r, `{"tag_name":"v99.1.0"}`)
					case "site.example":
						if !slowSite {
							time.Sleep(150 * time.Millisecond)
							return noticeResponse(r, `{"stable":{"tag":"v99.2.0","download":"https://file.example/MineDeck.exe"}}`)
						}
					}
					pending.Add(1)
					defer pending.Add(-1)
					<-r.Context().Done()
					return nil, r.Context().Err()
				})}
				for n, timeout := range []time.Duration{6 * time.Second, time.Second, 6 * time.Second} {
					if n == 2 {
						time.Sleep(time.Minute)
					}
					start := time.Now()
					ctx, cancel := context.WithCancel(t.Context())
					rel, ok, err := CheckNotice(ctx, app.DefaultUpdateRepo)
					synctest.Wait()
					inFlight := pending.Load()
					cancel()
					want := "v99.1.0"
					if !slowSite {
						want = "v99.2.0"
						timeout += 150 * time.Millisecond
					}
					if err != nil || !ok || rel.Tag != want || time.Since(start) != timeout || inFlight != 0 {
						t.Fatalf("第 %d 轮：%v，%+v，耗时 %v，预期 %v，遗留请求 %d", n+1, err, rel, time.Since(start), timeout, inFlight)
					}
					if (siteRoute.last.Load() != nil) != slowSite || (sumsRoute.last.Load() != nil) == slowSite || apiRoute.last.Load() != nil {
						t.Fatal("超时记到了错误的站点")
					}
				}
			})
		})
	}
}

func TestNoticeRecoversBeforeDownloadPenaltyExpires(t *testing.T) {
	setupNotice(t, app.UpdateSourceAuto)
	synctest.Test(t, func(t *testing.T) {
		const base = "https://recovery.example"
		ctx := context.WithValue(t.Context(), noticeKey{}, true)
		var route checkRoute
		dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("test unavailable")}
		})}
		_, err := dl.FetchBytes(ctx, []string{base})
		if err == nil || !dl.HostDown(base) {
			t.Fatal("应记录下载站连接失败")
		}
		defer func() {
			dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) { return noticeResponse(r, "ok") })}
			_, _ = dl.FetchBytes(ctx, []string{base})
		}()
		route.timeout(ctx, base, siteChecksumTimeout)
		if route.wait(ctx, base) >= siteChecksumTimeout {
			t.Fatal("近期超时应缩短等待")
		}
		time.Sleep(time.Minute)
		if !dl.HostDown(base) || route.wait(ctx, base) != siteChecksumTimeout {
			t.Fatal("下载器尚在降级时，通知也应在一分钟后恢复正常时限")
		}
		route.timeout(ctx, base, siteChecksumTimeout)
		route.reachable(base)
		if route.wait(ctx, base) != siteChecksumTimeout {
			t.Fatal("本次已经成功，不应继续缩短等待")
		}
	})
}

func TestNoticeRejectsSiteChecksumConflict(t *testing.T) {
	setupNotice(t, app.UpdateSourceAuto)
	dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "api.example":
			return noticeResponse(r, `{"tag_name":"v99.1.0"}`)
		case "site.example":
			sum := strings.Repeat("a", 64)
			return noticeResponse(r, noticeSiteDoc("v99.2.0", sum))
		default:
			return noticeResponse(r, strings.Repeat("b", 64)+"  "+platformAssetName())
		}
	})}
	// 官网先报告冲突时检查可以提前返回。恢复测试用客户端和地址前，等另一条查询响应取消。
	synctest.Test(t, func(t *testing.T) {
		if _, _, err := CheckNotice(t.Context(), app.DefaultUpdateRepo); !errors.Is(err, errChecksumMismatch) {
			t.Fatalf("通知不能忽略官网校验值冲突：%v", err)
		}
	})
}
