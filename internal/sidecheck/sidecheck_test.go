package sidecheck

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ---------- Synthetic .class & .jar test helpers ----------

type classBuilder struct {
	major      uint16
	thisClass  string
	superClass string
	interfaces []string
	cpClasses  []string
	cpMembers  [][2]string // [owner, memberName]
	cpUtf8s    []string
	cpEnumRefs [][2]string // [owner, constantName]
	fieldDesc  string
	fieldAnns  []annSpec
	visAnns    []annSpec
	invisAnns  []annSpec
	methodAnns []annSpec
	methodDesc string
}

type annSpec struct {
	desc    string
	enumKV  map[string][2]string // key -> [enumTypeDesc, constName]
	enumArr map[string][][2]string
	strKV   map[string]string
	boolKV  map[string]bool
	clsArr  map[string][]string // key -> []classDesc
	strArr  map[string][]string // key -> []string
}

func (cb *classBuilder) build() []byte {
	type cpItem struct {
		tag byte
		s   string
		i1  uint16
		i2  uint16
	}
	items := []cpItem{{}} // index 0 unused
	utf8Map := map[string]uint16{}
	classMap := map[string]uint16{}

	addUtf8 := func(s string) uint16 {
		if idx, ok := utf8Map[s]; ok {
			return idx
		}
		items = append(items, cpItem{tag: 1, s: s})
		idx := uint16(len(items) - 1)
		utf8Map[s] = idx
		return idx
	}
	addClass := func(name string) uint16 {
		if idx, ok := classMap[name]; ok {
			return idx
		}
		ni := addUtf8(name)
		items = append(items, cpItem{tag: 7, i1: ni})
		idx := uint16(len(items) - 1)
		classMap[name] = idx
		return idx
	}
	addMember := func(tag byte, owner, name, desc string) {
		ci := addClass(owner)
		ni := addUtf8(name)
		di := addUtf8(desc)
		items = append(items, cpItem{tag: 12, i1: ni, i2: di})
		nt := uint16(len(items) - 1)
		items = append(items, cpItem{tag: tag, i1: ci, i2: nt})
	}

	major := cb.major
	if major == 0 {
		major = 61 // Java 17
	}
	super := cb.superClass
	if super == "" {
		super = "java/lang/Object"
	}
	thisIdx := addClass(cb.thisClass)
	superIdx := addClass(super)
	var ifaceIdxs []uint16
	for _, ifc := range cb.interfaces {
		ifaceIdxs = append(ifaceIdxs, addClass(ifc))
	}
	for _, cr := range cb.cpClasses {
		addClass(cr)
	}
	for _, mr := range cb.cpMembers {
		addMember(10, mr[0], mr[1], "()V")
	}
	for _, ref := range cb.cpEnumRefs {
		addMember(9, ref[0], ref[1], "L"+ref[0]+";")
	}
	for _, u := range cb.cpUtf8s {
		addUtf8(u)
	}

	encodeAnns := func(anns []annSpec) []byte {
		var ab bytes.Buffer
		_ = binary.Write(&ab, binary.BigEndian, uint16(len(anns)))
		for _, a := range anns {
			_ = binary.Write(&ab, binary.BigEndian, addUtf8(a.desc))
			pairCount := len(a.enumKV) + len(a.enumArr) + len(a.strKV) + len(a.boolKV) + len(a.clsArr) + len(a.strArr)
			_ = binary.Write(&ab, binary.BigEndian, uint16(pairCount))
			for k, ev := range a.enumKV {
				_ = binary.Write(&ab, binary.BigEndian, addUtf8(k))
				ab.WriteByte('e')
				_ = binary.Write(&ab, binary.BigEndian, addUtf8(ev[0]))
				_ = binary.Write(&ab, binary.BigEndian, addUtf8(ev[1]))
			}
			for k, entries := range a.enumArr {
				_ = binary.Write(&ab, binary.BigEndian, addUtf8(k))
				ab.WriteByte('[')
				_ = binary.Write(&ab, binary.BigEndian, uint16(len(entries)))
				for _, ev := range entries {
					ab.WriteByte('e')
					_ = binary.Write(&ab, binary.BigEndian, addUtf8(ev[0]))
					_ = binary.Write(&ab, binary.BigEndian, addUtf8(ev[1]))
				}
			}
			for k, sv := range a.strKV {
				_ = binary.Write(&ab, binary.BigEndian, addUtf8(k))
				ab.WriteByte('s')
				_ = binary.Write(&ab, binary.BigEndian, addUtf8(sv))
			}
			for k, v := range a.boolKV {
				_ = binary.Write(&ab, binary.BigEndian, addUtf8(k))
				ab.WriteByte('Z')
				var n uint16
				if v {
					n = 1
				}
				items = append(items, cpItem{tag: 3, i2: n})
				_ = binary.Write(&ab, binary.BigEndian, uint16(len(items)-1))
			}
			for k, ca := range a.clsArr {
				_ = binary.Write(&ab, binary.BigEndian, addUtf8(k))
				ab.WriteByte('[')
				_ = binary.Write(&ab, binary.BigEndian, uint16(len(ca)))
				for _, c := range ca {
					ab.WriteByte('c')
					_ = binary.Write(&ab, binary.BigEndian, addUtf8(c))
				}
			}
			for k, sa := range a.strArr {
				_ = binary.Write(&ab, binary.BigEndian, addUtf8(k))
				ab.WriteByte('[')
				_ = binary.Write(&ab, binary.BigEndian, uint16(len(sa)))
				for _, s := range sa {
					ab.WriteByte('s')
					_ = binary.Write(&ab, binary.BigEndian, addUtf8(s))
				}
			}
		}
		return ab.Bytes()
	}

	type rawAttr struct {
		nameIdx uint16
		data    []byte
	}
	var attrs []rawAttr
	if len(cb.visAnns) > 0 {
		attrs = append(attrs, rawAttr{
			nameIdx: addUtf8("RuntimeVisibleAnnotations"),
			data:    encodeAnns(cb.visAnns),
		})
	}
	if len(cb.invisAnns) > 0 {
		attrs = append(attrs, rawAttr{
			nameIdx: addUtf8("RuntimeInvisibleAnnotations"),
			data:    encodeAnns(cb.invisAnns),
		})
	}

	// 字段和方法共用 member_info 格式，用真实字段描述符区分代理、客户端字段和方法。
	member := func(flags uint16, name, desc string, anns []annSpec) []byte {
		var b bytes.Buffer
		if desc == "" {
			_ = binary.Write(&b, binary.BigEndian, uint16(0))
			return b.Bytes()
		}
		_ = binary.Write(&b, binary.BigEndian, []uint16{1, flags, addUtf8(name), addUtf8(desc)})
		if len(anns) == 0 {
			_ = binary.Write(&b, binary.BigEndian, uint16(0))
		} else {
			_ = binary.Write(&b, binary.BigEndian, []uint16{1, addUtf8("RuntimeVisibleAnnotations")})
			data := encodeAnns(anns)
			_ = binary.Write(&b, binary.BigEndian, uint32(len(data)))
			b.Write(data)
		}
		return b.Bytes()
	}
	fields := member(0x0009, "field", cb.fieldDesc, cb.fieldAnns) // public static
	desc := cb.methodDesc
	if desc == "" && len(cb.methodAnns) > 0 {
		desc = "()V"
	}
	methods := member(0x0101, "draw", desc, cb.methodAnns) // public native

	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.BigEndian, uint32(0xCAFEBABE))
	_ = binary.Write(&buf, binary.BigEndian, uint16(0))
	_ = binary.Write(&buf, binary.BigEndian, major)
	_ = binary.Write(&buf, binary.BigEndian, uint16(len(items)))
	for i := 1; i < len(items); i++ {
		it := items[i]
		buf.WriteByte(it.tag)
		switch it.tag {
		case 1:
			_ = binary.Write(&buf, binary.BigEndian, uint16(len(it.s)))
			buf.WriteString(it.s)
		case 7:
			_ = binary.Write(&buf, binary.BigEndian, it.i1)
		case 3, 9, 10, 12:
			_ = binary.Write(&buf, binary.BigEndian, it.i1)
			_ = binary.Write(&buf, binary.BigEndian, it.i2)
		}
	}
	_ = binary.Write(&buf, binary.BigEndian, uint16(0x0021)) // public super
	_ = binary.Write(&buf, binary.BigEndian, thisIdx)
	_ = binary.Write(&buf, binary.BigEndian, superIdx)
	_ = binary.Write(&buf, binary.BigEndian, uint16(len(ifaceIdxs)))
	for _, idx := range ifaceIdxs {
		_ = binary.Write(&buf, binary.BigEndian, idx)
	}
	buf.Write(fields)
	buf.Write(methods)
	_ = binary.Write(&buf, binary.BigEndian, uint16(len(attrs)))
	for _, a := range attrs {
		_ = binary.Write(&buf, binary.BigEndian, a.nameIdx)
		_ = binary.Write(&buf, binary.BigEndian, uint32(len(a.data)))
		buf.Write(a.data)
	}
	return buf.Bytes()
}

func buildJarBytes(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes()
}

func writeTestJar(t *testing.T, dir, name string, entries map[string][]byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, buildJarBytes(t, entries), 0o644); err != nil {
		t.Fatalf("write jar %s: %v", p, err)
	}
	return p
}

// ---------- Unit Tests ----------

func TestClassFileParser(t *testing.T) {
	raw := (&classBuilder{
		major:      65, // Java 21
		thisClass:  "com/example/mixin/ClientHudMixin",
		superClass: "java/lang/Object",
		cpClasses:  []string{"net/minecraft/client/Minecraft"},
		cpMembers:  [][2]string{{"net/minecraft/client/Minecraft", "getInstance"}},
		visAnns: []annSpec{
			{
				desc:   "Lnet/minecraftforge/api/distmarker/OnlyIn;",
				enumKV: map[string][2]string{"value": {"Lnet/minecraftforge/api/distmarker/Dist;", "CLIENT"}},
			},
		},
		invisAnns: []annSpec{
			{
				desc:   "Lorg/spongepowered/asm/mixin/Mixin;",
				clsArr: map[string][]string{"value": {"Lnet/minecraft/client/gui/Gui;"}},
				strArr: map[string][]string{"targets": {"net.minecraft.client.gui.screens.TitleScreen"}},
			},
		},
	}).build()

	pc, err := ParseClass(raw)
	if err != nil {
		t.Fatalf("ParseClass failed: %v", err)
	}
	if pc.JavaMajor != 21 {
		t.Fatalf("expected JavaMajor=21, got %d", pc.JavaMajor)
	}
	if pc.ThisClass != "com/example/mixin/ClientHudMixin" {
		t.Fatalf("unexpected ThisClass: %q", pc.ThisClass)
	}
	if !pc.OnlyInClient {
		t.Fatalf("expected OnlyInClient=true")
	}
	if !pc.HasMixinAnnotation || len(pc.MixinTargets) != 2 {
		t.Fatalf("expected 2 mixin targets, got %v", pc.MixinTargets)
	}
}

func TestLegacyForgeSideOnlyMod(t *testing.T) {
	mod := annSpec{desc: "Lnet/minecraftforge/fml/common/Mod;", strKV: map[string]string{"modid": "voice"}}
	gui := annSpec{desc: "Lnet/minecraftforge/fml/common/Mod;", strKV: map[string]string{"modid": "voice_gui"}}
	mod1710 := annSpec{desc: "Lcpw/mods/fml/common/Mod;", strKV: map[string]string{"modid": "voice"}}
	side1710 := func(value string) annSpec {
		return annSpec{desc: "Lcpw/mods/fml/relauncher/SideOnly;", enumKV: map[string][2]string{"value": {"Lcpw/mods/fml/relauncher/Side;", value}}}
	}
	clientOnly, common := gui, gui
	clientOnly.boolKV = map[string]bool{"clientSideOnly": true}
	common.boolKV = map[string]bool{"clientSideOnly": false}
	side := func(value string) annSpec {
		return annSpec{desc: "Lnet/minecraftforge/fml/relauncher/SideOnly;", enumKV: map[string][2]string{"value": {"Lnet/minecraftforge/fml/relauncher/Side;", value}}}
	}
	for _, tc := range []struct {
		name         string
		main, helper []annSpec
		client       bool
		helperRef    string
	}{
		{"1.7.10 客户端入口", []annSpec{mod1710, side1710("CLIENT")}, nil, true, ""},
		{"1.7.10 服务端入口", []annSpec{mod1710, side1710("SERVER")}, nil, false, ""},
		{"1.7.10 仅辅助类", []annSpec{mod1710}, []annSpec{side1710("CLIENT")}, false, ""},
		{"客户端主类", []annSpec{mod, side("CLIENT")}, nil, true, ""},
		{"仅主入口标为客户端", []annSpec{mod, side("CLIENT")}, []annSpec{gui}, true, ""},
		{"子入口引用服务端类", []annSpec{mod, side("CLIENT")}, []annSpec{gui}, true, "net/minecraft/server/dedicated/DedicatedServer"},
		{"子入口由加载器跳过", []annSpec{mod}, []annSpec{clientOnly, side("CLIENT")}, false, ""},
		{"跳过的子入口引用客户端类", []annSpec{mod}, []annSpec{clientOnly, side("CLIENT")}, false, "net/minecraft/client/Minecraft"},
		{"仅子模组标为客户端", []annSpec{mod}, []annSpec{gui, side("CLIENT")}, true, ""},
		{"子入口显式声明两端加载", []annSpec{mod}, []annSpec{side("CLIENT"), common}, true, ""},
		{"跳过子入口仍需加载主入口", []annSpec{mod, side("CLIENT")}, []annSpec{clientOnly, side("CLIENT")}, true, ""},
		{"两个模组都标为客户端", []annSpec{mod, side("CLIENT")}, []annSpec{gui, side("CLIENT")}, true, ""},
		{"仅辅助类标为客户端", []annSpec{mod}, []annSpec{side("CLIENT")}, false, ""},
		{"服务端主类", []annSpec{side("SERVER"), mod}, nil, false, ""},
		{"只有模组声明", []annSpec{mod}, nil, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			helper := classBuilder{major: 52, thisClass: "example/Helper", visAnns: tc.helper}
			if tc.helperRef != "" {
				helper.cpClasses = []string{tc.helperRef}
			}
			jar := writeTestJar(t, t.TempDir(), "voice.jar", map[string][]byte{
				"mcmod.info":           []byte(`[{"modid":"voice","version":"1"}]`),
				"example/Voice.class":  (&classBuilder{major: 52, thisClass: "example/Voice", visAnns: tc.main}).build(),
				"example/Helper.class": helper.build(),
			})
			r, err := AnalyzeJar(context.Background(), jar, "", nil)
			if err != nil || r.DefaultDisable() != tc.client || (r.Group() == GroupClient) != tc.client {
				t.Fatalf("客户端判定错误：%v %v %v", r.Group(), r.Reasons, err)
			}
		})
	}
}

func TestParseWarningNamesJar(t *testing.T) {
	dir := t.TempDir()
	writeTestJar(t, dir, "unknown.jar", map[string][]byte{"other": nil})
	writeTestJar(t, dir, "bad.jar", map[string][]byte{"fabric.mod.json": []byte("{")})
	pack, err := AnalyzeDir(context.Background(), dir, AnalyzeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"unknown.jar": "没有模组", "bad.jar": "fabric.mod.json"}
	for _, w := range pack.Warnings {
		if w.Code == "parse-error" && strings.HasPrefix(w.Message, w.File+"：") && strings.Contains(w.Message, want[w.File]) {
			delete(want, w.File)
		}
	}
	if len(want) != 0 {
		t.Fatalf("提醒中缺少文件名或原因：%+v", pack.Warnings)
	}
}

func TestLegacyForgeModAnnotation(t *testing.T) {
	dir := t.TempDir()
	writeTestJar(t, dir, "legacy.jar", map[string][]byte{
		"META-INF/mods.toml": []byte("[[mods]]\nmodId=\"modern\"\n[[dependencies.modern]]\nmodId=\"minecraft\"\nmandatory=true\nversionRange=\"[1.14.4]\"\n"),
		"example/Legacy.class": (&classBuilder{major: 52, thisClass: "example/Legacy", visAnns: []annSpec{
			{desc: "Lnet/minecraftforge/fml/common/Mod;", strKV: map[string]string{"modid": "legacy"}},
		}}).build(),
	})
	for _, legacy := range []bool{true, false} {
		r, err := AnalyzeDir(context.Background(), dir, AnalyzeOptions{Loader: "forge", LegacyForge: legacy})
		if err != nil || len(r.Mods) != 1 {
			t.Fatalf("读取模组失败：%v %v", r, err)
		}
		m := r.Mods[0].Meta
		if legacy && (m.ID != "legacy" || len(m.Deps) != 0) || !legacy && (m.ID != "modern" || len(m.Deps) != 1) {
			t.Errorf("应按 Forge 版本选择声明：legacy=%t %+v", legacy, m)
		}
	}
}

func TestL1MetadataAndNestedJarJar(t *testing.T) {
	dir := t.TempDir()

	// Nested Jar-in-Jar providing an embedded server API + data/
	nestedJar := buildJarBytes(t, map[string][]byte{
		"META-INF/mods.toml": []byte(`
modLoader="javafml"
loaderVersion="[47,)"
[[mods]]
modId="embedded_server_lib"
version="1.0.0"
`),
		"data/embedded_server_lib/recipes/test.json": []byte(`{}`),
	})

	// Fabric client mod
	fabricClientJar := writeTestJar(t, dir, "fabric-client.jar", map[string][]byte{
		"fabric.mod.json": []byte(`{
			"schemaVersion": 1,
			"id": "my_client_hud",
			"version": "1.2.3",
			"name": "My Client HUD",
			"environment": "client",
			"provides": ["hud_alias"],
			"depends": {"java": ">=21", "fabricloader": ">=0.15.0"},
			"mixins": [{"config": "my_client_hud.mixins.json", "environment": "client"}]
		}`),
		"my_client_hud.mixins.json": []byte(`{"package":"com.hud.mixin","mixins":["HudMixin"]}`),
	})

	rep, err := AnalyzeJar(context.Background(), fabricClientJar, "mods/fabric-client.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar failed: %v", err)
	}
	if rep.Disposition != DispositionClientOnly || rep.Layer != LayerL1 {
		t.Fatalf("expected L1 client-only, got %s (%s): %v", rep.Disposition, rep.Layer, rep.Reasons)
	}
	if len(rep.Meta.Also) != 1 || rep.Meta.Also[0] != "hud_alias" {
		t.Fatalf("expected provides=[hud_alias], got %v", rep.Meta.Also)
	}

	// NeoForge parent mod embedding nestedJar via Jar-in-Jar
	jarjarParent := writeTestJar(t, dir, "jarjar-parent.jar", map[string][]byte{
		"META-INF/neoforge.mods.toml": []byte(`
modLoader="javafml"
loaderVersion="[4,)"
[[mods]]
modId="parent_mod"
version="2.0.0"
[[dependencies.parent_mod]]
modId="java"
type="required"
versionRange="[21,)"
`),
		"META-INF/jarjar/metadata.json":                 []byte(`{"jars":[{"path":"META-INF/jarjar/embedded_server_lib-1.0.0.jar"}]}`),
		"META-INF/jarjar/embedded_server_lib-1.0.0.jar": nestedJar,
	})
	repParent, err := AnalyzeJar(context.Background(), jarjarParent, "mods/jarjar-parent.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar jarjar failed: %v", err)
	}
	if repParent.Disposition != DispositionKeep {
		t.Fatalf("expected jarjar parent to be kept, got %s: %v", repParent.Disposition, repParent.Reasons)
	}
	if !slices.Contains(repParent.Meta.Also, "embedded_server_lib") {
		t.Fatalf("expected embedded_server_lib in Also, got %v", repParent.Meta.Also)
	}
	if len(repParent.Signals.ServerDataDirs) == 0 {
		t.Fatalf("expected nested jar server data to be surfaced in ServerDataDirs")
	}

	// Server mod with displayTest="IGNORE_SERVER_VERSION" MUST BE KEPT
	serverIgnoreTest := writeTestJar(t, dir, "server-only.jar", map[string][]byte{
		"META-INF/mods.toml": []byte(`
modLoader="javafml"
loaderVersion="[47,)"
[[mods]]
modId="server_admin_tool"
version="1.0.0"
displayTest="IGNORE_SERVER_VERSION"
[[dependencies.server_admin_tool]]
modId="forge"
mandatory=true
versionRange="[47,)"
side="SERVER"
`),
		"com/admin/AdminCommands.class": (&classBuilder{
			thisClass: "com/admin/AdminCommands",
			cpClasses: []string{"com/mojang/brigadier/CommandDispatcher", "net/minecraft/server/level/ServerPlayer"},
		}).build(),
	})
	repSrv, err := AnalyzeJar(context.Background(), serverIgnoreTest, "mods/server-only.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar serverIgnoreTest failed: %v", err)
	}
	if repSrv.Disposition != DispositionKeep {
		t.Fatalf("server mod with IGNORE_SERVER_VERSION must be kept! got %s: %v", repSrv.Disposition, repSrv.Reasons)
	}
}

func TestL2CommonMixinToClientAndPureClientClass(t *testing.T) {
	dir := t.TempDir()

	// Case 1: Declares side="BOTH", no clientSideOnly, BUT puts client mixin into "mixins" (common)
	commonMixinClient := writeTestJar(t, dir, "sneaky-client-mixin.jar", map[string][]byte{
		"META-INF/MANIFEST.MF": []byte("Manifest-Version: 1.0\nMixinConfigs: sneaky.mixins.json\n"),
		"META-INF/mods.toml": []byte(`
modLoader="javafml"
loaderVersion="[47,)"
[[mods]]
modId="sneaky_hud"
version="1.0.0"
[[dependencies.sneaky_hud]]
modId="forge"
mandatory=true
side="BOTH"
`),
		"sneaky.mixins.json": []byte(`{"package":"com.sneaky.mixin","mixins":["TitleMixin"],"client":[]}`),
		"com/sneaky/mixin/TitleMixin.class": (&classBuilder{
			thisClass: "com/sneaky/mixin/TitleMixin",
			cpClasses: []string{"net/minecraft/client/gui/screens/TitleScreen"},
			invisAnns: []annSpec{
				{
					desc:   "Lorg/spongepowered/asm/mixin/Mixin;",
					clsArr: map[string][]string{"value": {"Lnet/minecraft/client/gui/screens/TitleScreen;"}},
				},
			},
		}).build(),
	})

	rep1, err := AnalyzeJar(context.Background(), commonMixinClient, "mods/sneaky-client-mixin.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar failed: %v", err)
	}
	if rep1.Disposition != DispositionClientOnly || rep1.Layer != LayerL2 {
		t.Fatalf("expected L2 client-only for common-mixin-to-client, got %s (%s): %v", rep1.Disposition, rep1.Layer, rep1.Reasons)
	}
	if len(rep1.Signals.CommonMixinClientTargets) == 0 {
		t.Fatalf("expected CommonMixinClientTargets to be populated")
	}

	// Case 2: Pure client class mod without mixins (e.g. JEI/client HUD addon with no data/ or registrations)
	pureClientClass := writeTestJar(t, dir, "pure-client-classes.jar", map[string][]byte{
		"META-INF/mods.toml": []byte(`
modLoader="javafml"
loaderVersion="[47,)"
[[mods]]
modId="pure_client_overlay"
version="1.0.0"
`),
		"com/overlay/OverlayMod.class": (&classBuilder{
			thisClass: "com/overlay/OverlayMod",
			cpClasses: []string{"net/minecraft/client/Minecraft"},
			visAnns: []annSpec{
				{desc: "Lnet/minecraftforge/fml/common/Mod;", strKV: map[string]string{"value": "pure_client_overlay"}},
			},
		}).build(),
		"com/overlay/OverlayRenderer.class": (&classBuilder{
			thisClass: "com/overlay/OverlayRenderer",
			cpClasses: []string{"com/mojang/blaze3d/vertex/PoseStack", "net/minecraft/client/gui/GuiGraphics"},
		}).build(),
	})

	rep2, err := AnalyzeJar(context.Background(), pureClientClass, "mods/pure-client-classes.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar failed: %v", err)
	}
	if rep2.Disposition != DispositionClientOnly || rep2.Layer != LayerL2 {
		t.Fatalf("expected L2 client-only for pure-client-classes, got %s (%s): %v", rep2.Disposition, rep2.Layer, rep2.Reasons)
	}
}

// 光读 ForgeRegistries（查物品名）不算注册了游戏内容（作者 12-05 定的）：照 2026-12-05 真机验证香草纪元时弄崩服务端的
// searchonmcmod 的样子（@Mod 入口直接引用客户端的界面类，拿 ForgeRegistries 查物品名，没有 data/），要认成只给客户端、默认禁用。
// 真往注册表里登记的（IForgeRegistry.register、RegisterEvent）照旧算游戏内容，有客户端引用也只是留着并提醒。
func TestForgeRegistriesLookupIsNotGameplay(t *testing.T) {
	dir := t.TempDir()
	modClass := func(cls string, refs []string, members [][2]string) []byte {
		return (&classBuilder{
			thisClass: cls,
			cpClasses: append([]string{"net/minecraft/client/gui/screens/Screen", "net/minecraft/client/KeyMapping"}, refs...),
			cpMembers: members,
			visAnns:   []annSpec{{desc: "Lnet/minecraftforge/fml/common/Mod;", strKV: map[string]string{"value": "x"}}},
		}).build()
	}
	toml := func(id string) []byte {
		return []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"" + id + "\"\nversion=\"0.1.0\"\n")
	}
	lookup := writeTestJar(t, dir, "searchlike.jar", map[string][]byte{
		"META-INF/mods.toml": toml("searchlike"),
		"com/example/searchlike/SearchLike.class": modClass("com/example/searchlike/SearchLike",
			[]string{"net/minecraftforge/registries/ForgeRegistries", "net/minecraftforge/registries/IForgeRegistry"},
			[][2]string{{"net/minecraftforge/registries/ForgeRegistries", "ITEMS"}, {"net/minecraftforge/registries/IForgeRegistry", "getKey"}}),
	})
	registers := writeTestJar(t, dir, "registers.jar", map[string][]byte{
		"META-INF/mods.toml": toml("registers"),
		"com/example/registers/Registers.class": modClass("com/example/registers/Registers",
			[]string{"net/minecraftforge/registries/ForgeRegistries", "net/minecraftforge/registries/IForgeRegistry"},
			[][2]string{{"net/minecraftforge/registries/ForgeRegistries", "ITEMS"}, {"net/minecraftforge/registries/IForgeRegistry", "register"}}),
	})
	event := writeTestJar(t, dir, "event.jar", map[string][]byte{
		"META-INF/mods.toml": toml("event"),
		"com/example/event/Event.class": modClass("com/example/event/Event",
			[]string{"net/minecraftforge/registries/RegisterEvent"}, nil),
	})
	for _, c := range []struct {
		path string
		want Disposition
	}{{lookup, DispositionClientOnly}, {registers, DispositionKeep}, {event, DispositionKeep}} {
		rep, err := AnalyzeJar(context.Background(), c.path, "mods/"+filepath.Base(c.path), nil)
		if err != nil {
			t.Fatal(err)
		}
		if rep.Disposition != c.want {
			t.Errorf("%s：应为 %s，得到 %s（%s %v，注册 %v）", filepath.Base(c.path), c.want, rep.Disposition, rep.Layer, rep.Reasons, rep.Signals.GameplayRegs)
		}
		if c.want == DispositionKeep && !slices.Contains(rep.Signals.GameplayRegs, "Forge/NeoForgeRegistries") {
			t.Errorf("%s：真往注册表里登记的要算注册了游戏内容：%v", filepath.Base(c.path), rep.Signals.GameplayRegs)
		}
	}
}

// Fabric 发布包里原版的类是 Intermediary 名。
// 一、有 main 入口（Quilt 是 init）的双端模组：注册方块物品的调用认不出来、客户端类又占一半时，也不能按占比判成客户端；
// 只有 client 入口的、声明了 environment=client 的照旧判客户端。
func TestFabricCommonEntrypointIsNotClientByRatio(t *testing.T) {
	dir := t.TempDir()
	initClass := func(cls, iface string) []byte {
		return (&classBuilder{thisClass: cls, interfaces: []string{iface}}).build()
	}
	clientClass := func(cls string) []byte {
		return (&classBuilder{thisClass: cls, interfaces: []string{"net/fabricmc/api/ClientModInitializer"},
			cpClasses: []string{"net/fabricmc/fabric/api/client/rendering/v1/HudRenderCallback"}}).build()
	}
	cases := []struct {
		name string
		path string
		want Disposition
	}{
		{"main 加 client 两个入口", writeTestJar(t, dir, "gadgets.jar", map[string][]byte{
			"fabric.mod.json":                        []byte(`{"schemaVersion":1,"id":"gadgets","version":"1","entrypoints":{"main":["com.gadgets.Gadgets"],"client":["com.gadgets.client.GadgetsClient"]}}`),
			"com/gadgets/Gadgets.class":              initClass("com/gadgets/Gadgets", "net/fabricmc/api/ModInitializer"),
			"com/gadgets/client/GadgetsClient.class": clientClass("com/gadgets/client/GadgetsClient"),
		}), DispositionKeep},
		{"Quilt 的 init 加 client", writeTestJar(t, dir, "qgadgets.jar", map[string][]byte{
			"quilt.mod.json":             []byte(`{"schema_version":1,"quilt_loader":{"id":"qgadgets","version":"1","entrypoints":{"init":"com.q.Init","client_init":"com.q.client.QClient"}}}`),
			"com/q/Init.class":           initClass("com/q/Init", "org/quiltmc/qsl/base/api/entrypoint/ModInitializer"),
			"com/q/client/QClient.class": clientClass("com/q/client/QClient"),
		}), DispositionKeep},
		{"只有 client 入口", writeTestJar(t, dir, "hud.jar", map[string][]byte{
			"fabric.mod.json":          []byte(`{"schemaVersion":1,"id":"hud","version":"1","entrypoints":{"client":["com.hud.client.Hud"]}}`),
			"com/hud/client/Hud.class": clientClass("com/hud/client/Hud"),
		}), DispositionClientOnly},
		// 同时带 mods.toml 的多加载器 jar 在 Forge 上按 mods.toml 加载，fabric.mod.json 里的 main 不跑：照旧按占比判
		{"Forge 加 Fabric 的 jar，fabric 那部分有 main", writeTestJar(t, dir, "multi.jar", map[string][]byte{
			"META-INF/mods.toml":                 []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"multi\"\nversion=\"1\"\n"),
			"fabric.mod.json":                    []byte(`{"schemaVersion":1,"id":"multi","version":"1","entrypoints":{"main":["com.multi.Multi"],"client":["com.multi.client.MultiClient"]}}`),
			"com/multi/Multi.class":              initClass("com/multi/Multi", "net/fabricmc/api/ModInitializer"),
			"com/multi/client/MultiClient.class": clientClass("com/multi/client/MultiClient"),
		}), DispositionClientOnly},
		{"写明 environment=client，带 main 也照旧", writeTestJar(t, dir, "zoom.jar", map[string][]byte{
			"fabric.mod.json":                  []byte(`{"schemaVersion":1,"id":"zoom","version":"1","environment":"client","entrypoints":{"main":["com.zoom.Zoom"],"client":["com.zoom.client.ZoomClient"]}}`),
			"com/zoom/Zoom.class":              initClass("com/zoom/Zoom", "net/fabricmc/api/ModInitializer"),
			"com/zoom/client/ZoomClient.class": clientClass("com/zoom/client/ZoomClient"),
		}), DispositionClientOnly},
	}
	for _, c := range cases {
		rep, err := AnalyzeJar(context.Background(), c.path, "mods/"+filepath.Base(c.path), nil)
		if err != nil {
			t.Fatal(err)
		}
		if rep.Disposition != c.want {
			t.Errorf("%s：应为 %s，得到 %s（%s %v）", c.name, c.want, rep.Disposition, rep.Layer, rep.Reasons)
		}
	}
}

// 二、Intermediary 名的注册调用（Registry.register 是 class_2378 的 method_10230 等）和方块、物品父类认作游戏内容；
// 光读注册表（class_7923 是 BuiltInRegistries，取 ID 是 class_2378 的别的方法）不算（同 12-05 定的 ForgeRegistries 那条）。
// 样本没有 main 入口，客户端类占一半：认不出注册就会按占比判成客户端。
func TestFabricIntermediaryRegistrations(t *testing.T) {
	dir := t.TempDir()
	client := (&classBuilder{thisClass: "com/x/client/XClient",
		cpClasses: []string{"net/fabricmc/fabric/api/client/rendering/v1/HudRenderCallback"}}).build()
	mk := func(name string, cls *classBuilder) string {
		return writeTestJar(t, dir, name+".jar", map[string][]byte{
			"fabric.mod.json":            []byte(`{"schemaVersion":1,"id":"` + name + `","version":"1"}`),
			cls.thisClass + ".class":     cls.build(),
			"com/x/client/XClient.class": client,
		})
	}
	cases := []struct {
		path  string
		want  Disposition
		label string
	}{
		{mk("registers", &classBuilder{thisClass: "com/x/Registers", cpClasses: []string{"net/minecraft/class_7923"},
			cpMembers: [][2]string{{"net/minecraft/class_7923", "field_41175"}, {"net/minecraft/class_2378", "method_10230"}}}), DispositionKeep, "Registry.register"},
		{mk("registers_key", &classBuilder{thisClass: "com/x/RegistersKey",
			cpMembers: [][2]string{{"net/minecraft/class_2378", "method_39197"}}}), DispositionKeep, "Registry.register"},
		{mk("block", &classBuilder{thisClass: "com/x/MyBlock", superClass: "net/minecraft/class_2248"}), DispositionKeep, "extends:Block"},
		{mk("item", &classBuilder{thisClass: "com/x/MyItem", superClass: "net/minecraft/class_1792"}), DispositionKeep, "extends:Item"},
		{mk("lookup", &classBuilder{thisClass: "com/x/Lookup", cpClasses: []string{"net/minecraft/class_7923"},
			cpMembers: [][2]string{{"net/minecraft/class_7923", "field_41178"}, {"net/minecraft/class_2378", "method_10221"}}}), DispositionClientOnly, ""},
	}
	for _, c := range cases {
		rep, err := AnalyzeJar(context.Background(), c.path, "mods/"+filepath.Base(c.path), nil)
		if err != nil {
			t.Fatal(err)
		}
		if rep.Disposition != c.want || (c.label != "" && !slices.Contains(rep.Signals.GameplayRegs, c.label)) ||
			(c.label == "" && len(rep.Signals.GameplayRegs) != 0) {
			t.Errorf("%s：应为 %s、认出 %q，得到 %s（%s %v，注册 %v）", filepath.Base(c.path), c.want, c.label, rep.Disposition, rep.Layer, rep.Reasons, rep.Signals.GameplayRegs)
		}
	}
}

// 三、Fabric 模组的方块、物品类（父类是 Intermediary 名）直接引用客户端的类，同 Mojang 名的一样标高风险、留着
// （2026-12-06 Carbon 复核 R4-2，原来认「玩法类」的那份父类表只有 Mojang 名）。Intermediary 包里原版的客户端类也是
// class_NNN，认不出来；认得出来的是 Fabric API 的客户端模块、blaze3d、lwjgl 这些不改名的，样本用 Fabric API 的。
func TestFabricIntermediaryGameplayClientLeak(t *testing.T) {
	dir := t.TempDir()
	for _, super := range []string{"net/minecraft/class_2248", "net/minecraft/class_1792"} {
		path := writeTestJar(t, dir, filepath.Base(super)+".jar", map[string][]byte{
			"fabric.mod.json": []byte(`{"schemaVersion":1,"id":"leak","version":"1","entrypoints":{"main":["com.leak.Leak"]}}`),
			"com/leak/Leak.class": (&classBuilder{thisClass: "com/leak/Leak", interfaces: []string{"net/fabricmc/api/ModInitializer"},
				cpMembers: [][2]string{{"net/minecraft/class_2378", "method_10230"}}}).build(),
			"com/leak/LeakyBlock.class": (&classBuilder{thisClass: "com/leak/LeakyBlock", superClass: super,
				cpClasses: []string{"net/fabricmc/fabric/api/client/rendering/v1/ColorProviderRegistry"}}).build(),
		})
		rep, err := AnalyzeJar(context.Background(), path, "mods/"+filepath.Base(path), nil)
		if err != nil {
			t.Fatal(err)
		}
		if rep.Disposition != DispositionKeep || !rep.SidednessRisk || rep.Layer != LayerSidednessRisk {
			t.Errorf("%s：应留着并标高风险，得到 %s %s risk=%v（%v）", super, rep.Disposition, rep.Layer, rep.SidednessRisk, rep.Reasons)
		}
	}
}

func TestDualSideWithClientLeakBecomesSidednessRiskKept(t *testing.T) {
	dir := t.TempDir()

	// Dual-side mod with DeferredRegister + data/ recipes AND unguarded Minecraft.getInstance() in @Mod class!
	buggyDualSide := writeTestJar(t, dir, "buggy-dual-side.jar", map[string][]byte{
		"META-INF/mods.toml": []byte(`
modLoader="javafml"
loaderVersion="[47,)"
[[mods]]
modId="buggy_rpg"
version="1.0.0"
`),
		"data/buggy_rpg/recipes/magic_sword.json": []byte(`{"type":"minecraft:crafting_shaped"}`),
		"com/buggy/BuggyRpgMod.class": (&classBuilder{
			thisClass: "com/buggy/BuggyRpgMod",
			cpClasses: []string{
				"net/minecraftforge/registries/DeferredRegister",
				"net/minecraft/client/Minecraft",
			},
			visAnns: []annSpec{
				{desc: "Lnet/minecraftforge/fml/common/Mod;", strKV: map[string]string{"value": "buggy_rpg"}},
			},
		}).build(),
	})

	rep, err := AnalyzeJar(context.Background(), buggyDualSide, "mods/buggy-dual-side.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar failed: %v", err)
	}
	if rep.Disposition != DispositionKeep {
		t.Fatalf("MANDATORY RULE VIOLATED: dual-side mod with client leak must be KEPT, got %s", rep.Disposition)
	}
	if !rep.SidednessRisk || rep.Layer != LayerSidednessRisk {
		t.Fatalf("expected SidednessRisk=true and Layer=sidedness-risk, got risk=%v layer=%s", rep.SidednessRisk, rep.Layer)
	}
	if len(rep.SidednessEvidence) == 0 {
		t.Fatalf("expected SidednessEvidence to contain offending class")
	}

	// Properly guarded dual-side mod using DistExecutor MUST be kept WITHOUT SidednessRisk
	safeDualSide := writeTestJar(t, dir, "safe-dual-side.jar", map[string][]byte{
		"META-INF/mods.toml": []byte(`
modLoader="javafml"
loaderVersion="[47,)"
[[mods]]
modId="safe_rpg"
version="1.0.0"
`),
		"data/safe_rpg/loot_tables/boss.json": []byte(`{}`),
		"com/safe/SafeRpgMod.class": (&classBuilder{
			thisClass: "com/safe/SafeRpgMod",
			cpClasses: []string{
				"net/minecraftforge/registries/DeferredRegister",
				"net/minecraftforge/fml/DistExecutor",
				"net/minecraft/client/Minecraft",
			},
			visAnns: []annSpec{
				{desc: "Lnet/minecraftforge/fml/common/Mod;", strKV: map[string]string{"value": "safe_rpg"}},
			},
		}).build(),
	})
	repSafe, err := AnalyzeJar(context.Background(), safeDualSide, "mods/safe-dual-side.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar failed: %v", err)
	}
	if repSafe.Disposition != DispositionKeep || repSafe.SidednessRisk {
		t.Fatalf("guarded dual-side mod should be kept without SidednessRisk, got disp=%s risk=%v ev=%v",
			repSafe.Disposition, repSafe.SidednessRisk, repSafe.SidednessEvidence)
	}
}

func TestL3WhitelistAndDependencyChainClosure(t *testing.T) {
	// Scenario A: konkrete + melody only depended on by fancymenu -> both pruned via dep-chain
	dirA := t.TempDir()
	writeTestJar(t, dirA, "ftbquests.jar", map[string][]byte{
		"META-INF/mods.toml":    []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"ftbquests\"\n"),
		"ftbquests.mixins.json": []byte(`{"package":"dev.ftb.quests.mixin","client":["ClientMixin"]}`),
	})
	writeTestJar(t, dirA, "fancymenu.jar", map[string][]byte{
		"META-INF/mods.toml": []byte(`
modLoader="javafml"
[[mods]]
modId="fancymenu"
[[dependencies.fancymenu]]
modId="konkrete"
mandatory=true
side="BOTH"
[[dependencies.fancymenu]]
modId="melody"
mandatory=true
side="BOTH"
`),
	})
	writeTestJar(t, dirA, "konkrete.jar", map[string][]byte{
		"META-INF/mods.toml":   []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"konkrete\"\n"),
		"konkrete.mixins.json": []byte(`{"package":"de.keksuccino.konkrete","client":["MixinMinecraft"]}`),
	})
	writeTestJar(t, dirA, "melody.jar", map[string][]byte{
		"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"melody\"\n"),
		"melody.mixins.json": []byte(`{"package":"de.keksuccino.melody","client":["MixinSoundEngine"]}`),
	})

	packA, err := AnalyzeDir(context.Background(), dirA, AnalyzeOptions{})
	if err != nil {
		t.Fatalf("AnalyzePack dirA failed: %v", err)
	}
	byID := map[string]ModReport{}
	for _, r := range packA.Mods {
		byID[r.Meta.ID] = r
	}
	if byID["ftbquests"].Disposition != DispositionKeep || byID["ftbquests"].Layer != LayerWhitelist {
		t.Fatalf("ftbquests must be kept by whitelist, got %s (%s)", byID["ftbquests"].Disposition, byID["ftbquests"].Layer)
	}
	if byID["fancymenu"].Disposition != DispositionClientOnly || byID["fancymenu"].Layer != LayerL3 {
		t.Fatalf("fancymenu must be L3 client-only, got %s (%s)", byID["fancymenu"].Disposition, byID["fancymenu"].Layer)
	}
	if byID["konkrete"].Disposition != DispositionClientOnly || byID["konkrete"].Layer != LayerDepChain {
		t.Fatalf("konkrete must be dep-chain client-only, got %s (%s): %v", byID["konkrete"].Disposition, byID["konkrete"].Layer, byID["konkrete"].Reasons)
	}
	if byID["melody"].Disposition != DispositionClientOnly || byID["melody"].Layer != LayerDepChain {
		t.Fatalf("melody must be dep-chain client-only, got %s (%s): %v", byID["melody"].Disposition, byID["melody"].Layer, byID["melody"].Reasons)
	}

	// Scenario B: A kept server mod ALSO depends on konkrete -> konkrete MUST BE KEPT, melody still pruned!
	dirB := t.TempDir()
	writeTestJar(t, dirB, "fancymenu.jar", map[string][]byte{
		"META-INF/mods.toml": []byte(`
modLoader="javafml"
[[mods]]
modId="fancymenu"
[[dependencies.fancymenu]]
modId="konkrete"
mandatory=true
[[dependencies.fancymenu]]
modId="melody"
mandatory=true
`),
	})
	writeTestJar(t, dirB, "konkrete.jar", map[string][]byte{
		"META-INF/mods.toml":   []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"konkrete\"\n"),
		"konkrete.mixins.json": []byte(`{"package":"de.keksuccino.konkrete","client":["MixinMinecraft"]}`),
	})
	writeTestJar(t, dirB, "melody.jar", map[string][]byte{
		"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"melody\"\n"),
		"melody.mixins.json": []byte(`{"package":"de.keksuccino.melody","client":["MixinSoundEngine"]}`),
	})
	writeTestJar(t, dirB, "server_helper.jar", map[string][]byte{
		"META-INF/mods.toml": []byte(`
modLoader="javafml"
[[mods]]
modId="server_helper"
[[dependencies.server_helper]]
modId="konkrete"
mandatory=true
side="BOTH"
[[dependencies.server_helper]]
modId="missing_lib"
mandatory=true
side="BOTH"
`),
		"data/server_helper/recipes/r.json": []byte(`{}`),
	})

	packB, err := AnalyzeDir(context.Background(), dirB, AnalyzeOptions{})
	if err != nil {
		t.Fatalf("AnalyzePack dirB failed: %v", err)
	}
	byIDB := map[string]ModReport{}
	for _, r := range packB.Mods {
		byIDB[r.Meta.ID] = r
	}
	if byIDB["konkrete"].Disposition != DispositionKeep {
		t.Fatalf("konkrete MUST BE KEPT when depended on by kept server_helper! got %s: %v", byIDB["konkrete"].Disposition, byIDB["konkrete"].Reasons)
	}
	if byIDB["melody"].Disposition != DispositionClientOnly || byIDB["melody"].Layer != LayerDepChain {
		t.Fatalf("melody should still be dep-chain pruned, got %s (%s)", byIDB["melody"].Disposition, byIDB["melody"].Layer)
	}
	foundMissing := false
	for _, w := range packB.Warnings {
		if w.Code == "missing-dependency" && strings.Contains(w.Message, "missing_lib") {
			foundMissing = true
		}
	}
	if !foundMissing {
		t.Fatalf("expected missing-dependency warning for missing_lib, got %v", packB.Warnings)
	}
}

func TestQuiltCoremodAndErrorHandling(t *testing.T) {
	dir := t.TempDir()

	quiltClient := writeTestJar(t, dir, "quilt-client.jar", map[string][]byte{
		"quilt.mod.json": []byte(`{
			"schema_version": 1,
			"quilt_loader": {
				"id": "quilt_hud",
				"version": "1.0.0",
				"metadata": {"name": "Quilt HUD"},
				"provides": [{"id": "quilt_hud_alias"}],
				"depends": [{"id": "java", "versions": ">=17"}]
			},
			"minecraft": {"environment": "client"},
			"mixin": ["quilt_hud.mixins.json"]
		}`),
		"quilt_hud.mixins.json": []byte(`{"package":"com.quilt.hud","client":["HudMixin"]}`),
	})
	repQ, err := AnalyzeJar(context.Background(), quiltClient, "mods/quilt-client.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar quilt failed: %v", err)
	}
	if repQ.Disposition != DispositionClientOnly || repQ.Layer != LayerL1 {
		t.Fatalf("expected Quilt L1 client-only, got %s (%s)", repQ.Disposition, repQ.Layer)
	}
	if !slices.Contains(repQ.Meta.Also, "quilt_hud_alias") {
		t.Fatalf("unexpected quilt metadata: also=%v", repQ.Meta.Also)
	}

	// Corrupt jar should return an error from AnalyzeJar, and produce a parse-error warning in AnalyzePack.
	corrupt := filepath.Join(dir, "broken.jar")
	if err := os.WriteFile(corrupt, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := AnalyzeJar(context.Background(), corrupt, "mods/broken.jar", nil); err == nil {
		t.Fatalf("expected error on corrupt jar")
	}

	// IndexHint env.server=unsupported (L1)
	_ = writeTestJar(t, dir, "hinted.jar", map[string][]byte{
		"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"hinted_mod\"\nversion=\"1.0\"\n"),
	})
	pack, err := AnalyzeDir(context.Background(), dir, AnalyzeOptions{
		IndexHints: map[string]IndexHint{
			"mods/hinted.jar": {RelPath: "mods/hinted.jar", EnvClient: "required", EnvServer: "unsupported"},
		},
	})
	if err != nil {
		t.Fatalf("AnalyzePack failed: %v", err)
	}
	var foundHinted, foundParseWarn bool
	for _, r := range pack.Mods {
		if r.Meta.ID == "hinted_mod" {
			foundHinted = true
			if r.Disposition != DispositionClientOnly || r.Layer != LayerL1 {
				t.Fatalf("expected hinted_mod L1 client-only, got %s (%s)", r.Disposition, r.Layer)
			}
		}
	}
	for _, w := range pack.Warnings {
		if w.Code == "parse-error" && w.File == "broken.jar" {
			foundParseWarn = true
		}
	}
	if !foundHinted || !foundParseWarn {
		t.Fatalf("missing expected results: hinted=%v parseWarn=%v", foundHinted, foundParseWarn)
	}
}

// 模组页不看、只有分类看的那部分声明（modinfo 的 Extra*）要并进分类用的元数据：mods.toml 旁边那份 fabric.mod.json 的
// 环境、ID、mixin，quilt.mod.json 的依赖。
func TestExtraDeclarationsReachClassification(t *testing.T) {
	dir := t.TempDir()
	dual := writeTestJar(t, dir, "dual.jar", map[string][]byte{
		"META-INF/neoforge.mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"zoomy\"\nversion=\"1\"\n"),
		"fabric.mod.json":             []byte(`{"id":"zoomy_fabric","environment":"client","mixins":["zoomy.fabric.mixins.json"]}`),
	})
	rep, err := AnalyzeJar(context.Background(), dual, "mods/dual.jar", nil)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Meta.Env != "client" || !slices.Contains(rep.Meta.Also, "zoomy_fabric") || !slices.Contains(rep.Meta.Mixins, "zoomy.fabric.mixins.json") ||
		rep.Disposition != DispositionClientOnly {
		t.Errorf("NeoForge 加 Fabric 的 jar：%+v %s %v", rep.Meta, rep.Disposition, rep.Reasons)
	}
	q := writeTestJar(t, dir, "q.jar", map[string][]byte{
		"quilt.mod.json": []byte(`{"quilt_loader":{"id":"qm","version":"1","depends":["qsl"]},"mixin":"qm.mixins.json"}`),
	})
	rep, err = AnalyzeJar(context.Background(), q, "mods/q.jar", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Meta.Deps) != 1 || rep.Meta.Deps[0].ID != "qsl" || !slices.Contains(rep.Meta.Mixins, "qm.mixins.json") {
		t.Errorf("Quilt 的依赖和 mixin：%+v", rep.Meta)
	}
}

func TestTargetLoaderClientSignals(t *testing.T) {
	for _, target := range []struct{ loader, descriptor, wantLoader string }{
		{"forge", "META-INF/mods.toml", "forge"},
		{"neoforge", "META-INF/neoforge.mods.toml", "neoforge"},
		{"neoforge", "META-INF/mods.toml", "forge"},
	} {
		for _, tc := range []struct{ name, signal string }{
			{"environment", `"environment":"client"`},
			{"entrypoint", `"entrypoints":{"client":["example.Hud"]}`},
			{"mixin", `"mixins":[{"config":"configs/hud.json","environment":"client"}]`},
		} {
			t.Run(target.loader+"/"+target.wantLoader+"/"+tc.name, func(t *testing.T) {
				dir := t.TempDir()
				writeTestJar(t, dir, "dual.jar", map[string][]byte{
					target.descriptor:  []byte("[[mods]]\nmodId=\"hud\"\nversion=\"1\"\n[[dependencies.hud]]\nmodId=\"minecraft\"\nmandatory=true\n"),
					"fabric.mod.json":  []byte(`{"id":"fab_hud","version":"2","provides":["fab_api"],"depends":{"fab_lib":"*"},` + tc.signal + `}`),
					"configs/hud.json": []byte(`{"mixins":["Overlay"]}`),
				})
				pack, err := AnalyzeDir(context.Background(), dir, AnalyzeOptions{Loader: target.loader})
				if err != nil || len(pack.Mods) != 1 {
					t.Fatalf("读取模组失败：%v %v", pack, err)
				}
				r := pack.Mods[0]
				m := r.Meta
				if m.Loader != target.wantLoader || m.ID != "hud" || m.Version != "1" || len(m.Also) != 0 || len(m.Deps) != 1 || m.Deps[0].ID != "minecraft" {
					t.Errorf("模组身份和依赖应取自目标加载器：%+v", m)
				}
				if r.Group() != GroupClient || !r.DefaultDisable() {
					t.Errorf("应判为仅客户端并默认禁用，实际为 %s", r.Group())
				}
			})
		}
	}
}

func TestMultiLoaderCoreWrapperAndIgnoreAllWithClientMixins(t *testing.T) {
	dir := t.TempDir()

	// 1. Multi-loader IModLocator wrapper containing mod.jar (client entrypoint) + META-INF/core/forge1.20.jar
	modInnerJar := buildJarBytes(t, map[string][]byte{
		"fabric.mod.json": []byte(`{
			"schemaVersion": 1,
			"id": "wrapper_hud",
			"version": "1.0.0",
			"entrypoints": {"client": ["com.wrapper.ClientInit"]}
		}`),
		"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"wrapper_hud\"\nversion=\"1.0.0\"\n"),
	})
	coreForgeJar := buildJarBytes(t, map[string][]byte{
		"mixin.wrapper.json": []byte(`{"package":"com.wrapper.mixin","mixins":["CameraMixin","LivingEntityAccessor"]}`),
		"com/wrapper/mixin/CameraMixin.class": (&classBuilder{
			thisClass: "com/wrapper/mixin/CameraMixin",
			cpClasses: []string{"net/minecraft/client/Camera"},
			invisAnns: []annSpec{{
				desc:   "Lorg/spongepowered/asm/mixin/Mixin;",
				clsArr: map[string][]string{"value": {"Lnet/minecraft/client/Camera;"}},
			}},
		}).build(),
		"com/wrapper/mixin/LivingEntityAccessor.class": (&classBuilder{
			thisClass: "com/wrapper/mixin/LivingEntityAccessor",
			invisAnns: []annSpec{{
				desc:   "Lorg/spongepowered/asm/mixin/Mixin;",
				clsArr: map[string][]string{"value": {"Lnet/minecraft/world/entity/LivingEntity;"}},
			}},
		}).build(),
		"com/wrapper/RenderHelper.class": (&classBuilder{
			thisClass: "com/wrapper/RenderHelper",
			cpClasses: []string{"net/minecraft/client/gui/GuiGraphics"},
		}).build(),
	})
	wrapperJar := writeTestJar(t, dir, "WrapperMod-1.0.jar", map[string][]byte{
		"fabric.mod.json": []byte(`{"schemaVersion":1,"id":"wrapper_modloader","version":"1.0.0"}`),
		"META-INF/services/net.minecraftforge.forgespi.locating.IModLocator": []byte("com.wrapper.Locator\n"),
		"mod.jar":                     modInnerJar,
		"META-INF/core/forge1.20.jar": coreForgeJar,
	})

	repWrap, err := AnalyzeJar(context.Background(), wrapperJar, "mods/WrapperMod-1.0.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar wrapper failed: %v", err)
	}
	if repWrap.Disposition != DispositionClientOnly || repWrap.Layer != LayerL2 {
		t.Fatalf("expected wrapper mod to be L2 client-only, got %s (%s): %v",
			repWrap.Disposition, repWrap.Layer, repWrap.Reasons)
	}

	// 2. Client mod with IGNORE_ALL_VERSION, embedded API jar containing only data/*/tags/*,
	// @Mixin extending Block, and common mixins referencing LocalPlayer.
	apiJar := buildJarBytes(t, map[string][]byte{
		"META-INF/mods.toml":                          []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"client_crosshair_api\"\nversion=\"1.0\"\ndisplayTest=\"IGNORE_ALL_VERSION\"\n"),
		"data/client_crosshair/tags/items/tools.json": []byte(`{"values":[]}`),
	})
	crosshairJar := writeTestJar(t, dir, "client-crosshair.jar", map[string][]byte{
		"META-INF/mods.toml": []byte(`
modLoader="javafml"
[[mods]]
modId="client_crosshair"
version="1.0.0"
displayTest="IGNORE_ALL_VERSION"
`),
		"META-INF/jarjar/metadata.json": []byte(`{"jars":[{"path":"META-INF/jars/api.jar"}]}`),
		"META-INF/jars/api.jar":         apiJar,
		"client_crosshair.mixins.json":  []byte(`{"package":"com.ch.mixin","mixins":["BaseBlockMixin"],"client":["GuiMixin"]}`),
		"com/ch/mixin/BaseBlockMixin.class": (&classBuilder{
			thisClass:  "com/ch/mixin/BaseBlockMixin",
			superClass: "net/minecraft/world/level/block/Block",
			cpClasses:  []string{"net/minecraft/client/player/LocalPlayer"},
			invisAnns: []annSpec{{
				desc:   "Lorg/spongepowered/asm/mixin/Mixin;",
				clsArr: map[string][]string{"value": {"Lnet/minecraft/world/level/block/Block;"}},
			}},
		}).build(),
	})

	repCH, err := AnalyzeJar(context.Background(), crosshairJar, "mods/client-crosshair.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar crosshair failed: %v", err)
	}
	if repCH.Disposition != DispositionClientOnly || repCH.Layer != LayerL2 {
		t.Fatalf("expected IGNORE_ALL_VERSION + common LocalPlayer mixin to be L2 client-only, got %s (%s): %v",
			repCH.Disposition, repCH.Layer, repCH.Reasons)
	}

	// 3. Client coremod whose @Mod entrypoint unguardedly references net/minecraft/client/*
	// with zero data/ or gameplay regs -> must be L2 client-only (NOT kept as sidedness-risk).
	clientCoremodJar := writeTestJar(t, dir, "client-coremod.jar", map[string][]byte{
		"META-INF/mods.toml":     []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"client_coremod\"\nversion=\"1.0.0\"\n"),
		"META-INF/coremods.json": []byte(`{"t":"coremods/t.js"}`),
		"com/cm/ClientCoreMod.class": (&classBuilder{
			thisClass: "com/cm/ClientCoreMod",
			cpClasses: []string{"net/minecraft/client/searchtree/SuffixArray"},
			visAnns: []annSpec{{
				desc:  "Lnet/minecraftforge/fml/common/Mod;",
				strKV: map[string]string{"value": "client_coremod"},
			}},
		}).build(),
		"com/cm/HelperA.class": (&classBuilder{thisClass: "com/cm/HelperA"}).build(),
		"com/cm/HelperB.class": (&classBuilder{thisClass: "com/cm/HelperB"}).build(),
	})
	repCM, err := AnalyzeJar(context.Background(), clientCoremodJar, "mods/client-coremod.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar client-coremod failed: %v", err)
	}
	if repCM.Disposition != DispositionClientOnly || repCM.Layer != LayerL2 {
		t.Fatalf("expected client coremod with unguarded @Mod client ref to be L2 client-only, got %s (%s): %v",
			repCM.Disposition, repCM.Layer, repCM.Reasons)
	}

	// Server coremod with zero client refs must still be kept.
	serverCoremodJar := writeTestJar(t, dir, "server-coremod.jar", map[string][]byte{
		"META-INF/mods.toml":     []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"server_coremod\"\nversion=\"1.0.0\"\n"),
		"META-INF/coremods.json": []byte(`{"s":"coremods/s.js"}`),
		"com/cm/ServerCoreMod.class": (&classBuilder{
			thisClass: "com/cm/ServerCoreMod",
			visAnns: []annSpec{{
				desc:  "Lnet/minecraftforge/fml/common/Mod;",
				strKV: map[string]string{"value": "server_coremod"},
			}},
		}).build(),
	})
	repSCM, err := AnalyzeJar(context.Background(), serverCoremodJar, "mods/server-coremod.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar server-coremod failed: %v", err)
	}
	if repSCM.Disposition != DispositionKeep {
		t.Fatalf("expected server coremod with zero client refs to be kept, got %s (%s): %v",
			repSCM.Disposition, repSCM.Layer, repSCM.Reasons)
	}

	// 4. Dual-side library with common @Mod + NeoForge @Mod(value="...", dist=Dist.CLIENT) client entrypoint
	// must stay KEPT without SidednessRisk or false client-only classification.
	dualDistMod := writeTestJar(t, dir, "dual-dist-lib.jar", map[string][]byte{
		"META-INF/neoforge.mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"dual_dist_lib\"\nversion=\"1.0.0\"\n"),
		"com/lib/CommonInit.class": (&classBuilder{
			thisClass: "com/lib/CommonInit",
			visAnns: []annSpec{{
				desc:  "Lnet/neoforged/fml/common/Mod;",
				strKV: map[string]string{"value": "dual_dist_lib"},
			}},
		}).build(),
		"com/lib/CommonAPI.class":   (&classBuilder{thisClass: "com/lib/CommonAPI"}).build(),
		"com/lib/CommonUtils.class": (&classBuilder{thisClass: "com/lib/CommonUtils"}).build(),
		"com/lib/client/ClientInit.class": (&classBuilder{
			thisClass: "com/lib/client/ClientInit",
			cpClasses: []string{"net/minecraft/client/gui/screens/Screen"},
			visAnns: []annSpec{{
				desc:   "Lnet/neoforged/fml/common/Mod;",
				strKV:  map[string]string{"value": "dual_dist_lib"},
				enumKV: map[string][2]string{"dist": {"Lnet/neoforged/api/distmarker/Dist;", "CLIENT"}},
			}},
		}).build(),
	})
	repDualDist, err := AnalyzeJar(context.Background(), dualDistMod, "mods/dual-dist-lib.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar dual-dist-lib failed: %v", err)
	}
	if repDualDist.Disposition != DispositionKeep || repDualDist.SidednessRisk {
		t.Fatalf("expected dual-dist-lib to be kept without SidednessRisk, got disp=%s risk=%v reasons=%v",
			repDualDist.Disposition, repDualDist.SidednessRisk, repDualDist.Reasons)
	}
}

func TestClientOnlyClearsSidednessRiskAndDiscoversSingularMixinPrefix(t *testing.T) {
	dir := t.TempDir()

	// 1. Known client-only mod (e.g. oculus) that also has common mixins targeting client
	// or unguarded client refs must have SidednessRisk=false, SidednessEvidence=nil,
	// SidednessRiskCount=0, and emit zero sidedness-risk warnings.
	writeTestJar(t, dir, "oculus.jar", map[string][]byte{
		"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"oculus\"\nversion=\"1.8.0\"\n"),
		"oculus.mixins.json": []byte(`{"package":"net.irisshaders.iris.mixin","mixins":["MixinMinecraft"]}`),
		"net/irisshaders/iris/Iris.class": (&classBuilder{
			thisClass: "net/irisshaders/iris/Iris",
			cpClasses: []string{
				"net/minecraftforge/registries/ForgeRegistries",
				"net/minecraft/client/Minecraft",
			},
		}).build(),
		"net/irisshaders/iris/mixin/MixinMinecraft.class": (&classBuilder{
			thisClass: "net/irisshaders/iris/mixin/MixinMinecraft",
			cpClasses: []string{"net/minecraft/client/Minecraft"},
			invisAnns: []annSpec{{
				desc:   "Lorg/spongepowered/asm/mixin/Mixin;",
				clsArr: map[string][]string{"value": {"Lnet/minecraft/client/Minecraft;"}},
			}},
		}).build(),
	})

	// 2. Singular mixin.<name>.json without MANIFEST.MF MixinConfigs must be auto-discovered.
	writeTestJar(t, dir, "singular-mixin.jar", map[string][]byte{
		"META-INF/mods.toml":  []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"singular_hud\"\nversion=\"1.0.0\"\n"),
		"mixin.singular.json": []byte(`{"package":"com.singular.mixin","client":["ClientHudMixin"]}`),
		"com/singular/mixin/ClientHudMixin.class": (&classBuilder{
			thisClass: "com/singular/mixin/ClientHudMixin",
			cpClasses: []string{"net/minecraft/client/gui/Gui"},
			invisAnns: []annSpec{{
				desc:   "Lorg/spongepowered/asm/mixin/Mixin;",
				clsArr: map[string][]string{"value": {"Lnet/minecraft/client/gui/Gui;"}},
			}},
		}).build(),
	})

	pack, err := AnalyzeDir(context.Background(), dir, AnalyzeOptions{})
	if err != nil {
		t.Fatalf("AnalyzePack failed: %v", err)
	}
	if pack.SidednessRiskCount != 0 {
		t.Fatalf("expected SidednessRiskCount=0 for client-only mods, got %d (warnings=%+v)", pack.SidednessRiskCount, pack.Warnings)
	}
	for _, w := range pack.Warnings {
		if w.Code == "sidedness-risk" {
			t.Fatalf("client-only mod must not emit sidedness-risk warning: %+v", w)
		}
	}
	byID := map[string]ModReport{}
	for _, r := range pack.Mods {
		byID[r.Meta.ID] = r
	}
	if r := byID["oculus"]; r.Disposition != DispositionClientOnly || r.SidednessRisk || len(r.SidednessEvidence) != 0 {
		t.Fatalf("oculus must be client-only with cleared sidedness risk, got disp=%s risk=%v ev=%v",
			r.Disposition, r.SidednessRisk, r.SidednessEvidence)
	}
	if r := byID["singular_hud"]; r.Disposition != DispositionClientOnly || !slices.Contains(r.Meta.Mixins, "mixin.singular.json") {
		t.Fatalf("singular_hud must auto-discover mixin.singular.json and classify client-only, got disp=%s mixins=%v",
			r.Disposition, r.Meta.Mixins)
	}
}

func TestSidednessRiskPrecisionIgnoresDatagenAndClientExtensions(t *testing.T) {
	dir := t.TempDir()

	// Dual-side mod whose ONLY client references live in a datagen provider and an IClientItemExtensions inner class
	// must be KEPT with SidednessRisk=false.
	cleanDual := writeTestJar(t, dir, "clean-dual.jar", map[string][]byte{
		"META-INF/mods.toml":             []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"clean_dual\"\nversion=\"1.0.0\"\n"),
		"data/clean_dual/recipes/a.json": []byte(`{}`),
		"com/clean/datagen/MyBlockStates.class": (&classBuilder{
			thisClass:  "com/clean/datagen/MyBlockStates",
			superClass: "net/minecraftforge/client/model/generators/BlockStateProvider",
			cpClasses:  []string{"net/minecraft/client/renderer/RenderType"},
		}).build(),
		"com/clean/item/MagicWand$1.class": (&classBuilder{
			thisClass:  "com/clean/item/MagicWand$1",
			interfaces: []string{"net/minecraftforge/client/extensions/common/IClientItemExtensions"},
			cpClasses:  []string{"net/minecraft/client/model/HumanoidModel"},
		}).build(),
		"com/clean/item/MagicWand.class": (&classBuilder{
			thisClass:  "com/clean/item/MagicWand",
			superClass: "net/minecraft/world/item/Item",
			cpClasses:  []string{"net/minecraftforge/registries/DeferredRegister"},
		}).build(),
	})

	repClean, err := AnalyzeJar(context.Background(), cleanDual, "mods/clean-dual.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar clean-dual failed: %v", err)
	}
	if repClean.Disposition != DispositionKeep || repClean.SidednessRisk {
		t.Fatalf("datagen + IClientItemExtensions must not trigger SidednessRisk, got disp=%s risk=%v ev=%v",
			repClean.Disposition, repClean.SidednessRisk, repClean.SidednessEvidence)
	}

	// Dual-side mod whose common Item subclass directly calls Minecraft.getInstance() must stay KEPT with SidednessRisk=true.
	leakyItem := writeTestJar(t, dir, "leaky-item.jar", map[string][]byte{
		"META-INF/mods.toml":             []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"leaky_item\"\nversion=\"1.0.0\"\n"),
		"data/leaky_item/recipes/a.json": []byte(`{}`),
		"com/leaky/item/BrokenWand.class": (&classBuilder{
			thisClass:  "com/leaky/item/BrokenWand",
			superClass: "net/minecraft/world/item/Item",
			cpClasses:  []string{"net/minecraft/client/Minecraft"},
		}).build(),
	})

	repLeaky, err := AnalyzeJar(context.Background(), leakyItem, "mods/leaky-item.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar leaky-item failed: %v", err)
	}
	if repLeaky.Disposition != DispositionKeep || !repLeaky.SidednessRisk {
		t.Fatalf("common Item referencing Minecraft.getInstance() must stay KEPT with SidednessRisk=true, got disp=%s risk=%v",
			repLeaky.Disposition, repLeaky.SidednessRisk)
	}
}

func TestOnlyInClientPropagationAndBalmNetworking(t *testing.T) {
	dir := t.TempDir()

	// 1. Mod whose @Mod entrypoint unguardedly references an @OnlyIn(Dist.CLIENT) DeferredRegister class
	// (like mob_effects_vfx) must be classified client-only at L2.
	vfxJar := writeTestJar(t, dir, "vfx-only.jar", map[string][]byte{
		"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"custom_vfx\"\nversion=\"1.0.0\"\n"),
		"com/vfx/CustomVFXMod.class": (&classBuilder{
			thisClass: "com/vfx/CustomVFXMod",
			cpClasses: []string{"com/vfx/ClientParticles"},
			visAnns: []annSpec{
				{desc: "Lnet/minecraftforge/fml/common/Mod;", strKV: map[string]string{"value": "custom_vfx"}},
			},
		}).build(),
		"com/vfx/ClientParticles.class": (&classBuilder{
			thisClass: "com/vfx/ClientParticles",
			cpClasses: []string{"net/minecraftforge/registries/DeferredRegister"},
			visAnns: []annSpec{
				{
					desc:   "Lnet/minecraftforge/api/distmarker/OnlyIn;",
					enumKV: map[string][2]string{"value": {"Lnet/minecraftforge/api/distmarker/Dist;", "CLIENT"}},
				},
			},
		}).build(),
	})

	repVFX, err := AnalyzeJar(context.Background(), vfxJar, "mods/vfx-only.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar vfx-only failed: %v", err)
	}
	if repVFX.Disposition != DispositionClientOnly || repVFX.Layer != LayerL2 {
		t.Fatalf("expected L2 client-only for unguarded @Mod -> @OnlyIn(CLIENT) ref, got disp=%s layer=%s reasons=%v",
			repVFX.Disposition, repVFX.Layer, repVFX.Reasons)
	}

	// 2. Mod with majority client GUI classes + BalmNetworking server channel (like TrashSlot) must stay KEPT!
	balmMod := writeTestJar(t, dir, "balm-slot.jar", map[string][]byte{
		"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"balm_slot\"\nversion=\"1.0.0\"\n"),
		"com/slot/ClientGui1.class": (&classBuilder{
			thisClass: "com/slot/ClientGui1",
			cpClasses: []string{"net/minecraft/client/gui/screens/Screen"},
		}).build(),
		"com/slot/ClientGui2.class": (&classBuilder{
			thisClass: "com/slot/ClientGui2",
			cpClasses: []string{"net/minecraft/client/Minecraft"},
		}).build(),
		"com/slot/ModNetworking.class": (&classBuilder{
			thisClass: "com/slot/ModNetworking",
			cpClasses: []string{"net/blay09/mods/balm/api/network/BalmNetworking"},
		}).build(),
	})

	repBalm, err := AnalyzeJar(context.Background(), balmMod, "mods/balm-slot.jar", nil)
	if err != nil {
		t.Fatalf("AnalyzeJar balm-slot failed: %v", err)
	}
	if repBalm.Disposition != DispositionKeep {
		t.Fatalf("expected BalmNetworking mod to be kept, got disp=%s reasons=%v", repBalm.Disposition, repBalm.Reasons)
	}
}

// 照样本调出来的 ID 已去掉：searchonmcmod 不再凭名单判成客户端，hotai 不再凭名单留着。
// 三栏：客户端（把握高）、拿不准（把握中的客户端、有没加保护的客户端引用、读不了的 jar）、服务端。
func TestSampleIDsRemovedAndGroups(t *testing.T) {
	dir := t.TempDir()
	writeTestJar(t, dir, "searchonmcmod.jar", map[string][]byte{
		"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"searchonmcmod\"\nversion=\"1\"\n"),
	})
	clientCls := (&classBuilder{thisClass: "com/h/HudScreen", cpClasses: []string{"net/minecraft/client/Minecraft"}}).build()
	writeTestJar(t, dir, "hotai.jar", map[string][]byte{
		"META-INF/mods.toml":    []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"hotai\"\nversion=\"1\"\n"),
		"com/h/HudScreen.class": clientCls,
	})
	if err := os.WriteFile(filepath.Join(dir, "broken.jar"), []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	pack, err := AnalyzeDir(context.Background(), dir, AnalyzeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]ModReport{}
	for _, m := range pack.Mods {
		by[m.Meta.File] = m
	}
	if r := by["searchonmcmod.jar"]; r.Disposition != DispositionKeep || r.Layer == LayerL3 || r.Group() != GroupServer || r.DefaultDisable() {
		t.Errorf("searchonmcmod 不该再凭名单判成客户端：%+v", r)
	}
	if r := by["hotai.jar"]; r.Layer == LayerWhitelist || r.Disposition != DispositionClientOnly || r.Group() != GroupClient || !r.DefaultDisable() {
		t.Errorf("hotai 不该再凭名单留着（只有客户端的类）：%s %s %v", r.Disposition, r.Layer, r.Reasons)
	}
	if r := by["broken.jar"]; r.Group() != GroupUnsure || r.DefaultDisable() || !strings.Contains(r.Reasons[0], "读不了") {
		t.Errorf("读不了的 jar 应在拿不准那栏、默认留着：%+v", r)
	}
	medium := ModReport{Disposition: DispositionClientOnly, Confidence: "medium"}
	if medium.Group() != GroupUnsure || !medium.DefaultDisable() {
		t.Errorf("把握为中的客户端模组：拿不准那栏、默认禁用")
	}
	risky := ModReport{Disposition: DispositionKeep, SidednessRisk: true}
	if risky.Group() != GroupUnsure || risky.DefaultDisable() {
		t.Errorf("有没加保护的客户端引用的双端模组：拿不准那栏、默认留着")
	}
}
