package ai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestModelDetailsAndPriceCache(t *testing.T) {
	var data map[string]json.RawMessage
	if err := json.Unmarshal(samplePrices(t), &data); err != nil {
		t.Fatal(err)
	}
	for model, flags := range map[string]string{
		"a": `,"supports_function_calling":true,"supports_vision":false`,
		"b": `,"supports_function_calling":false,"supports_vision":true`,
		"c": "",
		"d": `,"supports_function_calling":null`,
		"e": `,"supports_function_calling":"false"`,
	} {
		data[model] = json.RawMessage(`{"mode":"chat","litellm_provider":"openai","input_cost_per_token":0.000001,"output_cost_per_token":0.000002` + flags + "}")
	}
	prices, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	f := newFake(t, func(_ int, r recorded, w http.ResponseWriter) {
		if r.Path == "/prices" {
			_, _ = w.Write(prices)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"a"},{"id":"b"},{"id":"c"},{"id":"d"},{"id":"e"},{"id":"unknown"}]}`)
	})
	dir := t.TempDir()
	path := filepath.Join(dir, "prices.json")
	old, err := json.Marshal(priceCache{V: 1, Fetched: time.Now(), Entries: map[string]Price{"old": {Provider: "openai"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, old, 0600); err != nil {
		t.Fatal(err)
	}
	opts := Options{Dir: dir, Keys: &memKeys{m: map[string]string{}}, HTTP: f.srv.Client(), PriceURL: f.srv.URL + "/prices"}
	s := NewService(opts)
	if s.prices.Status().Count != 0 {
		t.Fatal("旧版缓存仍被使用")
	}
	v, err := s.SaveProfile(ProfilePatch{Preset: strp("openai"), BaseURL: &f.srv.URL, Key: strp(commitOldKey), Model: strp("a"), Activate: true})
	if err != nil {
		t.Fatal(err)
	}
	s.prices.wait()
	if got := f.requests(); len(got) != 1 || got[0].Path != "/prices" || got[0].Header.Get("Authorization") != "" {
		t.Fatal("旧缓存未触发独立价格刷新")
	}
	for _, svc := range []*Service{s, NewService(opts)} {
		list, err := svc.Models(t.Context(), ModelsRequest{ID: v.Active})
		if err != nil || len(list.Models) != 6 {
			t.Fatalf("模型列表错误：%v", err)
		}
		ms := list.Models
		if !boolOr(ms[0].Tools, false) || boolOr(ms[0].Vision, true) || boolOr(ms[1].Tools, true) || !boolOr(ms[1].Vision, false) || svc.SupportsVision() {
			t.Fatal("显式 true 或 false 未保留")
		}
		for _, m := range ms[:5] {
			if m.Price == nil || *m.Price != (ListPrice{Input: 1, Output: 2, Currency: "USD"}) {
				t.Fatal("每百万 token 价格不符合约定")
			}
		}
		for _, m := range ms[2:] {
			b, _ := json.Marshal(m)
			if !strings.Contains(string(b), `"tools":null`) || !strings.Contains(string(b), `"vision":null`) || (m.ID == "unknown") != strings.Contains(string(b), `"price":null`) {
				t.Fatalf("未知字段应为 null：%s", b)
			}
		}
	}
}

// 连接第二家自定义接口时，不沿用使用中那一家的鉴权方式和 Key；同一个网站上没写的才沿用。本机模型不标云端的单价和能力。
func TestModelsDoNotInheritOtherProfile(t *testing.T) {
	a, b := twoSites(t)
	s := NewService(Options{Dir: t.TempDir(), Keys: &memKeys{m: map[string]string{}}, HTTP: a.srv.Client()})
	id := addCustom(t, s, a.srv.URL, commitOldKey, true)
	if _, err := s.SaveProfile(ProfilePatch{ID: id, Auth: strp("api-key")}); err != nil {
		t.Fatal(err)
	}
	ask := func(f *fakeServer, req ModelsRequest) recorded {
		t.Helper()
		req.Preset, req.Protocol, req.BaseURL = CustomID, OpenAI, f.srv.URL
		if _, err := s.Models(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		return f.requests()[len(f.requests())-1]
	}
	if h := ask(b, ModelsRequest{Key: commitNewKey}).Header; h.Get("Authorization") != "Bearer "+commitNewKey || h.Get("Api-Key") != "" {
		t.Errorf("另一家应按默认方式带自己的 Key：%v", h)
	}
	if h := ask(b, ModelsRequest{}).Header; h.Get("Authorization") != "" || h.Get("Api-Key") != "" {
		t.Errorf("没填 Key 时不该带上别家的：%v", h)
	}
	if h := ask(a, ModelsRequest{}).Header; h.Get("Api-Key") != commitOldKey || h.Get("Authorization") != "" {
		t.Errorf("同一个网站应沿用已存的 Key 和鉴权：%v", h)
	}
	s.prices.mu.Lock()
	yes := true
	s.prices.entries, s.prices.loaded = map[string]Price{"cloud/same-name": {Input: 1e-6, Output: 2e-6, Tools: &yes}}, true
	s.prices.mu.Unlock()
	local, _ := PresetByID("ollama")
	if m := s.modelDetails(local, []Model{{ID: "same-name"}})[0]; m.Price != nil || m.Tools != nil {
		t.Errorf("本机模型标成了云端的：%+v", m)
	}
}

// 只有对话接口、没有模型列表的中转：不算出错，给空的让界面改为手填；Key 不对仍要报出来。
func TestModelsWithoutListEndpoint(t *testing.T) {
	status := 404
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer srv.Close()
	s := NewService(Options{Dir: t.TempDir(), Keys: &memKeys{m: map[string]string{}}, HTTP: srv.Client()})
	req := ModelsRequest{Preset: CustomID, Protocol: OpenAI, BaseURL: srv.URL + "/v1", Key: "sk-x"}
	ml, err := s.Models(t.Context(), req)
	if err != nil || ml.Models == nil || len(ml.Models) != 0 || ml.Source != "preset" || ml.Warning == "" {
		t.Errorf("没有列表接口：%+v %v", ml, err)
	}
	status = 401
	if _, err := s.Models(t.Context(), req); err == nil {
		t.Error("鉴权失败要报出来，不能当成没有列表")
	}
}
