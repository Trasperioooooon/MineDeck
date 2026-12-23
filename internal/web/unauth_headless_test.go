package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"minedeck/internal/app"
)

// 还没登录时界面不知道对面是不是 Linux 无界面版：Linux 上 401 和登录探测带 headless: true，登录框据此说
// 「在服务器终端执行 minedeck passwd」；Windows 上两处都不带这一项，回包和以前一个字不差（作者 12-18 定）。
func TestUnauthRepliesCarryHeadlessOnlyOnLinux(t *testing.T) {
	decode := func(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatalf("回包不是 JSON：%v %q", err, rec.Body.String())
		}
		return m
	}
	for _, linux := range []bool{true, false} {
		t.Run(map[bool]string{true: "linux", false: "windows"}[linux], func(t *testing.T) {
			t.Cleanup(app.SetLinuxHeadlessForTest(linux)) // 中途 Fatal 也恢复，不留给后面的用例

			rec := httptest.NewRecorder()
			writeErr(rec, http.StatusUnauthorized, errors.New("需要登录"))
			m := decode(t, rec)
			if v, has := m["headless"]; linux && v != true || !linux && has {
				t.Errorf("401 的 headless 是 %v（有没有：%v）", v, has)
			}
			if m["ok"] != false || m["error"] != "需要登录" {
				t.Errorf("401 别的字段变了：%v", m)
			}

			// 别的错误码不带
			rec = httptest.NewRecorder()
			writeErr(rec, http.StatusForbidden, errors.New("不行"))
			if _, has := decode(t, rec)["headless"]; has {
				t.Errorf("403 不该带 headless")
			}

			// 登录探测
			rec = httptest.NewRecorder()
			(&Server{}).handleAuthProbe(rec, httptest.NewRequest("GET", "/api/auth/probe", nil))
			probe := decode(t, rec)
			data, _ := probe["data"].(map[string]any)
			if data == nil {
				data = probe
			}
			if v, has := data["headless"]; linux && v != true || !linux && has {
				t.Errorf("登录探测的 headless 是 %v（有没有：%v），回包 %v", v, has, probe)
			}
		})
	}
}
