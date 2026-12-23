package web

import (
	"encoding/json"
	"testing"

	"minedeck/internal/app"
)

// 不能用密码登录时要说对原因：Linux 无界面版的 setup 选仅本机时也设了密码，不能说「尚未设置访问密码」；
// 仅本机时不透露设没设过密码。Windows 的说法不变。
func TestLoginOffReason(t *testing.T) {
	const (
		localOnly = "当前仅限本机访问，不能用密码登录。请在服务器终端执行 sudo minedeck url，打开输出的地址"
		noPass    = "尚未设置访问密码，请在服务器终端执行 sudo minedeck passwd 设置"
		windows   = "还没有开启远程访问或尚未设置访问密码"
	)
	proxies := []string{"10.9.0.1"} // 用别的机器上的反代，本机直连的请求不用带转发头
	for _, tc := range []struct {
		name    string
		linux   bool
		mode    string
		hasPass bool
		proxies []string
		want    string
	}{
		{"Linux 仅本机、设过密码", true, app.ListenModeLocal, true, nil, localOnly},
		{"Linux 仅本机、没设密码", true, app.ListenModeLocal, false, nil, localOnly},
		{"Linux 没写过监听模式", true, "", true, nil, localOnly},
		{"Linux 局域网、没设密码", true, app.ListenModeLAN, false, nil, noPass},
		{"Linux 仅本机接反代、没设密码", true, app.ListenModeLocal, false, proxies, noPass},
		{"Windows 没开局域网", false, app.ListenModeLocal, true, nil, windows},
		{"Windows 没设密码", false, app.ListenModeLAN, false, nil, windows},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newFullEnv(t)
			t.Cleanup(app.SetLinuxHeadlessForTest(tc.linux))
			if _, err := app.UpdateConfig(func(c *app.Config) error {
				c.ListenMode, c.ListenLAN, c.TrustedProxies = tc.mode, tc.mode == app.ListenModeLAN, tc.proxies
				if !tc.hasPass {
					c.AccessPasswordHash = ""
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if app.GetConfig().AccessPasswordHash == "" == tc.hasPass {
				t.Fatal("用例没有摆对访问密码")
			}
			rec := e.call(t, "POST", "/api/login", `{"password":"`+lanPass+`"}`, 403, noToken)
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body["error"] != tc.want {
				t.Errorf("报错应为 %q，实际 %v", tc.want, body["error"])
			}
			if len(rec.Result().Cookies()) != 0 {
				t.Error("不能登录时不应下发 Cookie")
			}
		})
	}
}
