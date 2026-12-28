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
		{"另一异常直接缺类", "fabric", []string{entry, frame, "java.lang.NoClassDefFoundError: net/minecraft/class_310"}, false},
		{"另一异常间接缺类", "fabric", []string{entry, frame, "java.lang.NoClassDefFoundError: other/Class", cause + "class_310"}, false},
		{"另一异常", "fabric", []string{entry, frame, "java.lang.RuntimeException: other", cause + "class_310"}, false},
		{"被抑制的异常", "fabric", []string{entry, "\tSuppressed: java.lang.IllegalStateException", "\t" + cause + "class_310"}, false},
		{"外层原因", "fabric", []string{entry, "\tSuppressed: java.lang.IllegalStateException", "\t" + cause + "class_2378", cause + "class_310"}, true},
		{"内层包装", "fabric", []string{entry, "Caused by: java.lang.RuntimeException: java.lang.NoClassDefFoundError: net/minecraft/class_310", frame, cause + "class_310"}, true},
		{"直接抛出", "fabric", []string{`Exception in thread "main" ` + entry, cause + "class_339"}, true},
		{"Fabric API", "fabric", []string{entry, "Caused by: java.lang.NoClassDefFoundError: net/fabricmc/fabric/api/client/event/lifecycle/v1/ClientTickEvents"}, true},
		{"1.19.2 及以前两端共用的物品栏类", "fabric", []string{entry, "Caused by: java.lang.NoClassDefFoundError: net/fabricmc/fabric/api/client/itemgroup/FabricItemGroupBuilder"}, false},
		{"Forge 的类", "fabric", []string{entry, "Caused by: java.lang.NoClassDefFoundError: net/minecraftforge/client/event/ColorHandlerEvent$Block"}, false},
		{"无关模组类", "fabric", []string{entry, "Caused by: java.lang.NoClassDefFoundError: example/client/Helper"}, false},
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
			// 走到这里的多半是两端都要的模组，直接叫人禁用会丢掉世界里的方块和物品
			if f != nil && (strings.Contains(f.Summary, "只能装在客户端") || !strings.Contains(f.Fixes[0], "更换为能在服务端运行的版本") || !strings.Contains(strings.Join(f.Fixes, ""), "不要直接禁用")) {
				t.Fatalf("不能断言它只给客户端用，要先建议换版本：%+v", f)
			}
		})
	}
}

func TestFabricSuppressedEntries(t *testing.T) {
	const first = "java.lang.RuntimeException: Could not execute entrypoint stage 'main' due to errors, provided by 'overlay' at 'example.Overlay'!"
	const second = "\tSuppressed: java.lang.RuntimeException: Could not execute entrypoint stage 'main' due to errors, provided by 'other' at 'example.Other'!"
	const cause = "Caused by: java.lang.NoClassDefFoundError: net/minecraft/"
	for _, tc := range []struct {
		inner, outer string
		want         []string
	}{
		{"310", "437", []string{"overlay", "other"}},
		{"2378", "437", []string{"overlay"}},
		{"310", "2378", []string{"other"}},
	} {
		rep := Analyze(Input{Core: "fabric", Mods: []modinfo.Mod{{ID: "overlay", File: "overlay.jar"}}, Lines: []string{first, second, "\t" + cause + "class_" + tc.inner, "\t\tat example.Other.run(Other.java:10)", cause + "class_" + tc.outer}})
		f := find(rep, "client-only")
		if f == nil || !slices.Equal(f.Mods, tc.want) {
			t.Fatalf("内外层异常归属错误：%+v", rep)
		}
		if len(tc.want) == 2 && !strings.HasPrefix(f.Summary, "overlay.jar、other ") {
			t.Fatalf("已找到的文件和其余模组 ID 应各列一次：%+v", f)
		}
		hint := slices.ContainsFunc(f.Fixes, func(fix string) bool { return strings.Contains(fix, "认不出是哪个 jar") })
		if hint != slices.Contains(tc.want, "other") {
			t.Fatalf("仍有未定位模组时应保留查找 jar 的提示：%+v", f)
		}
	}
}

func TestFabricDualLoaderEntry(t *testing.T) {
	rep := Analyze(Input{Core: "fabric", Lines: []string{
		"java.lang.RuntimeException: Could not execute entrypoint stage 'main' due to errors, provided by 'hud'!",
		"\tSuppressed: java.lang.NoClassDefFoundError: net/minecraft/class_310",
		"Caused by: java.lang.NoClassDefFoundError: net/minecraft/class_437",
	}, Mods: []modinfo.Mod{{ID: "hud", File: "old.jar.disabled", Disabled: true}, {ID: "forge_hud", ExtraAlso: []string{"hud"}, File: "dual.jar"}}})
	if f := find(rep, "client-only"); f == nil || !slices.Equal(f.Files, []string{"dual.jar"}) || strings.Contains(f.Summary, "class_310") {
		t.Fatalf("应定位启用的多加载器文件并排除无归属的旁支：%+v", rep)
	}
}

func TestFabricDualLoaderMixin(t *testing.T) {
	const cfg = "screen.mixins.json"
	rep := Analyze(Input{Core: "fabric", Lines: []string{"MixinApplyError in config [" + cfg + "]"}, Mods: []modinfo.Mod{
		{ID: "old", File: "old.jar.disabled", Disabled: true, Mixins: []string{cfg}},
		{ID: "hud", File: "dual.jar", ExtraMixins: []string{cfg}},
	}})
	if f := find(rep, "mixin"); f == nil || !slices.Equal(f.Files, []string{"dual.jar"}) || !slices.Equal(f.Mods, []string{"hud"}) {
		t.Fatalf("应定位启用文件中的 Fabric 配置：%+v", rep)
	}
}
