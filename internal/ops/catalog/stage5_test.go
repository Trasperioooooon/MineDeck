package catalog

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/ops"
)

func TestGlobalFrpsConfigOps(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI 测试仅在 Windows 上运行")
	}
	reg, _ := newCatalog(t)
	ctx := context.Background()
	local := ops.Caller{Source: ops.SrcUI, Local: true}
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.9"}

	// 初始状态：config 里带 frpsAddr="", frpsPort=0, frpsTokenSet=false
	v, err := reg.Do(ctx, local, "app.info", nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(v)
	if !strings.Contains(string(raw), `"frpsAddr":""`) || !strings.Contains(string(raw), `"frpsPort":0`) || !strings.Contains(string(raw), `"frpsTokenSet":false`) {
		t.Fatalf("app.info 缺少初始 frps 字段：%s", raw)
	}

	// 局域网不得修改自建 frps 设置
	for _, body := range []string{
		`{"frpsAddr":"frp.example.com","frpsPort":7000}`,
		`{"frpsToken":"secret"}`,
		`{"frpsTokenClear":true}`,
	} {
		if _, err := reg.Do(ctx, lan, "app.config.set", ops.Args(body)); err == nil || ops.CodeOf(err) != 403 {
			t.Fatalf("局域网调用 %s 应回 403，实际：%v", body, err)
		}
	}

	// 本机设置地址、端口与认证令牌
	res, err := reg.Do(ctx, local, "app.config.set", ops.Args(`{"frpsAddr":"[frp.example.com]","frpsPort":7000,"frpsToken":"my-secret-tok"}`))
	if err != nil {
		t.Fatalf("设置全局 frps 失败：%v", err)
	}
	b, _ := json.Marshal(res)
	if !strings.Contains(string(b), `"frpsAddr":"frp.example.com"`) || !strings.Contains(string(b), `"frpsPort":7000`) || !strings.Contains(string(b), `"frpsTokenSet":true`) {
		t.Fatalf("设置后回包不对：%s", b)
	}
	if strings.Contains(string(b), "my-secret-tok") {
		t.Fatalf("响应里不得出现令牌明文：%s", b)
	}
	if app.FrpsToken() != "my-secret-tok" {
		t.Fatalf("secrets.json 未保存令牌：%q", app.FrpsToken())
	}

	// frpsToken 传空串表示不修改令牌（与 cfApiKey 不同）
	if _, err := reg.Do(ctx, local, "app.config.set", ops.Args(`{"frpsAddr":"frp2.example.com","frpsPort":7001,"frpsToken":""}`)); err != nil {
		t.Fatalf("传空 frpsToken 修改地址失败：%v", err)
	}
	if app.FrpsToken() != "my-secret-tok" {
		t.Fatalf("frpsToken 传空串不应清除已保存令牌：%q", app.FrpsToken())
	}

	// frpsTokenClear=true 清除令牌
	res, err = reg.Do(ctx, local, "app.config.set", ops.Args(`{"frpsTokenClear":true}`))
	if err != nil {
		t.Fatalf("清除 frpsToken 失败：%v", err)
	}
	b, _ = json.Marshal(res)
	if !strings.Contains(string(b), `"frpsTokenSet":false`) || app.FrpsToken() != "" {
		t.Fatalf("清除后令牌应为空：%s token=%q", b, app.FrpsToken())
	}

	// 校验非法地址、端口、同时传清除与新令牌
	for _, bad := range []string{
		`{"frpsAddr":"https://frp.example.com","frpsPort":7000}`,
		`{"frpsAddr":"frp.example.com","frpsPort":70000}`,
		`{"frpsAddr":"frp.example.com","frpsPort":0}`,
		`{"frpsToken":"new","frpsTokenClear":true}`,
	} {
		if _, err := reg.Do(ctx, local, "app.config.set", ops.Args(bad)); err == nil {
			t.Errorf("非法参数 %s 应报错", bad)
		}
	}

	// 清空地址顺带清零端口
	res, err = reg.Do(ctx, local, "app.config.set", ops.Args(`{"frpsAddr":""}`))
	if err != nil {
		t.Fatalf("清空 frpsAddr 失败：%v", err)
	}
	if c := app.GetConfig(); c.FrpsAddr != "" || c.FrpsPort != 0 {
		t.Fatalf("清空后应归零：%+v", c)
	}
}
