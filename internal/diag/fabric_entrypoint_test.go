package diag

import (
	"slices"
	"strings"
	"testing"

	"minedeck/internal/modinfo"
)

func TestFabricEntrypointClient(t *testing.T) {
	const entry = "java.lang.RuntimeException: Could not execute entrypoint stage 'main' due to errors, provided by 'overlay' at 'example.Overlay'!"
	const cause = "Caused by: java.lang.NoClassDefFoundError: net/minecraft/"
	const frame = "\tat net.fabricmc.loader.impl.FabricLoaderImpl.invokeEntrypoints(FabricLoaderImpl.java:405)"
	for _, tc := range []struct {
		name, core string
		lines      []string
		want       bool
	}{
		{"仍在启动中", "fabric", []string{entry, frame, cause + "class_310"}, true},
		{"嵌套原因", "fabric", []string{"Caused by: " + entry, frame, "Caused by: java.lang.ExceptionInInitializerError", frame, cause + "class_437$class_6390"}, true},
		{"原名", "fabric", []string{entry, cause + "client/gui/screen/Screen"}, true},
		{"共用类", "fabric", []string{entry, cause + "class_2378"}, false},
		{"类名不能只看前缀", "fabric", []string{entry, cause + "class_3100"}, false},
		{"无入口", "fabric", []string{cause + "class_310"}, false},
		{"无原因", "fabric", []string{entry}, false},
		{"聊天", "fabric", []string{"[12:00:00] [Server thread/INFO]: <Steve> " + entry, cause + "class_310"}, false},
		{"另一异常", "fabric", []string{entry, frame, "java.lang.RuntimeException: other", cause + "class_310"}, false},
		{"被抑制的异常", "fabric", []string{entry, "\tSuppressed: java.lang.IllegalStateException", cause + "class_310"}, false},
		{"新日志", "fabric", []string{entry, "[12:00:00] [main/ERROR]: other", cause + "class_310"}, false},
		{"其他核心", "forge", []string{entry, frame, cause + "class_310"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rep := Analyze(Input{Core: tc.core, Lines: tc.lines, Mods: []modinfo.Mod{{ID: "overlay", File: "overlay.jar"}}})
			f := find(rep, "client-only")
			if (f != nil) != tc.want {
				t.Fatalf("客户端判定不符：%+v", rep)
			}
			if f != nil && (!slices.Equal(f.Mods, []string{"overlay"}) || !slices.Equal(f.Files, []string{"overlay.jar"}) || len(f.Evidence) != 2 || !strings.Contains(f.Summary, "overlay.jar") || rep.Crashed) {
				t.Fatalf("应根据入口和缺少的类定位模组：%+v", rep)
			}
		})
	}
}
