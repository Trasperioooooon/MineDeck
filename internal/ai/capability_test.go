package ai

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestCapabilityProbeAndPersistence(t *testing.T) {
	for _, want := range []ToolCapability{ToolsMulti, ToolsSingle, ToolsNone, ToolsUnknown} {
		t.Run(string(want), func(t *testing.T) {
			f := newFake(t, func(n int, _ recorded, w http.ResponseWriter) {
				if n == 0 && want == ToolsNone {
					w.WriteHeader(400)
					fmt.Fprint(w, `{"error":{"message":"This model does not support tools"}}`)
					return
				}
				if n == 1 && want == ToolsSingle {
					w.WriteHeader(400)
					fmt.Fprint(w, `{"error":{"message":"tool_calls must be followed by tool messages"}}`)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if n == 0 && (want == ToolsMulti || want == ToolsSingle) {
					fmt.Fprintln(w, `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"ping","type":"function","function":{"name":"minedeck_ping","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`)
				} else {
					fmt.Fprintln(w, `data: {"choices":[{"index":0,"delta":{"content":"测试回复不落盘"},"finish_reason":"stop"}]}`)
				}
				fmt.Fprint(w, "\ndata: [DONE]\n\n")
			})
			opts := Options{Dir: t.TempDir(), HTTP: f.srv.Client(), Keys: &memKeys{m: map[string]string{}}}
			s := NewService(opts)
			key := strings.Repeat("a", 23)
			if err := s.SetProvider(ProviderPatch{Preset: strp(CustomID), BaseURL: strp(f.srv.URL), Model: strp("m"), Key: &key}); err != nil {
				t.Fatal(err)
			}
			rev := s.View().Provider.Rev
			r, err := s.Test(t.Context())
			if err != nil || r.ToolCapability != want || r.OK != (want != ToolsSingle) {
				t.Fatalf("测试结论应为 %q：%+v %v", want, r, err)
			}
			reloaded := NewService(opts)
			if reloaded.Current().ToolCapability != want || reloaded.View().Provider.Rev != rev {
				t.Fatalf("重启应保留能力，不能影响保存冲突检查：%q", want)
			}
			b, err := os.ReadFile(s.settingsPath())
			if err != nil || containsAny(string(b), []string{key, "minedeck_ping", "测试回复不落盘", "tool_calls", "does not support"}) {
				t.Fatal("不应将密钥、请求或服务商回复存入设置")
			}
		})
	}
}

func TestCapabilityInvalidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit ProviderPatch
	}{
		{"服务商", ProviderPatch{Preset: strp("ollama"), BaseURL: strp("https://example.invalid/v1"), Model: strp("m")}},
		{"地址", ProviderPatch{BaseURL: strp("https://example.invalid/other")}},
		{"协议", ProviderPatch{Protocol: (*Protocol)(strp("anthropic"))}},
		{"模型", ProviderPatch{Model: strp("n")}},
		{"停用", ProviderPatch{Preset: strp("")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := Options{Dir: t.TempDir(), HTTP: (&noDial{}).client(), Keys: &memKeys{m: map[string]string{}}}
			s := NewService(opts)
			start := ProviderPatch{Preset: strp(CustomID), Protocol: (*Protocol)(strp("openai")), BaseURL: strp("https://example.invalid/v1"), Model: strp("m")}
			if err := s.SetProvider(start); err != nil {
				t.Fatal(err)
			}
			target := s.Current()
			if err := s.NoteUnsupported(target); err != nil {
				t.Fatal(err)
			}
			if err := s.SetProvider(ProviderPatch{Echo: strp("off")}); err != nil || s.Current().ToolCapability != ToolsNone {
				t.Fatalf("无关设置不应清除结论：%v", err)
			}
			if err := s.SetProvider(tc.edit); err != nil {
				t.Fatal(err)
			}
			if s.snapshot().ToolCapability != ToolsUnknown || NewService(opts).snapshot().ToolCapability != ToolsUnknown {
				t.Fatal("切换配置后内存和磁盘上的结论均应失效")
			}
			if err := s.SetProvider(start); err != nil {
				t.Fatal(err)
			}
			if err := s.NoteUnsupported(target); err != nil || s.Current().ToolCapability != ToolsUnknown {
				t.Fatalf("切换后又切回，迟到的结论也不能生效：%v", err)
			}
		})
	}
}

func TestExplicitToolsUnsupported(t *testing.T) {
	for _, msg := range []string{"does not support tools", "Tools are not supported", "unsupported parameter: 'tools'", "模型不支持工具调用", "function calling is not supported"} {
		if !ToolsUnsupported(fmt.Errorf("服务商：%w", &APIError{Status: 400, Message: msg})) {
			t.Errorf("应识别：%s", msg)
		}
	}
	for _, msg := range []string{"invalid tools schema", "unsupported parameter: tools[0].name", "tool_calls must be followed by tool messages", "tool_choice is not supported", "too many tools", "reasoning_content is required for tool calls"} {
		if ToolsUnsupported(&APIError{Status: 400, Message: msg}) {
			t.Errorf("不应降档：%s", msg)
		}
	}
}
