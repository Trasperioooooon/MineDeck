package web

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/inst"
	"minedeck/internal/ops"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/tunnel"
)

func TestBGManageRemoteAdminAndAuth(t *testing.T) {
	oldForceRemote := testForceLinuxRemoteAdmin
	testForceLinuxRemoteAdmin = true
	t.Cleanup(func() { testForceLinuxRemoteAdmin = oldForceRemote })

	oldBase, oldSrv, oldBak, oldCache, oldRt := app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir
	oldReady := app.StorageReady()
	oldCfg := app.GetConfig()
	oldPopulate := populateRemoteCaller

	resetLoginLimiterForTest()
	sessions = newSessionManager()
	t.Cleanup(func() {
		populateRemoteCaller = oldPopulate
		resetLoginLimiterForTest()
		sessions = newSessionManager()
		app.SetStorageReady(false)
		_, _ = app.UpdateConfig(func(c *app.Config) error {
			*c = oldCfg
			return nil
		})
		app.Base, app.ServersDir, app.BackupsDir, app.CacheDir, app.RuntimesDir = oldBase, oldSrv, oldBak, oldCache, oldRt
		app.SetStorageReady(oldReady)
	})

	base := t.TempDir()
	app.Base = base
	app.ServersDir = filepath.Join(base, "servers")
	app.BackupsDir = filepath.Join(base, "backups")
	app.CacheDir = filepath.Join(base, "cache")
	app.RuntimesDir = filepath.Join(base, "runtimes")
	app.SetStorageReady(true)
	if err := app.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	const bgPass = "RemoteBG#Admin2026!"
	hash, err := app.HashAccessPassword(bgPass)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateConfig(func(c *app.Config) error {
		*c = app.Config{
			Source:             "auto",
			ListenMode:         app.ListenModeLAN,
			ListenLAN:          true,
			AccessPasswordHash: hash,
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	tun := tunnel.NewManager()
	reg := catalog.New(catalog.Env{Mgr: mgr, Tun: tun, Port: 27333})
	h := New(mgr, tun, reg, nil)

	pngBytes := "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde"
	doReq := func(req *http.Request) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. 未登录远程请求上传/删除壁纸回 401
	unauthUp := httptest.NewRequest(http.MethodPost, "/api/bg?name=unauth.png", strings.NewReader(pngBytes))
	unauthUp.Host, unauthUp.RemoteAddr = "192.168.1.10:27333", "192.168.1.23:52000"
	if rec := doReq(unauthUp); rec.Code != http.StatusUnauthorized {
		t.Fatalf("未登录 POST /api/bg 应回 401，得到 %d：%s", rec.Code, rec.Body)
	}
	unauthDel := httptest.NewRequest(http.MethodDelete, "/api/bg/unauth.png", nil)
	unauthDel.Host, unauthDel.RemoteAddr = "192.168.1.10:27333", "192.168.1.23:52000"
	if rec := doReq(unauthDel); rec.Code != http.StatusUnauthorized {
		t.Fatalf("未登录 DELETE /api/bg 应回 401，得到 %d：%s", rec.Code, rec.Body)
	}

	// 2. 远程管理员登录拿会话 Cookie 与 CSRF Token
	loginReq := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"password":"`+bgPass+`"}`))
	loginReq.Host, loginReq.RemoteAddr = "192.168.1.10:27333", "192.168.1.23:52000"
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := doReq(loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("远程管理员登录失败：%d %s", loginRec.Code, loginRec.Body)
	}
	var sessCookie *http.Cookie
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == sessionCookieHTTP || c.Name == sessionCookieHTTPS {
			sessCookie = c
		}
	}
	if sessCookie == nil {
		t.Fatal("登录未下发会话 Cookie")
	}
	var lr struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(loginRec.Body.Bytes(), &lr); err != nil || lr.Data.CSRFToken == "" {
		t.Fatalf("登录未返回 csrfToken：%v %s", err, loginRec.Body)
	}

	// 3. 已登录远程管理员缺 X-CSRF-Token 回 403
	noCSRFUp := httptest.NewRequest(http.MethodPost, "/api/bg?name=nocsrf.png", strings.NewReader(pngBytes))
	noCSRFUp.Host, noCSRFUp.RemoteAddr = "192.168.1.10:27333", "192.168.1.23:52000"
	noCSRFUp.AddCookie(sessCookie)
	if rec := doReq(noCSRFUp); rec.Code != http.StatusForbidden {
		t.Fatalf("缺 CSRF 的 POST /api/bg 应回 403，得到 %d：%s", rec.Code, rec.Body)
	}
	noCSRFDel := httptest.NewRequest(http.MethodDelete, "/api/bg/nocsrf.png", nil)
	noCSRFDel.Host, noCSRFDel.RemoteAddr = "192.168.1.10:27333", "192.168.1.23:52000"
	noCSRFDel.AddCookie(sessCookie)
	if rec := doReq(noCSRFDel); rec.Code != http.StatusForbidden {
		t.Fatalf("缺 CSRF 的 DELETE /api/bg 应回 403，得到 %d：%s", rec.Code, rec.Body)
	}

	// 4. 已登录远程管理员携 Cookie + X-CSRF-Token 可上传（原始体与 multipart）和删除壁纸
	upRaw := httptest.NewRequest(http.MethodPost, "/api/bg?name=remote.png", strings.NewReader(pngBytes))
	upRaw.Host, upRaw.RemoteAddr = "192.168.1.10:27333", "192.168.1.23:52000"
	upRaw.AddCookie(sessCookie)
	upRaw.Header.Set("X-CSRF-Token", lr.Data.CSRFToken)
	if rec := doReq(upRaw); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"remote.png"`) {
		t.Fatalf("远程管理员原始体上传壁纸失败：%d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(bgDir(), "remote.png")); err != nil {
		t.Fatalf("壁纸文件未写入 bg/：%v", err)
	}

	var mpBody bytes.Buffer
	mw := multipart.NewWriter(&mpBody)
	fw, err := mw.CreateFormFile("file", "remote-mp.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte(pngBytes))
	_ = mw.Close()
	upMP := httptest.NewRequest(http.MethodPost, "/api/bg", &mpBody)
	upMP.Host, upMP.RemoteAddr = "192.168.1.10:27333", "192.168.1.23:52000"
	upMP.Header.Set("Content-Type", mw.FormDataContentType())
	upMP.AddCookie(sessCookie)
	upMP.Header.Set("X-CSRF-Token", lr.Data.CSRFToken)
	if rec := doReq(upMP); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"remote-mp.png"`) {
		t.Fatalf("远程管理员 multipart 上传壁纸失败：%d %s", rec.Code, rec.Body)
	}

	delRaw := httptest.NewRequest(http.MethodDelete, "/api/bg/remote.png", nil)
	delRaw.Host, delRaw.RemoteAddr = "192.168.1.10:27333", "192.168.1.23:52000"
	delRaw.AddCookie(sessCookie)
	delRaw.Header.Set("X-CSRF-Token", lr.Data.CSRFToken)
	if rec := doReq(delRaw); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"removed":true`) {
		t.Fatalf("远程管理员删除壁纸失败：%d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(bgDir(), "remote.png")); !os.IsNotExist(err) {
		t.Fatalf("remote.png 应已删除：%v", err)
	}

	delMP := httptest.NewRequest(http.MethodDelete, "/api/bg/remote-mp.png", nil)
	delMP.Host, delMP.RemoteAddr = "192.168.1.10:27333", "192.168.1.23:52000"
	delMP.AddCookie(sessCookie)
	delMP.Header.Set("X-CSRF-Token", lr.Data.CSRFToken)
	if rec := doReq(delMP); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"removed":true`) {
		t.Fatalf("远程管理员删除 multipart 壁纸失败：%d %s", rec.Code, rec.Body)
	}

	// 5. 非管理员会话（Local: false, RemoteAdmin: false）与 AI/MCP 来源必须拒绝（403）
	populateRemoteCaller = func(*ops.Caller, string, bool, func(string) error) {}
	noAdminUp := httptest.NewRequest(http.MethodPost, "/api/bg?name=noadmin.png", strings.NewReader(pngBytes))
	noAdminUp.Host, noAdminUp.RemoteAddr = "192.168.1.10:27333", "192.168.1.23:52000"
	noAdminUp.AddCookie(sessCookie)
	noAdminUp.Header.Set("X-CSRF-Token", lr.Data.CSRFToken)
	if rec := doReq(noAdminUp); rec.Code != http.StatusForbidden {
		t.Fatalf("非管理员会话 POST /api/bg 应回 403，得到 %d：%s", rec.Code, rec.Body)
	}
	noAdminDel := httptest.NewRequest(http.MethodDelete, "/api/bg/noadmin.png", nil)
	noAdminDel.Host, noAdminDel.RemoteAddr = "192.168.1.10:27333", "192.168.1.23:52000"
	noAdminDel.AddCookie(sessCookie)
	noAdminDel.Header.Set("X-CSRF-Token", lr.Data.CSRFToken)
	if rec := doReq(noAdminDel); rec.Code != http.StatusForbidden {
		t.Fatalf("非管理员会话 DELETE /api/bg 应回 403，得到 %d：%s", rec.Code, rec.Body)
	}
	populateRemoteCaller = oldPopulate

	for _, c := range []ops.Caller{
		{Source: ops.SrcAssistant, Local: true, RemoteAdmin: true},
		{Source: ops.SrcMCP, Local: true, RemoteAdmin: true},
		{Source: ops.SrcGameChat, Local: true},
		{Source: ops.SrcSchedule, Local: true},
		{Source: ops.SrcLAN},
	} {
		if allowBGCaller(c) {
			t.Errorf("非人工或非管理员调用方不应放行：%+v", c)
		}
	}
	for _, c := range []ops.Caller{
		{Source: ops.SrcUI, Local: true},
		{Source: ops.SrcAPI, Local: true},
		{Source: ops.SrcLAN, RemoteAdmin: true},
	} {
		if !allowBGCaller(c) {
			t.Errorf("人工本机或远程管理员应放行：%+v", c)
		}
	}

	// 6. 本机带 X-Token 上传/删除照常 200
	localUp := httptest.NewRequest(http.MethodPost, "/api/bg?name=local.png", strings.NewReader(pngBytes))
	localUp.Host, localUp.RemoteAddr = "127.0.0.1:27333", "127.0.0.1:52000"
	localUp.Header.Set("X-Token", Token)
	if rec := doReq(localUp); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"local.png"`) {
		t.Fatalf("本机 POST /api/bg 失败：%d %s", rec.Code, rec.Body)
	}
	localDel := httptest.NewRequest(http.MethodDelete, "/api/bg/local.png", nil)
	localDel.Host, localDel.RemoteAddr = "127.0.0.1:27333", "127.0.0.1:52000"
	localDel.Header.Set("X-Token", Token)
	if rec := doReq(localDel); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"removed":true`) {
		t.Fatalf("本机 DELETE /api/bg 失败：%d %s", rec.Code, rec.Body)
	}
}
