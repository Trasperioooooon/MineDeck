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
			if f.Title != "模组在服务端用到了客户端的类" || !strings.HasPrefix(f.Summary, f.Files[0]+" ") || strings.Contains(f.Summary, "只能装在客户端") {
				t.Fatalf("不能由客户端类推断模组只给客户端用：%+v", f)
			}
			if len(f.Fixes) != 2 || !strings.Contains(f.Fixes[0], "更换为能在服务端运行的版本") || !strings.Contains(f.Fixes[1], "不要直接禁用") {
				t.Fatalf("已定位文件，只应给出更换版本和谨慎禁用两项建议：%+v", f.Fixes)
			}
		})
	}
}

// 运行过程中，模组首次使用某个客户端类也可能触发相同错误。
func TestForgeClientClassAfterStartup(t *testing.T) {
	for _, core := range []string{"forge", "neoforge"} {
		in := Input{Core: core, Lines: []string{
			`[Server thread/INFO]: Done (5.0s)! For help, type "help"`,
			"java.lang.RuntimeException: Attempted to load class net/minecraft/client/Minecraft for invalid dist DEDICATED_SERVER",
			"\tat example.SharedItem.use(SharedItem.java:42) ~[example.jar!/:1]",
		}}
		f := find(Analyze(in), "client-only")
		if f == nil || strings.Contains(f.Summary, "启动时") || !strings.Contains(f.Summary, "example.jar") || !strings.Contains(f.Summary, "net.minecraft.client.Minecraft") {
			t.Errorf("%s 不应将运行期的客户端类错误描述成启动失败：%+v", core, f)
		}
	}
}
