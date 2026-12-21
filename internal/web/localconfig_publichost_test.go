package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/mcp"
)

// 服务在跑时 minedeck config --public-host 经本机套接字调 /_local/config：要真写进配置（以前这个键会被静默丢掉、
// 命令却说已更新），坏值和网页接口一样 400，空串清除。
func TestLocalConfigPublicHost(t *testing.T) {
	e := newSecurityEnv(t)
	tok, err := LoadOrCreateLocalToken()
	if err != nil {
		t.Fatal(err)
	}
	setLocalToken(tok)
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "http://localhost/_local/config", strings.NewReader(body))
		req = req.WithContext(mcp.WithLocalSocket(req.Context()))
		req.RemoteAddr = "@"
		req.Host = "localhost"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Token", tok)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec
	}
	if rec := post(`{"publicHost":" [2001:db8::1] "}`); rec.Code != http.StatusOK || app.GetConfig().PublicHost != "2001:db8::1" {
		t.Fatalf("设置公网地址：%d %s，配置里是 %q", rec.Code, rec.Body.String(), app.GetConfig().PublicHost)
	}
	for _, bad := range []string{`"http://mc.example.com"`, `"mc.example.com:25565"`, `"mc.example.com/x"`, `"mc example.com"`} {
		if rec := post(`{"publicHost":` + bad + `}`); rec.Code != http.StatusBadRequest || app.GetConfig().PublicHost != "2001:db8::1" {
			t.Errorf("坏值 %s 应回 400 且不改配置：%d，配置里是 %q", bad, rec.Code, app.GetConfig().PublicHost)
		}
	}
	if rec := post(`{"publicHost":""}`); rec.Code != http.StatusOK || app.GetConfig().PublicHost != "" {
		t.Fatalf("清除公网地址：%d %s", rec.Code, rec.Body.String())
	}
}
