//go:build linux

package web

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/secret"
)

func TestAppServiceUnitWarning(t *testing.T) {
	oldBase, oldKeyDir := app.Base, secret.KeyDir()
	t.Cleanup(func() {
		app.Base = oldBase
		secret.SetKeyDir(oldKeyDir)
	})
	app.Base = t.TempDir()
	secret.SetKeyDir(app.Base)
	h := bareServer()

	callApp := func() map[string]any {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/app", nil)
		req.Host, req.RemoteAddr = "127.0.0.1", "127.0.0.1:52000"
		req.Header.Set("X-Token", Token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var resp struct {
			Data map[string]any `json:"data"`
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &resp) != nil || resp.Data == nil {
			t.Fatalf("GET /api/app 异常: HTTP %d", rec.Code)
		}
		return resp.Data
	}

	t.Setenv("INVOCATION_ID", "")
	t.Setenv("MINEDECK_SYSTEMD", "")
	if data := callApp(); data["serviceUnitWarning"] != nil {
		t.Fatalf("非 systemd 模式不应返回 serviceUnitWarning: %v", data["serviceUnitWarning"])
	}

	t.Setenv("INVOCATION_ID", "web-systemd-test")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_CTYPE", "")
	t.Setenv("LANG", "")
	data := callApp()
	warn, _ := data["serviceUnitWarning"].(string)
	if !strings.Contains(warn, "LANG=C.UTF-8") || !strings.Contains(warn, "安装脚本") {
		t.Fatalf("systemd 缺少 UTF-8 locale 时 /api/app 应下发 serviceUnitWarning，实际：%v", data["serviceUnitWarning"])
	}

	t.Setenv("LANG", "C.UTF-8")
	if data := callApp(); data["serviceUnitWarning"] != nil {
		t.Fatalf("配置了 LANG=C.UTF-8 后不应返回 serviceUnitWarning: %v", data["serviceUnitWarning"])
	}
}
