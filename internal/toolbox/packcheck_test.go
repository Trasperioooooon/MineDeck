package toolbox

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// 走转换会话，让预览和改动开关后的复查使用同一份实际从 jar 读到的声明。
func checkPack(t *testing.T, mc, loader, version string, jars map[string][]byte) (*Service, SPView) {
	t.Helper()
	s, file, tm := spEnv(t)
	index := fmt.Sprintf(`{"formatVersion":1,"dependencies":{"minecraft":%q,%q:%q},"files":[]}`, mc, loader, version)
	files := map[string][]byte{"modrinth.index.json": []byte(index)}
	for name, jar := range jars {
		files["overrides/mods/"+name] = jar
	}
	if err := os.WriteFile(file, spZip(t, files), 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := s.GetServerPack(spReady(t, s, tm, file))
	if err != nil {
		t.Fatal(err)
	}
	return s, v
}

func TestPackCheckTargetLoader(t *testing.T) {
	files := map[string][]byte{
		"fabric.mod.json": []byte(`{"id":"fab","version":"1","depends":{"minecraft":"1.20.4","fabricloader":">=0.15"}}`),
		"META-INF/mods.toml": []byte(`[[mods]]
modId="fg"
[[dependencies.fg]]
modId="minecraft"
mandatory=true
versionRange="[1.20.1]"`),
	}
	dual := spZip(t, files)
	files["META-INF/neoforge.mods.toml"] = []byte(`[[mods]]
modId="neo"
[[dependencies.neo]]
modId="minecraft"
type="required"
versionRange="[1.21.1]"`)
	jar := spZip(t, files)
	for _, tc := range []struct{ mc, loader, version, id string }{
		{"1.20.4", "fabric-loader", "0.16.9", "fab"},
		{"1.20.1", "forge", "47.4.29", "fg"},
		{"1.21.1", "neoforge", "21.1.1", "neo"},
	} {
		t.Run(tc.loader, func(t *testing.T) {
			data := jar
			if tc.loader == "fabric-loader" {
				data = dual
			}
			s, v := checkPack(t, tc.mc, tc.loader, tc.version, map[string][]byte{"shared.jar": data})
			if len(v.Mods) != 1 || v.Mods[0].ID != tc.id || v.Mods[0].Loader != string(v.Info.Core) || len(v.Warnings) != 0 {
				t.Fatalf("目标加载器的声明不符：%+v %v", v.Mods, v.Warnings)
			}
			if ws, err := s.CheckServerPack(SPPlanReq{Session: v.ID}); err != nil || len(ws) != 0 {
				t.Fatalf("复查误报：%v %v", ws, err)
			}
		})
	}
}

func TestPackCheckNestedProviders(t *testing.T) {
	lib := spZip(t, map[string][]byte{"fabric.mod.json": []byte(`{"id":"mixinextras","provides":["extra_api"]}`)})
	parent := spZip(t, map[string][]byte{
		"fabric.mod.json":                      []byte(`{"id":"parent","jars":[{"file":"META-INF/jars/mixinextras-fabric.jar"}],"depends":{"mixinextras":"*"}}`),
		"META-INF/jars/mixinextras-fabric.jar": lib,
	})
	consumer := spZip(t, map[string][]byte{"fabric.mod.json": []byte(`{"id":"consumer","depends":{"extra_api":"*"}}`)})
	s, v := checkPack(t, "1.20.4", "fabric-loader", "0.16.9", map[string][]byte{"parent.jar": parent, "consumer.jar": consumer})
	if len(v.Mods) != 2 || len(v.Warnings) != 0 {
		t.Fatalf("应识别内嵌模组和它的 provides：%v", v.Warnings)
	}
	ws, err := s.CheckServerPack(SPPlanReq{Session: v.ID, Choices: map[string]bool{"parent.jar": true}})
	if err != nil || len(ws) != 1 || ws[0].File != "consumer.jar" || ws[0].Code != "missing-dependency" {
		t.Fatalf("禁用外层模组后应缺少内嵌前置：%v %v", ws, err)
	}

	for _, tc := range []struct{ mc, loader, version, descriptor string }{
		{"1.20.1", "forge", "47.4.29", "META-INF/mods.toml"},
		{"1.21.1", "neoforge", "21.1.1", "META-INF/neoforge.mods.toml"},
	} {
		t.Run(tc.loader, func(t *testing.T) {
			inner := spZip(t, map[string][]byte{tc.descriptor: []byte("[[mods]]\nmodId=\"embedded\"\n")})
			jar := spZip(t, map[string][]byte{
				tc.descriptor:                   []byte("[[mods]]\nmodId=\"parent\"\n[[dependencies.parent]]\nmodId=\"embedded\"\nmandatory=true\n"),
				"META-INF/jarjar/metadata.json": []byte(`{"jars":[{"path":"libs/api.jar"}]}`),
				"libs/api.jar":                  inner,
			})
			_, v := checkPack(t, tc.mc, tc.loader, tc.version, map[string][]byte{"parent.jar": jar})
			if len(v.Mods) != 1 || !slices.Contains(v.Mods[0].Also, "embedded") || len(v.Warnings) != 0 {
				t.Fatalf("应识别 Jar-in-Jar：%+v %v", v.Mods, v.Warnings)
			}
		})
	}
}

func TestPackCheckBuiltinDependency(t *testing.T) {
	s, v := checkPack(t, "1.20.4", "fabric-loader", "0.16.9", map[string][]byte{
		"consumer.jar": spZip(t, map[string][]byte{"fabric.mod.json": []byte(`{"id":"consumer","depends":{"mixinextras":"*","extra_api":"*"}}`)}),
		"api.jar":      spZip(t, map[string][]byte{"fabric.mod.json": []byte(`{"id":"extra_api"}`)}),
	})
	if len(v.Warnings) != 0 {
		t.Errorf("加载器自带的前置无需单独安装：%v", v.Warnings)
	}
	ws, err := s.CheckServerPack(SPPlanReq{Session: v.ID, Choices: map[string]bool{"api.jar": true}})
	if err != nil || len(ws) != 1 || ws[0].Code != "missing-dependency" || ws[0].File != "consumer.jar" || !strings.Contains(ws[0].Message, "extra_api") {
		t.Fatalf("复查应只报告已禁用的前置：%v %v", ws, err)
	}
}

func TestPackCheckFabricAPI(t *testing.T) {
	jars := map[string][]byte{
		"consumer.jar": spZip(t, map[string][]byte{"fabric.mod.json": []byte(`{"id":"consumer","depends":{"fabric":"*","mixinextras":"*"}}`)}),
		"api.jar":      spZip(t, map[string][]byte{"fabric.mod.json": []byte(`{"id":"fabric-api","provides":["fabric"]}`)}),
	}
	s, v := checkPack(t, "1.20.4", "fabric-loader", "0.16.9", jars)
	if len(v.Warnings) != 0 {
		t.Fatalf("已启用 Fabric API 时不应提示缺失：%v", v.Warnings)
	}
	ws, err := s.CheckServerPack(SPPlanReq{Session: v.ID, Choices: map[string]bool{"api.jar": true}})
	if err != nil || len(ws) != 1 || ws[0].Code != "missing-dependency" || ws[0].File != "consumer.jar" || !strings.HasSuffix(ws[0].Message, " fabric") {
		t.Fatalf("禁用后应只提醒缺少 fabric：%v %v", ws, err)
	}
	delete(jars, "api.jar")
	_, v = checkPack(t, "1.20.4", "fabric-loader", "0.16.9", jars)
	if len(v.Warnings) != 1 || v.Warnings[0].Code != "missing-dependency" || !strings.HasSuffix(v.Warnings[0].Message, " fabric") {
		t.Fatalf("未安装时应只提醒缺少 fabric：%v", v.Warnings)
	}
}

func TestPackCheckLoaderIDCase(t *testing.T) {
	for _, tc := range []struct{ mc, id, version, descriptor string }{
		{"1.20.1", "Forge", "47.4.29", "META-INF/mods.toml"},
		{"1.21.1", "NeoForge", "21.1.1", "META-INF/neoforge.mods.toml"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			body := fmt.Sprintf(`[[mods]]
modId="consumer"
[[dependencies.consumer]]
modId=%q
mandatory=true
type="required"
versionRange="[99,)"`, tc.id)
			_, v := checkPack(t, tc.mc, strings.ToLower(tc.id), tc.version, map[string][]byte{
				"consumer.jar": spZip(t, map[string][]byte{tc.descriptor: []byte(body)}),
			})
			if len(v.Warnings) != 1 || v.Warnings[0].Code != "host-version" {
				t.Fatalf("应提示加载器版本不符：%v", v.Warnings)
			}
		})
	}
}

func TestPackCheckLegacyForge(t *testing.T) {
	jar := spZip(t, map[string][]byte{
		"mcmod.info": []byte(`[{"modid":"legacy","version":"1"}]`),
		"META-INF/mods.toml": []byte(`[[mods]]
modId="modern"
[[dependencies.modern]]
modId="minecraft"
mandatory=true
versionRange="[1.14.4]"`),
	})
	_, v := checkPack(t, "1.12.2", "forge", "14.23.5.2860", map[string][]byte{"legacy.jar": jar})
	if len(v.Mods) != 1 || v.Mods[0].ID != "legacy" || len(v.Warnings) != 0 {
		t.Fatalf("旧版 Forge 应采用 mcmod.info：%+v %v", v.Mods, v.Warnings)
	}
}

func TestPackCheckRealMismatch(t *testing.T) {
	_, v := checkPack(t, "1.20.4", "fabric-loader", "0.16.9", map[string][]byte{
		"forge.jar": spZip(t, map[string][]byte{"META-INF/mods.toml": []byte("[[mods]]\nmodId=\"fg\"\n")}),
		"newer.jar": spZip(t, map[string][]byte{"fabric.mod.json": []byte(`{"id":"newer","depends":{"minecraft":">=1.21"}}`)}),
	})
	if len(v.Warnings) != 2 || v.Warnings[0].Code != "loader-mismatch" || v.Warnings[0].File != "forge.jar" ||
		v.Warnings[1].Code != "host-version" || v.Warnings[1].File != "newer.jar" {
		t.Fatalf("应报告实际加载器和版本不符：%v", v.Warnings)
	}
}
