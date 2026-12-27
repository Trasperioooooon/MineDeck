package modcart

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
)

func TestTimedModrinthSources(t *testing.T) {
	for _, tc := range []struct {
		name             string
		mirror, official time.Duration
		status           int
		want             string
		wantOfficial     bool
	}{
		{"镜像在后半段返回且官方暂不可用", 8 * time.Second, 0, 503, "mirror", true},
		{"镜像较慢但仍先成功", 6 * time.Second, 3 * time.Second, 200, "mirror", true},
		{"官方先成功", 18 * time.Second, time.Second, 200, "official", true},
		{"镜像及时返回", time.Second, 0, 200, "mirror", false},
		{"总时限优先", 15 * time.Second, 15 * time.Second, 200, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			synctest.Test(t, func(t *testing.T) {
				old := dl.Client
				defer func() { dl.Client = old }()
				var active, mirrors, officials atomic.Int32
				dl.Client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
					active.Add(1)
					defer active.Add(-1)
					wait, status, source := tc.mirror, 200, "mirror"
					if strings.HasPrefix(r.URL.String(), app.ModrinthOfficialAPI) {
						officials.Add(1)
						wait, status, source = tc.official, tc.status, "official"
					} else {
						mirrors.Add(1)
					}
					select {
					case <-r.Context().Done():
						return nil, r.Context().Err()
					case <-time.After(wait):
					}
					return &http.Response{StatusCode: status, Header: http.Header{}, Request: r,
						Body: io.NopCloser(strings.NewReader(`[{"id":"test","title":"` + source + `","project_type":"mod"}]`))}, nil
				})}
				start := time.Now()
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				projects, err := New(dir, "").projects(ctx, []string{"test"})
				if tc.want == "" {
					if err == nil || time.Since(start) != 10*time.Second {
						t.Fatalf("未遵守总时限：%v %v", err, time.Since(start))
					}
				} else if err != nil || len(projects) != 1 || projects[0].Title != tc.want {
					t.Fatalf("应使用 %s：%v %v", tc.want, projects, err)
				}
				if mirrors.Load() != 1 || (officials.Load() > 0) != tc.wantOfficial || active.Load() != 0 {
					t.Fatalf("请求数或未结束请求不符：%d %d %d", mirrors.Load(), officials.Load(), active.Load())
				}
			})
		})
	}
}

func TestModrinthCallerCancellation(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		old := dl.Client
		defer func() { dl.Client = old }()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		var active atomic.Int32
		dl.Client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			active.Add(1)
			defer active.Add(-1)
			if strings.HasPrefix(r.URL.String(), app.ModrinthOfficialAPI) {
				cancel()
			}
			<-r.Context().Done()
			return nil, r.Context().Err()
		})}
		_, err := New(dir, "").Projects(ctx, []string{"test"})
		if !errors.Is(err, context.Canceled) || active.Load() != 0 {
			t.Fatalf("取消后请求应全部结束：%v %d", err, active.Load())
		}
	})
}

func TestTimedModrinthIgnoresPartialJSON(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		old := dl.Client
		defer func() { dl.Client = old }()
		dl.Client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			body := `{"bad":{"id":"partial"},"other":42}`
			if strings.HasPrefix(r.URL.String(), app.ModrinthOfficialAPI) {
				body = `{"good":{"id":"ok"}}`
			}
			if r.Method != http.MethodPost {
				return nil, errors.New("应使用 POST")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Request: r, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		start := time.Now()
		v, err := New(dir, "").versionFiles(ctx, []string{"bad", "good"})
		if err != nil || len(v) != 1 || v["good"].ID != "ok" || time.Since(start) != 0 {
			t.Fatalf("镜像解码失败后应立即回退，不能合并部分结果：%v %v", v, err)
		}
	})
}
