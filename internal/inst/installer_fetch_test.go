package inst

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
)

// 自动选 NeoForge 构建以后接着下安装器：安装器的地址用选构建时查到的那份，构建列表只查一次；写明了构建的没查过，下的时候才查。
func TestNeoForgeBuildListAskedOnce(t *testing.T) {
	oldCache := app.CacheDir
	const list = "https://bmclapi2.bangbang93.com/neoforge/list/1.21.1"
	const jar = "https://bmclapi2.bangbang93.com/neoforge/from-list/installer.jar"
	var lists atomic.Int32
	old := dl.Client.Transport
	t.Cleanup(func() { dl.Client.Transport, app.CacheDir = old, oldCache })
	dl.Client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body []byte
		switch u := r.URL.String(); u {
		case list:
			lists.Add(1)
			body = []byte(`[{"version":"21.1.77","installerPath":"/neoforge/from-list/installer.jar"}]`)
		case jar:
			body = bytes.Repeat([]byte("N"), 600*1024)
		default: // 官方的 .sha1 拿不到时不校验，照下
			return &http.Response{StatusCode: http.StatusNotFound, Status: "404 Not Found", Header: http.Header{}, Body: http.NoBody, Request: r}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body)), Request: r}, nil
	})
	ctx := context.Background()
	for _, auto := range []bool{true, false} {
		lists.Store(0)
		app.CacheDir = t.TempDir() // 不用上一遍下好的安装器
		req := CreateReq{Core: mcsrc.CoreNeoForge, MC: "1.21.1", Build: "21.1.77"}
		if auto {
			b, _, neoPaths, err := mcsrc.DefaultLoaderBuild(ctx, req.Core, req.MC)
			if err != nil || b != "21.1.77" {
				t.Fatalf("自动选的构建：%q %v", b, err)
			}
			req.neoPaths = neoPaths
		}
		tk, _ := tasks.NewManager().New("新建", createSteps)
		name, err := fetchInstaller(ctx, tk, req, t.TempDir())
		if err != nil {
			t.Fatalf("自动选 %v：%v\n%s", auto, err, strings.Join(tk.Snapshot().Log, "\n"))
		}
		if name != "neoforge-21.1.77-installer.jar" || lists.Load() != 1 {
			t.Errorf("自动选 %v：安装器 %q，构建列表查了 %d 次，应为 1 次", auto, name, lists.Load())
		}
	}
}
