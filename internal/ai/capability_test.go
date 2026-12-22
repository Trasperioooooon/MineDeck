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
			if err := saveActiveProfile(s, ProfilePatch{Preset: strp(CustomID), BaseURL: strp(f.srv.URL), Model: strp("m"), Key: &key}); err != nil {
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
		edit ProfilePatch
	}{
		{"服务商", ProfilePatch{Preset: strp("ollama"), BaseURL: strp("https://example.invalid/v1"), Model: strp("m")}},
		{"地址", ProfilePatch{BaseURL: strp("https://example.invalid/other")}},
		{"协议", ProfilePatch{Protocol: (*Protocol)(strp("anthropic"))}},
		{"模型", ProfilePatch{Model: strp("n")}},
		{"停用", ProfilePatch{Preset: strp("")}},
		{"思考回传", ProfilePatch{Echo: strp("on")}},
		{"鉴权方式", ProfilePatch{Auth: strp("bearer")}},
		{"换 Key", ProfilePatch{Key: strp("另一把")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := Options{Dir: t.TempDir(), HTTP: (&noDial{}).client(), Keys: &memKeys{m: map[string]string{}}}
			s := NewService(opts)
			start := ProfilePatch{Preset: strp(CustomID), Protocol: (*Protocol)(strp("openai")), BaseURL: strp("https://example.invalid/v1"), Model: strp("m")}
			if err := saveActiveProfile(s, start); err != nil {
				t.Fatal(err)
			}
			target := s.Current()
			if err := s.NoteUnsupported(target); err != nil {
				t.Fatal(err)
			}
			if err := saveActiveProfile(s, ProfilePatch{Effort: strp("low")}); err != nil || s.Current().ToolCapability != ToolsNone {
				t.Fatalf("无关设置不应清除结论：%v", err)
			}
			if err := saveActiveProfile(s, tc.edit); err != nil {
				t.Fatal(err)
			}
			if s.snapshot().ToolCapability != ToolsUnknown || NewService(opts).snapshot().ToolCapability != ToolsUnknown {
				t.Fatal("切换配置后内存和磁盘上的结论均应失效")
			}
			if err := saveActiveProfile(s, start); err != nil {
				t.Fatal(err)
			}
			if err := s.NoteUnsupported(target); err != nil || s.Current().ToolCapability != ToolsUnknown {
				t.Fatalf("切换后又切回，迟到的结论也不能生效：%v", err)
			}
		})
	}
}

// 聊天时偶然被拒过一次（中转临时没有能用工具的上游）记成了不支持：点「测试连接」带着工具测通了，
// 哪怕模型没去调用，也不再按不支持算；测出过能用的，这样一次不改结论。
func TestProbeClearsStaleUnsupported(t *testing.T) {
	for before, want := range map[ToolCapability]ToolCapability{ToolsNone: ToolsUnknown, ToolsMulti: ToolsMulti, ToolsSingle: ToolsSingle} {
		t.Run(string(before), func(t *testing.T) {
			f := newFake(t, func(_ int, _ recorded, w http.ResponseWriter) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"好的\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			})
			opts := Options{Dir: t.TempDir(), HTTP: f.srv.Client(), Keys: &memKeys{m: map[string]string{}}}
			s := NewService(opts)
			if err := saveActiveProfile(s, ProfilePatch{Preset: strp(CustomID), BaseURL: strp(f.srv.URL), Model: strp("m"), Key: strp("k")}); err != nil {
				t.Fatal(err)
			}
			if err := s.saveCapability(s.Current(), before, false, nil, nil); err != nil {
				t.Fatal(err)
			}
			if r, err := s.Test(t.Context()); err != nil || !r.OK || r.Tools != "unknown" {
				t.Fatalf("应测通、工具能力未确认：%+v %v", r, err)
			}
			if got := NewService(opts).Current().ToolCapability; got != want {
				t.Fatalf("原来是 %q，测通以后应是 %q，得到 %q", before, want, got)
			}
		})
	}
}

// 「这个模型不认 reasoning_content」也是旧配置试出来的：换了 Key 就重新试，只改思考档不清。
func TestNewKeyForgetsNoEcho(t *testing.T) {
	s := NewService(Options{Dir: t.TempDir(), HTTP: (&noDial{}).client(), Keys: &memKeys{m: map[string]string{}}})
	if err := saveActiveProfile(s, ProfilePatch{Preset: strp(CustomID), BaseURL: strp("https://example.invalid/v1"), Model: strp("m"), Key: strp("旧的")}); err != nil {
		t.Fatal(err)
	}
	dropped := func() bool { st, key := s.current(); return s.config(st, key, true).DropReasoning }
	st, key := s.current()
	s.config(st, key, true).OnDropReasoning()
	if err := saveActiveProfile(s, ProfilePatch{Effort: strp("low")}); err != nil || !dropped() {
		t.Fatalf("只改思考档不用重新试：%v", err)
	}
	if err := saveActiveProfile(s, ProfilePatch{Key: strp("新的")}); err != nil || dropped() {
		t.Fatalf("换了 Key 应重新试：%v", err)
	}
}

func TestExplicitToolsUnsupported(t *testing.T) {
	for _, msg := range []string{"does not support tools", "Tools are not supported", "unsupported parameter: 'tools'", "模型不支持工具调用", "function calling is not supported"} {
		if !ToolsUnsupported(fmt.Errorf("服务商：%w", &APIError{Status: 400, Message: msg})) {
			t.Errorf("应识别：%s", msg)
		}
	}
	for _, msg := range []string{"invalid tools schema", "unsupported parameter: tools[0].name", "tool_calls must be followed by tool messages", "tool_choice is not supported", "parallel_tool_calls is not supported", "too many tools", "reasoning_content is required for tool calls"} {
		if ToolsUnsupported(&APIError{Status: 400, Message: msg}) {
			t.Errorf("不应降档：%s", msg)
		}
	}
}
