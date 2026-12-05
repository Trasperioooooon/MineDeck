package modpack

import (
	"archive/zip"
	"errors"
	"strings"
	"testing"

	"minedeck/internal/mcsrc"
)

// ServerPackCreator 打的服务端包，最外层有一份它自己的 manifest.json。2026-11 正式版前检查时，
// 作者拿来的三份真包（BMC4、BMC5 Neo、Prominence II）都是这样，以前被当成 CurseForge 清单去解析，
// 报的是「解析 manifest.json 失败: json: cannot unmarshal string into ...」，没有人话。
const spcManifest = `{"files":["mods/a.jar","config/b.toml"],"minecraftVersion":"1.20.1","modloader":"Forge",` +
	`"modloaderVersion":"47.4.20","serverPackCreatorVersion":"8.1.2"}`

// 只带启动脚本、没装加载器的 ServerPackCreator 包：不当成 CurseForge 清单解析，按现成服务端收下。
// 要哪个加载器包里写明了（variables.txt，没写全再看它自己的 manifest.json），记上 InstallCore，导入时由 MineDeck 下载安装。
// v3.3.0-beta.1 以前这种包只报「看着像现成服务端，但没认出核心和版本」，要用户先解压、跑一遍启动脚本再接管。
func TestServerPackCreatorWithoutLoaderInstallsOnImport(t *testing.T) {
	for name, c := range map[string]struct {
		files  map[string]string
		root   string
		loader string
	}{
		"最外层，variables.txt 没写全，看 manifest.json": {files: map[string]string{
			"manifest.json":     spcManifest,
			"variables.txt":     "MINECRAFT_VERSION=1.20.1\nMODLOADER=Forge\n",
			"start.bat":         "@echo off\r\n",
			"mods/a.jar":        "mod",
			"config/b.toml":     "x = 1\n",
			"server.properties": "server-port=25565\n",
		}, loader: "47.4.20"},
		"variables.txt 写全了，以它为准": {files: map[string]string{ // 服主改版本改的是它，启动脚本照着装的也是它
			"manifest.json": spcManifest,
			"variables.txt": "###\r\n# ServerPack variables\r\n###\r\nMINECRAFT_VERSION=1.20.1\r\nMODLOADER=\"Forge\"\r\nMODLOADER_VERSION=47.4.29\r\nJAVA_ARGS=\"-Xmx4G -Xms2G\"\r\n",
			"start.bat":     "@echo off\r\n",
			"mods/a.jar":    "mod",
		}, loader: "47.4.29"},
		"套一层": {files: map[string]string{
			"BMC4_ServerPack/manifest.json": spcManifest,
			"BMC4_ServerPack/start.bat":     "@echo off\r\n",
			"BMC4_ServerPack/mods/a.jar":    "mod",
		}, root: "BMC4_ServerPack", loader: "47.4.20"},
		"开头带 BOM": {files: map[string]string{ // 用记事本这类存过的
			"manifest.json": "\xef\xbb\xbf" + spcManifest,
			"start.bat":     "@echo off\r\n",
			"mods/a.jar":    "mod",
		}, loader: "47.4.20"},
		"旁边放着认不出的 jar（ServerStarterJar）": {files: map[string]string{
			"variables.txt": "MINECRAFT_VERSION=1.20.1\nMODLOADER=Forge\nMODLOADER_VERSION=47.4.20\n",
			"server.jar":    jarOf(t, map[string]string{"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\r\nMain-Class: net.neoforged.serverstarterjar.Main\r\n\r\n"}),
			"mods/a.jar":    "mod",
		}, loader: "47.4.20"},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := Parse(mkZip(t, c.files))
			if err != nil {
				t.Fatalf("写明了加载器的应收下：%v", err)
			}
			if p.Format != FormatServer || !p.InstallCore || p.Root != c.root || p.Core != mcsrc.CoreForge || p.MC != "1.20.1" || p.Loader != c.loader || p.Launch != "" {
				t.Fatalf("认成了 format=%s installCore=%v root=%q core=%s mc=%s loader=%s launch=%q", p.Format, p.InstallCore, p.Root, p.Core, p.MC, p.Loader, p.Launch)
			}
		})
	}
}

// 包里装好了核心的不走「导入时安装」：照旧按现成服务端解压，variables.txt 里写的是什么都不管。
func TestServerPackCreatorInstalledLoaderWins(t *testing.T) {
	p, err := Parse(mkZip(t, map[string]string{
		"manifest.json": spcManifest,
		"variables.txt": "MINECRAFT_VERSION=1.20.1\nMODLOADER=Forge\nMODLOADER_VERSION=47.4.29\n",
		"mods/a.jar":    "mod",
		"libraries/net/minecraftforge/forge/1.20.1-47.4.20/win_args.txt": "--launchTarget forgeserver --fml.forgeVersion 47.4.20 --fml.mcVersion 1.20.1\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if p.InstallCore || p.Loader != "47.4.20" || p.Launch == "" {
		t.Fatalf("装好了的应以包里那份为准：installCore=%v loader=%s launch=%q", p.InstallCore, p.Loader, p.Launch)
	}
}

// 写明的加载器各认成什么；写得不像样、不认识的算没写，报的还是认不出核心那一句。
func TestDeclaredCore(t *testing.T) {
	vars := func(mc, loader, ver string) []byte {
		return []byte("MINECRAFT_VERSION=" + mc + "\nMODLOADER=" + loader + "\nMODLOADER_VERSION=" + ver + "\n")
	}
	for _, c := range []struct {
		name      string
		vars, man []byte
		want      Declared
		ok        bool
	}{
		{name: "Forge", vars: vars("1.20.1", "Forge", "47.4.29"), want: Declared{Core: mcsrc.CoreForge, MC: "1.20.1", Loader: "47.4.29"}, ok: true},
		{name: "NeoForge", vars: vars("1.21.1", "NeoForge", "21.1.228"), want: Declared{Core: mcsrc.CoreNeoForge, MC: "1.21.1", Loader: "21.1.228"}, ok: true},
		{name: "NeoForge 从 1.20.2 起", vars: vars("1.20.2", "NeoForge", "20.2.88"), want: Declared{Core: mcsrc.CoreNeoForge, MC: "1.20.2", Loader: "20.2.88"}, ok: true},
		{name: "NeoForge 年份版本号", vars: vars("26.1", "NeoForge", "26.1.0.115"), want: Declared{Core: mcsrc.CoreNeoForge, MC: "26.1", Loader: "26.1.0.115"}, ok: true},
		// 1.20.1 那一代 NeoForge 认得出、装不了（和 Quilt 一样）；variables.txt 这样写了，也不拿 manifest.json 里的另一种写法顶上
		{name: "NeoForge 1.20.1 装不了", vars: vars("1.20.1", "NeoForge", "47.1.106"), want: Declared{MC: "1.20.1", Loader: "47.1.106", OldNeo: true}, ok: true},
		{name: "NeoForge 1.20.1 只写在 manifest.json", man: []byte(`{"minecraftVersion":"1.20.1","modloader":"NeoForge","modloaderVersion":"47.1.106"}`), want: Declared{MC: "1.20.1", Loader: "47.1.106", OldNeo: true}, ok: true},
		{name: "NeoForge 1.20.1 不换成 manifest.json 里的 Forge", vars: vars("1.20.1", "NeoForge", "47.1.106"), man: []byte(spcManifest), want: Declared{MC: "1.20.1", Loader: "47.1.106", OldNeo: true}, ok: true},
		// NeoForge 没写加载器版本和 Forge 一样算没写全，再看 manifest.json（1.20.1 那一代也一样，不先说装不了）
		{name: "NeoForge 没写版本", vars: vars("1.21.1", "NeoForge", "")},
		{name: "NeoForge 1.20.1 没写版本，看 manifest.json", vars: vars("1.20.1", "NeoForge", ""), man: []byte(spcManifest), want: Declared{Core: mcsrc.CoreForge, MC: "1.20.1", Loader: "47.4.20"}, ok: true},
		{name: "NeoForge 1.20.1 没写版本，manifest.json 也是那一代", vars: vars("1.20.1", "NeoForge", ""), man: []byte(`{"minecraftVersion":"1.20.1","modloader":"NeoForge","modloaderVersion":"47.1.106"}`), want: Declared{MC: "1.20.1", Loader: "47.1.106", OldNeo: true}, ok: true},
		{name: "Fabric", vars: vars("1.20.1", "Fabric", "0.16.14"), want: Declared{Core: mcsrc.CoreFabric, MC: "1.20.1", Loader: "0.16.14"}, ok: true},
		{name: "Fabric 没写加载器版本", vars: vars("1.20.1", "fabric", ""), want: Declared{Core: mcsrc.CoreFabric, MC: "1.20.1"}, ok: true},
		{name: "Quilt 认得出、不支持", vars: vars("1.20.1", "Quilt", "0.26.0"), want: Declared{MC: "1.20.1", Loader: "0.26.0", Quilt: true}, ok: true},
		{name: "只有 manifest.json", man: []byte(spcManifest), want: Declared{Core: mcsrc.CoreForge, MC: "1.20.1", Loader: "47.4.20"}, ok: true},
		{name: "Forge 没写版本", vars: vars("1.20.1", "Forge", "")},
		{name: "LegacyFabric 不认识", vars: vars("1.8.9", "LegacyFabric", "0.14.22")},
		{name: "没写 Minecraft 版本", vars: vars("", "Forge", "47.4.29")},
		// 这两项要拼进下载地址和安装器的文件名：带分隔符、带 .. 的不收
		{name: "加载器版本带路径", vars: vars("1.20.1", "Forge", "../../evil")},
		{name: "加载器版本带反斜杠", vars: vars("1.20.1", "Forge", `47\..\x`)},
		{name: "Minecraft 版本带路径", vars: vars("1.20.1/../x", "Forge", "47.4.29")},
		{name: "两份都没有"},
		{name: "manifest.json 不是 JSON", man: []byte("不是 JSON")},
		{name: "CurseForge 的 manifest.json", man: []byte(cfManifest("1.20.1", "forge-47.3.0"))},
	} {
		got, ok := DeclaredCore(c.vars, c.man)
		if ok != c.ok || got != c.want {
			t.Errorf("%s：得到 %+v ok=%v，应为 %+v ok=%v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// 写的是 Quilt、1.20.1 那一代 NeoForge、没写明加载器的 Server Pack：前两种说不支持，最后一种还是那句认不出核心（详情里有先装好再接管的办法）。
func TestServerPackWithoutUsableDeclaration(t *testing.T) {
	_, err := Parse(mkZip(t, map[string]string{
		"variables.txt": "MINECRAFT_VERSION=1.20.1\nMODLOADER=Quilt\nMODLOADER_VERSION=0.26.0\n",
		"start.bat":     "@echo off\r\n",
		"mods/a.jar":    "mod",
	}))
	var h interface{ Hint() string }
	if err == nil || !errors.As(err, &h) || !strings.Contains(h.Hint(), "Quilt") {
		t.Fatalf("写明是 Quilt 的应说暂不支持：%v", err)
	}
	// 包里没有装好的核心，解压了直接接管也认不出：要说先运行启动脚本装好再接管，不能照装好了 Quilt 的那句叫人「手动选一个接近的类型」
	if !strings.Contains(err.Error(), "运行包里的启动脚本") || strings.Contains(err.Error(), "接近的类型") {
		t.Fatalf("只带启动脚本的 Quilt 包应说先运行启动脚本装好再接管：%v", err)
	}
	// 1.20.1 那一代 NeoForge：说清是版本不支持（从 1.20.2 起），不报那句认不出（那句教人先装好加载器再接管）
	_, err = Parse(mkZip(t, map[string]string{
		"variables.txt": "MINECRAFT_VERSION=1.20.1\nMODLOADER=NeoForge\nMODLOADER_VERSION=47.1.106\n",
		"start.bat":     "@echo off\r\n",
		"mods/a.jar":    "mod",
	}))
	if err == nil || !errors.As(err, &h) || !strings.Contains(h.Hint(), "1.20.2") || !strings.Contains(err.Error(), "NeoForge 47.1.106（Minecraft 1.20.1）") {
		t.Fatalf("写明是 1.20.1 那一代 NeoForge 的应说从 1.20.2 起才支持：%v", err)
	}
	for name, files := range map[string]map[string]string{
		"LegacyFabric": {
			"variables.txt": "MINECRAFT_VERSION=1.8.9\nMODLOADER=LegacyFabric\nMODLOADER_VERSION=0.14.22\n",
			"start.bat":     "@echo off\r\n",
			"mods/a.jar":    "mod",
		},
		"manifest.json 里没有加载器": {
			"manifest.json": `{"files":["mods/a.jar"],"serverPackCreatorVersion":"8.1.2"}`,
			"start.bat":     "@echo off\r\n",
			"mods/a.jar":    "mod",
		},
		"版本写得不像版本号": {
			"variables.txt": "MINECRAFT_VERSION=1.20.1\nMODLOADER=Forge\nMODLOADER_VERSION=../../x\n",
			"mods/a.jar":    "mod",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(mkZip(t, files))
			var h interface{ Hint() string }
			if err == nil || !errors.As(err, &h) || h.Hint() != "看着像现成服务端，但没认出核心和版本" {
				t.Fatalf("没写明能装的加载器，应报认不出核心：%v", err)
			}
			if strings.Contains(err.Error(), "解析 manifest.json 失败") {
				t.Fatalf("不该当成 CurseForge 清单解析：%v", err)
			}
		})
	}
}

// 装好了加载器的 ServerPackCreator 包：按现成服务端导入。
func TestServerPackCreatorWithInstalledLoader(t *testing.T) {
	p, err := Parse(mkZip(t, map[string]string{
		"manifest.json": spcManifest,
		"mods/a.jar":    "mod",
		"libraries/net/minecraftforge/forge/1.20.1-47.4.20/win_args.txt": "--launchTarget forgeserver --fml.forgeVersion 47.4.20 --fml.mcVersion 1.20.1\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if p.Format != FormatServer || p.Core != mcsrc.CoreForge || p.MC != "1.20.1" || p.Loader != "47.4.20" {
		t.Fatalf("认成了 format=%s core=%s mc=%s loader=%s", p.Format, p.Core, p.MC, p.Loader)
	}
}

// 哪些 manifest.json 算 CurseForge 清单。
func TestCurseForgeManifestDetection(t *testing.T) {
	withType := `{"manifestType":"minecraftModpack","manifestVersion":1,"name":"带类型","overrides":"overrides",` +
		`"minecraft":{"version":"1.20.1","modLoaders":[{"id":"forge-47.3.0","primary":true}]},"files":[]}`
	p, err := Parse(mkZip(t, map[string]string{"manifest.json": withType}))
	if err != nil || p.Format != FormatCurseForge {
		t.Fatalf("写了 manifestType 的应按 CurseForge 解析：%+v %v", p, err)
	}
	// 没写 manifestType、但有 minecraft 那一段：老的或别的工具导出的，仍按 CurseForge
	p, err = Parse(mkZip(t, map[string]string{"manifest.json": cfManifest("1.20.1", "forge-47.3.0")}))
	if err != nil || p.Format != FormatCurseForge {
		t.Fatalf("有 minecraft 段的应按 CurseForge 解析：%+v %v", p, err)
	}
	// manifestType 写的是别的：不算整合包清单；这里也不像服务端，报认不出
	other := `{"manifestType":"somethingElse","minecraft":{"version":"1.20.1"}}`
	if _, err = Parse(mkZip(t, map[string]string{"manifest.json": other, "readme.txt": "x"})); err == nil || strings.Contains(err.Error(), "解析 manifest.json 失败") {
		t.Fatalf("manifestType 不是 minecraftModpack 的不该当 CurseForge 清单：%v", err)
	}
	// 不是 JSON：仍当成清单，让用户看到解析失败的原因
	if _, err = Parse(mkZip(t, map[string]string{"manifest.json": "不是 JSON"})); err == nil || !strings.Contains(err.Error(), "解析 manifest.json 失败") {
		t.Fatalf("坏掉的 manifest.json 应报解析失败：%v", err)
	}
}

// 为了看 manifest.json 的内容解开的总量有上限，每看一份至少扣 indexSniffMin（申报大小写成 0 的也扣）：
// 上限只够看两份时，排在后面的不看内容。最外层的那份按文件名算，成了清单；文件夹里的从严，看不了内容就不算（A40）。
// 几份实际都只有两百来字节：要是只按实际大小扣，都看得了，就都不算清单。
func TestIndexSniffBudget(t *testing.T) {
	entries := [][2]string{{"A/manifest.json", spcManifest}, {"B/manifest.json", spcManifest}, {"C/manifest.json", spcManifest}}
	find := func(entries [][2]string) *indexLoc {
		zr, err := zip.OpenReader(mkZipOrdered(t, entries))
		if err != nil {
			t.Fatal(err)
		}
		defer zr.Close()
		l := newZipLayout(zr.File)
		loc, err := findIndex(zr.File, l, !l.looksLikeServer(""))
		if err != nil {
			t.Fatal(err)
		}
		return loc
	}
	rootLast := append(entries[:2:2], [2]string{"manifest.json", spcManifest})
	if loc := find(entries); loc != nil {
		t.Fatalf("三份都是 ServerPackCreator 的，都不该算清单：%+v", loc)
	}
	if loc := find(rootLast); loc != nil {
		t.Fatalf("最外层那份也是 ServerPackCreator 的，不该算清单：%+v", loc)
	}
	old := indexSniffMax
	indexSniffMax = 2 * indexSniffMin
	defer func() { indexSniffMax = old }()
	if loc := find(entries); loc != nil {
		t.Fatalf("上限只够看两份时，文件夹里的第三份看不了内容，不该算清单：%+v", loc)
	}
	if loc := find(rootLast); loc == nil || loc.kind != FormatCurseForge || loc.root != "" {
		t.Fatalf("上限只够看两份时，最外层排在后面的那份应按文件名算成清单：%+v", loc)
	}
}
