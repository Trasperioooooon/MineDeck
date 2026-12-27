package main

import (
	"strings"
	"testing"
)

func TestSubcommandHelp(t *testing.T) {
	for _, cmd := range []string{"setup", "passwd", "auth-unban", "url", "token-reset", "tls-regen", "tls-fingerprint", "config", "tos"} {
		for _, arg := range []string{"--help", "-h"} {
			t.Run(cmd+arg, func(t *testing.T) {
				handled, code, out, stderr := runSubcmdWithAllIO(t, "", cmd, arg)
				if !handled || code != 0 || stderr != "" || !strings.Contains(out, "用法") || !strings.Contains(out, "minedeck "+cmd) || strings.Contains(out, "Usage of") || strings.Contains(out, "default ") {
					t.Fatalf("请求帮助应只显示中文用法并正常退出：%v %d %q %q", handled, code, out, stderr)
				}
				if cmd == "config" && (!strings.Contains(out, "--listen-mode") || !strings.Contains(out, "--local-port") || !strings.Contains(out, "监听模式")) {
					t.Errorf("缺少选项说明：%s", out)
				}
			})
		}
	}
}
