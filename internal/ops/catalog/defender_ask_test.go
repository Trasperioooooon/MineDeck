package catalog

import (
	"context"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/ops"
)

// 首次引导的排除项那一页走过没有（config.defenderAsk）：新用户同意协议的那一次和 onboarded、tosAccepted 一起写 pending，
// 离开那一页写 done。只收这两种；同协议一样只在本机改得了，局域网带着它整次拒绝、配置不动。
func TestDefenderAskConfigKey(t *testing.T) {
	reg, _ := newCatalog(t)
	ctx := context.Background()
	local := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.9"}

	// 新用户同意协议的那一次：和协议同一次写进去
	res, err := reg.Do(ctx, local, "app.config.set", ops.ArgsOf(map[string]any{"onboarded": true, "tosAccepted": true, "defenderAsk": app.DefenderAskPending}))
	if err != nil {
		t.Fatalf("同意协议时写 defenderAsk：%v", err)
	}
	if cfg := res.(app.Config); cfg.DefenderAsk != app.DefenderAskPending || !cfg.TosAccepted {
		t.Fatalf("回的配置里应是 pending：%+v", cfg)
	}

	// 局域网带着它：403，配置不动
	if _, err := reg.Do(ctx, lan, "app.config.set", ops.ArgsOf(map[string]any{"defenderAsk": app.DefenderAskDone})); ops.CodeOf(err) != 403 || err == nil || err.Error() != localOnlyWantFor("安全中心排除项设置仅支持在本机修改", "Linux 无界面服务端模式不支持「Windows 安全中心排除项」") {
		t.Fatalf("局域网改 defenderAsk 应返回 403，实际 %v", err)
	}
	// 别的值：拒绝，配置不动
	if _, err := reg.Do(ctx, local, "app.config.set", ops.ArgsOf(map[string]any{"defenderAsk": "skip"})); err == nil || !strings.Contains(err.Error(), "defenderAsk") {
		t.Fatalf("defenderAsk 只收 pending / done，实际 %v", err)
	}
	if got := app.GetConfig().DefenderAsk; got != app.DefenderAskPending {
		t.Fatalf("被拒以后应仍是 pending，实际 %q", got)
	}

	// 改别的设置不碰它
	if _, err := reg.Do(ctx, local, "app.config.set", ops.ArgsOf(map[string]any{"chromeColor": "#112233"})); err != nil {
		t.Fatal(err)
	}
	if got := app.GetConfig().DefenderAsk; got != app.DefenderAskPending {
		t.Fatalf("改别的设置以后应仍是 pending，实际 %q", got)
	}

	// 离开那一页：done
	if _, err := reg.Do(ctx, local, "app.config.set", ops.ArgsOf(map[string]any{"defenderAsk": app.DefenderAskDone})); err != nil {
		t.Fatal(err)
	}
	if got := app.GetConfig().DefenderAsk; got != app.DefenderAskDone {
		t.Fatalf("离开那一页以后应是 done，实际 %q", got)
	}
}
