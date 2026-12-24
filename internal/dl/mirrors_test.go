package dl

import (
	"slices"
	"testing"
)

// 候选地址的先后：自家下载镜像、gh-proxy.com、GitHub 直连。没有自家镜像那一份的只有后两条。
func TestMirrorCandidateOrder(t *testing.T) {
	const (
		frp = "https://github.com/fatedier/frp/releases/download/v0.61.1/frp_0.61.1_windows_amd64.zip"
		raw = "https://raw.githubusercontent.com/BerriAI/litellm/main/model_prices_and_context_window.json"
	)
	for _, tc := range []struct {
		name      string
		got, want []string
	}{
		{"只有 GitHub 的", GHMirrors(frp), []string{"https://gh-proxy.com/" + frp, frp}},
		{"frp 的包", SiteMirrors("frp/v0.61.1/frp_0.61.1_windows_amd64.zip", frp), []string{
			"https://dl.minedeck.cn/frp/v0.61.1/frp_0.61.1_windows_amd64.zip", "https://gh-proxy.com/" + frp, frp}},
		{"AI 价格数据", PriceMirrors(raw), []string{
			"https://dl.minedeck.cn/data/litellm/model_prices_and_context_window.json", "https://gh-proxy.com/" + raw, raw}},
	} {
		if !slices.Equal(tc.got, tc.want) {
			t.Errorf("%s 的候选地址：\n有 %q\n应为 %q", tc.name, tc.got, tc.want)
		}
	}
}
