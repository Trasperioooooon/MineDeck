package diag

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/mclog"
	"minedeck/internal/modinfo"
)

func load(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

// input 按样本文件名（<规则>@<核心>-….log）组一份输入；本机 16 GB、可用 9 GB，最大内存按启动参数取。
func input(t *testing.T, path string) Input {
	t.Helper()
	lines := load(t, path)
	base := filepath.Base(path)
	core := base
	if _, after, ok := strings.Cut(base, "@"); ok {
		core = after
	}
	core = strings.SplitN(strings.TrimSuffix(core, ".log"), "-", 2)[0]
	in := Input{Lines: lines, Core: core, RAMMB: 16384, AvailMB: 9216, XmxMB: 6144, Port: 25565}
	if strings.Contains(lines[0], "-Xmx4096M") {
		in.XmxMB = 4096
	}
	if strings.Contains(lines[0], "-Xmx16384M") {
		in.XmxMB = 16384
	}
	return in
}

func rulesOf(r Report) []string {
	var out []string
	for _, f := range r.Findings {
		out = append(out, f.Rule)
	}
	return out
}

func find(r Report, rule string) *Finding {
	for i := range r.Findings {
		if r.Findings[i].Rule == rule {
			return &r.Findings[i]
		}
	}
	return nil
}

// 13 类样本全部认出来，而且只认出这一类（不串到别的规则）；设计文档 §5.3 的 13 类都有样本。
// 文件名带 -linux 的是 Linux 上的日志，按 Linux 来认（有的写法只在 Linux 上认，见 javaMissingLibRes）。
func TestPositiveSamples(t *testing.T) {
	files, _ := filepath.Glob("testdata/positive/*.log")
	if len(files) < 13 {
		t.Fatalf("样本太少：%d", len(files))
	}
	old := hostOS
	t.Cleanup(func() { hostOS = old })
	covered := map[string]bool{}
	for _, f := range files {
		want, _, _ := strings.Cut(filepath.Base(f), "@")
		hostOS = old
		if strings.Contains(filepath.Base(f), "-linux.") {
			hostOS = "linux"
		}
		rep := Analyze(input(t, f))
		got := rulesOf(rep)
		if !slices.Equal(got, []string{want}) {
			t.Errorf("%s：认出 %v，应只有 %s", filepath.Base(f), got, want)
			continue
		}
		fd := rep.Findings[0]
		if fd.Title == "" || fd.Summary == "" || len(fd.Fixes) == 0 || len(fd.Evidence) == 0 || (fd.Severity != "error" && fd.Severity != "warn") {
			t.Errorf("%s：结论不全：%+v", filepath.Base(f), fd)
		}
		covered[want] = true
	}
	for _, r := range []string{"missing-deps", "client-only", "wrong-loader", "duplicate-mods", "incompatible-mods", "mixin",
		"java-broken", "java-version", "jvm-option", "core-broken", "port-in-use", "out-of-memory", "watchdog", "eula", "client-mismatch", "broken-config"} {
		if !covered[r] {
			t.Errorf("规则 %s 没有样本", r)
		}
	}
}

// 正常启动的日志不误报：常见的 WARN（refmap、minVersion、配置自动修正、Can't keep up、离线模式）、
// 聊天里打出报错原文、/say 广播、插件运行时的普通异常、用户自己停服，都不算。
func TestNegativeSamples(t *testing.T) {
	files, _ := filepath.Glob("testdata/negative/*.log")
	if len(files) < 5 {
		t.Fatalf("反例太少：%d", len(files))
	}
	for _, f := range files {
		rep := Analyze(input(t, f))
		if len(rep.Findings) != 0 || rep.Crashed {
			t.Errorf("%s 误报：%v crashed=%v %+v", filepath.Base(f), rulesOf(rep), rep.Crashed, rep.Findings)
		}
	}
}

// 各规则取出的细节。
func TestFindingDetails(t *testing.T) {
	get := func(name, rule string, mods ...modinfo.Mod) *Finding {
		t.Helper()
		in := input(t, "testdata/positive/"+name)
		in.Mods = mods
		f := find(Analyze(in), rule)
		if f == nil {
			t.Fatalf("%s 没认出 %s", name, rule)
		}
		return f
	}
	f := get("missing-deps@forge-1.20.1.log", "missing-deps", modinfo.Mod{File: "mowziesmobs-1.6.4.jar", ID: "mowziesmobs"})
	if len(f.Details) != 2 || !strings.Contains(f.Details[0], "mowziesmobs 需要 geckolib（版本 [4.2,)），但没有装") ||
		!strings.Contains(f.Details[1], "装的是 0.5.0.i，版本不对") || !slices.Contains(f.Files, "mowziesmobs-1.6.4.jar") || !slices.Contains(f.Mods, "geckolib") {
		t.Errorf("缺少前置（Forge）：%+v", f)
	}
	f = get("missing-deps@neoforge-1.21.1.log", "missing-deps")
	if len(f.Details) != 2 || !strings.Contains(f.Details[1], "farmersdelight 需要 neoforge（版本 21.1.90 or above），装的是 21.1.77") {
		t.Errorf("缺少前置（NeoForge，ModSorter 和汇总里的同一条只算一次）：%+v", f.Details)
	}
	f = get("missing-deps@fabric-1.21.1.log", "missing-deps")
	if len(f.Details) != 2 || !strings.Contains(f.Details[0], "sodium-extra 需要 fabric-api（版本 任意版本）") || !strings.Contains(f.Details[1], "create 需要 flywheel（版本 0.6.10 or later）") {
		t.Errorf("缺少前置（Fabric）：%+v", f.Details)
	}
	// Connector 转过来的 Fabric 模组：版本范围是空的，前置装了但加载器说不满足（测试报告 E-06，S2 实测日志）
	f = get("missing-deps@forge-1.20.1-connector.log", "missing-deps")
	if len(f.Details) != 2 || !strings.Contains(f.Details[0], "continuity 需要 fabric_api，装的是 0.92.6+1.11.14+1.20.1，加载器认为版本不对") ||
		!strings.Contains(f.Details[1], "continuity 需要 connectormod，装的是 1.0.0-beta.48+1.20.1") {
		t.Errorf("缺少前置（版本范围空着）：%+v", f.Details)
	}
	f = get("client-only@forge-1.20.1.log", "client-only")
	if !slices.Equal(f.Files, []string{"Xaeros_Minimap_24.5.0_Forge_1.20.jar"}) || !slices.Contains(f.Mods, "xaerominimap") || !strings.Contains(f.Summary, "net.minecraft.client.gui.screens.Screen") {
		t.Errorf("客户端模组（堆栈里带 jar 名）：%+v", f)
	}
	f = get("client-only@neoforge-1.21.1.log", "client-only")
	if !slices.Contains(f.Files, "journeymap-neoforge-1.21.1-6.0.0-beta.33.jar") || !slices.Contains(f.Mods, "journeymap") {
		t.Errorf("客户端模组（NeoForge）：%+v", f)
	}
	f = get("wrong-loader@neoforge-1.21.1.log", "wrong-loader")
	if len(f.Files) != 3 || !strings.Contains(strings.Join(f.Details, "|"), "EssentialsX-2.21.0.jar 是插件") {
		t.Errorf("装错加载器：%+v", f)
	}
	if f = get("wrong-loader@paper-1.21.4.log", "wrong-loader"); !slices.Equal(f.Files, []string{"create-1.21.1-6.0.4.jar"}) {
		t.Errorf("插件服里放了模组：%+v", f)
	}
	f = get("duplicate-mods@forge-1.20.1.log", "duplicate-mods")
	if !slices.Equal(f.Mods, []string{"jei"}) || !slices.Equal(f.Files, []string{"jei-1.20.1-forge-15.2.0.27.jar", "jei-1.20.1-forge-15.3.0.4.jar"}) {
		t.Errorf("重复模组：%+v", f)
	}
	f = get("incompatible-mods@neoforge-1.21.1.log", "incompatible-mods")
	if !slices.Equal(f.Mods, []string{"embeddium", "optifine"}) || !slices.Equal(f.Details, []string{"embeddium 声明和 optifine（HD_U_J1）不兼容"}) || len(f.Evidence) != 3 {
		t.Errorf("不兼容（ModSorter 和汇总里的同一对只算一处，留写了版本的；原文两行都留）：%+v", f)
	}
	// mixin：有模组清单时按清单把配置对到 jar；没有时按配置名猜
	f = get("mixin@forge-1.20.1.log", "mixin", modinfo.Mod{File: "create-1.20.1-0.5.1.f.jar", ID: "create", Mixins: []string{"create.mixins.json"}})
	if !slices.Equal(f.Mods, []string{"create"}) || !slices.Equal(f.Files, []string{"create-1.20.1-0.5.1.f.jar"}) {
		t.Errorf("mixin：%+v", f)
	}
	if f = get("mixin@neoforge-1.21.1.log", "mixin"); !slices.Equal(f.Mods, []string{"sodiumextra"}) {
		t.Errorf("mixin（按配置名猜）：%+v", f)
	}
	if f = get("java-version@neoforge-1.21.1.log", "java-version"); !strings.Contains(f.Summary, "需要 Java 21 或更高版本，当前使用的是 Java 17") || !strings.Contains(f.Fixes[0], "Java 21") {
		t.Errorf("Java 版本：%+v", f)
	}
	if f = get("java-version@velocity-4.3.2.log", "java-version"); !strings.Contains(f.Summary, "需要 Java 25 或更高版本，当前使用的是 Java 21") || !strings.Contains(f.Fixes[0], "Java 25") {
		t.Errorf("Velocity 4 用 Java 21 起：%+v", f)
	}
	if f = get("java-version@forge-1.16.5.log", "java-version"); !strings.Contains(f.Fixes[0], "Java 8") {
		t.Errorf("老 Forge：%+v", f)
	}
	if f = get("java-version@neoforge-feature.log", "java-version"); !slices.Equal(f.Mods, []string{"examplemod"}) || !strings.Contains(f.Fixes[0], "javaVersion 21") {
		t.Errorf("NeoForge 声明了 Java 要求：%+v", f)
	}
	if f = get("jvm-option@paper-1.21.4.log", "jvm-option"); !strings.Contains(f.Summary, "ZGenerational") {
		t.Errorf("JVM 参数：%+v", f)
	}
	if f = get("port-in-use@forge-1.20.1.log", "port-in-use"); !strings.Contains(f.Summary, "端口 25566") {
		t.Errorf("端口（取自 Starting Minecraft server on）：%+v", f)
	}
	if f = get("out-of-memory@forge-runtime.log", "out-of-memory"); !strings.Contains(f.Fixes[0], "调到 9216 MB") {
		t.Errorf("运行中内存不够（6 GB → 9 GB，本机 16 GB）：%+v", f.Fixes)
	}
	if f = get("out-of-memory@vanilla-startup.log", "out-of-memory"); !strings.Contains(f.Fixes[0], "调低至 8192 MB") {
		t.Errorf("一启动就内存不够（可用 9 GB）：%+v", f.Fixes)
	}
	if f = get("watchdog@forge-1.20.1.log", "watchdog"); !strings.Contains(f.Summary, "60.00 秒") || !strings.Contains(strings.Join(f.Fixes, ""), "max-tick-time") {
		t.Errorf("看门狗：%+v", f)
	}
	if f = get("eula@vanilla-1.21.1.log", "eula"); !strings.Contains(strings.Join(f.Fixes, ""), "AI 不能替你同意") {
		t.Errorf("EULA：%+v", f)
	}
	f = get("client-mismatch@neoforge-1.21.1.log", "client-mismatch")
	if f.Severity != "warn" || !strings.Contains(f.Summary, "Steve、Bob") || !slices.Equal(f.Mods, []string{"create", "voicechat"}) {
		t.Errorf("好友进不来：%+v", f)
	}
	// 登录阶段断开时日志里是 GameProfile 对象（测试报告 E-06）：横幅只写玩家名
	f = get("client-mismatch@forge-1.20.1.log", "client-mismatch")
	if !strings.HasPrefix(f.Summary, "TesterA连服时") || strings.Contains(f.Summary, "GameProfile") {
		t.Errorf("好友进不来（GameProfile 只取玩家名）：%q", f.Summary)
	}
	for in, want := range map[string]string{
		"Steve": "Steve",
		"com.mojang.authlib.GameProfile@29746d4f[id=<null>,name=TesterA,properties={},legacy=false]": "TesterA",
		"com.mojang.authlib.GameProfile@1a2b3c4d[id=<null>,name=<null>,properties={},legacy=false]":  "",
	} {
		if got := playerName(in); got != want {
			t.Errorf("playerName(%q) = %q，应为 %q", in, got, want)
		}
	}
	if f = get("broken-config@forge-1.20.1.log", "broken-config"); !slices.Equal(f.Details, []string{"create-common.toml"}) || !slices.Equal(f.Mods, []string{"create"}) {
		t.Errorf("配置坏了（Forge）：%+v", f)
	}
	if f = get("broken-config@neoforge-1.21.1.log", "broken-config"); !slices.Equal(f.Details, []string{"config/farmersdelight-common.toml"}) {
		t.Errorf("配置坏了（NeoForge）：%+v", f)
	}
	// Java 无法启动（缺 jvm.dll）：便携版给 javaBroken={major:17}，本机 Java 不给 javaBroken
	f = get("java-broken@forge-1.20.1.log", "java-broken")
	if f.JavaBroken == nil || f.JavaBroken.Major != 17 || !strings.Contains(f.Summary, `bin\server\jvm.dll`) || !strings.Contains(f.Fixes[0], "重新下载 Java 17") {
		t.Errorf("便携 Java 无法启动：%+v", f)
	}
	sysRep := Analyze(Input{
		Lines:     []string{"Error: could not find java.dll"},
		Core:      "paper",
		JavaMajor: 21,
		JavaPath:  `C:\Program Files\Java\jdk-21\bin\java.exe`,
	})
	if sf := find(sysRep, "java-broken"); sf == nil || sf.JavaBroken != nil || !strings.Contains(sf.Summary, "本机 Java") {
		t.Errorf("本机 Java 无法启动不应挂 javaBroken：%+v", sf)
	}
}

// 同一台两百个模组的 Fabric 服务器（Minecraft 1.21.1，Fabric Loader 0.20.1）三种语言的真日志，2026-12-13 在作者的电脑上取的：
// 一段报错里缺前置、版本不对、不兼容、要更高的 Java 都有，三条规则各认各的，三种语言结论一样。
//   - 简体（-zh）是中文 Windows 上用 MineDeck 启动的，只留了开头两行和报错那一段；
//   - 英文（-en）、繁体（-zh-tw）是直接跑 Java、加 -Duser.language、-Duser.country 让加载器换的语言，一行没删。
//
// 三份的头尾两行「[MineDeck] …」都是照 MineDeck 的写法补的（启动参数不是真的），其余是原文。
func TestFabricRealLogs(t *testing.T) {
	for _, l := range []struct{ file, atLeast, above string }{ // 「N 及以上」「N 以上、不含 N」在这种语言里的写法
		{"fabric-1.21.1-zh.log", "%s 及以上版本", "%s 以上任意版本"},
		{"fabric-1.21.1-en.log", "%s or later", "any version after %s"},
		{"fabric-1.21.1-zh-tw.log", "%s 以上（含）", "任何大於 %s 的版本"},
	} {
		in := input(t, "testdata/multi/"+l.file)
		in.Mods = []modinfo.Mod{{File: "dbtools-2.4.6.jar", ID: "dbtools"}, {File: "moonrise-0.1.0.jar", ID: "moonrise"}, {File: "packetevents-2.15.0.jar", ID: "packetevents-fabric-official"}}
		rep := Analyze(in)
		if got := rulesOf(rep); !slices.Equal(got, []string{"missing-deps", "incompatible-mods", "java-version"}) {
			t.Errorf("%s：认出 %v", l.file, got)
			continue
		}
		atLeast := func(v string) string { return fmt.Sprintf(l.atLeast, v) }
		for _, c := range []struct {
			rule, summary        string
			details, files, mods []string
			fixes                []string
		}{
			{"missing-deps", "少装了前置模组，或者前置的版本不对：axiom、ftbquests、minecraft", []string{
				"dbtools 需要 axiom（版本 6.2.0），装的是 6.2.1，版本不对",
				"ftbqopt 需要 ftbquests（版本 任意版本），但没有装",
				"fabric-permissions-api-v0 需要 minecraft（版本 " + atLeast("1.21.6") + "），装的是 1.21.1，版本不对",
				"grimac-mc1215 需要 minecraft（版本 " + atLeast("1.21.2") + "），装的是 1.21.1，版本不对",
				"packetevents-fabric-official 需要 minecraft（版本 " + fmt.Sprintf(l.above, "1.21.11") + "），装的是 1.21.1，版本不对",
			}, []string{"dbtools-2.4.6.jar", "packetevents-2.15.0.jar"},
				[]string{"axiom", "dbtools", "ftbquests", "ftbqopt", "fabric-permissions-api-v0", "grimac-mc1215", "packetevents-fabric-official"},
				[]string{
					"没有装的前置：在这台服务器的「模组」标签切到「添加」，按模组 ID 搜索该前置，加入待装清单后安装；搜不到时那里会说明原因",
					"装了但版本不对的前置，换成满足版本范围的那一版",
					"好友的客户端也要装同样的前置",
					"版本不对的是 minecraft 时，要换的是提出要求的那个模组：换成适合这台服务器 Minecraft 版本的那一版",
				}},
			{"incompatible-mods", "有模组声明了不能和另一个模组一起装：async 声明和 moonrise（0.1.0-beta.15+2eae1b1）不兼容；async 声明和 openpartiesandclaims（0.34.1）不兼容；" +
				"moonrise 声明和 notenoughcrashes（4.4.9+1.21.1）不兼容 等 10 处", []string{
				"async 声明和 moonrise（0.1.0-beta.15+2eae1b1）不兼容",
				"async 声明和 openpartiesandclaims（0.34.1）不兼容",
				"moonrise 声明和 notenoughcrashes（4.4.9+1.21.1）不兼容",
				"moonrise 声明和 scalablelux（0.1.0.1+fabric.d0d58ab）不兼容",
				"moonrise 声明和 c2me（0.4.0-alpha.0.30+1.21.1）不兼容",
				"harimt 声明和 moonrise（0.1.0-beta.15+2eae1b1）不兼容",
				"harimt 声明和 openpartiesandclaims（0.34.1）不兼容",
				"zfastnoise 声明和 moonrise（0.1.0-beta.15+2eae1b1）不兼容",
				"zfastnoise 声明和 noisium（2.7.0+mc1.21-1.21.1）不兼容",
				"zfastnoise 声明和 noisiumed（3.0.6-fabric-1.21.1）不兼容",
			}, []string{"moonrise-0.1.0.jar"},
				[]string{"async", "moonrise", "openpartiesandclaims", "notenoughcrashes", "scalablelux", "c2me", "harimt", "zfastnoise", "noisium", "noisiumed"},
				[]string{"两个里面留一个：想留哪个由你决定，另一个禁用（改名成 .jar.disabled）"}},
			{"java-version", "c2me-opts-accel-opencl、c2me-opts-natives-math、packetevents-fabric-official 需要 Java 25 或更高版本，当前使用的是 Java 21", []string{
				"c2me-opts-accel-opencl 需要 Java " + atLeast("25") + "，当前为 Java 21",
				"c2me-opts-natives-math 需要 Java " + atLeast("25") + "，当前为 Java 21",
				"packetevents-fabric-official 需要 Java " + atLeast("25") + "，当前为 Java 21",
			}, []string{"packetevents-2.15.0.jar"}, []string{"c2me-opts-accel-opencl", "c2me-opts-natives-math", "packetevents-fabric-official"}, []string{
				"请将此服务器切换为 Java 25（可在「设置 → 启动与内存」中使用 MineDeck 下载的 Java）",
				"不想更换 Java 时，将提出要求的模组换成支持 Java 21 的版本",
			}},
		} {
			f := find(rep, c.rule)
			if f.Summary != c.summary || len(f.Evidence) != len(c.details) {
				t.Errorf("%s %s：%s（原文 %d 行）", l.file, c.rule, f.Summary, len(f.Evidence))
			}
			for _, x := range []struct {
				what      string
				got, want []string
			}{{"逐项", f.Details, c.details}, {"文件", f.Files, c.files}, {"模组", f.Mods, c.mods}, {"修复建议", f.Fixes, c.fixes}} {
				if !slices.Equal(x.got, x.want) {
					t.Errorf("%s %s 的%s：\n%s\n应为\n%s", l.file, c.rule, x.what, strings.Join(x.got, "\n"), strings.Join(x.want, "\n"))
				}
			}
		}
	}
}

// Fabric Loader 的报错跟着系统语言走：英文、简体、繁体，各种版本范围的写法都认，结论一样。
// 除了真日志（testdata/multi/ 里的三份）里有的句式，这里的行是照 Fabric Loader 的语言文件（Messages*.properties）拼的。
func TestFabricLocalizedLines(t *testing.T) {
	const (
		miss = "missing-deps: "
		inc  = "incompatible-mods: "
		java = "java-version: "
	)
	for _, c := range []struct{ name, line, want string }{ // want 是「规则: Details 里的那一句」；空串表示哪条都不该认
		{"英文：没装", "\t - Mod 'A' (a) 1.0 requires any version of b, which is missing!", miss + "a 需要 b（版本 任意版本），但没有装"},
		{"英文：任意小版本", "\t - Mod 'A' (a) 1.0 requires any 1.2.x version of b, which is missing!", miss + "a 需要 b（版本 any 1.2.x version），但没有装"},
		{"英文：一段范围", "\t - Mod 'A' (a) 1.0 requires any version between 1.2 (inclusive) and 2 (exclusive) of b, which is missing!",
			miss + "a 需要 b（版本 any version between 1.2 (inclusive) and 2 (exclusive)），但没有装"},
		{"英文：版本不对", "\t - Mod 'A' (a) 1.0 requires version 6.2.0 of mod 'Axiom' (axiom), but only the wrong version is present: 6.2.1!", miss + "a 需要 axiom（版本 6.2.0），装的是 6.2.1，版本不对"},
		{"英文：装了两份都不对", "\t - Mod 'A' (a) 1.0 requires version 3 or later of mod 'B' (b), but only the wrong versions are present: 1/2!", miss + "a 需要 b（版本 3 or later），装的是 1/2，版本不对"},
		{"英文：Java", "\t - Mod 'A' (a) 1.0 requires version 25 or later of 'OpenJDK 64-Bit Server VM' (java), but only the wrong version is present: 21!", java + "a 需要 Java 25 or later，当前为 Java 21"},
		{"英文：建议安装不算", "\t - Mod 'A' (a) 1.0 recommends any version of b, which is missing!", ""},
		{"英文：不兼容（0.19.3 起）", "\t - Mod 'A' (a) 1.0 is incompatible with any version of mod 'B' (b), yet a conflicting version is present: 2.0!", inc + "a 声明和 b（2.0）不兼容"},
		{"英文：不兼容（0.19.2 以前）", "\t - Mod 'A' (a) 1.0 is incompatible with any version before 2 of mod 'B' (b), but a matching version is present: 1.0!",
			inc + "a 声明和 b（版本 any version before 2）不兼容，装的是 1.0"},
		{"英文：不兼容，装了两份", "\t - Mod 'A' (a) 1.0 is incompatible with any version of mod 'B' (b), but matching versions are present: 1/2!", inc + "a 声明和 b（1/2）不兼容"},
		{"英文：冲突只是警告", " - Mod 'A' (a) 1.0 conflicts with any version of mod 'B' (b), which is present with the following versions: 2.0!", ""},

		{"简体：没装", "\t - 模组 'A' (a) 1.0 需要 b 的 任意版本，但没有安装它！", miss + "a 需要 b（版本 任意版本），但没有装"},
		{"简体：没装，指定版本", "\t - 模组 'A' (a) 1.0 需要 b 的 1.2.0 版本，但没有安装它！", miss + "a 需要 b（版本 1.2.0），但没有装"},
		{"简体：任意小版本", "\t - 模组 'A' (a) 1.0 需要 b 的 任意 1.2.x 版本，但没有安装它！", miss + "a 需要 b（版本 任意 1.2.x），但没有装"},
		{"简体：一段范围", "\t - 模组 'A' (a) 1.0 需要 b 的 从 1.2（含）到 2（不含）的任意版本，但没有安装它！", miss + "a 需要 b（版本 从 1.2（含）到 2（不含）的任意版本），但没有装"},
		{"简体：几个范围", "\t - 模组 'A' (a) 1.0 需要 b 的 1.2 以下任意版本、任意 2.x 版本 或 3 及以上版本，但没有安装它！",
			miss + "a 需要 b（版本 1.2 以下任意版本、任意 2.x 版本 或 3 及以上版本），但没有装"},
		{"简体：装了两份都不对", "\t - 模组 'A' (a) 1.0 需要 模组 'B' (b) 的 3 及以下版本，但已经安装了的版本 4/5 不对！", miss + "a 需要 b（版本 3 及以下版本），装的是 4/5，版本不对"},
		{"简体：名字里有「的」「需要」、括号和单引号", "\t - 模组 '我的 的 'X' (测试) 需要 b 的 包' (a) 1.0 beta 需要 模组 '它 的 (C) 前置' (b-c_d) 的 2 及以上版本，但已经安装了的版本 1 不对！",
			miss + "a 需要 b-c_d（版本 2 及以上版本），装的是 1，版本不对"},
		{"简体：Java", "\t - 模组 'A' (a) 1.0 需要 'OpenJDK 64-Bit Server VM' (java) 的 25 及以上版本，但已经安装了的版本 21 不对！", java + "a 需要 Java 25 及以上版本，当前为 Java 21"},
		{"简体：建议安装不算", " - 模组 'A' (a) 1.0 建议安装 b 的 任意版本，但没有安装它！", ""},
		{"简体：建议的版本不对也不算", " - 模组 'A' (a) 1.0 建议安装 模组 'B' (b) 的 2 及以上版本，但已经安装了的版本 1 不对！", ""},
		{"简体：不兼容，写明了版本", "\t - 模组 'A' (a) 1.0 与 模组 'B 与 C' (b) 的 1.2.0 版本 不兼容，但已经安装了的版本是 1.2.0！", inc + "a 声明和 b（版本 1.2.0）不兼容，装的是 1.2.0"},
		{"简体：冲突只是警告", " - 模组 'A' (a) 1.0 与 模组 'B' (b) 的 任意版本 冲突，但已经安装了的版本是 2.0！", ""},
		{"简体：在服务端被停用的不算没装", "\t - 模组 'A' (a) 1.0 需要 b 的 任意版本，但它在此环境中被停用（仅适用于用户端／服务器）！", ""},
		{"简体：中文名玩家在聊天里贴的不算", "[21:42:17] [Server thread/INFO]: <小明> - 模组 'A' (a) 1.0 需要 b 的 任意版本，但没有安装它！", ""},
		{"简体：聊天里贴的不兼容也不算", "[21:42:17] [Server thread/INFO]: <小明> - 模组 'A' (a) 1.0 与 模组 'B' (b) 的 任意版本 不兼容，但已经安装了的版本是 2.0！", ""},

		{"繁体：没装", "\t - 模組 'A' (a) 1.0 需要 所有版本 b，但該版本缺失！", miss + "a 需要 b（版本 任意版本），但没有装"},
		{"繁体：没装，要更高版本", "\t - 模組 'A' (a) 1.0 需要 版本 1.2 以上（含） b，但該版本缺失！", miss + "a 需要 b（版本 1.2 以上（含）），但没有装"},
		{"繁体：任意小版本", "\t - 模組 'A' (a) 1.0 需要 任何 1.2.x 版本 b，但該版本缺失！", miss + "a 需要 b（版本 任何 1.2.x 版本），但没有装"},
		{"繁体：版本不对", "\t - 模組 'A' (a) 1.0 需要 版本 6.2.0 模組 'Axiom Tool' (axiom)，但只有錯誤的版本可用：6.2.1！", miss + "a 需要 axiom（版本 6.2.0），装的是 6.2.1，版本不对"},
		{"繁体：Minecraft 版本不对", "\t - 模組 'A' (a) 1.0 需要 任何大於 1.21.1 的版本 'Minecraft' (minecraft)，但只有錯誤的版本可用：1.21.1！",
			miss + "a 需要 minecraft（版本 任何大於 1.21.1 的版本），装的是 1.21.1，版本不对"},
		{"繁体：Java", "\t - 模組 'A' (a) 1.0 需要 版本 25 以上（含） 'OpenJDK 64-Bit Server VM' (java)，但只有錯誤的版本可用：21！", java + "a 需要 Java 25 以上（含），当前为 Java 21"},
		{"繁体：建议安装不算", " - 模組 'A' (a) 1.0 建議安裝 所有版本 b，但該版本缺失！", ""},
		{"繁体：不兼容", "\t - 模組 'A' (a) 1.0 與 所有版本 模組 'B' (b) 不相容，但有匹配的版本可用：2.0！", inc + "a 声明和 b（2.0）不兼容"},
		{"繁体：冲突只是警告", " - 模組 'A' (a) 1.0 與 所有版本 模組 'B' (b) 衝突，其具體版本為：2.0！", ""},
	} {
		got := ""
		for _, f := range Analyze(Input{Core: "fabric", Lines: []string{c.line}}).Findings {
			got += f.Rule + ": " + strings.Join(f.Details, "|")
		}
		if got != c.want {
			t.Errorf("%s：%q，应为 %q", c.name, got, c.want)
		}
	}
}

// 缺前置、不兼容、Java 版本不对：说法和修复建议跟着情形走，不套用不到的。
// Fabric 的行是照 Fabric Loader 的语言文件拼的，NeoForge 的是照 testdata/positive 里那两份的格式拼的。
func TestAdviceFollowsCase(t *testing.T) {
	const (
		fabric, neo = "fabric", "neoforge"

		search  = "按模组 ID 搜索该前置"
		swap    = "装了但版本不对的前置，换成满足版本范围的那一版"
		friends = "好友的客户端也要装"
		mcFix   = "换成适合这台服务器 Minecraft 版本的那一版"
		buildTo = "要换的是加载器的版本：在「设置 → 启动与内存」的「构建」中换"

		noB      = "\t - 模组 'A' (a) 1.0 需要 b 的 任意版本，但没有安装它！"
		oldAxiom = "\t - 模组 'A' (a) 1.0 需要 模组 'Axiom' (axiom) 的 6.2.0 版本，但已经安装了的版本 6.2.1 不对！"
		needMC   = "\t - 模组 'D' (d) 1.0 需要 'Minecraft' (minecraft) 的 1.21.6 及以上版本，但已经安装了的版本 1.21.1 不对！"
		needFL   = "\t - 模组 'Example Core' (example_core) 1.0 需要 模组 'Fabric Loader' (fabricloader) 的 0.19.3 及以上版本，但已经安装了的版本 0.16.5 不对！"
		neoDeps  = "[09:30:03] [main/ERROR] [ne.ne.fm.lo.ModSorter/LOADING]: Missing or unsupported mandatory dependencies:"
		needNeo  = "\tMod ID: 'neoforge', Requested by: 'farmersdelight', Expected range: '[21.1.90,)', Actual version: '21.1.77'"
		noForge  = "\tMod ID: 'forge', Requested by: 'oldmod', Expected range: '[47,)', Actual version: '[MISSING]'"

		keepOne  = "两个里面留一个"
		outRange = "不在这个范围里的一版"
		badMC    = "和 minecraft 不兼容的，是提出来的那个模组不支持现在的版本"
		anyMod   = "\t - 模组 'A' (a) 1.0 与 模组 'B' (b) 的 任意版本 不兼容，但已经安装了的版本是 2.0！"
		oldMod   = "\t - 模组 'A' (a) 1.0 与 模组 'C' (c) 的 3 以下任意版本 不兼容，但已经安装了的版本是 2.0！"
		oldMC    = "\t - 模组 'D' (d) 1.0 与 'Minecraft' (minecraft) 的 1.21.4 以下任意版本 不兼容，但已经安装了的版本是 1.21.1！"
		neoMC    = "\t- Mod examplemod is incompatible with minecraft [1.21,1.21.2)"

		java25     = "\t - 模组 'A' (a) 1.0 需要 'OpenJDK 64-Bit Server VM' (java) 的 25 及以上版本，但已经安装了的版本 21 不对！"
		java22     = "\t - 模组 'B' (b) 1.0 需要 'OpenJDK 64-Bit Server VM' (java) 的 22 及以上版本，但已经安装了的版本 21 不对！"
		java99     = "\t - 模组 'B' (b) 1.0 需要 'OpenJDK 64-Bit Server VM' (java) 的 99 及以上版本，但已经安装了的版本 21 不对！"
		javaLow    = "\t - 模组 'C' (c) 1.0 需要 'OpenJDK 64-Bit Server VM' (java) 的 21 以下任意版本，但已经安装了的版本 21 不对！"
		javaDotEN  = "\t - Mod 'Example Core' (example_core) 1.0 requires version 25.0.1 or later of 'OpenJDK 64-Bit Server VM' (java), but only the wrong version is present: 25!"
		javaDotZH  = "\t - 模组 'Example Core' (example_core) 1.0 需要 'OpenJDK 64-Bit Server VM' (java) 的 25.0.1 及以上版本，但已经安装了的版本 25 不对！"
		javaDotTW  = "\t - 模組 'Example Core' (example_core) 1.0 需要 版本 25.0.1 以上（含） 'OpenJDK 64-Bit Server VM' (java)，但只有錯誤的版本可用：25！"
		class66    = "java.lang.UnsupportedClassVersionError: com/example/Main has been compiled by a more recent version of the Java Runtime (class file version 66.0), this version of the Java Runtime only recognizes class file versions up to 65.0"
		javaNotDot = "example_core 要求的 Java 版本和当前使用的 Java 25 不符"
	)
	// 标题：报出来的全是 Minecraft 或加载器的版本对不上时，不再说「缺少前置模组」「模组之间声明不兼容」。键是下表的用例名
	titles := map[string]string{
		"只有没装的": "缺少前置模组",
		"只有版本不对的：不说去搜、加入待装清单":                   "缺少前置模组",
		"没装的和加载器都有：搜只针对没装的":                     "缺少前置模组",
		"只有加载器的版本不对":                            hostMismatchTitle,
		"只有 Minecraft 的版本不对":                    hostMismatchTitle,
		"NeoForge 自己的版本不对":                      hostMismatchTitle,
		"要别的加载器的和加载器版本不对的都有：按版本不符说":             hostMismatchTitle,
		"混合端（按原样启动）不判装错加载器":                     hostMismatchTitle,
		"NeoForge 上装了要 Forge 的模组":               wrongLoaderTitle,
		"两个模组":                                  "模组之间声明不兼容",
		"只和 Minecraft 不兼容：没有「留一个」，只提 Minecraft": hostMismatchTitle,
		"只和 Minecraft 不兼容（NeoForge）":            hostMismatchTitle,
		"和 Minecraft 的范围不算模组之间的范围":              "模组之间声明不兼容",
	}
	for _, c := range []struct {
		name    string
		core    string
		lines   []string
		rule    string
		summary string // 空的不查
		has     []string
		not     []string
	}{
		{"只有没装的", fabric, []string{noB}, "missing-deps", "少装了前置模组，或者前置的版本不对：b", []string{search, friends}, []string{"没有装的前置：", swap, "minecraft", "加载器"}},
		{"只有版本不对的：不说去搜、加入待装清单", fabric, []string{oldAxiom}, "missing-deps", "少装了前置模组，或者前置的版本不对：axiom", []string{swap, friends}, []string{search, "待装清单"}},
		{"没装的和版本不对的都有：分开说", fabric, []string{noB, oldAxiom}, "missing-deps", "", []string{"没有装的前置：", search, swap, friends}, nil},
		{"只有加载器的版本不对", fabric, []string{needFL}, "missing-deps", "有模组要求的版本和这台服务器的不符：fabricloader",
			[]string{"版本不对的是 fabricloader 时", buildTo, "支持当前加载器版本的那一版"}, []string{search, "待装清单", swap, friends, "minecraft"}},
		{"没装的和加载器都有：搜只针对没装的", fabric, []string{noB, needFL}, "missing-deps", "少装了前置模组，或者前置的版本不对：b、fabricloader", []string{"没有装的前置：", search, friends, buildTo}, []string{swap}},
		{"只有 Minecraft 的版本不对", fabric, []string{needMC}, "missing-deps", "有模组要求的版本和这台服务器的不符：minecraft", []string{mcFix}, []string{search, swap, friends, "加载器"}},
		{"Banner 的构建不是加载器的版本", "banner", []string{needFL}, "missing-deps", "", []string{"要求 fabricloader 的模组，换成适合这台服务器的加载器和版本的那一版"}, []string{"构建"}},
		{"NeoForge 自己的版本不对", neo, []string{neoDeps, needNeo}, "missing-deps", "有模组要求的版本和这台服务器的不符：neoforge", []string{"版本不对的是 neoforge 时", buildTo}, []string{search, friends}},
		{"NeoForge 上装了要 Forge 的模组", neo, []string{neoDeps, noForge}, "wrong-loader", "有 1 个文件是给别的加载器用的：oldmod", []string{"要求 forge 的模组，换成适合这台服务器的加载器和版本的那一版"}, []string{search, "构建"}},
		{"要别的加载器的和加载器版本不对的都有：按版本不符说", neo, []string{neoDeps, noForge, needNeo}, "missing-deps", "有模组要求的版本和这台服务器的不符：forge、neoforge", []string{"要求 forge 的模组", buildTo}, []string{search}},
		{"混合端（按原样启动）不判装错加载器", "other", []string{neoDeps, noForge}, "missing-deps", "有模组要求的版本和这台服务器的不符：forge", nil, nil},

		{"两个模组", fabric, []string{anyMod}, "incompatible-mods", "有模组声明了不能和另一个模组一起装：a 声明和 b（2.0）不兼容", []string{keepOne}, []string{"两个模组不兼容的", outRange, "minecraft"}},
		{"写明了版本范围", fabric, []string{anyMod, oldMod}, "incompatible-mods", "", []string{keepOne, outRange}, []string{"minecraft"}},
		{"只和 Minecraft 不兼容：没有「留一个」，只提 Minecraft", fabric, []string{oldMC}, "incompatible-mods",
			"有模组声明了不支持现在的 minecraft 版本：d 声明和 minecraft（版本 1.21.4 以下任意版本）不兼容，装的是 1.21.1", []string{badMC}, []string{keepOne, outRange, "java", "fabricloader"}},
		{"只和 Minecraft 不兼容（NeoForge）", neo, []string{neoMC}, "incompatible-mods",
			"有模组声明了不支持现在的 minecraft 版本：examplemod 声明和 minecraft 不兼容", []string{badMC}, []string{keepOne, "java", "fabricloader"}},
		{"和 Minecraft 的范围不算模组之间的范围", fabric, []string{anyMod, oldMC}, "incompatible-mods",
			"有模组声明了不能和另一个模组一起装，或者不支持现在的 minecraft 版本：a 声明和 b（2.0）不兼容；d 声明和 minecraft（版本 1.21.4 以下任意版本）不兼容，装的是 1.21.1",
			[]string{"两个模组不兼容的，" + keepOne, badMC}, []string{outRange}},

		{"Java：按要求最高的那个换", fabric, []string{java22, java25, java22}, "java-version", "b、a 需要 Java 25 或更高版本，当前使用的是 Java 21", []string{"切换为 Java 25（", "支持 Java 21 的版本"}, []string{"Java 22"}},
		{"Java：要的那一版没有下载，指到能下载的", fabric, []string{java22}, "java-version", "b 需要 Java 22 或更高版本，当前使用的是 Java 21", []string{"切换为 Java 22 或更高版本", "MineDeck 下载的 Java 25"}, nil},
		{"Java：类文件要的那一版没有下载，也一样", "paper", []string{class66}, "java-version", "com.example.Main 需要 Java 22 或更高版本，当前使用的是 Java 21", []string{"切换为 Java 22 或更高版本", "MineDeck 下载的 Java 25"}, nil},
		{"Java：比能下载的都新", fabric, []string{java99}, "java-version", "", []string{"切换为 Java 99 或更高版本", "自行安装"}, []string{"MineDeck 下载的"}},
		{"Java：有要更低的就不说换成哪一版", fabric, []string{java25, javaLow}, "java-version", "", []string{"按要求为此服务器切换 Java（可在"}, []string{"切换为 Java"}},
		{"Java：要求带小版本（英文）", fabric, []string{javaDotEN}, "java-version", javaNotDot, []string{"按要求为此服务器切换 Java"}, []string{"切换为 Java", "下载"}},
		{"Java：要求带小版本（简体）", fabric, []string{javaDotZH}, "java-version", javaNotDot, []string{"按要求为此服务器切换 Java"}, []string{"切换为 Java", "下载"}},
		{"Java：要求带小版本（繁体）", fabric, []string{javaDotTW}, "java-version", javaNotDot, []string{"按要求为此服务器切换 Java"}, []string{"切换为 Java", "下载"}},
	} {
		f := find(Analyze(Input{Core: c.core, Lines: c.lines}), c.rule)
		if f == nil {
			t.Errorf("%s：没认出来", c.name)
			continue
		}
		if want, ok := titles[c.name]; ok && f.Title != want {
			t.Errorf("%s：标题是「%s」，应为「%s」", c.name, f.Title, want)
		}
		if c.summary != "" && f.Summary != c.summary {
			t.Errorf("%s：摘要是「%s」，应为「%s」", c.name, f.Summary, c.summary)
		}
		for _, id := range f.Mods {
			if modinfo.HostID(id) {
				t.Errorf("%s：%s 不是模组，不该列在相关模组里", c.name, id)
			}
		}
		fixes := strings.Join(f.Fixes, "\n")
		for _, w := range c.has {
			if !strings.Contains(fixes, w) {
				t.Errorf("%s：修复建议里没有「%s」：%q", c.name, w, f.Fixes)
			}
		}
		for _, w := range c.not {
			if strings.Contains(fixes, w) {
				t.Errorf("%s：修复建议里不该有「%s」：%q", c.name, w, f.Fixes)
			}
		}
	}
}

// 依赖检查报出来的「要别的加载器」和规则 3 说的是一回事：标题、摘要一样，认得出 jar 的写文件名。
func TestForeignLoaderIsWrongLoader(t *testing.T) {
	rep := Analyze(Input{Core: "neoforge", Mods: []modinfo.Mod{{File: "oldmod-1.2.jar", ID: "oldmod"}}, Lines: []string{
		"[09:30:03] [main/ERROR] [ne.ne.fm.lo.ModSorter/LOADING]: Missing or unsupported mandatory dependencies:",
		"\tMod ID: 'forge', Requested by: 'oldmod', Expected range: '[47,)', Actual version: '[MISSING]'",
	}})
	if len(rep.Findings) != 1 {
		t.Fatalf("应只有一条结论：%+v", rep.Findings)
	}
	f := rep.Findings[0]
	if f.Rule != "wrong-loader" || f.Title != "装错加载器" || f.Summary != "有 1 个文件是给别的加载器用的：oldmod-1.2.jar" ||
		!slices.Equal(f.Files, []string{"oldmod-1.2.jar"}) || !slices.Equal(f.Mods, []string{"oldmod"}) ||
		!slices.Equal(f.Details, []string{"oldmod 需要 forge（版本 [47,)），但没有装"}) {
		t.Errorf("%+v", f)
	}
	// 同时还有加载器直接认出来的（规则 3 自己的那一句）：两条结论，各列各的文件
	rep = Analyze(Input{Core: "neoforge", Mods: []modinfo.Mod{{File: "oldmod-1.2.jar", ID: "oldmod"}}, Lines: []string{
		"[09:30:02] [main/WARN] [ne.ne.fm.lo.mo.ModFile/LOADING]: File C:\\srv\\mods\\sodium-fabric.jar is a Fabric mod and cannot be loaded",
		"[09:30:03] [main/ERROR] [ne.ne.fm.lo.ModSorter/LOADING]: Missing or unsupported mandatory dependencies:",
		"\tMod ID: 'forge', Requested by: 'oldmod', Expected range: '[47,)', Actual version: '[MISSING]'",
	}})
	var got []string
	for _, f := range rep.Findings {
		got = append(got, f.Rule+"："+f.Summary)
	}
	if want := []string{"wrong-loader：有 1 个文件是给别的加载器用的：oldmod-1.2.jar", "wrong-loader：有 1 个文件是给别的加载器用的：sodium-fabric.jar"}; !slices.Equal(got, want) {
		t.Errorf("%q，应为 %q", got, want)
	}
}

func TestTempServerRepairTargets(t *testing.T) {
	for _, tc := range []struct {
		sample, rule, inst, temp string
	}{
		{"missing-deps@fabric-1.21.1", "missing-deps", "「模组」标签", "整合包"},
		{"out-of-memory@vanilla-startup", "out-of-memory", "调小最大内存", "「验证设置」中调小内存"},
		{"out-of-memory@forge-runtime", "out-of-memory", "调高最大内存", "「验证设置」中调高内存"},
		{"jvm-option@paper-1.21.4", "jvm-option", "设置 → 启动与内存", "正式开服时"},
		{"java-broken@forge-1.20.1", "java-broken", "重新下载 Java 17", "Java 运行时"},
		{"", "java-broken", "设置 → 启动与内存", "Java 运行时"},
		{"", "out-of-memory", "设置 → 启动与内存", "正式开服时"},
	} {
		t.Run(tc.rule+"/"+tc.sample, func(t *testing.T) {
			var in Input
			switch {
			case tc.sample != "":
				in = input(t, "testdata/positive/"+tc.sample+".log")
				in.XmxMB, in.RAMMB, in.AvailMB = 0, 0, 0 // 与开服验证传入的字段一致
			case tc.rule == "java-broken":
				in.Lines = []string{"Error: could not find java.dll"}
			default:
				in.Lines = []string{"java.lang.OutOfMemoryError: Metaspace"}
			}
			inst := find(Analyze(in), tc.rule)
			in.Temp = true
			temp := find(Analyze(in), tc.rule)
			if inst == nil || temp == nil || !strings.Contains(strings.Join(inst.Fixes, "\n"), tc.inst) {
				t.Fatalf("登记服务器的修复建议不符或未识别：%+v，%+v", inst, temp)
			}
			fixes := strings.Join(temp.Fixes, "\n")
			if !strings.Contains(fixes, tc.temp) || strings.Contains(fixes, "设置 → 启动与内存") || strings.Contains(fixes, "「模组」标签") {
				t.Errorf("开服验证的修复建议不符：%s", fixes)
			}
		})
	}
}

// 加载器、Java 版本不对：登记了的服务器指到设置页去换；开服验证的临时服务器（Input.Temp）没有设置页，说那里走得通的办法。
// NeoForge 的两行取自 testdata/positive/missing-deps@neoforge-1.21.1.log，Fabric 的照语言文件拼。
func TestTempServerAdvice(t *testing.T) {
	const settings = "设置 → 启动与内存"
	for _, c := range []struct {
		name, core string
		lines      []string
		rule       string
		inst, temp string // 第一条修复建议：登记了的服务器、开服验证
	}{
		{"NeoForge 的版本不对", "neoforge", []string{"\t- Mod farmersdelight requires neoforge 21.1.90 or above", "\t\tCurrently, neoforge is 21.1.77"}, "missing-deps",
			"版本不对的是 neoforge 时，要换的是加载器的版本：在「设置 → 启动与内存」的「构建」中换成满足要求的那一版，或者将提出要求的模组换成支持当前加载器版本的那一版",
			"版本不对的是 neoforge 时，是整合包的加载器版本不满足要求：更新整合包的加载器，或者将提出要求的模组换成支持当前加载器版本的那一版，然后重新选择整合包转换；服务端不需要该模组时，也可以返回上一步将其禁用，再重新验证"},
		{"Fabric Loader 的版本不对", "fabric", []string{"\t - 模组 'Example Core' (example_core) 1.0 需要 模组 'Fabric Loader' (fabricloader) 的 0.19.3 及以上版本，但已经安装了的版本 0.16.5 不对！"}, "missing-deps",
			"版本不对的是 fabricloader 时，要换的是加载器的版本：在「设置 → 启动与内存」的「构建」中换成满足要求的那一版，或者将提出要求的模组换成支持当前加载器版本的那一版",
			"版本不对的是 fabricloader 时，是整合包的加载器版本不满足要求：更新整合包的加载器，或者将提出要求的模组换成支持当前加载器版本的那一版，然后重新选择整合包转换；服务端不需要该模组时，也可以返回上一步将其禁用，再重新验证"},
		{"要更高的 Java", "fabric", []string{"\t - 模组 'A' (a) 1.0 需要 'OpenJDK 64-Bit Server VM' (java) 的 25 及以上版本，但已经安装了的版本 21 不对！"}, "java-version",
			"请将此服务器切换为 Java 25（可在「设置 → 启动与内存」中使用 MineDeck 下载的 Java）",
			"开服验证使用 MineDeck 按 Minecraft 版本选定的 Java，不能在此更换；正式开服时请使用 Java 25 或更高版本"},
		{"要别的 Java，说不出哪一版", "fabric", []string{"\t - 模组 'A' (a) 1.0 需要 'OpenJDK 64-Bit Server VM' (java) 的 21 以下任意版本，但已经安装了的版本 21 不对！"}, "java-version",
			"请按要求为此服务器切换 Java（可在「设置 → 启动与内存」中使用 MineDeck 下载的 Java）",
			"开服验证使用 MineDeck 按 Minecraft 版本选定的 Java，不能在此更换；正式开服时请使用满足要求的 Java"},
	} {
		in := Input{Core: c.core, Lines: c.lines}
		inst := find(Analyze(in), c.rule)
		in.Temp = true
		temp := find(Analyze(in), c.rule)
		if inst == nil || temp == nil {
			t.Errorf("%s：没认出来", c.name)
			continue
		}
		if inst.Fixes[0] != c.inst {
			t.Errorf("%s，登记了的服务器：%q", c.name, inst.Fixes)
		}
		if temp.Fixes[0] != c.temp || strings.Contains(strings.Join(temp.Fixes, "\n"), settings) {
			t.Errorf("%s，开服验证：%q", c.name, temp.Fixes)
		}
		if inst.Summary != temp.Summary || !slices.Equal(inst.Details, temp.Details) || !slices.Equal(inst.Fixes[1:], temp.Fixes[1:]) {
			t.Errorf("%s：两种场合只该差第一条修复建议：\n%+v\n%+v", c.name, inst, temp)
		}
	}
}

// NeoForge 把同一对不兼容用两种格式各报一遍（ModSorter 和加载失败的汇总），算一处，留写了版本的那条，先后颠倒也一样。
// 两种格式取自 testdata/positive/incompatible-mods@neoforge-1.21.1.log，第二对是照着加的。
func TestIncompatiblePairCountedOnce(t *testing.T) {
	sorter := []string{
		"[09:33:00] [main/ERROR] [ne.ne.fm.lo.ModSorter/LOADING]: Incompatibilities between mods:",
		"\tMod ID: 'optifine', Requested by: 'embeddium', Expected range: '*', Actual version: 'HD_U_J1'",
		"\tMod ID: 'sodium', Requested by: 'embeddium', Expected range: '*', Actual version: '0.6.0'",
	}
	summary := []string{
		"[09:33:01] [main/ERROR] [ne.ne.fm.ModLoader/LOADING]: Loading errors encountered:",
		"\t- Mod embeddium is incompatible with optifine *",
		"\t- Mod embeddium is incompatible with sodium *",
	}
	for _, lines := range [][]string{slices.Concat(sorter, summary), slices.Concat(summary, sorter)} {
		f := find(Analyze(Input{Core: "neoforge", Lines: lines}), "incompatible-mods")
		if f == nil || !slices.Equal(f.Details, []string{"embeddium 声明和 optifine（HD_U_J1）不兼容", "embeddium 声明和 sodium（0.6.0）不兼容"}) ||
			f.Summary != "有模组声明了不能和另一个模组一起装："+strings.Join(f.Details, "；") || len(f.Evidence) != 5 {
			t.Errorf("先报 %s：%+v", lines[0], f)
		}
	}
}

// 修复建议里说的「MineDeck 下载的 Java N」，N 得是设置页上真能下载的：名单在界面代码里，这里对一遍。
func TestJavaDownloadsMatchUI(t *testing.T) {
	b, err := os.ReadFile("../web/ui/js/core/java-versions.js")
	if err != nil {
		t.Fatal(err)
	}
	for name, majors := range map[string][]int{"JAVA_DOWNLOADABLE": javaDownloads, "MAC_DOWNLOADABLE": macJavaDownloads} {
		m := regexp.MustCompile("const " + name + ` = \[([\d, ]+)\];`).FindSubmatch(b)
		want := strings.Trim(strings.ReplaceAll(fmt.Sprint(majors), " ", ", "), "[]")
		if m == nil || string(m[1]) != want {
			t.Errorf("%s 与诊断列表不一致，期望 %s", name, want)
		}
	}
}

// 启动日志可能先给出游戏端口号，再报告查询或 RCON 启动失败。
func TestPortSummaryUsesGamePortOnly(t *testing.T) {
	const reason = "（可能存在未关闭的残留进程、端口重复或被其他程序占用）"
	for _, tc := range []struct {
		port       int
		line, want string
	}{
		{25565, "Starting Minecraft server on *:25570", "端口 25570 已被占用，服务器无法绑定"},
		{25565, "", "端口 25565 已被占用，服务器无法绑定"},
		{0, "", "服务器的端口已被占用"},
		{25565, "Unable to initialise query", "查询（query）端口已被占用"},
		{25565, "Unable to initialize rcon", "远程控制（RCON）端口已被占用"},
		{25565, "Unable to initialise RCON", "远程控制（RCON）端口已被占用"},
	} {
		rep := Analyze(Input{Port: tc.port, Lines: []string{tc.line, "java.net.BindException: Address already in use"}})
		if f := find(rep, "port-in-use"); f == nil || f.Summary != tc.want+reason {
			t.Errorf("端口 %d，日志 %q：%+v", tc.port, tc.line, f)
		}
	}
}

// 端口被占的修复说明要指向真正被占的那个端口（A96）：查询或 RCON 起不来时改的是 query.port、rcon.port，
// 不是游戏端口 server-port，也不用让好友换地址。日志行是照原版的写法拼的，不是真机日志。
func TestPortInUseFixNamesTheBoundPort(t *testing.T) {
	for _, c := range []struct{ name, failLine, wantKey string }{
		{"查询端口", "[12:00:08] [Server thread/WARN]: Unable to initialise query system on 0.0.0.0:25565", "query.port"},
		{"RCON 端口", "[12:00:08] [Server thread/WARN]: Unable to initialise RCON on 0.0.0.0:25575", "rcon.port"},
	} {
		lines := []string{
			"[12:00:01] [Server thread/INFO]: Starting Minecraft server on *:25565",
			c.failLine,
			"java.net.BindException: Address already in use: bind",
		}
		f := find(Analyze(Input{Lines: lines, Core: "vanilla", Port: 25565}), "port-in-use")
		if f == nil {
			t.Fatalf("%s：没认出端口被占", c.name)
		}
		fixes := strings.Join(f.Fixes, "\n")
		if !strings.Contains(fixes, c.wantKey) || strings.Contains(fixes, "server-port") || strings.Contains(fixes, "换成新端口") {
			t.Errorf("%s：修复说明应改 %s、不提 server-port、不让好友换端口：%q", c.name, c.wantKey, f.Fixes)
		}
	}
	// 游戏端口被占时原来的说法不变
	f := find(Analyze(input(t, "testdata/positive/port-in-use@vanilla-1.21.1.log")), "port-in-use")
	if f == nil || !strings.Contains(strings.Join(f.Fixes, "\n"), "server-port") {
		t.Errorf("游戏端口被占时仍应说改 server-port：%+v", f)
	}
}

// 退出状态：用户停服、强杀、在控制台打停服命令都不算崩溃；自己退出、规则又没认出原因时给一条「异常退出」。
// 只看最近一次启动之后的输出。
func TestExitState(t *testing.T) {
	start := StartMark + " java -jar server.jar nogui"
	const failed = "[MineDeck] 服务器进程已退出（exit status 1）"
	cases := []struct {
		core    string
		lines   []string
		crashed bool
	}{
		{"", []string{start, "[12:00:00] [Server thread/INFO]: Done (1.0s)!"}, false},
		{"", []string{start, "[MineDeck] 正在保存世界并停止服务器...", "[MineDeck] 服务器已正常关闭"}, false},
		{"", []string{start, "[MineDeck] 正在保存存档并停止服务器…", "[MineDeck] 服务器已正常关闭"}, false},
		{"", []string{start, "[MineDeck] 强制结束进程", "[MineDeck] 服务器进程已退出（exit status 1）"}, false},
		{"", []string{start, "> stop", "[MineDeck] 服务器已正常关闭"}, false},
		{"", []string{start, "> /STOP", "[MineDeck] 服务器已正常关闭"}, false},
		{"", []string{start, "[12:00:00] [Server thread/INFO]: [Steve: Stopping the server]", "[MineDeck] 服务器正在关闭（有人执行了 stop）", "[MineDeck] 服务器已正常关闭"}, false},
		{"", []string{start, "> stopsound @a", "[MineDeck] 服务器进程已退出（退出码 0，但没人让它停）"}, true},
		{"", []string{start, "[MineDeck] 服务器进程已退出（exit status -1）"}, true},
		{"", []string{start, "[MineDeck] 服务器进程已退出（exit status 1）", start, "[12:00:00] [Server thread/INFO]: Done (1.0s)!"}, false},
		// 换地图时停服（inst 的 StopAndWait）写的是另一句
		{"", []string{start, "[MineDeck] 换地图：正在保存世界并停止服务器（不会强制结束）...", failed}, false},
		// 有人要停才写「服务器已正常关闭」，前面没有认得的停服也不是崩溃
		{"", []string{start, "[MineDeck] 服务器已正常关闭"}, false},
		// 停服命令按核心认；用退出码不是 0 的来查，正常退出的那一行自己就说明有人要停
		{"velocity", []string{start, "> end", failed}, false},
		{"velocity", []string{start, "> /Shutdown", failed}, false},
		{"velocity", []string{start, "> stop", failed}, false},
		{"waterfall", []string{start, "> END", failed}, false},
		{"waterfall", []string{start, "> stop", failed}, true}, // Waterfall 不认 stop，只回一句 Command not found
		{"paper", []string{start, "> stop", failed}, false},
		{"paper", []string{start, "> end", failed}, true},
		{"velocity", []string{start, "> endless", failed}, true},
	}
	for i, c := range cases {
		rep := Analyze(Input{Core: c.core, Lines: c.lines})
		if rep.Crashed != c.crashed {
			t.Errorf("第 %d 个：crashed=%v", i, rep.Crashed)
		}
		if c.crashed && (len(rep.Findings) != 1 || rep.Findings[0].Rule != "crash" || rep.Findings[0].Evidence[0] != rep.Exit) {
			t.Errorf("第 %d 个：异常退出应给一条通用结论：%+v", i, rep)
		}
	}
	if got := SinceStart([]string{"a", start, "b", start, "c"}); len(got) != 2 || got[1] != "c" {
		t.Errorf("SinceStart：%v", got)
	}
}

// 给 AI 的控制台精简：WARN / ERROR、异常块（每块最多 200 行 at，并展开 ... N more）、最后几行；重复的行合并成 ×N。
func TestCondense(t *testing.T) {
	var lines []string
	lines = append(lines, StartMark+" java -jar server.jar nogui")
	for i := 0; i < 50; i++ {
		lines = append(lines, fmt.Sprintf("[12:00:%02d] [Server thread/INFO]: 普通信息 %d", i%60, i))
	}
	for i := 0; i < 37; i++ {
		lines = append(lines, fmt.Sprintf("[12:01:%02d] [Server thread/WARN]: Can't keep up!", i%60))
	}
	lines = append(lines, "[12:02:00] [Server thread/ERROR]: Encountered an unexpected exception", "java.lang.IllegalStateException: boom")
	for i := 0; i < 210; i++ {
		lines = append(lines, fmt.Sprintf("\tat a.b.C.m%d(C.java:%d)", i, i))
	}
	lines = append(lines, "Caused by: java.lang.NullPointerException", "\tat x.Y.z(Y.java:1)", "\t... 2 more")
	for i := 0; i < 10; i++ {
		lines = append(lines, fmt.Sprintf("[12:03:%02d] [Server thread/INFO]: 后面的信息 %d", i, i))
	}
	out := Condense(lines, 5)
	text := strings.Join(out, "\n")
	for _, want := range []string{StartMark, "Can't keep up!  ×37", "java.lang.IllegalStateException: boom", "\tat a.b.C.m199(C.java:199)",
		"Caused by: java.lang.NullPointerException", "\tat x.Y.z(Y.java:1)", "\tat a.b.C.m209(C.java:209)", "后面的信息 9", "……（省略 50 行）"} {
		if !strings.Contains(text, want) {
			t.Errorf("精简结果里应有 %q：\n%s", want, text)
		}
	}
	for _, bad := range []string{"\tat a.b.C.m200(", "普通信息 3", "后面的信息 4"} {
		if strings.Contains(text, bad) {
			t.Errorf("精简结果里不该有 %q", bad)
		}
	}
}

// 时间带毫秒的重复行（NeoForge 加载阶段）也合并得起来。
func TestCondenseMillis(t *testing.T) {
	var lines []string
	for i := 0; i < 20; i++ {
		lines = append(lines, fmt.Sprintf("[12:01:02.%03d] [main/WARN] [mixin/]: 同一句", i))
	}
	if out := Condense(lines, 0); len(out) != 1 || !strings.HasSuffix(out[0], "同一句  ×20") {
		t.Errorf("应合并成一行：%q", out)
	}
}

func TestCrashSummary(t *testing.T) {
	var b strings.Builder
	b.WriteString("---- Minecraft Crash Report ----\n// Uh... Did I do that?\n\nTime: 2026-10-28 13:10:44\nDescription: Watching Server\n\njava.lang.Error: Watchdog\n")
	for i := 0; i < 220; i++ {
		fmt.Fprintf(&b, "\tat a.b.C.m%d(C.java:%d)\n", i, i)
	}
	b.WriteString("\n\nA detailed walkthrough of the error, its code path and all known details is as follows:\n---------------------------------------------------------------------------------------\n\n-- Head --\nThread: Server Watchdog\nSuspected Mods: \n\tCreate (create), Version: 6.0.4\n\t\tIssue tracker URL: https://github.com/Creators-of-Create/Create/issues\n")
	b.WriteString("Stacktrace:\n\tat x.y.Z(Z.java:1)\n\n-- System Details --\nDetails:\n\tMinecraft Version: 1.21.1\n\tOperating System: Windows 11 (amd64) version 10.0\n\tJava Version: 21.0.4, Eclipse Adoptium\n\tMemory: 1234567 bytes (1 MiB) / 4294967296 bytes (4096 MiB) up to 6442450944 bytes (6144 MiB)\n\tJVM Flags: 3 total; -Xms1024M -Xmx6144M -Dfile.encoding=UTF-8\n\tModLauncher: 11.0.4+main.d2e20e43\n\tMod List: \n\t\tcreate-1.21.1-6.0.4.jar |Create |create |6.0.4 |Manifest: NOSIGNATURE\n")
	s := CrashSummary(b.String())
	for _, want := range []string{"Description: Watching Server", "java.lang.Error: Watchdog", "\tat a.b.C.m199(", "Suspected Mods:", "Minecraft Version: 1.21.1", "Java Version: 21.0.4", "JVM Flags: 3 total", "Memory:"} {
		if !strings.Contains(s, want) {
			t.Errorf("崩溃报告节选里应有 %q：\n%s", want, s)
		}
	}
	if strings.Contains(s, "m200(") || strings.Contains(s, "create-1.21.1-6.0.4.jar |Create") {
		t.Errorf("节选太长：\n%s", s)
	}
	hs := HsErrSummary("#\n# A fatal error has been detected by the Java Runtime Environment:\n#\n#  EXCEPTION_ACCESS_VIOLATION (0xc0000005) at pc=0x00007ff8, pid=1234, tid=5678\n#\n# Problematic frame:\n# C  [lwjgl.dll+0x1234]\n#\n\n---------------  S U M M A R Y ------------\n\nCommand Line: -Xmx4G\nUSERNAME=alice\n")
	if !strings.Contains(hs, "EXCEPTION_ACCESS_VIOLATION") || !strings.Contains(hs, "lwjgl.dll") || strings.Contains(hs, "USERNAME") {
		t.Errorf("hs_err 摘要：%q", hs)
	}
}

func TestLineLevel(t *testing.T) {
	for line, want := range map[string]string{
		"[12:00:00] [Server thread/WARN]: Can't keep up!":                         "warn",
		"[12:00:00] [main/ERROR] [mixin/]: Mixin apply failed":                    "error",
		"[12:00:00 FATAL]: boom":                                                  "error",
		"java.lang.NullPointerException: x":                                       "error",
		"\tat a.b.C.d(C.java:1)":                                                  "error",
		"Caused by: java.io.IOException":                                          "error",
		"[12:00:00] [Server thread/INFO]: Done (1.0s)!":                           "",
		"[12:00:00] [Server thread/INFO] [minecraft/MinecraftServer]: <Steve> hi": "",
	} {
		if got := LineLevel(line); got != want {
			t.Errorf("%q：%q，应为 %q", line, got, want)
		}
	}
}

func TestLegacyForgeInvalidSide(t *testing.T) {
	probe := "[12:00:00] [main/WARN] [mixin]: Error loading class: net/minecraft/server/integrated/IntegratedServer (java.lang.ClassNotFoundException: net.minecraft.server.integrated.IntegratedServer)"
	in := Input{Core: "forge", Lines: []string{probe, "[12:00:00] [main/WARN] [mixin]: @Mixin target net.minecraft.server.integrated.IntegratedServer was not found example.json:ServerMixin"}}
	if f := find(Analyze(in), "client-only"); f != nil {
		t.Fatalf("探测集成服务器类不应命中：%+v", f)
	}
	in.Lines = append(in.Lines, "Caused by: java.lang.RuntimeException: Attempted to load class example/VoiceMod for invalid side SERVER")
	in.FindClass = func(class string) string {
		if class == "example/VoiceMod" {
			return "voice.jar"
		}
		return ""
	}
	f := find(Analyze(in), "client-only")
	if f == nil || !slices.Equal(f.Files, []string{"voice.jar"}) || len(f.Evidence) != 1 || !strings.Contains(f.Evidence[0], "invalid side SERVER") {
		t.Fatalf("应只定位到加载客户端主类的一行：%+v", f)
	}
}

// mixin 找不到目标类、跳过了（或事件总线找不到父类、跳过了）的那个类引起的 dist 报错不算「客户端模组放进了服务端」
// （作者 12-05 定的，原来只放过 PlayerEngine）：哪个模组的 mixin 都认，但跳过的说法要紧跟在那一行后面 5 行以内、说的是同一个类；
// 只有「Error loading class」没说跳过的、跳过的是别的类的、隔得远的、在前面的照常报。PlayerEngine 那几行和真正的客户端模组
// 同时出现时，结论里只有那个客户端模组。
func TestBenignDistSkipped(t *testing.T) {
	f := find(Analyze(input(t, "testdata/positive/client-only@neoforge-1.21.1-playerengine.log")), "client-only")
	if f == nil || !slices.Equal(f.Files, []string{"journeymap-neoforge-1.21.1-6.0.0-beta.33.jar"}) || !slices.Equal(f.Mods, []string{"journeymap"}) ||
		strings.Contains(strings.Join(f.Evidence, "\n"), "MultiPlayerGameMode") || !strings.Contains(f.Summary, "net.minecraft.client.KeyMapping") {
		t.Fatalf("同时有 PlayerEngine 的那几行和真正的客户端模组：%+v", f)
	}
	head := "[MineDeck] 启动: java -Xmx6144M @libraries/net/neoforged/neoforge/21.1.265/win_args.txt nogui\n"
	dist := "[11:51:05.506] [main/ERROR] [common.asm.RuntimeDistCleaner/DISTXFORM]: Attempted to load class net/minecraft/client/multiplayer/MultiPlayerGameMode for invalid dist DEDICATED_SERVER\n"
	warn := "[11:51:05.523] [main/WARN] [mixin/]: Error loading class: net/minecraft/client/multiplayer/MultiPlayerGameMode (java.lang.RuntimeException: Attempted to load class net/minecraft/client/multiplayer/MultiPlayerGameMode for invalid dist DEDICATED_SERVER)\n"
	miss := func(class, cfg string) string {
		return "[11:51:05.524] [main/WARN] [mixin/]: @Mixin target " + class + " was not found " + cfg + ":ClientBlockBreakMixin from mod playerengine\n"
	}
	run := func(log string) []string {
		return rulesOf(Analyze(Input{Lines: strings.Split(strings.TrimRight(head+log, "\n"), "\n"), Core: "neoforge"}))
	}
	chatWarn := "[12:00:00] [Server thread/INFO] [minecraft/MinecraftServer]: <Steve> [main/WARN] [mixin/]: @Mixin target net.minecraft.client.multiplayer.MultiPlayerGameMode was not found x.mixins.json:Y\n"
	cases := []struct {
		name string
		log  string
		want []string
	}{
		{"PlayerEngine 原样的三行", dist + warn + miss("net.minecraft.client.multiplayer.MultiPlayerGameMode", "playerengine.mixins.json"), nil},
		{"中间隔了几行也认", dist + "[11:51:05.510] [main/INFO] [mixin/]: x\n" + warn + miss("net.minecraft.client.multiplayer.MultiPlayerGameMode", "playerengine.mixins.json"), nil},
		{"没有 was not found 那一行", dist + warn, []string{"client-only"}},
		{"别的模组的 mixin 也认", dist + warn + miss("net.minecraft.client.multiplayer.MultiPlayerGameMode", "xaerominimap.mixins.json"), nil},
		{"was not found 说的是别的类", dist + warn + miss("net.minecraft.client.gui.screens.Screen", "playerengine.mixins.json"), []string{"client-only"}},
		{"隔得太远", dist + strings.Repeat("[11:51:05.510] [main/INFO] [mixin/]: x\n", 6) + miss("net.minecraft.client.multiplayer.MultiPlayerGameMode", "playerengine.mixins.json"), []string{"client-only"}},
		{"was not found 在前面的不算", miss("net.minecraft.client.multiplayer.MultiPlayerGameMode", "lib.mixins.json") + dist, []string{"client-only"}},
		{"模组自己的类被跳过也认", "[11:51:05.506] [main/ERROR] [common.asm.RuntimeDistCleaner/DISTXFORM]: Attempted to load class com/example/ClientOnly for invalid dist DEDICATED_SERVER\n" +
			miss("com.example.ClientOnly", "compat.mixins.json"), nil},
		{"事件总线找不到父类、跳过了", "[11:51:05.506] [main/ERROR] [common.asm.RuntimeDistCleaner/DISTXFORM]: Attempted to load class net/minecraft/client/gui/screens/Screen for invalid dist DEDICATED_SERVER\n" +
			"[11:51:05.507] [main/WARN] [net.minecraftforge.eventbus.EventSubClassTransformer/EVENTBUS]: Could not find parent net/minecraft/client/gui/screens/Screen for class com/example/MyScreen in classloader\n" +
			"java.lang.ClassNotFoundException: net.minecraft.client.gui.screens.Screen\n", nil},
		{"玩家在聊天里说的不算", dist + warn + "[12:00:00] [Server thread/INFO] [minecraft/MinecraftServer]: <Steve> @Mixin target net.minecraft.client.multiplayer.MultiPlayerGameMode was not found\n", []string{"client-only"}},
		{"聊天里带着 WARN 字样也不算", dist + warn + chatWarn, []string{"client-only"}},
		// 下面几条的日志是照 Mixin 的源码推演的，没有真样本：开了 mixin.debug.targets（strict）时，找不到目标类打的是 ERROR，
		// 随后抛 InvalidMixinException，配置是 required 的就崩服；没开时是 WARN、跳过这个 mixin（上面那些真样本都是这种）
		{"跳过的说法是 ERROR 级", dist + warn + strings.Replace(miss("net.minecraft.client.multiplayer.MultiPlayerGameMode", "playerengine.mixins.json"), "/WARN]", "/ERROR]", 1) +
			"org.spongepowered.asm.mixin.transformer.throwables.InvalidMixinException: @Mixin target net.minecraft.client.multiplayer.MultiPlayerGameMode was not found playerengine.mixins.json:ClientBlockBreakMixin\n",
			[]string{"client-only", "mixin"}},
		{"WARN 跳过以后紧跟同一个 mixin 的 InvalidMixinException", dist + warn + miss("net.minecraft.client.multiplayer.MultiPlayerGameMode", "playerengine.mixins.json") +
			"org.spongepowered.asm.mixin.transformer.throwables.InvalidMixinException: @Mixin target net.minecraft.client.multiplayer.MultiPlayerGameMode was not found playerengine.mixins.json:ClientBlockBreakMixin\n",
			[]string{"client-only", "mixin"}},
		{"WARN 跳过以后紧跟同一个配置的 MixinPrepareError", dist + warn + miss("net.minecraft.client.multiplayer.MultiPlayerGameMode", "playerengine.mixins.json") +
			"org.spongepowered.asm.mixin.transformer.throwables.MixinPrepareError: Mixin prepare for playerengine.mixins.json:ClientBlockBreakMixin failed\n",
			[]string{"client-only"}},
		{"跟的是别的 mixin 的异常不碍事", dist + warn + miss("net.minecraft.client.multiplayer.MultiPlayerGameMode", "playerengine.mixins.json") +
			"org.spongepowered.asm.mixin.transformer.throwables.InvalidMixinException: @Mixin target a.b.C was not found other.mixins.json:Other\n",
			[]string{"mixin"}},
		// 模组 A 加载 Screen 崩了（没有跳过），紧接着模组 B 的 mixin 也探了 Screen、跳过了：A 那一行不能借 B 的「跳过」
		{"往后找遇到新的 invalid dist 就停", "[11:51:05.400] [main/ERROR] [common.asm.RuntimeDistCleaner/DISTXFORM]: Attempted to load class net/minecraft/client/gui/screens/Screen for invalid dist DEDICATED_SERVER\n" +
			"[11:51:05.506] [main/ERROR] [common.asm.RuntimeDistCleaner/DISTXFORM]: Attempted to load class net/minecraft/client/gui/screens/Screen for invalid dist DEDICATED_SERVER\n" +
			"[11:51:05.523] [main/WARN] [mixin/]: Error loading class: net/minecraft/client/gui/screens/Screen (java.lang.RuntimeException: Attempted to load class net/minecraft/client/gui/screens/Screen for invalid dist DEDICATED_SERVER)\n" +
			miss("net.minecraft.client.gui.screens.Screen", "fabric-screen-api-v1.mixins.json"), []string{"client-only"}},
	}
	for _, c := range cases {
		if got := run(c.log); !slices.Equal(got, c.want) {
			t.Errorf("%s：认出 %v，应为 %v", c.name, got, c.want)
		}
	}
	// 被跳过的类和别的客户端类同时出现：只报没被跳过的那个
	mixed := strings.Split(strings.TrimRight(head+dist+warn+miss("net.minecraft.client.multiplayer.MultiPlayerGameMode", "playerengine.mixins.json")+
		"[11:51:06.000] [main/ERROR] [common.asm.RuntimeDistCleaner/DISTXFORM]: Attempted to load class net/minecraft/client/Minecraft for invalid dist DEDICATED_SERVER\n", "\n"), "\n")
	if f := find(Analyze(Input{Lines: mixed, Core: "neoforge"}), "client-only"); f == nil || len(f.Evidence) != 1 || !strings.Contains(f.Evidence[0], "net/minecraft/client/Minecraft") {
		t.Errorf("只报没被跳过的类：%+v", f)
	}
	// 开服验证单独列出的「不影响启动的提示」：被跳过的那个类的两行（ERROR 和 mixin 的 WARN 都带着原文），没被跳过的不在里面
	if got := BenignDistLines(mixed); len(got) != 2 || !strings.Contains(got[0], "MultiPlayerGameMode") || !strings.Contains(got[1], "Error loading class") {
		t.Errorf("不影响启动的行：%q", got)
	}
	// 开服验证列「不影响启动的提示」时，同控制台的排错一样不看聊天行
	if got := BenignDistLines(strings.Split(strings.TrimRight(head+dist+warn+chatWarn, "\n"), "\n")); len(got) != 0 {
		t.Errorf("聊天里的话不能让 invalid dist 变成不影响启动：%q", got)
	}
	// 2026-12-05 真机开服验证香草纪元（Forge 47.3.33）的原样：Forgified Fabric 的界面 API 先探了 Screen、跳过了，
	// 十几秒后 searchonmcmod 在模组加载线程上加载 Screen 崩了。前面那次不影响启动，后面那次要报出来。
	real := strings.Split(head+
		"[17:25:50] [main/ERROR] [ne.mi.fm.lo.RuntimeDistCleaner/DISTXFORM]: Attempted to load class net/minecraft/client/gui/screens/Screen for invalid dist DEDICATED_SERVER\n"+
		"[17:25:50] [main/WARN] [mixin/]: Error loading class: net/minecraft/client/gui/screens/Screen (java.lang.RuntimeException: Attempted to load class net/minecraft/client/gui/screens/Screen for invalid dist DEDICATED_SERVER)\n"+
		"[17:25:50] [main/WARN] [mixin/]: @Mixin target net.minecraft.client.gui.screens.Screen was not found fabric-screen-api-v1.mixins.json:ScreenAccessor from mod fabric_screen_api_v1\n"+
		strings.Repeat("[17:25:51] [main/INFO] [co.si.co.ConnectorEarlyLoader/]: x\n", 40)+
		"[17:26:03] [modloading-worker-0/ERROR] [ne.mi.fm.lo.RuntimeDistCleaner/DISTXFORM]: Attempted to load class net/minecraft/client/gui/screens/Screen for invalid dist DEDICATED_SERVER\n"+
		"[17:26:03] [modloading-worker-0/ERROR] [ne.mi.fm.ja.FMLModContainer/LOADING]: Failed to create mod instance. ModID: searchonmcmod, class com.yshs.searchonmcmod.SearchOnMcmod\n"+
		"java.lang.RuntimeException: Attempted to load class net/minecraft/client/gui/screens/Screen for invalid dist DEDICATED_SERVER\n"+
		"\tat com.yshs.searchonmcmod.SearchOnMcmod.<init>(SearchOnMcmod.java:60) ~[searchonmcmod-forge-1.20.x-0.1.0.jar%23812!/:0.1.0] {re:classloading}", "\n")
	f = find(Analyze(Input{Lines: real, Core: "forge"}), "client-only")
	if f == nil || !slices.Contains(f.Mods, "searchonmcmod") || !slices.Contains(f.Files, "searchonmcmod-forge-1.20.x-0.1.0.jar") ||
		strings.Contains(strings.Join(f.Evidence, "\n"), "17:25:50") {
		t.Errorf("同一个类先被跳过、后来真崩了：要报后面那次：%+v", f)
	}
	if got := BenignDistLines(real); len(got) != 2 || !strings.Contains(got[0], "17:25:50") {
		t.Errorf("不影响启动的只有前面那两行：%q", got)
	}
}

// 核心文件缺失或已损坏（B5-34）：只认 Java 启动器自己报的那几句，结论带 coreBroken，横幅据此给「重新安装核心」。
// 找不到主类（自定义 JVM 参数漏了短横线也这么报）、Java 自己的 jvm.cfg 打不开、自己写的 @ 参数文件、玩家在聊天里打的同一句都不算。
// 找不到的是核心自己的启动类时只认服务端还没打日志以前、启动器（老 Forge 是 FML 的 ServerLaunchWrapper）报的那一种，并且按核心认：
// 服务端起来以后再找不到 launchwrapper，是 1.12 的老模组放进了新版 Forge / NeoForge / Fabric，重装核心修不好（复审 4-2）。
// Forge 1.13–1.16.5 缺文件时不报找不到类，是它自己打的几句（启动器叫你运行安装器、FML 找不到自己的核心文件），只在 Forge 上认。
func TestCoreBroken(t *testing.T) {
	run := func(core string, lines ...string) Report {
		return Analyze(Input{Lines: append([]string{"[MineDeck] 启动: java -Xmx4096M -jar server.jar nogui"}, lines...), Core: core})
	}
	exit := "[MineDeck] 服务器进程已退出（exit status 1）"
	cnfeBoot := "原因: java.lang.ClassNotFoundException: cpw.mods.bootstraplauncher.BootstrapLauncher"
	// 1.12 的老模组放进新版加载器：服务端已经起来、加载模组时抛的（真实日志的样子，模组名是编的）
	oldMod := func(head string) []string {
		return []string{head,
			"[12:00:05] [main/ERROR]: Failed to load mod oldcore",
			"java.lang.NoClassDefFoundError: net/minecraft/launchwrapper/Launch",
			"\tat com.example.oldcore.OldCorePlugin.<clinit>(OldCorePlugin.java:21)",
			"Caused by: java.lang.ClassNotFoundException: net.minecraft.launchwrapper.Launch",
			"\tat java.base/jdk.internal.loader.BuiltinClassLoader.loadClass(BuiltinClassLoader.java:641)",
			"\t... 12 more", exit}
	}
	cases := []struct {
		name    string
		core    string
		lines   []string
		summary string // 空串：不该认成 core-broken
	}{
		{"找不到 jar", "paper", []string{"Error: Unable to access jarfile server.jar", exit}, "找不到启动文件 server.jar，核心可能没有装完整，或文件已被删除"},
		{"jar 损坏", "paper", []string{"Error: Invalid or corrupt jarfile paper-1.21.4-232.jar", exit}, "启动文件 paper-1.21.4-232.jar 已损坏，无法打开"},
		{"@ 参数文件打不开", "neoforge", []string{"Error: could not open `libraries\\net\\neoforged\\neoforge\\21.1.77\\win_args.txt'", exit},
			"找不到启动文件 libraries\\net\\neoforged\\neoforge\\21.1.77\\win_args.txt，核心可能没有装完整，或文件已被删除"},
		{"Mac / Linux 的 unix_args.txt 也认", "forge", []string{"Error: could not open `libraries/net/minecraftforge/forge/1.20.1-47.3.0/unix_args.txt'", exit},
			"找不到启动文件 libraries/net/minecraftforge/forge/1.20.1-47.3.0/unix_args.txt，核心可能没有装完整，或文件已被删除"},
		{"自己写的 @ 参数文件不算", "forge", []string{"Error: could not open `my_args.txt'", exit}, ""},
		{"找不到主类不算", "paper", []string{"Error: Could not find or load main class MaxGCPauseMillis=200", "Caused by: java.lang.ClassNotFoundException: MaxGCPauseMillis=200", exit}, ""},
		{"找不到的是 Forge 的启动类（中文系统）", "forge", []string{"错误: 找不到或无法加载主类 cpw.mods.bootstraplauncher.BootstrapLauncher", cnfeBoot, exit},
			"找不到核心的启动类 cpw.mods.bootstraplauncher.BootstrapLauncher，核心的依赖库可能缺失或已损坏"},
		{"NeoForge 也认，类名不在行尾的说法（日文系统）也认", "neoforge",
			[]string{"エラー: メイン・クラスcpw.mods.bootstraplauncher.BootstrapLauncherを検出およびロードできませんでした", cnfeBoot, exit},
			"找不到核心的启动类 cpw.mods.bootstraplauncher.BootstrapLauncher，核心的依赖库可能缺失或已损坏"},
		{"Forge 新的启动类（英文系统）", "forge", []string{"Error: Could not find or load main class net.minecraftforge.bootstrap.ForgeBootstrap",
			"Caused by: java.lang.ClassNotFoundException: net.minecraftforge.bootstrap.ForgeBootstrap", exit},
			"找不到核心的启动类 net.minecraftforge.bootstrap.ForgeBootstrap，核心的依赖库可能缺失或已损坏"},
		{"上一次开着时打过日志，这次一启动就找不到", "forge", []string{"[21:00:00] [Server thread/INFO] [minecraft/DedicatedServer]: Done (12.3s)!",
			"[MineDeck] 启动: java -Xmx4096M @libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt nogui",
			"错误: 找不到或无法加载主类 cpw.mods.bootstraplauncher.BootstrapLauncher", cnfeBoot, exit},
			"找不到核心的启动类 cpw.mods.bootstraplauncher.BootstrapLauncher，核心的依赖库可能缺失或已损坏"},
		{"别的核心找不到这个类不算", "paper", []string{"错误: 找不到或无法加载主类 cpw.mods.bootstraplauncher.BootstrapLauncher", cnfeBoot, exit}, ""},
		{"launchwrapper 只属于老 Forge", "neoforge", []string{"Error: Could not find or load main class net.minecraft.launchwrapper.Launch",
			"Caused by: java.lang.ClassNotFoundException: net.minecraft.launchwrapper.Launch", exit}, ""},
		{"上一行不是启动器那句不算", "forge", []string{"Exception in thread \"main\" java.lang.IllegalStateException: 别的问题", cnfeBoot, exit}, ""},
		// 老 Forge（1.7.10–1.12.2）的启动 jar 主类是 FML 的 ServerLaunchWrapper，缺了 launchwrapper 时它自己打这两句，
		// 第二句不换行就接着打异常（Forge 1.7.10 的 jar 里核对过这段文字）
		{"老 Forge 缺 launchwrapper", "forge", []string{"We appear to be missing one or more essential library files.",
			"You will need to add them to your server before FML and Forge will run successfully.java.lang.ClassNotFoundException: net.minecraft.launchwrapper.Launch",
			"\tat java.net.URLClassLoader.findClass(URLClassLoader.java:381)",
			"\tat net.minecraftforge.fml.relauncher.ServerLaunchWrapper.run(ServerLaunchWrapper.java:43)",
			"\tat net.minecraftforge.fml.relauncher.ServerLaunchWrapper.main(ServerLaunchWrapper.java:27)", exit},
			"找不到核心的启动类 net.minecraft.launchwrapper.Launch，核心的依赖库可能缺失或已损坏"},
		{"老 Forge 缺 ASM", "forge", []string{"We appear to be missing one or more essential library files.",
			"You will need to add them to your server before FML and Forge will run successfully.java.lang.ClassNotFoundException: org.objectweb.asm.Type",
			"\tat net.minecraftforge.fml.relauncher.ServerLaunchWrapper.run(ServerLaunchWrapper.java:53)", exit},
			"找不到核心启动要用的依赖库，核心可能没有装完整，或文件已被删除"},
		{"不能单凭 ASM 类名诊断", "forge", []string{"Error: Could not find or load main class org.objectweb.asm.Type",
			"Caused by: java.lang.ClassNotFoundException: org.objectweb.asm.Type", exit}, ""},
		{"启动后缺 ASM", "forge", []string{"[21:00:00] [Server thread/INFO]: Done (12.3s)!",
			"We appear to be missing one or more essential library files.", "java.lang.ClassNotFoundException: org.objectweb.asm.Type"}, ""},
		{"非 Forge 缺 ASM", "neoforge", []string{"We appear to be missing one or more essential library files.",
			"java.lang.ClassNotFoundException: org.objectweb.asm.Type"}, ""},
		// Forge 1.13–1.16.5 的启动 jar 主类是 ServerMain：找不到 modlauncher、forgespi 时只打这一句就退出
		// （12-06 真机 Forge 1.16.5-36.2.34 删掉 modlauncher 的 jar，控制台原样就这一行）
		{"Forge 1.16.5 缺启动要用的依赖库", "forge", []string{"FATAL ERROR, You need to run the installer. The libraries required to launch a server are missing", exit},
			"找不到核心启动要用的依赖库，核心可能没有装完整，或文件已被删除"},
		{"要运行安装器那句：别的核心不算", "paper", []string{"FATAL ERROR, You need to run the installer. The libraries required to launch a server are missing", exit}, ""},
		{"要运行安装器那句：聊天里的不算", "forge", []string{"[21:42:17] [Server thread/INFO]: <Steve> FATAL ERROR, You need to run the installer. The libraries required to launch a server are missing"}, ""},
		// 同一代 Forge 的 FML 开服前核对自己的核心文件（安装器解出来的 universal jar、处理器生成的 srg jar 和打过补丁的服务端 jar），
		// 不在时打一行 FATAL 再抛异常（12-06 真机 Forge 1.16.5-36.2.34 分别删掉这几个文件，控制台就是下面这样，路径是编的）
		{"Forge 1.16.5 缺处理器生成的服务端 jar", "forge", []string{
			"[12:58:41] [main/INFO]: ModLauncher running: args [--gameDir, ., --launchTarget, fmlserver, --fml.forgeVersion, 36.2.34, --fml.mcpVersion, 20210115.111550, --fml.mcVersion, 1.16.5, --fml.forgeGroup, net.minecraftforge, nogui]",
			"[12:58:41] [main/FATAL]: Failed to find Minecraft resource version 1.16.5-20210115.111550 at C:\\Games\\My Server\\libraries\\net\\minecraftforge\\forge\\1.16.5-36.2.34\\forge-1.16.5-36.2.34-server.jar",
			"Exception in thread \"main\" [12:58:41] [main/INFO]: [java.lang.ThreadGroup:uncaughtException:1052]: java.lang.RuntimeException: Missing minecraft resource!", exit},
			"找不到核心文件 forge-1.16.5-36.2.34-server.jar，核心可能没有装完整，或文件已被删除"},
		{"Forge 1.16.5 缺 universal jar（日志带 logger 段的写法也认）", "forge", []string{
			"[13:05:50] [main/FATAL] [net.minecraftforge.fml.loading.FMLCommonLaunchHandler/CORE]: Failed to find forge version 36.2.34 for MC 1.16.5 at /srv/mc/libraries/net/minecraftforge/forge/1.16.5-36.2.34/forge-1.16.5-36.2.34-universal.jar",
			"Exception in thread \"main\" java.lang.RuntimeException: Missing forge!", exit},
			"找不到核心文件 forge-1.16.5-36.2.34-universal.jar，核心可能没有装完整，或文件已被删除"},
		{"FML 那句：别的核心不算", "neoforge", []string{"[12:58:41] [main/FATAL]: Failed to find Minecraft resource version 1.16.5-20210115.111550 at C:\\mc\\libraries\\x.jar", exit}, ""},
		{"FML 那句：聊天里的不算", "forge", []string{"[21:42:17] [Server thread/INFO]: <Steve> Failed to find forge version 36.2.34 for MC 1.16.5 at C:\\x.jar"}, ""},
		// 离线模式下中文名、带连字符的玩家名认不出是聊天行（N3-1）：这句得是日志正文的开头才算
		{"FML 那句：中文名玩家聊天里贴的不算", "forge", []string{"[21:42:17] [Server thread/INFO]: <小明> Failed to find forge version 36.2.34 for MC 1.16.5 at C:\\x.jar"}, ""},
		{"FML 那句：带连字符的名字也不算", "forge", []string{"[21:42:17] [Server thread/INFO] [minecraft/DedicatedServer]: <Mr-X> Failed to find Minecraft resource version 1.16.5-20210115.111550 at C:\\x.jar"}, ""},
		// 连日志头整行贴进聊天（N6-1）：聊天内容里的「[main/FATAL]: 」不算日志头
		{"FML 那句：整行日志贴进聊天也不算", "forge", []string{"[21:42:17] [Server thread/INFO]: <小明> [12:58:41] [main/FATAL]: Failed to find forge version 36.2.34 for MC 1.16.5 at C:\\x.jar"}, ""},
		{"FML 那句：聊天里只打「]: 」开头也不算", "forge", []string{"[21:42:17] [Server thread/INFO]: <小明> ]: Failed to find forge version 36.2.34 for MC 1.16.5 at C:\\x.jar"}, ""},
		{"FML 那句：没有日志前缀、路径以斜杠结尾", "forge", []string{"Failed to find forge version 36.2.34 for MC 1.16.5 at /srv/mc/libraries/forge-universal.jar/", exit},
			"找不到核心文件 forge-universal.jar，核心可能没有装完整，或文件已被删除"},
		{"老模组放进新版 Forge 不算", "forge", oldMod("[12:00:01] [main/INFO] [cpw.mods.modlauncher.Launcher/MODLAUNCHER]: ModLauncher running"), ""},
		{"老模组放进 NeoForge 不算", "neoforge", oldMod("[12:00:01] [main/INFO] [cpw.mods.modlauncher.Launcher/MODLAUNCHER]: ModLauncher running"), ""},
		{"加载阶段已经打过日志（时间带毫秒）以后再出现的不算", "neoforge", []string{
			"[12:00:01.264] [main/INFO] [Launcher/MODLAUNCHER]: ModLauncher running",
			"错误: 找不到或无法加载主类 cpw.mods.bootstraplauncher.BootstrapLauncher", cnfeBoot, exit}, ""},
		{"老模组放进 Fabric 不算", "fabric", oldMod("[12:00:01] [main/INFO]: Loading Minecraft 1.20.1 with Fabric Loader 0.16.9"), ""},
		{"jvm.cfg 打不开归 Java", "paper", []string{"Error: could not open `D:\\MineDeck\\runtimes\\java-21\\lib\\jvm.cfg'", exit}, ""},
		{"聊天里的同一句不算", "paper", []string{"[21:42:17 INFO]: <Steve> Error: Unable to access jarfile server.jar"}, ""},
	}
	for _, c := range cases {
		f := find(run(c.core, c.lines...), "core-broken")
		if c.summary == "" {
			if f != nil {
				t.Errorf("%s：不该认成核心损坏：%+v", c.name, f)
			}
			continue
		}
		if f == nil {
			t.Errorf("%s：没认出核心损坏", c.name)
			continue
		}
		if f.Summary != c.summary || !f.CoreBroken || f.Severity != "error" || len(f.Evidence) != 1 || len(f.Fixes) == 0 {
			t.Errorf("%s：结论不对：%+v", c.name, f)
		}
	}
}

// Linux 上 Java 的库缺了：启动器报「Error: failed …/libjvm.so, because …」（前面一行 dl failure）、动态链接器报
// 「error while loading shared libraries: libjvm.so」，同 Windows 的 jvm.dll、java.dll 一样认成 Java 无法启动。
func TestJavaBrokenLinuxLibs(t *testing.T) {
	old := hostOS
	t.Cleanup(func() { hostOS = old })
	hostOS = "linux"
	for _, c := range []struct{ line, part string }{
		{"Error: failed /opt/jdk-21/lib/server/libjvm.so, because /opt/jdk-21/lib/server/libjvm.so: cannot open shared object file: No such file or directory", "libjvm.so"},
		{"Error: dl failure on line 542: /opt/jdk-21/lib/server/libjvm.so: cannot open shared object file", "libjvm.so"},
		{"java: error while loading shared libraries: libjvm.so: cannot open shared object file: No such file or directory", "libjvm.so"},
		{"Error: could not find libjava.so", "libjava.so"},
		{"Error: failed to load /opt/jdk-21/lib/libjava.so", "libjava.so"},
	} {
		rep := Analyze(Input{Lines: []string{c.line}, Core: "paper", JavaMajor: 21, JavaPath: "/usr/lib/jvm/java-21-openjdk-amd64/bin/java"})
		f := find(rep, "java-broken")
		if f == nil || f.JavaBroken != nil || !strings.Contains(f.Summary, "缺少 "+c.part) {
			t.Errorf("%q：%+v", c.line, f)
		}
	}
	// 便携 Java（MineDeck 下载的）给 javaBroken，带路去重新下载
	f := find(Analyze(input(t, "testdata/positive/java-broken@paper-1.21.1-linux.log")), "java-broken")
	if f == nil || f.JavaBroken == nil || f.JavaBroken.Major != 21 || !strings.Contains(f.Summary, "libjvm.so") || !strings.Contains(f.Fixes[0], "重新下载 Java 21") {
		t.Errorf("Linux 上便携 Java 缺 libjvm.so：%+v", f)
	}
	// 不是 Java 自己的库：不认
	if f := find(Analyze(Input{Lines: []string{"error while loading shared libraries: libfoo.so: cannot open shared object file"}, Core: "paper"}), "java-broken"); f != nil {
		t.Errorf("别的库不该认成 Java 坏了：%+v", f)
	}
}

// 「缺 Java 自己的库」认哪几种写法，按系统分：Windows 上只认原来那几种开头（could not find、Failed to load、loading:）
// 和 Windows 的文件名，Linux 的「failed」「dl failure」、动态链接器那句、.so 的库名一概不认；Linux 上两边的都认，
// 但「failed」开头配 Windows 的文件名也不认。同一条日志在两个系统下各查一遍。
func TestJavaMissingLibByOS(t *testing.T) {
	old := hostOS
	t.Cleanup(func() { hostOS = old })
	cases := []struct {
		line         string
		windows, lin bool
	}{
		{"Error: could not find java.dll", true, true},
		{`Error: Failed to load C:\Program Files\Java\jdk-21\bin\server\jvm.dll`, true, true},
		{"Error: loading: jvm.cfg", true, true},
		{"Error: failed to copy jvm.dll", false, false},
		{"Error: dl failure on line 542: jvm.dll", false, false},
		{"Error: failed /opt/jdk-21/lib/server/libjvm.so, because /opt/jdk-21/lib/server/libjvm.so: cannot open shared object file", false, true},
		{"Error: dl failure on line 542: /opt/jdk-21/lib/server/libjvm.so: cannot open shared object file", false, true},
		{"java: error while loading shared libraries: libjvm.so: cannot open shared object file: No such file or directory", false, true},
		{"Error: could not find libjava.so", false, true},
		{"error while loading shared libraries: libfoo.so: cannot open shared object file", false, false},
	}
	for _, goos := range []string{"windows", "linux"} {
		hostOS = goos
		for _, c := range cases {
			want := c.windows
			if goos == "linux" {
				want = c.lin
			}
			f := find(Analyze(Input{Lines: []string{c.line}, Core: "paper", JavaMajor: 21, JavaPath: "/usr/lib/jvm/java-21-openjdk-amd64/bin/java"}), "java-broken")
			if (f != nil) != want {
				t.Errorf("%s 上 %q：应%s认成 Java 无法启动，结果 %+v", goos, c.line, map[bool]string{true: "", false: "不"}[want], f)
			}
		}
	}
}

// 结论里只在 Windows 成立的说法，Linux 上换掉：Java 的文件缺了不说杀毒软件、核心缺文件不提排除项、内存不够不说关浏览器和游戏客户端。
// Windows 上一个字不变。
func TestLinuxWordingInFindings(t *testing.T) {
	old := hostOS
	t.Cleanup(func() { hostOS = old })
	for _, goos := range []string{"windows", "linux"} {
		hostOS = goos
		linux := goos == "linux"

		f := find(Analyze(input(t, "testdata/positive/java-broken@forge-1.20.1.log")), "java-broken")
		wantJava := map[bool]string{false: "文件可能已被杀毒软件删除或磁盘异常", true: "文件可能被误删或磁盘异常"}[linux]
		if f == nil || !strings.HasSuffix(f.Summary, "，"+wantJava) {
			t.Errorf("%s 便携 Java：%+v", goos, f)
		}
		sys := find(Analyze(Input{Lines: []string{"Error: could not find java.dll"}, Core: "paper", JavaMajor: 21, JavaPath: `C:\Program Files\Java\jdk-21\bin\java.exe`}), "java-broken")
		wantSys := map[bool]string{false: "这台服务器配置的本机 Java 缺少 java.dll，文件可能已被杀毒软件删除或损坏", true: "这台服务器配置的本机 Java 缺少 java.dll，文件可能被误删或已损坏"}[linux]
		if sys == nil || sys.Summary != wantSys {
			t.Errorf("%s 本机 Java：%+v", goos, sys)
		}

		cb := find(Analyze(input(t, "testdata/positive/core-broken@paper-1.21.4.log")), "core-broken")
		if cb == nil {
			t.Fatalf("%s：核心缺文件没认出来", goos)
		}
		hasAV := slices.Contains(cb.Fixes, "若文件是被杀毒软件删除的，请先将服务器文件夹加入它的排除项，再重新安装")
		if hasAV == linux || cb.Fixes[0] != "重新安装核心：只重新下载并替换核心文件，存档、模组、插件与配置保持不变" { // Paper 没有安装器
			t.Errorf("%s 核心缺文件的办法：%q", goos, cb.Fixes)
		}

		mem := find(Analyze(input(t, "testdata/positive/out-of-memory@vanilla-startup.log")), "out-of-memory")
		wantMem := map[bool]string{false: "关闭占用内存较多的程序（如浏览器、游戏客户端）后再启动", true: "关闭这台服务器上占用内存较多的程序后再启动"}[linux]
		if mem == nil || mem.Fixes[len(mem.Fixes)-1] != wantMem {
			t.Errorf("%s 内存不够的办法：%+v", goos, mem)
		}
	}
}

func TestModLookupSkipsDisabledFiles(t *testing.T) {
	const cfg = "screen.mixins.json"
	mods := []modinfo.Mod{
		{ID: "hud", File: "hud-1.jar.disabled", Disabled: true, Mixins: []string{cfg}},
		{ID: "hud", File: "hud-2.jar", Mixins: []string{cfg}, ExtraMixins: []string{"fabric.mixins.json"}, ExtraAlso: []string{"hud_fabric"}},
	}
	for _, core := range []string{"fabric", "forge", "neoforge"} {
		t.Run(core, func(t *testing.T) {
			c := ruleCtx{in: Input{Core: core, Mods: mods}}
			if got := c.modFile("hud"); got != "hud-2.jar" {
				t.Errorf("按 ID 应命中启用文件，实际 %q", got)
			}
			if id, file := c.modByMixin(cfg); id != "hud" || file != "hud-2.jar" {
				t.Errorf("按 Mixin 应命中启用文件，实际 %q %q", id, file)
			}
			_, extra := c.modByMixin("fabric.mixins.json")
			want := ""
			if core == "fabric" {
				want = "hud-2.jar"
			}
			if extra != want || c.modFile("hud_fabric") != want {
				t.Errorf("额外的 Fabric 描述不应影响其他加载器：%q、%q", extra, c.modFile("hud_fabric"))
			}
			c.in.Mods = mods[:1]
			if _, file := c.modByMixin(cfg); file != "" || c.modFile("hud") != "" {
				t.Error("只有已禁用的文件时不应提示再次禁用它")
			}
		})
	}
}

func TestExitStateWithEvents(t *testing.T) {
	for _, e := range []mclog.Event{mclog.NoEvent, mclog.Stop, mclog.WorldStop, mclog.ForceStop, mclog.TimeoutStop, mclog.CommandStop} {
		lines := []string{"[MineDeck] 强制结束进程", "start", "log", "exit"}
		marks := mclog.Events{1: mclog.Start, 2: e, 3: mclog.ProcessExit}
		rep := Analyze(Input{Lines: lines, Events: marks})
		if rep.Crashed != (e == mclog.NoEvent) || rep.Exit != "exit" {
			t.Errorf("事件 %v：%+v", e, rep)
		}
	}
	if rep := Analyze(Input{Lines: []string{"[MineDeck] 服务器进程已退出"}, Events: mclog.Events{0: mclog.CleanExit}}); rep.Crashed || rep.Exit == "" {
		t.Fatalf("正常退出应以事件为准：%+v", rep)
	}
}
