package catalog

import (
	"slices"
	"testing"

	"minedeck/internal/ai"
)

// 程序里建 AI 接入层时用的价格下载地址：自家下载镜像、gh-proxy.com、GitHub 直连。
// internal/web 的用例自己装配 AI 服务，不经过 NewAI，这里换了地址那边看不出来。
func TestNewAIPriceSources(t *testing.T) {
	newCatalog(t)
	o := aiOptions()
	if o.PriceURL != "" || o.Mirrors == nil {
		t.Fatalf("应按默认的价格文件地址、带上候选地址：%q，候选地址给没给 %v", o.PriceURL, o.Mirrors != nil)
	}
	const raw = "https://raw.githubusercontent.com/BerriAI/litellm/main/model_prices_and_context_window.json"
	want := []string{"https://dl.minedeck.cn/data/litellm/model_prices_and_context_window.json", "https://gh-proxy.com/" + raw, raw}
	if got := o.Mirrors(ai.PriceURL); !slices.Equal(got, want) {
		t.Errorf("价格文件的候选地址：\n有 %q\n应为 %q", got, want)
	}
}
