package ai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeProfileFixture(t *testing.T, dir, raw string) string {
	t.Helper()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestProfileMigration(t *testing.T) {
	for _, tc := range []struct {
		name, fields, preset string
		broken, disabled     bool
	}{
		{"DeepSeek", `"preset":"deepseek","protocol":"openai","baseUrl":"https://api.deepseek.com","model":"m"`, "deepseek", false, false},
		{"MiMo", `"preset":"mimo","protocol":"anthropic","baseUrl":"https://api.xiaomimimo.com/anthropic","model":"m","effort":"high","maxOutput":1234,"eager":true,"fallback":false`, "mimo", false, false},
		{"自定义", `"preset":"custom","protocol":"openai","baseUrl":"https://relay.example/v1","model":"m","auth":"both","echo":"on"`, "custom", false, false},
		{"已停用", `"disabled":true`, "", false, true},
		{"从未配置", `"disabled":false`, "", false, false},
		{"解不开", `"preset":"deepseek","protocol":"openai","baseUrl":"https://api.deepseek.com","model":"m"`, "deepseek", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			raw := "{" + tc.fields + `,"quota":{"assistant":17},"prices":[{"model":"m","currency":"CNY","input":1,"output":2}],"lanAssistant":false,"readFiles":"never"}`
			path := writeProfileFixture(t, dir, raw)
			stamp, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			keys := &memKeys{m: map[string]string{"ai.key": commitOldKey}, broken: tc.broken}
			keys.failSet = func(string, string) error { t.Fatal("迁移不应写密钥库"); return nil }
			opts := Options{Dir: dir, Keys: keys, HTTP: (&noDial{}).client()}
			s := NewService(opts)
			v := s.View()
			if v.Provider.Preset != tc.preset || v.Disabled != tc.disabled || v.KeyBroken != tc.broken || v.Enabled != (tc.preset != "" && !tc.broken) {
				t.Fatalf("迁移状态不符：%+v", v)
			}
			if v.Quota[FeatAssistant] != 17 || len(v.CustomPrices) != 1 || v.LANAssistant || v.ReadFiles != ReadFilesNever {
				t.Fatal("全局设置丢失")
			}
			if tc.preset == "" {
				if v.Active != "" || v.KeySet || v.Profiles == nil || len(v.Profiles) != 0 {
					t.Fatal("空配置不能启用残留 Key")
				}
			} else {
				if v.Active != "main" || len(v.Profiles) != 1 || v.Profiles[0].ID != "main" || v.Profiles[0].KeySet == tc.broken || v.Profiles[0].KeyBroken != tc.broken {
					t.Fatal("未迁移到 main")
				}
				cl, err := s.Client(false)
				if tc.broken {
					if err == nil || !strings.Contains(v.Missing, "解不开") {
						t.Fatal("解不开的 Key 不应可用")
					}
				} else if err != nil || cl.cfg.Key != commitOldKey || cl.cfg.BaseURL != v.Provider.BaseURL || cl.cfg.Model != "m" {
					t.Fatal("旧密钥或地址没有沿用")
				}
				if tc.preset == "mimo" && (v.Provider.Protocol != Anthropic || !strings.HasSuffix(v.Provider.BaseURL, "/anthropic") || v.Provider.MaxOutput != 1234 || v.Provider.Effort != "high" || !v.Provider.Eager || v.Provider.Fallback) {
					t.Fatal("MiMo 协议变体丢失")
				}
				if tc.preset == CustomID && (v.Provider.Auth != "both" || v.Provider.Echo != "on") {
					t.Fatal("自定义选项丢失")
				}
			}
			b, err := os.ReadFile(path)
			after, statErr := os.Stat(path)
			if err != nil || statErr != nil || !os.SameFile(stamp, after) || !stamp.ModTime().Equal(after.ModTime()) || string(b) != raw {
				t.Fatal("只读时改写了设置")
			}
			if err := s.SetQuota(map[Feature]int64{FeatGameChat: 20}); err != nil {
				t.Fatal(err)
			}
			b, err = os.ReadFile(path)
			var top map[string]json.RawMessage
			if err != nil || json.Unmarshal(b, &top) != nil || top["profiles"] == nil || string(top["profiles"]) == "null" || top["active"] == nil || bytes.Contains(b, []byte(commitOldKey)) {
				t.Fatal("新格式错误")
			}
			for _, field := range strings.Fields("preset protocol baseUrl model maxOutput effort auth echo eager fallback toolCapability toolScope") {
				if top[field] != nil {
					t.Fatalf("顶层仍有 %s", field)
				}
			}
			if again := NewService(opts).View(); again.Provider != v.Provider || again.Active != v.Active || again.Disabled != v.Disabled || again.KeyBroken != v.KeyBroken || again.Quota[FeatGameChat] != 20 {
				t.Fatal("重启后设置不一致")
			}
		})
	}
}

func TestProfileIDsAndLimit(t *testing.T) {
	row := func(id, model string) string {
		return fmt.Sprintf(`{"id":%q,"preset":"custom","protocol":"openai","baseUrl":"https://example.invalid","model":%q}`, id, model)
	}
	rows := []string{row("first", "a"), row("first", "wrong"), row("", "empty"), row("UPPER", "invalid"), row("a.b", "invalid"), row("01234567890123456", "too-long"), row("中", "invalid"), `{"id":123}`, row("0123456789abcdef", "b")}
	for i := 0; i < 35; i++ {
		rows = append(rows, row(fmt.Sprintf("p%d", i), "more"))
	}
	dir := t.TempDir()
	opts := Options{Dir: dir, HTTP: (&noDial{}).client()}
	for _, list := range []string{"[" + strings.Join(rows, ",") + "]", "null", "[]"} {
		raw := `{"preset":"deepseek","protocol":"openai","baseUrl":"https://old.example","model":"old","active":"first","quota":{"gamechat":42},"lanAssistant":false,"readFiles":"always","prices":[{"model":"m","currency":"USD"}],"profiles":` + list + "}"
		writeProfileFixture(t, dir, raw)
		s := NewService(opts)
		v := s.View()
		if v.Quota[FeatGameChat] != 42 || len(v.CustomPrices) != 1 || v.LANAssistant || v.ReadFiles != ReadFilesAlways {
			t.Fatal("全局配置受到影响")
		}
		if list == "null" || list == "[]" {
			if v.Active != "" || v.Profiles == nil || len(v.Profiles) != 0 || v.Provider.Preset != "" {
				t.Fatal("不应采用旧字段")
			}
			continue
		}
		if len(v.Profiles) != 32 || v.Active != "first" || v.Provider.Model != "a" || v.Profiles[1].Model != "b" || v.Profiles[31].ID != "p29" {
			t.Fatal("非法或重复 id 未被单独丢弃，或上限不正确")
		}
		if _, err := s.SaveProfile(ProfilePatch{Preset: strp("deepseek")}); err == nil {
			t.Fatal("超过 32 项仍能新建")
		}
		if _, err := s.SaveProfile(ProfilePatch{ID: "first", Model: strp("updated")}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProfileDowngrade(t *testing.T) {
	dir := t.TempDir()
	path := writeProfileFixture(t, dir, `{"preset":"deepseek","protocol":"openai","baseUrl":"https://api.deepseek.com","model":"old","quota":{"assistant":11}}`)
	keys := &memKeys{m: map[string]string{"ai.key": commitOldKey}}
	opts := Options{Dir: dir, Keys: keys, HTTP: (&noDial{}).client()}
	s := NewService(opts)
	if _, err := s.SaveProfile(ProfilePatch{Preset: strp("custom"), BaseURL: strp("https://other.example"), Model: strp("new"), Key: strp(commitNewKey), Activate: true}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(b, []byte(`"profiles"`)) {
		t.Fatal("未写入新格式")
	}
	var old struct {
		Preset         string            `json:"preset,omitempty"`
		Protocol       Protocol          `json:"protocol,omitempty"`
		BaseURL        string            `json:"baseUrl,omitempty"`
		Model          string            `json:"model,omitempty"`
		MaxOutput      int               `json:"maxOutput,omitempty"`
		Effort         string            `json:"effort,omitempty"`
		Auth           string            `json:"auth,omitempty"`
		Echo           string            `json:"echo,omitempty"`
		Eager          *bool             `json:"eager,omitempty"`
		Fallback       *bool             `json:"fallback,omitempty"`
		ToolCapability ToolCapability    `json:"toolCapability,omitempty"`
		ToolScope      string            `json:"toolScope,omitempty"`
		Quota          map[Feature]int64 `json:"quota,omitempty"`
	}
	if err := json.Unmarshal(b, &old); err != nil {
		t.Fatal(err)
	}
	if old.Preset != "" || old.Protocol != "" || old.BaseURL != "" || old.Model != "" {
		t.Fatal("旧版读到了服务商配置")
	}
	b, err = json.Marshal(old)
	if err != nil || string(b) != `{"quota":{"assistant":11}}` {
		t.Fatalf("旧版写回没有丢弃 profiles 或顶层存在服务商字段：%s", b)
	}
	writeProfileFixture(t, dir, string(b))
	if _, err := NewService(opts).Client(false); err == nil || keys.m["ai.key"] != commitOldKey {
		t.Fatal("降级后残留的 Key 不应匹配任何配置")
	}
}
