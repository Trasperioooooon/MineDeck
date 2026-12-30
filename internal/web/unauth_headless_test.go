package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"minedeck/internal/app"
)

// 登录前仅 Linux 无界面版在 401 和登录探测中标明 headless。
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

func TestPasswordLoginAvailability(t *testing.T) {
	newSecurityEnv(t)
	for _, tc := range []struct {
		name              string
		headless          bool
		mode              string
		configured, proxy bool
		want              bool
	}{
		{"仅本机", true, app.ListenModeLocal, true, false, false},
		{"仅本机未设密码", true, app.ListenModeLocal, false, false, false},
		{"仅本机接反向代理", true, app.ListenModeLocal, true, true, true},
		{"局域网", true, app.ListenModeLAN, true, false, true},
		{"局域网未设密码", true, app.ListenModeLAN, false, false, false},
		{"窗口版不发送", false, app.ListenModeLAN, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Cleanup(app.SetLinuxHeadlessForTest(tc.headless))
			if _, err := app.UpdateConfig(func(c *app.Config) error {
				c.ListenMode, c.ListenLAN = tc.mode, tc.mode == app.ListenModeLAN
				c.TrustedProxies, c.AccessPasswordHash = nil, ""
				if tc.proxy {
					c.TrustedProxies = []string{"2001:db8::1"}
				}
				if tc.configured {
					c.AccessPasswordHash = "test-sentinel"
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			for _, probe := range []bool{false, true} {
				rec := httptest.NewRecorder()
				if probe {
					(&Server{}).handleAuthProbe(rec, httptest.NewRequest("GET", "/api/auth/probe", nil))
				} else {
					writeErr(rec, http.StatusUnauthorized, errors.New("需要登录"))
				}
				var body map[string]any
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if probe {
					body, _ = body["data"].(map[string]any)
				}
				got, has := body["passwordLogin"]
				if has != tc.headless || has && got != tc.want {
					t.Errorf("probe=%v，passwordLogin=%v，应发送=%v，预期值=%v", probe, got, tc.headless, tc.want)
				}
				for _, name := range []string{"listenMode", "accessPasswordHash", "trustedProxies"} {
					if _, exists := body[name]; exists {
						t.Errorf("未登录时不应提供 %s", name)
					}
				}
			}
		})
	}
}
