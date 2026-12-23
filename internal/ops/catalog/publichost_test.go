package catalog

import (
	"context"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/ops"
)

// publicHost（玩家直连本服务器时用的公网地址，仅用于显示）：本机与远程管理员能改、普通局域网 403、
// 坏值（带端口、带协议、带路径、中间有空格）400，app.info 下发的 config 里读得到，空串清掉。
func TestPublicHostConfigKey(t *testing.T) {
	reg, _ := newCatalog(t)
	ctx := context.Background()
	local := ops.Caller{Source: ops.SrcUI, Actor: "本机", Local: true}
	remoteAdmin := ops.Caller{Source: ops.SrcLAN, Actor: "远程管理员", SessionID: "s-rem", RemoteAdmin: true}
	lan := ops.Caller{Source: ops.SrcLAN, Actor: "192.168.1.9"}

	// 本机能设：首尾空白按 NormServerAddr 的规矩去掉，回包里就是规范化后的地址
	res, err := reg.Do(ctx, local, "app.config.set", ops.ArgsOf(map[string]any{"publicHost": "  mc.example.com  "}))
	if err != nil {
		t.Fatalf("本机设置 publicHost：%v", err)
	}
	if cfg := res.(app.Config); cfg.PublicHost != "mc.example.com" {
		t.Fatalf("回的配置里应是规范化后的地址，实际 %q", cfg.PublicHost)
	}

	// app.info 下发的 config 里读得到
	v, err := reg.Do(ctx, local, "app.info", nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg := v.(map[string]any)["config"].(app.Config); cfg.PublicHost != "mc.example.com" {
		t.Fatalf("app.info 的 config 里读不到 publicHost，实际 %q", cfg.PublicHost)
	}

	// IPv6 方括号按 NormServerAddr 的规矩去掉
	if _, err := reg.Do(ctx, local, "app.config.set", ops.ArgsOf(map[string]any{"publicHost": "[2001:db8::1]"})); err != nil {
		t.Fatalf("设置 IPv6 publicHost：%v", err)
	}
	if got := app.GetConfig().PublicHost; got != "2001:db8::1" {
		t.Fatalf("IPv6 方括号应去掉，实际 %q", got)
	}

	// 远程管理员能设（门槛同 frpsAddr 那几项）
	if _, err := reg.Do(ctx, remoteAdmin, "app.config.set", ops.ArgsOf(map[string]any{"publicHost": "mc2.example.com"})); err != nil {
		t.Fatalf("远程管理员设置 publicHost：%v", err)
	}
	if got := app.GetConfig().PublicHost; got != "mc2.example.com" {
		t.Fatalf("远程管理员设置后应是 mc2.example.com，实际 %q", got)
	}

	// 普通局域网 403，配置不动
	if _, err := reg.Do(ctx, lan, "app.config.set", ops.ArgsOf(map[string]any{"publicHost": "evil.example.com"})); ops.CodeOf(err) != 403 {
		t.Fatalf("普通局域网改 publicHost 应回 403，实际 %v", err)
	}
	if got := app.GetConfig().PublicHost; got != "mc2.example.com" {
		t.Fatalf("被拒以后应仍是 mc2.example.com，实际 %q", got)
	}

	// 坏值 400：带端口、带协议、带路径、中间有空格
	for _, bad := range []string{"mc.example.com:25565", "http://mc.example.com", "mc.example.com/x", "mc .example.com"} {
		if _, err := reg.Do(ctx, local, "app.config.set", ops.ArgsOf(map[string]any{"publicHost": bad})); ops.CodeOf(err) != 400 {
			t.Errorf("坏值 %q 应回 400，实际 %v", bad, err)
		}
	}
	if got := app.GetConfig().PublicHost; got != "mc2.example.com" {
		t.Fatalf("坏值被拒以后应仍是 mc2.example.com，实际 %q", got)
	}

	// 空串清掉
	res, err = reg.Do(ctx, local, "app.config.set", ops.ArgsOf(map[string]any{"publicHost": ""}))
	if err != nil {
		t.Fatalf("清除 publicHost：%v", err)
	}
	if cfg := res.(app.Config); cfg.PublicHost != "" {
		t.Fatalf("清除后回包里应为空，实际 %q", cfg.PublicHost)
	}
	if got := app.GetConfig().PublicHost; got != "" {
		t.Fatalf("清除后应为空，实际 %q", got)
	}
}
