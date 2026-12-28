package main

import (
	"runtime"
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

func TestUnknownSubcommand(t *testing.T) {
	for _, args := range [][]string{{"urll"}, {"--datadir", t.TempDir(), "urll"}, {"-datadir=dir", "urll", "--help"}} {
		handled, code, out, stderr := runSubcmdWithAllIO(t, "", args...)
		if runtime.GOOS != "linux" { // 可能是拖到程序图标上的文件
			if handled || stderr != "" {
				t.Fatalf("窗口版应照常打开 %v：%v %d %q", args, handled, code, stderr)
			}
			continue
		}
		if !handled || code != 2 || out != "" || !strings.Contains(stderr, "未知子命令") || !strings.Contains(stderr, "urll") {
			t.Fatalf("%v 不能回退到启动：%v %d %q %q", args, handled, code, out, stderr)
		}
	}
	for _, args := range [][]string{nil, {"--datadir", "dir"}, {"-port", "29873"}, {"-nogui"}, {"-mcp"}} {
		if handled, _ := maybeRunSubcommand(args); handled {
			t.Errorf("应保留普通启动选项 %v", args)
		}
	}
}
