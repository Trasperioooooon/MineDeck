package ai

import (
	"encoding/json"
	"fmt"
	"net/http"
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
