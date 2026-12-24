package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"minedeck/internal/ai"
	"minedeck/internal/app"
)

// AI 设置的接口：没配置时没有任何对外连接（一拨号就报错的客户端证明），也不取价格；修改类的仅本机，局域网只能看；
// Key 用 DPAPI 加密存进 secrets.json（键名 ai.key.<id>），任何响应、设置文件和操作记录里都没有明文；
// 改了接口地址旧 Key 自动清掉；配好要花钱的服务商之后，才去取价格（自家下载镜像、GitHub 加速站、GitHub 直连）。
func TestAISettingsAPI(t *testing.T) {
	e := newFullEnv(t)
	type view struct {
		Data struct {
			Enabled  bool   `json:"enabled"`
			KeySet   bool   `json:"keySet"`
			Local    bool   `json:"local"`
			Missing  string `json:"missing"`
			Presets  []any  `json:"presets"`
			Provider struct {
				Preset  string `json:"preset"`
				BaseURL string `json:"baseUrl"`
				Model   string `json:"model"`
			} `json:"provider"`
			Quota       map[string]int64 `json:"quota"`
			PriceNeeded bool             `json:"priceNeeded"`
		} `json:"data"`
	}
	get := func(opts ...reqOpt) view {
		t.Helper()
		var v view
		if err := json.Unmarshal(e.call(t, "GET", "/api/ai/settings", "", 200, opts...).Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	// 没配置：只能看、能存额度和自填单价，测试连接和刷新价格报「未启用」，全程不联网
	e.call(t, "GET", "/api/app", "", 200)
	wantPresets := 9
	if runtime.GOOS == "linux" {
		wantPresets = 8
	}
	if v := get(); v.Data.Enabled || !v.Data.Local || v.Data.Missing != "选择服务商" || len(v.Data.Presets) != wantPresets || v.Data.Provider.Preset != "" {
		t.Fatalf("没配置时：%+v", v.Data)
	}
	e.call(t, "PUT", "/api/ai/quota", `{"assistant":500000,"gamechat":20000}`, 200)
	e.call(t, "PUT", "/api/ai/prices", `{"prices":[{"model":"m","currency":"USD","input":1,"output":2,"cacheRead":0.1}]}`, 200)
	e.call(t, "PUT", "/api/ai/prices", `{"prices":[{"model":"m","currency":"EUR","input":1,"output":2}]}`, 400)
	e.call(t, "POST", "/api/ai/test", "", 400)
	e.call(t, "POST", "/api/ai/prices/refresh", "", 400)
	time.Sleep(50 * time.Millisecond)
	if d := e.dials.list(); len(d) != 0 {
		t.Fatalf("没配置 AI 却发出了连接：%v", d)
	}
	// 远程管理员：local 仍为 false；未登录回 401；Linux 下远程管理员放开 6 组 AI 设置，Windows/macOS 局域网仍保持 403。
	// 严格 LocalOnly 的 PUT /api/ai/read-files 一律对非本机回 403。
	if v := get(fromLAN); v.Data.Local || v.Data.Quota["assistant"] != 500000 {
		t.Errorf("局域网看到的：%+v", v.Data)
	}
	e.call(t, "PUT", "/api/ai/read-files", `{"mode":"always"}`, 401, fromLAN, noToken)
	e.call(t, "PUT", "/api/ai/read-files", `{"mode":"always"}`, 403, fromLAN)
	remoteAllowed := isRemoteAdminPlatformAllowed()
	for _, c := range []struct {
		method, path, body string
		remoteCode         int
	}{
		{"PUT", "/api/ai/profiles", `{"activate":true,"preset":"deepseek"}`, 200},
		{"POST", "/api/ai/profiles/{id}/use", "", 200},
		{"DELETE", "/api/ai/profiles/{id}", "", 200},
		{"POST", "/api/ai/test", "", 400},
		{"POST", "/api/ai/models", `{}`, 400},
		{"PUT", "/api/ai/quota", `{"assistant":500000,"gamechat":20000}`, 200},
		{"PUT", "/api/ai/prices", `{"prices":[{"model":"m","currency":"USD","input":1,"output":2,"cacheRead":0.1}]}`, 200},
		{"POST", "/api/ai/prices/refresh", "", 400},
	} {
		if strings.Contains(c.path, "{id}") {
			id := "missing"
			if remoteAllowed {
				id = e.aiSettings(t).Data.Active
			}
			c.path = strings.Replace(c.path, "{id}", id, 1)
		}
		e.call(t, c.method, c.path, c.body, 401, fromLAN, noToken)
		wantCode := 403
		if remoteAllowed {
			wantCode = c.remoteCode
		}
		e.call(t, c.method, c.path, c.body, wantCode, fromLAN)
	}
	// 本机存 Key：加密进 secrets.json，响应里只有 keySet
	resp := e.call(t, "PUT", "/api/ai/profiles", `{"activate":true,"preset":"deepseek","key":"  `+aiKey+`  "}`, 200, fromUI).Body.String()
	if strings.Contains(resp, aiKey) {
		t.Fatalf("响应里有 Key：%s", resp)
	}
	v := get()
	if !v.Data.Enabled || !v.Data.KeySet || v.Data.Provider.BaseURL != "https://api.deepseek.com" || v.Data.Provider.Model != "deepseek-flash" || !v.Data.PriceNeeded {
		t.Fatalf("存好之后：%+v", v.Data)
	}
	wantPrefix := "dpapi:"
	switch runtime.GOOS {
	case "linux":
		wantPrefix = "keyfile:"
	case "darwin":
		wantPrefix = "keychain:"
	}
	var secrets map[string]string
	b, _ := os.ReadFile(filepath.Join(app.Base, "secrets.json"))
	if err := json.Unmarshal(b, &secrets); err != nil || !strings.HasPrefix(secrets["ai.key."+e.aiSettings(t).Data.Active], wantPrefix) || strings.Contains(string(b), aiKey) {
		t.Fatalf("secrets.json 里 ai.key 应是平台加密密文（前缀 %s）：%s", wantPrefix, b)
	}
	if settings, _ := os.ReadFile(filepath.Join(app.Base, "data", "ai", "settings.json")); strings.Contains(string(settings), aiKey) || !strings.Contains(string(settings), `"preset": "deepseek"`) {
		t.Errorf("settings.json：%s", settings)
	}
	// 配好要花钱的服务商之后才去取价格：先试自家下载镜像，再试加速站，最后直连 GitHub
	deadline := time.Now().Add(3 * time.Second)
	for len(e.dials.list()) < 3 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if d := e.dials.list(); strings.Join(d, ",") != "dl.minedeck.cn:443,gh-proxy.com:443,raw.githubusercontent.com:443" {
		t.Errorf("取价格的连接：%v", d)
	}
	// 操作记录：改 Key 的那一条，Key 写成 ***
	logs, _ := filepath.Glob(filepath.Join(app.Base, "logs", "ops", "*.jsonl"))
	var found bool
	for _, f := range logs {
		b, _ := os.ReadFile(f)
		if strings.Contains(string(b), aiKey) {
			t.Errorf("操作记录里有 Key")
		}
		found = found || strings.Contains(string(b), `"op":"ai.profile.save","src":"ui","actor":"本机","args":{"activate":true,"key":"***","preset":"deepseek"}`)
	}
	if !found {
		t.Error("改 AI 设置应写操作记录，Key 写成 ***")
	}
	// 改了接口地址：旧 Key 清掉，要重填
	e.call(t, "PUT", "/api/ai/profiles", `{"id":"`+e.aiSettings(t).Data.Active+`","baseUrl":"https://relay.example/v1"}`, 200)
	if v := get(); v.Data.KeySet || v.Data.Enabled || v.Data.Missing != "填写 Key" {
		t.Errorf("改了地址后旧 Key 应清掉：%+v", v.Data)
	}
	b, _ = os.ReadFile(filepath.Join(app.Base, "secrets.json"))
	if strings.Contains(string(b), "ai.key") {
		t.Errorf("secrets.json 里还有 ai.key：%s", b)
	}
	// 停用
	e.call(t, "DELETE", "/api/ai/profiles/"+e.aiSettings(t).Data.Active, "", 200)
	if v := get(); v.Data.Enabled || v.Data.Provider.Preset != "" {
		t.Errorf("停用后：%+v", v.Data)
	}
}

// aiSettings GET /api/ai/settings 里这几个测试要看的部分。
type aiSettings struct {
	Data struct {
		Active   string `json:"active"`
		KeySet   bool   `json:"keySet"`
		Provider struct {
			Model string `json:"model"`
			Rev   string `json:"rev"`
		} `json:"provider"`
		CustomPrices []struct {
			Model string  `json:"model"`
			Input float64 `json:"input"`
		} `json:"customPrices"`
	} `json:"data"`
}

func (e *fullEnv) aiSettings(t *testing.T) aiSettings {
	t.Helper()
	var v aiSettings
	if err := json.Unmarshal(e.call(t, "GET", "/api/ai/settings", "", 200).Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// 两个窗口同时开着「设置 → AI」：A 带着读到的 rev 换了模型；B 还拿着旧 rev 保存（顺带填了新 Key），409，
// 正文说清是别的窗口改过，设置和 Key 都没动；B 重新读取拿到新 rev 再存就成（2026-11-17）。
func TestAIProviderStaleRev(t *testing.T) {
	e := newFullEnv(t)
	e.call(t, "PUT", "/api/ai/profiles", `{"activate":true,"preset":"deepseek","key":"`+aiKey+`"}`, 200, fromUI)
	rev := e.aiSettings(t).Data.Provider.Rev
	if len(rev) != 16 {
		t.Fatalf("provider.rev：%q", rev)
	}
	e.call(t, "PUT", "/api/ai/profiles", `{"id":"`+e.aiSettings(t).Data.Active+`","model":"deepseek-v4-pro","rev":"`+rev+`"}`, 200, fromUI) // 窗口 A
	revA := e.aiSettings(t).Data.Provider.Rev
	if revA == rev {
		t.Fatal("换了模型 rev 应变")
	}
	secrets := filepath.Join(app.Base, "secrets.json")
	before, _ := os.ReadFile(secrets)
	resp := e.call(t, "PUT", "/api/ai/profiles", `{"id":"`+e.aiSettings(t).Data.Active+`","model":"deepseek-v4-flash","key":"sk-other-key-1","rev":"`+rev+`"}`, 409, fromUI) // 窗口 B
	if !strings.Contains(resp.Body.String(), "AI 设置刚在别的窗口改过，这一页显示的还是旧的。重新读取以后再改") {
		t.Errorf("409 的正文：%s", resp.Body)
	}
	if v := e.aiSettings(t); v.Data.Provider.Model != "deepseek-v4-pro" || v.Data.Provider.Rev != revA || !v.Data.KeySet {
		t.Errorf("被拒的保存不该改设置：%+v", v.Data)
	}
	if after, _ := os.ReadFile(secrets); string(after) != string(before) {
		t.Error("被拒的保存不该动 Key")
	}
	e.call(t, "PUT", "/api/ai/profiles", `{"id":"`+e.aiSettings(t).Data.Active+`","model":"deepseek-v4-flash","rev":"`+revA+`"}`, 200, fromUI)
	if v := e.aiSettings(t); v.Data.Provider.Model != "deepseek-v4-flash" || !v.Data.KeySet {
		t.Errorf("重新读取以后再存：%+v", v.Data)
	}
}

// 两个窗口同时开着「设置 → AI」：A 只换 Key（七项设置没变，rev 也不变），A 存好、放开锁以后、算返回内容之前，
// B 拿着同一个 rev 换了模型。A 拿到的应是自己这次存下的那份（旧模型、旧 rev），不是 B 的新 rev：不然 A 的页面
// 带着新 rev 和表单上的旧模型再存，版本检查拦不住，B 换的模型就被改回去了（Codex 复审 2026-11-17）。
func TestAIProviderResponseIsThisSave(t *testing.T) {
	e := newFullEnv(t)
	e.call(t, "PUT", "/api/ai/profiles", `{"activate":true,"preset":"deepseek","key":"`+aiKey+`"}`, 200, fromUI)
	v0 := e.aiSettings(t).Data.Provider
	t.Cleanup(func() { ai.ProviderSavedHook = nil })
	ai.ProviderSavedHook = func() {
		ai.ProviderSavedHook = nil
		e.call(t, "PUT", "/api/ai/profiles", `{"id":"`+e.aiSettings(t).Data.Active+`","model":"deepseek-v4-pro","rev":"`+v0.Rev+`"}`, 200, fromUI) // 窗口 B
	}
	var got aiSettings
	resp := e.call(t, "PUT", "/api/ai/profiles", `{"id":"`+e.aiSettings(t).Data.Active+`","key":"sk-other-key-2","rev":"`+v0.Rev+`"}`, 200, fromUI) // 窗口 A
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if ai.ProviderSavedHook != nil {
		t.Fatal("窗口 B 那次保存没有跑")
	}
	if p := got.Data.Provider; p.Rev != v0.Rev || p.Model != v0.Model {
		t.Fatalf("A 拿到的应是自己存下的那份 %+v：%+v", v0, p)
	}
	now := e.aiSettings(t).Data.Provider
	if now.Model != "deepseek-v4-pro" || now.Rev == v0.Rev {
		t.Fatalf("B 换的模型应已存下：%+v", now)
	}
	// A 带着拿到的 rev 和表单上的旧模型再存（只想改别的）：应被拦下，B 换的模型还在
	e.call(t, "PUT", "/api/ai/profiles", `{"id":"`+e.aiSettings(t).Data.Active+`","model":"`+v0.Model+`","rev":"`+got.Data.Provider.Rev+`"}`, 409, fromUI)
	if p := e.aiSettings(t).Data.Provider; p.Model != "deepseek-v4-pro" || p.Rev != now.Rev {
		t.Errorf("被拦下的保存不该改设置：%+v", p)
	}
}

// 自填单价按条增删：A 加了 m1，B 还是旧样子、只发「删 m0」，A 加的留着；添加已有的模型是换掉；
// 参数不合规的 400；什么都不给不改（2026-11-17）。老写法 {"prices":[...]} 见 TestAISettingsAPI。
func TestAIPricesPatchAPI(t *testing.T) {
	e := newFullEnv(t)
	e.call(t, "PUT", "/api/ai/prices", `{"prices":[{"model":"m0","currency":"USD","input":1,"output":2}]}`, 200, fromUI)
	e.call(t, "PUT", "/api/ai/prices", `{"addPrices":[{"model":"m1","currency":"CNY","input":3,"output":4}]}`, 200, fromUI) // 窗口 A
	e.call(t, "PUT", "/api/ai/prices", `{"removePrices":["m0"]}`, 200, fromUI)                                              // 窗口 B
	if v := e.aiSettings(t).Data.CustomPrices; len(v) != 1 || v[0].Model != "m1" || v[0].Input != 3 {
		t.Fatalf("应只剩 A 加的 m1：%+v", v)
	}
	e.call(t, "PUT", "/api/ai/prices", `{"addPrices":[{"model":"m1","currency":"CNY","input":5,"output":4}]}`, 200, fromUI)
	e.call(t, "PUT", "/api/ai/prices", `{}`, 200, fromUI)
	if v := e.aiSettings(t).Data.CustomPrices; len(v) != 1 || v[0].Model != "m1" || v[0].Input != 5 {
		t.Errorf("添加已有的模型应换掉它，什么都不给不改：%+v", v)
	}
	e.call(t, "PUT", "/api/ai/prices", `{"removePrices":[""]}`, 400, fromUI)
	e.call(t, "PUT", "/api/ai/prices", `{"addPrices":[{"model":"m2","currency":"EUR","input":1,"output":1}]}`, 400, fromUI)
	e.call(t, "PUT", "/api/ai/prices", `{"addPrices":[{"model":"m2","currency":"USD","input":1,"output":1},{"model":"m2","currency":"USD","input":2,"output":1}]}`, 400, fromUI)
	if v := e.aiSettings(t).Data.CustomPrices; len(v) != 1 {
		t.Errorf("400 的不该改：%+v", v)
	}
}
