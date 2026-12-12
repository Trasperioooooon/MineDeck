package web

// 开启远程语音的接口（#48）。

import (
	"encoding/json"
	"strings"
	"testing"
)

// 三个接口都通、都走操作层：看状态局域网也能看；开启仅本机（局域网 403），原版服务器报原因；记「不需要」只收 no 和空。
func TestVoiceRoutes(t *testing.T) {
	e := newFullEnv(t)
	ip := "/api/instances/%E7%94%9F%E5%AD%98%E6%9C%8D" // 生存服（vanilla）
	cases := []struct {
		method, path, body string
		code               int
		errHas             string
		opts               []reqOpt
	}{
		{"GET", ip + "/voice", "", 200, "", nil},
		{"GET", ip + "/voice", "", 200, "", []reqOpt{fromLAN}},
		{"GET", "/api/instances/nope/voice", "", 404, "服务器「nope」不存在", nil},
		{"POST", ip + "/voice/setup", "", 400, "原版服务器装不了模组和插件", nil},
		{"POST", ip + "/voice/setup", `{"bridge":true}`, 403, "开启远程语音仅支持在运行 MineDeck 的电脑上操作", []reqOpt{fromLAN}},
		{"PUT", ip + "/voice/ask", `{"ask":"maybe"}`, 400, "", nil},
		{"PUT", ip + "/voice/ask", `{"ask":"no"}`, 200, "", []reqOpt{fromLAN}},
	}
	for _, c := range cases {
		rec := e.call(t, c.method, c.path, c.body, c.code, c.opts...)
		var resp struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.OK != (c.code == 200) {
			t.Errorf("%s %s：响应不对：%s", c.method, c.path, rec.Body)
		}
		if c.errHas != "" && !strings.Contains(resp.Error, c.errHas) {
			t.Errorf("%s %s：错误「%s」里应有「%s」", c.method, c.path, resp.Error, c.errHas)
		}
	}
	var got struct {
		Data struct {
			Capable bool   `json:"capable"`
			Why     string `json:"why"`
			Ask     string `json:"ask"`
			AskNow  bool   `json:"askNow"`
		} `json:"data"`
	}
	if err := json.Unmarshal(e.call(t, "GET", ip+"/voice", "", 200).Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Data.Capable || got.Data.Why == "" || got.Data.Ask != "no" || got.Data.AskNow {
		t.Fatalf("原版服务器的语音状态：%+v", got.Data)
	}
}
