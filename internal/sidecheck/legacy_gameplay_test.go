package sidecheck

import (
	"slices"
	"testing"
)

// 两个类里一个引用客户端，恰好达到按占比默认禁用的阈值。旧版没有 data/，要从类里识别游戏内容。
func TestLegacyForgeGameplay(t *testing.T) {
	const old = "cpw/mods/fml/common/registry/"
	const fml = "net/minecraftforge/fml/common/registry/"
	const registry = "net/minecraftforge/registries/IForgeRegistry"
	for _, tc := range []struct {
		name, owner, member, super string
		keep                       bool
	}{
		{"1710方块", old + "GameRegistry", "registerBlock", "", true},
		{"1710物品", old + "GameRegistry", "registerItem", "", true},
		{"1710配方", old + "GameRegistry", "addRecipe", "", true},
		{"1710实体", old + "EntityRegistry", "registerModEntity", "", true},
		{"18世界生成", fml + "GameRegistry", "registerWorldGenerator", "", true},
		{"110物品", fml + "GameRegistry", "register", "", true},
		{"1112注册表", fml + "IForgeRegistry", "register", "", true},
		{"1112批量注册", fml + "FMLControlledNamespacedRegistry", "registerAll", "", true},
		{"1112查表", fml + "IForgeRegistry", "getValue", "", false},
		{"1122方块实体", fml + "GameRegistry", "registerTileEntity", "", true},
		{"1122注册事件", registry, "register", "", true},
		{"1122批量注册", registry, "registerAll", "", true},
		{"方块父类", "", "", "net/minecraft/block/Block", true},
		{"物品父类", "", "", "net/minecraft/item/Item", true},
		{"方块实体父类", "", "", "net/minecraft/tileentity/TileEntity", true},
		{"旧版药水", "", "", "net/minecraft/potion/Potion", true},
		{"旧版附魔", "", "", "net/minecraft/enchantment/Enchantment", true},
		{"只查方块", old + "GameRegistry", "findBlock", "", false},
		{"只查注册表", fml + "GameRegistry", "findRegistry", "", false},
		{"只查物品", registry, "getValue", "", false},
		{"同名方法", "example/Registry", "register", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			common := &classBuilder{thisClass: "example/Content", major: 52, superClass: tc.super}
			if tc.owner != "" {
				common.cpMembers = [][2]string{{tc.owner, tc.member}}
			}
			checkLegacyContent(t, common, tc.keep)
		})
	}
}

func TestLegacyForgeSideGuards(t *testing.T) {
	for _, prefix := range []string{"Lcpw/mods/fml/relauncher/", "Lnet/minecraftforge/fml/relauncher/"} {
		ann := []annSpec{{desc: prefix + "SideOnly;", enumKV: map[string][2]string{"value": {prefix + "Side;", "CLIENT"}}}}
		for _, tc := range []struct {
			name string
			keep bool
		}{
			{"纯客户端预览实体", false}, {"纯客户端登记", false}, {"仅客户端调用的方法", true}, {"世界侧别检查", true}, {"世界侧别检查混淆名", true},
		} {
			t.Run(tc.name+"/"+prefix, func(t *testing.T) {
				content := &classBuilder{major: 52, thisClass: "example/Content", superClass: "net/minecraft/block/Block", cpClasses: []string{"net/minecraft/client/Minecraft"}}
				switch tc.name {
				case "纯客户端预览实体":
					content.superClass = "net/minecraft/entity/Entity"
					content.visAnns = ann
				case "纯客户端登记":
					content.superClass = ""
					content.visAnns = ann
					content.cpMembers = [][2]string{{"cpw/mods/fml/common/registry/GameRegistry", "registerItem"}}
				case "仅客户端调用的方法":
					content.methodAnns = ann
				case "世界侧别检查":
					content.cpMembers = [][2]string{{"net/minecraft/world/World", "isRemote"}}
				case "世界侧别检查混淆名":
					content.cpMembers = [][2]string{{"net/minecraft/world/World", "field_72995_K"}}
				}
				if tc.keep {
					content.visAnns = []annSpec{{desc: "Lnet/minecraftforge/fml/common/Mod$EventBusSubscriber;"}}
				}
				checkLegacyContent(t, content, tc.keep)
			})
		}
	}
}

func TestLegacyForgeRegistryEventAndRecipe(t *testing.T) {
	checkLegacyContent(t, &classBuilder{major: 52, thisClass: "example/Content", cpClasses: []string{"net/minecraftforge/event/RegistryEvent$Register"}}, true)
	checkLegacyContent(t, &classBuilder{major: 52, thisClass: "example/Content", interfaces: []string{"net/minecraft/item/crafting/IRecipe"}}, true)
}

func checkLegacyContent(t *testing.T, common *classBuilder, keep bool) {
	t.Helper()
	dir := t.TempDir()
	writeTestJar(t, dir, "sample.jar", map[string][]byte{
		"mcmod.info":            []byte(`[{"modid":"sample","name":"Sample","version":"1"}]`),
		"example/Content.class": common.build(),
		"example/Gui.class":     (&classBuilder{thisClass: "example/Gui", major: 52, cpClasses: []string{"net/minecraft/client/Minecraft"}}).build(),
	})
	report, err := AnalyzeDir(t.Context(), dir, AnalyzeOptions{Loader: "forge", LegacyForge: true})
	if err != nil || len(report.Mods) != 1 {
		t.Fatalf("分析失败: %v %v", report, err)
	}
	mod := report.Mods[0]
	if mod.DefaultDisable() == keep || (len(mod.Signals.GameplayRegs) > 0) != keep ||
		keep && (mod.Group() != GroupServer || mod.SidednessRisk || len(report.Warnings) != 0) {
		t.Errorf("应保留=%v，实际 %v，分组 %v，依据 %v，内容 %v，告警 %v", keep, mod.Disposition, mod.Group(), mod.Reasons, mod.Signals.GameplayRegs, report.Warnings)
	}
}

// 旧版模组可以只改变伤害规则，不增加物品。读取受伤事件的客户端提示不能算改变规则。
func TestLegacyForgeDamageHandler(t *testing.T) {
	for _, prefix := range []string{"cpw/mods/fml/", "net/minecraftforge/fml/"} {
		for _, method := range []string{"setCanceled", "setAmount", "getSource"} {
			t.Run(prefix+method, func(t *testing.T) {
				content := &classBuilder{major: 52, thisClass: "example/Content", visAnns: []annSpec{{desc: "L" + prefix + "common/Mod;", strKV: map[string]string{"modid": "sample"}}},
					cpMembers: [][2]string{{prefix + "common/eventhandler/EventBus", "register"}, {"net/minecraftforge/event/entity/living/LivingHurtEvent", method}},
				}
				checkLegacyContent(t, content, method != "getSource")
			})
		}
	}
}

// 旧版玩法类有客户端常量不一定会在服务端加载，例如 1.7.10 的物品图标。
// 旧版父类只能作为内容证据，不能仅凭它扩大需要警告的范围。
func TestLegacyForgeGameplayWithoutNewWarnings(t *testing.T) {
	checkLegacyContent(t, &classBuilder{major: 52, thisClass: "example/Content", superClass: "net/minecraft/block/Block", cpClasses: []string{"net/minecraft/client/renderer/texture/IIconRegister"}}, true)
}

// 入口与辅助类分开。另加两个引用客户端的类，保证缺少游戏内容时会按占比默认禁用。
func legacySplitMod(t *testing.T, prefix string, helper classBuilder, registered bool) ModReport {
	t.Helper()
	entry := classBuilder{major: 52, thisClass: "example/Main", visAnns: []annSpec{{
		desc: "L" + prefix + "common/Mod;", strKV: map[string]string{"modid": "sample"},
	}}}
	if registered {
		entry.cpMembers = [][2]string{{prefix + "common/registry/EntityRegistry", "registerModEntity"}}
	}
	dir := t.TempDir()
	helper.major = 52
	writeTestJar(t, dir, "sample.jar", map[string][]byte{
		"mcmod.info":                []byte(`[{"modid":"sample","version":"1"}]`),
		"example/Main.class":        entry.build(),
		helper.thisClass + ".class": helper.build(),
		"example/Gui.class":         (&classBuilder{major: 52, thisClass: "example/Gui", superClass: "net/minecraft/client/gui/inventory/GuiContainer", cpClasses: []string{helper.thisClass}}).build(),
		"example/Keys.class":        (&classBuilder{major: 52, thisClass: "example/Keys", cpClasses: []string{"net/minecraft/client/Minecraft"}}).build(),
	})
	r, err := AnalyzeDir(t.Context(), dir, AnalyzeOptions{Loader: "forge", LegacyForge: true})
	if err != nil || len(r.Mods) != 1 || len(r.Warnings) != 0 {
		t.Fatalf("分类结果或告警异常：%+v %v", r, err)
	}
	return r.Mods[0]
}

func TestLegacyForgeClientHelpers(t *testing.T) {
	const entity = "net/minecraft/entity/Entity"
	const container = "net/minecraft/inventory/Container"
	for _, tc := range []struct {
		name, super              string
		direct, registered, keep bool
	}{
		{"example/client/Placeholder", container, false, false, false},
		{"example/client/Effect", entity, true, false, false},
		{"example/Effect", entity, true, false, false},
		{"example/gui/Placeholder", container, false, false, false},
		{"example/client/Effect", entity, true, true, true},
		{"example/Animal", entity, false, false, true},
		{"example/Inventory", container, false, false, true},
		{"example/container/ContainerEnderItemStorage", container, false, false, true},
		{"example/EntityPenguin", entity, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			helper := classBuilder{thisClass: tc.name, superClass: tc.super}
			if tc.direct {
				helper.cpClasses = []string{"net/minecraft/client/Minecraft"}
			}
			m := legacySplitMod(t, "cpw/mods/fml/", helper, tc.registered)
			if m.DefaultDisable() == tc.keep || m.SidednessRisk || (len(m.Signals.GameplayRegs) > 0) != tc.keep ||
				tc.registered && !slices.Contains(m.Signals.GameplayRegs, "Forge/NeoForgeRegistries") {
				t.Fatalf("应保留=%v，分类=%v，依据=%v，游戏内容=%v", tc.keep, m.Group(), m.Reasons, m.Signals.GameplayRegs)
			}
		})
	}
}

// 占位容器可能没有 client 包名，配置类还会稀释客户端类占比。
// 只有入口直接调用客户端时才排除这样的弱证据。另有注册时仍保留并提示风险。
func TestLegacyForgeClientEntryWithContainer(t *testing.T) {
	const prefix = "Lcpw/mods/fml/"
	for _, tc := range []struct {
		name, getter      string
		protect, register bool
	}{
		{"普通包名", "getMinecraft", false, false},
		{"混淆方法", "func_71410_x", false, false},
		{"入口有保护", "getMinecraft", true, false},
		{"同时注册物品", "getMinecraft", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := classBuilder{major: 52, thisClass: "example/Main",
				visAnns:   []annSpec{{desc: prefix + "common/Mod;", strKV: map[string]string{"modid": "sample"}}},
				cpMembers: [][2]string{{"net/minecraft/client/Minecraft", tc.getter}},
			}
			if tc.protect {
				entry.methodAnns = []annSpec{{desc: prefix + "relauncher/SideOnly;", enumKV: map[string][2]string{"value": {prefix + "relauncher/Side;", "CLIENT"}}}}
			}
			if tc.register {
				entry.cpMembers = append(entry.cpMembers, [2]string{"cpw/mods/fml/common/registry/GameRegistry", "registerItem"})
			}
			files := map[string][]byte{
				"mcmod.info":                []byte(`[{"modid":"sample","version":"1"}]`),
				"example/Main.class":        entry.build(),
				"example/Placeholder.class": (&classBuilder{major: 52, thisClass: "example/Placeholder", superClass: "net/minecraft/inventory/Container"}).build(),
				"example/View.class":        (&classBuilder{major: 52, thisClass: "example/View", superClass: "net/minecraft/client/gui/inventory/GuiContainer", cpClasses: []string{"example/Placeholder"}}).build(),
			}
			for _, name := range []string{"example/Options", "example/Storage"} {
				files[name+".class"] = (&classBuilder{major: 52, thisClass: name}).build()
			}
			jar := writeTestJar(t, t.TempDir(), "sample.jar", files)
			m, err := AnalyzeJar(t.Context(), jar, "", nil)
			if err != nil || m.DefaultDisable() != (!tc.protect && !tc.register) || m.SidednessRisk != tc.register ||
				tc.protect && !slices.Contains(m.Signals.GameplayRegs, "extends:Container") {
				t.Fatalf("默认禁用=%v，风险=%v，内容=%v，错误=%v", m.DefaultDisable(), m.SidednessRisk, m.Signals.GameplayRegs, err)
			}
		})
	}
}

func TestLegacyForgeDamageListeners(t *testing.T) {
	const fml = "net/minecraftforge/fml/"
	const cpw = "cpw/mods/fml/"
	for _, tc := range []struct {
		prefix, event, method, scope string
		keep                         bool
	}{
		{cpw, "LivingHurtEvent", "setCanceled", "独立监听器", true},
		{cpw, "LivingAttackEvent", "setCanceled", "独立监听器", true},
		{fml, "LivingHurtEvent", "setAmount", "独立监听器", true},
		{fml, "LivingDamageEvent", "setAmount", "自动订阅", true},
		{fml, "LivingDamageEvent", "setCanceled", "独立监听器", true},
		{fml, "LivingAttackEvent", "setCanceled", "双端订阅", true},
		{fml, "LivingDamageEvent", "getAmount", "自动订阅", false},
		{fml, "LivingAttackEvent", "setCanceled", "客户端订阅", false},
		{cpw, "LivingHurtEvent", "setCanceled", "客户端方法", false},
		{fml, "LivingDamageEvent", "setAmount", "客户端类", false},
		{fml, "LivingAttackEvent", "setCanceled", "混入类", false},
		{fml, "LivingAttackEvent", "setCanceled", "不相关的监听器", false},
		{fml, "LivingDamageEvent", "setAmount", "新版事件总线", false},
	} {
		t.Run(tc.scope+"/"+tc.event+"/"+tc.method, func(t *testing.T) {
			sub := annSpec{desc: "L" + tc.prefix + "common/Mod$EventBusSubscriber;"}
			side := "L" + tc.prefix + "relauncher/Side;"
			only := annSpec{desc: "L" + tc.prefix + "relauncher/SideOnly;", enumKV: map[string][2]string{"value": {side, "CLIENT"}}}
			owner := "net/minecraftforge/event/entity/living/" + tc.event
			handler := classBuilder{
				thisClass:  "example/Damage",
				cpMembers:  [][2]string{{owner, tc.method}},
				methodDesc: "(L" + owner + ";)V",
				methodAnns: []annSpec{{desc: "L" + tc.prefix + "common/eventhandler/SubscribeEvent;"}},
			}
			switch tc.scope {
			case "不相关的监听器":
				handler.methodDesc = "(Lnet/minecraftforge/fml/common/gameevent/TickEvent$ClientTickEvent;)V"
			case "新版事件总线":
				handler.methodAnns[0].desc = "Lnet/minecraftforge/eventbus/api/SubscribeEvent;"
			case "客户端类":
				handler.visAnns = []annSpec{only}
			case "客户端方法":
				handler.methodAnns = append(handler.methodAnns, only)
			case "混入类":
				handler.invisAnns = []annSpec{{desc: "Lorg/spongepowered/asm/mixin/Mixin;"}}
			case "客户端订阅", "双端订阅", "自动订阅":
				if tc.scope == "客户端订阅" {
					sub.enumArr = map[string][][2]string{"value": {{side, "CLIENT"}}}
				} else if tc.scope == "双端订阅" {
					sub.enumArr = map[string][][2]string{"value": {{side, "CLIENT"}, {side, "SERVER"}}}
				}
				handler.visAnns = []annSpec{sub}
			}
			m := legacySplitMod(t, tc.prefix, handler, false)
			if m.DefaultDisable() == tc.keep || m.SidednessRisk || slices.Contains(m.Signals.GameplayRegs, tc.event) != tc.keep || tc.keep && m.Group() != GroupServer {
				t.Fatalf("应保留=%v，分类=%v，依据=%v，游戏内容=%v", tc.keep, m.Group(), m.Reasons, m.Signals.GameplayRegs)
			}
		})
	}
}

// 使用新版入口的 Forge 包也可能含有旧版名字的 Entity。
// 旧版入口的规则不应把原先保留并提醒的模组改为禁用。
func TestForgeEntityWithModernEntry(t *testing.T) {
	main := classBuilder{thisClass: "example/Mod",
		visAnns:   []annSpec{{desc: "Lnet/minecraftforge/fml/common/Mod;", strKV: map[string]string{"value": "sample"}}},
		cpMembers: [][2]string{{"net/minecraft/client/Minecraft", "getInstance"}},
	}
	jar := writeTestJar(t, t.TempDir(), "sample.jar", map[string][]byte{
		"META-INF/mods.toml":   []byte("[[mods]]\nmodId=\"sample\"\nversion=\"1\"\n"),
		"example/Mod.class":    main.build(),
		"example/Animal.class": (&classBuilder{thisClass: "example/Animal", superClass: "net/minecraft/entity/Entity"}).build(),
	})
	m, err := AnalyzeJar(t.Context(), jar, "", nil)
	if err != nil || m.DefaultDisable() || !m.SidednessRisk || !slices.Contains(m.Signals.GameplayRegs, "extends:Entity") {
		t.Fatalf("新版 Forge 应保留并提示风险：%v，%v，%v", m.Reasons, m.Signals.GameplayRegs, err)
	}
}

// Forge 通用包里也有 ModelRegistryEvent。仅声明这个参数和实际引用渲染器要分开判定。
func TestLegacyForgeModelRegistryEvent(t *testing.T) {
	for _, renderer := range []bool{false, true} {
		b := &classBuilder{major: 52, thisClass: "example/Registration",
			visAnns:   []annSpec{{desc: "Lnet/minecraftforge/fml/common/Mod$EventBusSubscriber;"}},
			cpClasses: []string{"net/minecraftforge/event/RegistryEvent$Register"},
			cpUtf8s:   []string{"Lnet/minecraftforge/client/event/ModelRegistryEvent;"},
		}
		if renderer {
			b.cpClasses = append(b.cpClasses, "net/minecraft/client/renderer/block/model/ModelResourceLocation")
		}
		jar := writeTestJar(t, t.TempDir(), "registration.jar", map[string][]byte{
			"mcmod.info":                 []byte(`[{"modid":"registration","name":"Registration","version":"1"}]`),
			"example/Registration.class": b.build(),
		})
		m, err := AnalyzeJar(t.Context(), jar, "", nil)
		if err != nil || m.DefaultDisable() || m.SidednessRisk != renderer {
			t.Errorf("引用渲染器=%v，风险标记=%v，依据 %v，错误 %v", renderer, m.SidednessRisk, m.Reasons, err)
		}
	}
}
