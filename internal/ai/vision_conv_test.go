package ai

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParsePricesVisionAndServiceSupportsVision(t *testing.T) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(samplePrices(t), &top); err != nil {
		t.Fatal(err)
	}
	top["openai/vision-yes"] = json.RawMessage(`{"mode":"chat","litellm_provider":"openai","input_cost_per_token":1e-6,"output_cost_per_token":2e-6,"supports_vision":true}`)
	top["openai/vision-no"] = json.RawMessage(`{"mode":"chat","litellm_provider":"openai","input_cost_per_token":1e-6,"output_cost_per_token":2e-6,"supports_vision":false}`)
	top["openai/vision-omit"] = json.RawMessage(`{"mode":"chat","litellm_provider":"openai","input_cost_per_token":1e-6,"output_cost_per_token":2e-6}`)
	raw, err := json.Marshal(top)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := ParsePrices(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p := ps["openai/vision-yes"]; p.Vision == nil || !*p.Vision {
		t.Fatalf("vision-yes 应为 true：%+v", p.Vision)
	}
	if p := ps["openai/vision-no"]; p.Vision == nil || *p.Vision {
		t.Fatalf("vision-no 应为 false：%+v", p.Vision)
	}
	if p := ps["openai/vision-omit"]; p.Vision != nil {
		t.Fatalf("vision-omit 应为 nil：%+v", p.Vision)
	}

	dir := t.TempDir()
	svc := NewService(Options{Dir: dir, Now: time.Now})
	svc.prices = newPriceBook(filepath.Join(dir, "prices.json"), nil, nil, time.Now)
	svc.prices.entries, svc.prices.loaded = ps, true

	// 未配置时默认支持
	if !svc.SupportsVision() {
		t.Error("未配置 AI 时 SupportsVision 应默认 true")
	}

	setModel := func(preset, model string) {
		svc.mu.Lock()
		svc.st.Preset = preset
		svc.st.Model = model
		svc.mu.Unlock()
	}

	setModel("openai", "vision-no")
	if svc.SupportsVision() {
		t.Error("supports_vision=false 时 SupportsVision 应返回 false")
	}
	setModel("openai", "vision-yes")
	if !svc.SupportsVision() {
		t.Error("supports_vision=true 时 SupportsVision 应返回 true")
	}
	setModel("openai", "vision-omit")
	if !svc.SupportsVision() {
		t.Error("未标 supports_vision 时应默认 true")
	}
	setModel("openai", "brand-new-model-not-in-book")
	if !svc.SupportsVision() {
		t.Error("价格本里查不到的新模型应默认 true")
	}
	setModel("ollama", "qwen3:8b")
	if !svc.SupportsVision() {
		t.Error("本机模型应默认 true")
	}
}

func TestConversationAddUserMessageMultimodal(t *testing.T) {
	img := ImageInput{MediaType: "image/png", Data: []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}}

	// OpenAI 兼容协议：纯文本仍为字符串，带图片为多模态内容数组
	cOpen, err := newConversation(OpenAI, "sys", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := cOpen.AddUserMessage("", nil); err == nil {
		t.Fatal("纯空消息应报错")
	}
	if err := cOpen.AddUserMessage("看看截图", []ImageInput{img}); err != nil {
		t.Fatal(err)
	}
	raw := string(cOpen.msgs[0])
	if !strings.Contains(raw, `"type":"image_url"`) || !strings.Contains(raw, `data:image/png;base64,`) || !strings.Contains(raw, `"text":"看看截图"`) {
		t.Fatalf("OpenAI 多模态编码不对：%s", raw)
	}
	// 保存并读回，逐字节相同
	var buf bytes.Buffer
	if err := cOpen.Save(&buf); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadConversation(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(loaded.msgs[0], cOpen.msgs[0]) {
		t.Fatalf("读回的多模态消息字节不一致：\n%s\n%s", loaded.msgs[0], cOpen.msgs[0])
	}
	if !loaded.UndoUser() || loaded.Len() != 0 {
		t.Fatalf("UndoUser 应撤回多模态消息：len=%d", loaded.Len())
	}

	// Anthropic 协议：image 块 + 无文字时不附加空 text 块
	cCla, err := newConversation(Anthropic, "sys", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := cCla.AddUserMessage("", []ImageInput{img}); err != nil {
		t.Fatal(err)
	}
	claRaw := string(cCla.msgs[0])
	if !strings.Contains(claRaw, `"type":"image"`) || !strings.Contains(claRaw, `"media_type":"image/png"`) || strings.Contains(claRaw, `"type":"text"`) {
		t.Fatalf("Anthropic 纯图编码不对：%s", claRaw)
	}
}
