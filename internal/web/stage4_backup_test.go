package web

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/hostdlg"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/tunnel"
)

func setupStage4BackupServer(t *testing.T) (http.Handler, *inst.Manager, string) {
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

	srvDir := filepath.Join(app.ServersDir, "生存服")
	if err := os.MkdirAll(filepath.Join(srvDir, "world"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srvDir, "world", "level.dat"), []byte("world-data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srvDir, "instance.json"), []byte(`{"name":"生存服","core":"paper","mc":"1.21.4","xmxMb":2048,"xmsMb":1024}`), 0o644); err != nil {
		t.Fatal(err)
	}
	mgr, err := inst.NewManager()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Get("生存服"); err != nil {
		t.Fatalf("未加载测试实例: %v (cores=%v)", err, mcsrc.CorePaper)
	}
	file, err := mgr.CreateBackup("生存服", "测试")
	if err != nil {
		t.Fatalf("CreateBackup: %v", err)
	}
	tun := tunnel.NewManager()
	aiSvc := catalog.NewAI()
	reg := catalog.New(catalog.Env{Mgr: mgr, Tun: tun, AI: aiSvc, Port: 27333})
	h := New(mgr, tun, reg, catalog.NewAssistant(reg, aiSvc, Token))
	return h, mgr, file
}

func TestStage4BackupDownloadAndSaveAs(t *testing.T) {
	h, _, file := setupStage4BackupServer(t)
	origOwner := hostdlg.HasWindow()
	hostdlg.SetOwner(0)
	t.Cleanup(func() {
		if origOwner {
			hostdlg.SetOwner(1)
		} else {
			hostdlg.SetOwner(0)
		}
	})

	// 1. 本机下载正常 ZIP，含 RFC 5987 文件名头
	dlURL := "/api/instances/" + url.PathEscape("生存服") + "/backups/download?file=" + url.QueryEscape(file)
	req := httptest.NewRequest("GET", dlURL, nil)
	req.Host = "127.0.0.1"
	req.RemoteAddr = "127.0.0.1:52001"
	req.Header.Set("X-Token", Token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("download HTTP %d: %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("Content-Type=%q", ct)
	}
	cd := rec.Header().Get("Content-Disposition")
	if !strings.Contains(cd, "attachment;") || !strings.Contains(cd, "filename*=UTF-8''") {
		t.Fatalf("Content-Disposition=%q", cd)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil || len(zr.File) == 0 {
		t.Fatalf("下载内容不是合法 zip: err=%v files=%d", err, len(zr.File))
	}

	// 2. 路径穿越 400、不存在 404
	badURL := "/api/instances/" + url.PathEscape("生存服") + "/backups/download?file=" + url.QueryEscape("../"+file)
	reqBad := httptest.NewRequest("GET", badURL, nil)
	reqBad.Host = "127.0.0.1"
	reqBad.RemoteAddr = "127.0.0.1:52001"
	reqBad.Header.Set("X-Token", Token)
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("路径穿越应 400，实际 %d: %s", recBad.Code, recBad.Body)
	}

	missURL := "/api/instances/" + url.PathEscape("生存服") + "/backups/download?file=20990101-000000.zip"
	reqMiss := httptest.NewRequest("GET", missURL, nil)
	reqMiss.Host = "127.0.0.1"
	reqMiss.RemoteAddr = "127.0.0.1:52001"
	reqMiss.Header.Set("X-Token", Token)
	recMiss := httptest.NewRecorder()
	h.ServeHTTP(recMiss, reqMiss)
	if recMiss.Code != http.StatusNotFound {
		t.Fatalf("不存在的备份应 404，实际 %d: %s", recMiss.Code, recMiss.Body)
	}

	// 3. Linux 无界面服务端模式下 save-as 明确返回 400 不支持；其他平台非桌面窗口（-nogui）返回 fallback: true
	saveURL := "/api/instances/" + url.PathEscape("生存服") + "/backups/save-as"
	reqSave := httptest.NewRequest("POST", saveURL, strings.NewReader(`{"file":"`+file+`"}`))
	reqSave.Host = "127.0.0.1"
	reqSave.RemoteAddr = "127.0.0.1:52001"
	reqSave.Header.Set("X-Token", Token)
	reqSave.Header.Set("Content-Type", "application/json")
	recSave := httptest.NewRecorder()
	h.ServeHTTP(recSave, reqSave)
	if runtime.GOOS == "linux" {
		if recSave.Code != http.StatusBadRequest || !strings.Contains(recSave.Body.String(), "Linux 无界面") {
			t.Fatalf("Linux 无界面下 save-as 应返回 400 不支持，实际 HTTP %d: %s", recSave.Code, recSave.Body)
		}
	} else {
		if recSave.Code != http.StatusOK {
			t.Fatalf("save-as fallback HTTP %d: %s", recSave.Code, recSave.Body)
		}
		var resp struct {
			OK   bool `json:"ok"`
			Data struct {
				Saved    bool `json:"saved"`
				Fallback bool `json:"fallback"`
			} `json:"data"`
		}
		if err := json.Unmarshal(recSave.Body.Bytes(), &resp); err != nil || !resp.OK || !resp.Data.Fallback {
			t.Fatalf("非桌面窗口应返回 fallback:true，实际: %s", recSave.Body)
		}
	}

	// 4. 开启局域网模式后：局域网会话可 download，但 save-as 被拒 403
	reqCfg := httptest.NewRequest("PUT", "/api/config", strings.NewReader(`{"lanPassword":"secret-lan-pass","listenLan":true}`))
	reqCfg.Host = "127.0.0.1"
	reqCfg.RemoteAddr = "127.0.0.1:52001"
	reqCfg.Header.Set("X-Token", Token)
	reqCfg.Header.Set("Content-Type", "application/json")
	recCfg := httptest.NewRecorder()
	h.ServeHTTP(recCfg, reqCfg)
	if recCfg.Code != http.StatusOK {
		t.Fatalf("开启局域网失败: %d %s", recCfg.Code, recCfg.Body)
	}

	reqLogin := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"password":"secret-lan-pass"}`))
	reqLogin.Host = "192.168.1.5:27333"
	reqLogin.RemoteAddr = "192.168.1.20:54321"
	reqLogin.Header.Set("Content-Type", "application/json")
	recLogin := httptest.NewRecorder()
	h.ServeHTTP(recLogin, reqLogin)
	if recLogin.Code != http.StatusOK {
		t.Fatalf("局域网登录失败: %d %s", recLogin.Code, recLogin.Body)
	}
	cookies := recLogin.Result().Cookies()
	var lr struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	_ = json.Unmarshal(recLogin.Body.Bytes(), &lr)

	reqLanDL := httptest.NewRequest("GET", dlURL, nil)
	reqLanDL.Host = "192.168.1.5:27333"
	reqLanDL.RemoteAddr = "192.168.1.20:54321"
	for _, c := range cookies {
		reqLanDL.AddCookie(c)
	}
	recLanDL := httptest.NewRecorder()
	h.ServeHTTP(recLanDL, reqLanDL)
	if recLanDL.Code != http.StatusOK {
		t.Fatalf("局域网会话应允许下载备份，实际 %d: %s", recLanDL.Code, recLanDL.Body)
	}

	reqLanSave := httptest.NewRequest("POST", saveURL, strings.NewReader(`{"file":"`+file+`"}`))
	reqLanSave.Host = "192.168.1.5:27333"
	reqLanSave.RemoteAddr = "192.168.1.20:54321"
	reqLanSave.Header.Set("Content-Type", "application/json")
	if lr.Data.CSRFToken != "" {
		reqLanSave.Header.Set("X-CSRF-Token", lr.Data.CSRFToken)
	}
	for _, c := range cookies {
		reqLanSave.AddCookie(c)
	}
	recLanSave := httptest.NewRecorder()
	h.ServeHTTP(recLanSave, reqLanSave)
	if recLanSave.Code != http.StatusForbidden {
		t.Fatalf("局域网会话调 save-as 应返回 403，实际 %d: %s", recLanSave.Code, recLanSave.Body)
	}
}
