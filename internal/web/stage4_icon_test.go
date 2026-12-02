package web

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/tunnel"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 72, G: 168, B: 96, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func setupStage4IconServer(t *testing.T) (http.Handler, string) {
	t.Helper()
	old := []string{app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir}
	t.Cleanup(func() {
		app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir = old[0], old[1], old[2], old[3], old[4]
	})
	base := t.TempDir()
	app.Base = base
	app.ServersDir = filepath.Join(base, "servers")
	app.BackupsDir = filepath.Join(base, "backups")
	app.CacheDir = filepath.Join(base, "cache")
	app.RuntimesDir = filepath.Join(base, "runtimes")
	if _, err := app.UpdateConfig(func(c *app.Config) error { *c = app.Config{Source: "auto"}; return nil }); err != nil {
		t.Fatal(err)
	}

	srvDir := filepath.Join(app.ServersDir, "图标服")
	if err := os.MkdirAll(srvDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srvDir, "instance.json"), []byte(`{"name":"图标服","core":"paper","mc":"1.21.4","xmxMb":2048,"xmsMb":1024}`), 0o644); err != nil {
		t.Fatal(err)
	}
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	aiSvc := catalog.NewAI()
	reg := catalog.New(catalog.Env{Mgr: mgr, Tun: tun, AI: aiSvc, Port: 27333})
	h := New(mgr, tun, reg, catalog.NewAssistant(reg, aiSvc, Token))
	return h, srvDir
}

func TestStage4ServerIconSummaryAndEndpoint(t *testing.T) {
	h, srvDir := setupStage4IconServer(t)
	iconPath := filepath.Join(srvDir, inst.ServerIconFile)

	getSummaryIconURL := func() (string, bool) {
		req := httptest.NewRequest("GET", "/api/instances", nil)
		req.Host = "127.0.0.1"
		req.RemoteAddr = "127.0.0.1:52001"
		req.Header.Set("X-Token", Token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("/api/instances HTTP %d: %s", rec.Code, rec.Body)
		}
		var resp struct {
			OK   bool             `json:"ok"`
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || !resp.OK || len(resp.Data) != 1 {
			t.Fatalf("unexpected instances response: %s", rec.Body)
		}
		v, ok := resp.Data[0]["iconUrl"]
		if !ok {
			return "", false
		}
		s, _ := v.(string)
		return s, true
	}

	getIcon := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		req.Host = "127.0.0.1"
		req.RemoteAddr = "127.0.0.1:52001"
		req.Header.Set("X-Token", Token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. 没有 server-icon.png：摘要不带 iconUrl，接口回 404
	if u, has := getSummaryIconURL(); has {
		t.Fatalf("无图标时摘要不应包含 iconUrl，实际=%q", u)
	}
	if rec := getIcon("/api/instances/" + url.PathEscape("图标服") + "/icon"); rec.Code != http.StatusNotFound {
		t.Fatalf("无图标时接口应回 404，实际 %d", rec.Code)
	}

	// 2. 放入合法 64×64 PNG：摘要带 iconUrl（含 ?v=），接口回 200 image/png 且能通过 PNG 解码
	png64 := makeTestPNG(t, 64, 64)
	if err := os.WriteFile(iconPath, png64, 0o644); err != nil {
		t.Fatal(err)
	}
	u, has := getSummaryIconURL()
	if !has || !strings.HasPrefix(u, "/api/instances/"+url.PathEscape("图标服")+"/icon?v=") {
		t.Fatalf("有合法图标时摘要应带 iconUrl，实际 has=%v url=%q", has, u)
	}
	rec := getIcon(u)
	if rec.Code != http.StatusOK {
		t.Fatalf("合法图标接口应回 200，实际 %d: %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type=%q, want image/png", ct)
	}
	if !bytes.Equal(rec.Body.Bytes(), png64) {
		t.Fatalf("返回的 PNG 字节与磁盘不一致")
	}

	// 3. 替换成非 PNG 文本：摘要没有 iconUrl，接口回 404
	if err := os.WriteFile(iconPath, []byte("not a png file"), 0o644); err != nil {
		t.Fatal(err)
	}
	if u, has := getSummaryIconURL(); has {
		t.Fatalf("非 PNG 内容时摘要不应带 iconUrl，实际=%q", u)
	}
	if rec := getIcon("/api/instances/" + url.PathEscape("图标服") + "/icon"); rec.Code != http.StatusNotFound {
		t.Fatalf("非 PNG 内容接口应回 404，实际 %d", rec.Code)
	}

	// 4. 替换成尺寸不对的 32×32 PNG：摘要没有 iconUrl，接口回 404
	png32 := makeTestPNG(t, 32, 32)
	if err := os.WriteFile(iconPath, png32, 0o644); err != nil {
		t.Fatal(err)
	}
	if u, has := getSummaryIconURL(); has {
		t.Fatalf("32×32 PNG 时摘要不应带 iconUrl，实际=%q", u)
	}
	if rec := getIcon("/api/instances/" + url.PathEscape("图标服") + "/icon"); rec.Code != http.StatusNotFound {
		t.Fatalf("32×32 PNG 接口应回 404，实际 %d", rec.Code)
	}

	// 5. 服务器名写成 .. 或目录穿越：拿不到别处文件（在 servers 上层也放一个 64×64 PNG 校验）
	if err := os.WriteFile(filepath.Join(app.ServersDir, inst.ServerIconFile), png64, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, badPath := range []string{
		"/api/instances/../icon",
		"/api/instances/%2e%2e/icon",
		"/api/instances/..%5c图标服/icon",
		"/api/instances/不存在的服/icon",
	} {
		rec := getIcon(badPath)
		if rec.Code == http.StatusOK || rec.Header().Get("Content-Type") == "image/png" {
			t.Fatalf("非法路径 %q 绝不能返回 PNG，实际 %d", badPath, rec.Code)
		}
		if rec.Code == http.StatusTemporaryRedirect || rec.Code == http.StatusMovedPermanently {
			if loc := rec.Header().Get("Location"); loc != "" {
				if rec2 := getIcon(loc); rec2.Code == http.StatusOK || rec2.Header().Get("Content-Type") == "image/png" {
					t.Fatalf("非法路径 %q 跳转 %q 后绝不能返回 PNG，实际 %d", badPath, loc, rec2.Code)
				}
			}
		} else if rec.Code != http.StatusNotFound && rec.Code != http.StatusBadRequest {
			t.Fatalf("非法路径 %q 期望 404/400，实际 %d", badPath, rec.Code)
		}
	}
}
