package mcp

import (
	"context"
	"strings"
	"testing"

	"minedeck/internal/ops"
)

// 提案的改动清单里会读出改之前的值：密钥类的键（server.properties 的 rcon.password）不经确认就回给外部 AI，要遮住。
func TestProposalHidesSecretValues(t *testing.T) {
	f := newFixture(t)
	f.on()
	f.reg.Register(&ops.Op{Name: "test.props", Title: "改配置", Level: ops.Write,
		Run: func(context.Context, ops.Caller, ops.Args) (any, error) { return "ok", nil },
		Preview: func(context.Context, ops.Caller, ops.Args) (*ops.Plan, error) {
			return &ops.Plan{Summary: "修改 server.properties", Changes: []ops.Change{
				{What: "rcon.password", Before: "mcAdmin2026", After: "newPass77"},
				{What: "management-server-secret", After: "short-secret"},
				{What: "max-players", Before: "20", After: "10"},
			}}, nil
		}})
	_, sid := f.initialize("2025-06-18", "测试客户端")
	text, failed := f.call(sid, "test_props", nil).text()
	if failed || !strings.Contains(text, "rcon.password 从 *** 改成 ***") || !strings.Contains(text, "max-players 从 20 改成 10") {
		t.Errorf("密钥类的值应遮住，其余照常写明：%s", text)
	}
	for _, leak := range []string{"mcAdmin2026", "newPass77", "short-secret"} {
		if strings.Contains(text, leak) {
			t.Errorf("没有确认就把密钥交给了外部 AI：%s", leak)
		}
	}
	if p := f.svc.Pending(); len(p) != 1 || p[0].Plan.Changes[0].Before != "mcAdmin2026" {
		t.Error("给人看的确认卡片照旧显示原值")
	}
}
