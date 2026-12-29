package diag

import (
	"strings"
	"testing"
)

func TestForgeClientClassDoesNotProveClientOnly(t *testing.T) {
	for _, name := range []string{"client-only@forge-1.20.1.log", "client-only@neoforge-1.21.1.log"} {
		t.Run(name, func(t *testing.T) {
			f := find(Analyze(input(t, "testdata/positive/"+name)), "client-only")
			if f == nil || len(f.Files) == 0 || len(f.Evidence) == 0 || !strings.Contains(f.Summary, "net.minecraft.client.") {
				t.Fatalf("应保留文件名和客户端类的定位依据：%+v", f)
			}
			if strings.Contains(f.Title, "客户端模组") || strings.Contains(f.Summary, "只能装在客户端") || len(f.Fixes) < 2 || !strings.Contains(f.Fixes[0], "更换为能在服务端运行的版本") || !strings.Contains(f.Fixes[1], "不要直接禁用") {
				t.Fatalf("日志不能证明整个模组只给客户端用：%+v", f)
			}
		})
	}
}
