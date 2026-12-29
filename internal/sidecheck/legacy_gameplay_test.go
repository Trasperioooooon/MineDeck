package sidecheck

import (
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
