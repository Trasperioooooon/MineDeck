package catalog

import (
	"context"
	"slices"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/ops"
)

// 全局「开机自动启动」只在本机改得了（作者 12-09 定，#47）：局域网带着 autoStart 整次 403、注册表不碰、同一次里别的键也不改；
// 本机照常写（测试里换掉写注册表的那一下）；AI 本来就调不到（仅人工）。
func TestConfigAutoStartLocalOnly(t *testing.T) {
	reg, _ := newCatalog(t)
	ctx := context.Background()
	var calls []bool
	old := setAutoStart
	setAutoStart = func(on bool) error { calls = append(calls, on); return nil }
	t.Cleanup(func() { setAutoStart = old })
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.9"}
	local := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}

	_, err := reg.Do(ctx, lan, "app.config.set", ops.Args(`{"autoStart":true,"minimizeToTray":true}`))
	if ops.CodeOf(err) != 403 || err == nil || err.Error() != localOnlyWantFor("开机自动启动仅支持在本机修改", "Linux 无界面服务端模式不支持「开机自动启动」") {
		t.Fatalf("局域网改开机自动启动应 403：%v", err)
	}
	if len(calls) != 0 {
		t.Fatalf("局域网被拒时不该碰注册表：%v", calls)
	}
	if app.GetConfig().MinimizeToTray {
		t.Fatal("整次拒绝：同一次里的别的键也不该改")
	}
	// 局域网不带这个键的照旧能改别的
	if _, err := reg.Do(ctx, lan, "app.config.set", ops.Args(`{"minimizeToTray":true}`)); err != nil {
		t.Fatalf("局域网改别的键不受影响：%v", err)
	}
	// 本机照常写
	if _, err := reg.Do(ctx, local, "app.config.set", ops.Args(`{"autoStart":true}`)); err != nil {
		t.Fatalf("本机应能开：%v", err)
	}
	if !slices.Equal(calls, []bool{true}) {
		t.Fatalf("本机开启应写一次注册表：%v", calls)
	}
	// AI 调不到（仅人工）
	asst := ops.Caller{Source: ops.SrcAssistant, Actor: "本机", Session: "s1", Local: true}
	if _, err := reg.Do(ctx, asst, "app.config.set", ops.Args(`{"autoStart":false}`)); ops.CodeOf(err) != 403 {
		t.Fatalf("AI 改开机自动启动应 403：%v", err)
	}
}
