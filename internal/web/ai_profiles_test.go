package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/ai"
	"minedeck/internal/app"
	"minedeck/internal/ops/catalog"
)

func TestAIProfilesHTTP(t *testing.T) {
	base := newSecurityEnv(t)
	const otherKey = "other-profile-credential"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+otherKey {
			t.Error("未使用指定配置的密钥")
		}
		if strings.HasSuffix(r.URL.Path, "/models") {
			fmt.Fprint(w, `{"data":[{"id":"relay-model"}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: "+`{"choices":[{"index":0,"delta":{"content":"pong"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer upstream.Close()
	nd := &noDial{allow: strings.TrimPrefix(upstream.URL, "http://")}
	svc := ai.NewService(ai.Options{Dir: t.TempDir(), Keys: &memMCPKeys{}, HTTP: nd.client()})
	reg := catalog.New(catalog.Env{AI: svc})
	e := &fullEnv{h: New(base.mgr, base.tun, reg, base.asst)}
	call := func(method, path, body string, code int) string {
		t.Helper()
		got := e.call(t, method, "/api/ai/"+path, body, code, fromUI).Body.String()
		if strings.Contains(got, aiKey) || strings.Contains(got, otherKey) {
			t.Fatal("响应泄露密钥")
		}
		return got
	}
	view := func(method, path, body string) ai.View {
		t.Helper()
		var resp struct {
			OK   bool    `json:"ok"`
			Data ai.View `json:"data"`
		}
		raw := call(method, path, body, 200)
		if json.Unmarshal([]byte(raw), &resp) != nil || !resp.OK || !resp.Data.Local || !resp.Data.CanManage || resp.Data.Profiles == nil || resp.Data.CustomPrices == nil {
			t.Fatal("设置视图或权限字段不正确")
		}
		return resp.Data
	}
	if v := view("GET", "settings", ""); v.Active != "" || len(v.Profiles) != 0 || v.Disabled {
		t.Fatal("初始状态错误")
	}
	call("PUT", "profiles", "{}", 400)
	for _, c := range []struct{ method, path string }{{"POST", "profiles/absent/use"}, {"DELETE", "profiles/absent"}, {"PUT", "profiles"}, {"POST", "test"}, {"POST", "models"}} {
		call(c.method, c.path, `{"id":"absent"}`, 404)
	}
	first := view("PUT", "profiles", `{"preset":"deepseek","key":"`+aiKey+`","activate":true}`)
	if !first.Enabled || len(first.Profiles) != 1 || first.Profiles[0].Rev != first.Provider.Rev || first.Active == "" {
		t.Fatal("启用失败")
	}
	call("PUT", "profiles", `{"preset":"deepseek"}`, 409)
	next := view("PUT", "profiles", `{"preset":"custom","model":"m","baseUrl":"`+upstream.URL+`","key":"`+otherKey+`"}`)
	if next.Active != first.Active || len(next.Profiles) != 2 || next.Profiles[1].Missing != "" {
		t.Fatal("新连接应等待测试")
	}
	id := next.Profiles[1].ID
	body := `{"id":"` + id + `"}`
	ms := call("POST", "models", body, 200)
	for _, f := range []string{"tools", "vision", "price"} {
		if !strings.Contains(ms, `"`+f+`":null`) {
			t.Fatalf("缺少 %s", f)
		}
	}
	if !strings.Contains(call("POST", "test", body, 200), `"reply":"pong"`) || svc.Current().ID != first.Active {
		t.Fatal("测试的不是指定的那一家，或改变了使用中项")
	}
	if v := view("POST", "profiles/"+id+"/use", ""); v.Active != id || !v.KeySet {
		t.Fatal("切换失败")
	}
	call("PUT", "profiles", `{"id":"`+first.Active+`","rev":"bad","activate":true,"key":"invalid"}`, 409)
	if svc.Current().ID != id {
		t.Fatal("冲突写入不应切换")
	}
	v := view("PUT", "profiles", `{"id":"`+first.Active+`","rev":"`+first.Provider.Rev+`","activate":true,"model":"another"}`)
	if v.Active != first.Active || v.Provider.Model != "another" || v.Provider.Rev == first.Provider.Rev {
		t.Fatal("修改并启用失败")
	}
	if call("DELETE", "profiles/"+first.Active+"?rev=bad", "", 409); len(svc.View().Profiles) != 2 {
		t.Fatal("别的窗口改过以后，拿旧 rev 不该删得掉")
	}
	if v = view("DELETE", "profiles/"+first.Active+"?rev="+v.Provider.Rev, ""); v.Active != id || len(v.Profiles) != 1 {
		t.Fatal("未顺序切换")
	}
	if v = view("DELETE", "profiles/"+id, ""); !v.Disabled || v.Enabled || v.Active != "" || len(v.Profiles) != 0 || len(svc.StoredKeys()) != 0 {
		t.Fatal("删除最后一项未停用或未清除密钥")
	}
	if v = view("PUT", "profiles", `{"preset":"deepseek"}`); v.Disabled || v.Enabled || v.Active != "" || v.Profiles[0].ID == first.Active {
		t.Fatal("重新连接应清除停用标记且不复用 id")
	}
	files, err := filepath.Glob(filepath.Join(app.Base, "logs", "ops", "*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatal("没有操作记录")
	}
	var logged bool
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil || strings.Contains(string(b), aiKey) || strings.Contains(string(b), otherKey) {
			t.Fatal("操作记录未脱敏")
		}
		logged = logged || strings.Contains(string(b), `"op":"ai.profile.save","src":"ui","actor":"本机","args":{"activate":true,"key":"***","preset":"deepseek"}`)
	}
	if !logged {
		t.Fatal("保存操作未记录或未遮蔽密钥")
	}
}
