package update

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
)

type noticeTransport func(*http.Request) (*http.Response, error)

func (f noticeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestNoticeRemembersSlowRoutes(t *testing.T) {
	for _, source := range []string{app.UpdateSourceAuto, app.UpdateSourceSite} {
		t.Run(source, func(t *testing.T) {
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
			synctest.Test(t, func(t *testing.T) {
				n := 0
				sum := strings.Repeat("a", 64)
				dl.Client = &http.Client{Transport: noticeTransport(func(r *http.Request) (*http.Response, error) {
					if r.URL.Host != "site.example" {
						<-r.Context().Done()
						return nil, r.Context().Err()
					}
					n++
					doc := fmt.Sprintf(`{"stable":{"tag":"v99.0.%d","download":"https://file.example/app","sha256":"%s","linux":{"%s":{"sha256":"%s"}}}}`, n, sum, runtime.GOARCH, sum)
					return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(doc)), Request: r}, nil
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
				if err != nil || time.Since(start) != first || rel.SHA256 != sum || rel.SHA256Source != "site" {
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
