package tunnel

import (
	"strings"
	"testing"
)

func TestCustomFrpcErrorSummary(t *testing.T) {
	for _, tc := range []struct {
		line, want, detail string
		online             bool
	}{
		{lineLostFrps, "连接或登录自建 frps 失败", "dial tcp: refused", false},
		{"\x1b[33m2026-12-21 19:30:24.951 [W] [client/service.go:298] login to server failed: i/o timeout\x1b[0m", "连接或登录自建 frps 失败", "i/o timeout", false},
		{"login to the server failed: connection refused", "连接或登录自建 frps 失败", "connection refused", false},
		{"[mc] start error: port unavailable", "自建 frps 映射启动失败", "port unavailable", false},
		{lineLocalDown, "自建 frps 映射无法连接本机", "connect to local service", true},
	} {
		m, tun := newBareTunnel(t, "custom")
		rs := &runState{online: true}
		m.handleLine(tun, rs, tc.line)
		got := m.lastError(tun.ID)
		if !strings.HasPrefix(got, tc.want+"：") || !strings.Contains(got, tc.detail) || strings.Contains(got, "\x1b") || rs.online != tc.online {
			t.Errorf("输出 %q，期望 %q 和 %q，收到 %q，在线 %v", tc.line, tc.want, tc.detail, got, rs.online)
		}
	}
	for _, provider := range []string{"openfrp", "natfrp"} {
		m, tun := newBareTunnel(t, provider)
		m.handleLine(tun, &runState{}, lineLostFrps)
		if got := m.lastError(tun.ID); got != frpcReason(lineLostFrps) {
			t.Errorf("平台隧道误加自建提示 %q", got)
		}
	}
}

func TestCustomFrpcErrorKeepsConsoleAndMasksDetail(t *testing.T) {
	m, tun := newBareTunnel(t, "custom")
	const value = "example-placeholder"
	line := "login to server failed: invalid token " + value
	con := m.Console(tun.ID)
	m.pumpOutput(tun, &runState{}, con, strings.NewReader(line), credMasker(value))
	redacted := strings.ReplaceAll(line, value, "***")
	if got := m.lastError(tun.ID); got != "连接或登录自建 frps 失败："+redacted {
		t.Errorf("卡片没有保留结论和脱敏原文 %q", got)
	}
	if got := strings.Join(con.Lines(), "\n"); got != redacted {
		t.Errorf("控制台应只保留脱敏原文 %q", got)
	}
}
