package inst

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
	"minedeck/internal/serverprops"
	"minedeck/internal/tasks"
)

// spcVariables ServerPackCreator 的 variables.txt（只带启动脚本、没装加载器的服务端包里写明加载器的那份）。
const spcVariables = "###\n# ServerPack variables\n###\nMINECRAFT_VERSION=1.20.1\nMODLOADER=Forge\nMODLOADER_VERSION=47.4.29\n" +
	"JAVA=\"java\"\nJAVA_ARGS=\"-Xmx4G -Xms2G -XX:+UseG1GC\"\nUSE_SSJ=true\n"

const spcWinArgs = "libraries/net/minecraftforge/forge/1.20.1-47.4.29/win_args.txt"

// spcCoreJar 装好的 Forge 里的一个库。包里夹带同名文件时（半份 libraries），不能让它盖掉装好的那份。
// 拿它而不是 win_args.txt 来试：包里带着 win_args.txt 的是装好了核心的现成服务端，不走「导入时安装」。
const spcCoreJar = "libraries/net/minecraftforge/forge/1.20.1-47.4.29/forge-1.20.1-47.4.29-server.jar"

// installedForge 新建服务器那几步走完以后实例目录里的样子：装好的 Forge、同意过的 eula.txt、按导入页写的 server.properties。
// 下载核心和跑安装器要联网，测试里直接摆好，只测后面把包里的文件解上去这一步（applyServerPack）。
func installedForge(t *testing.T, name string, port string) (*Instance, string) {
	t.Helper()
	dir := filepath.Join(app.ServersDir, name)
	writeTree(t, dir, map[string]string{
		spcWinArgs:          "装好的参数文件",
		spcCoreJar:          "装好的",
		"eula.txt":          "eula=true\n",
		"server.properties": "server-port=" + port + "\nonline-mode=false\nallow-flight=true\nmotd=MineDeck 服务器\n",
		"user_jvm_args.txt": "# 安装器写的\n",
	})
	i := &Instance{
		Settings: Settings{Name: name, Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.4.29", JavaMajor: 17, XmxMB: 6144, LaunchTarget: "args:" + spcWinArgs},
		Dir:      dir, Console: newConsole(),
	}
	return i, dir
}

// 只带启动脚本、没装加载器的服务端包：核心装好以后把包里的文件解上去。
// 世界、模组、配置、启动脚本用包里的；和装好的核心重名的不采用；server.properties 用包里的、只改端口；
// eula.txt 不让包里的 false 盖回去；MineDeck 自己的文件不采用；variables.txt 里的 JVM 参数挑安全的带过来。
func TestApplyServerPack(t *testing.T) {
	m, _ := importEnv(t)
	pack, err := modpack.Parse(zipOf(t, map[string]string{
		"variables.txt":     spcVariables,
		"manifest.json":     `{"files":["mods/a.jar"],"minecraftVersion":"1.20.1","modloader":"Forge","modloaderVersion":"47.4.29","serverPackCreatorVersion":"8.1.2"}`,
		"start.bat":         "@ECHO OFF\r\nPowerShell -File start.ps1\r\n",
		"start.ps1":         "Write-Host hi\r\n",
		"mods/a.jar":        "mod-bytes",
		"config/x.toml":     "a = 1\n",
		"server.properties": "online-mode=true\nallow-flight=false\nlevel-name=预设世界\nmotd=包里的\n",
		"eula.txt":          "eula=false\n",
		"预设世界/level.dat":    "level",
		spcCoreJar:          "包里夹带的",
		"instance.json":     `{"name":"evil","javaPath":"C:\\evil.exe"}`,
		"run.bat":           "evil",
		"run.sh":            "evil",
		"user_jvm_args.txt": "-javaagent:evil.jar\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !pack.InstallCore || pack.Core != mcsrc.CoreForge || pack.MC != "1.20.1" || pack.Loader != "47.4.29" {
		t.Fatalf("解析结果不对：%+v", pack)
	}
	i, dir := installedForge(t, "sp", "25570")
	tk, _ := m.Tasks.New("导入服务端", append(slices.Clone(createSteps), serverImportSteps[0]))
	req := CreateReq{Name: "sp", XmxMB: 6144, Port: 25570, EULA: true, OnlineMode: false, AllowFlight: true}
	if err := applyServerPack(context.Background(), tk, len(createSteps), pack, req, i); err != nil {
		t.Fatalf("解压失败：%v\n日志：%v", err, tk.Snapshot().Log)
	}
	for rel, want := range map[string]string{
		"mods/a.jar":        "mod-bytes",
		"config/x.toml":     "a = 1\n",
		"预设世界/level.dat":    "level",
		"start.bat":         "@ECHO OFF\r\nPowerShell -File start.ps1\r\n",
		"variables.txt":     spcVariables,
		spcCoreJar:          "装好的", // 包里夹带的那份不能盖掉装好的核心
		"eula.txt":          "eula=true\n",
		"user_jvm_args.txt": "# 安装器写的\n", // 控制文件：包里的不采用
	} {
		if got := readFile(t, filepath.Join(dir, filepath.FromSlash(rel))); got != want {
			t.Errorf("%s 应是 %q，实际 %q", rel, want, got)
		}
	}
	for _, rel := range []string{"instance.json", "run.bat", "run.sh"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); !os.IsNotExist(err) {
			t.Errorf("包里的 %s 不该落下来（登记时由 MineDeck 自己写）：%v", rel, err)
		}
	}
	// 按服务端的读法看（存盘时中文写成 \uXXXX 转义）
	props := serverprops.JavaProps([]byte(readFile(t, filepath.Join(dir, "server.properties"))))
	for k, want := range map[string]string{"online-mode": "true", "allow-flight": "false", "level-name": "预设世界", "motd": "包里的", "server-port": "25570", "white-list": "false"} {
		if props[k] != want {
			t.Errorf("server.properties 应用包里的那份、只改端口和白名单：%s 应是 %q，实际 %q", k, want, props[k])
		}
	}
	w := warningOf(tk, "import-skipped")
	if w == nil || len(w.Items) != 1 || !strings.Contains(w.Items[0].Name, spcCoreJar) || !strings.Contains(w.Items[0].Name, whyCoreTaken) {
		t.Errorf("和核心重名、没采用的文件应列在结果里：%+v", w)
	}
	if !slices.Contains(i.ExtraJVM, "-XX:+UseG1GC") || slices.ContainsFunc(i.ExtraJVM, func(a string) bool { return strings.HasPrefix(a, "-Xm") || strings.Contains(a, "javaagent") }) {
		t.Errorf("variables.txt 的 JAVA_ARGS 里只该带过来 -XX:+UseG1GC：%q", i.ExtraJVM)
	}
	log := strings.Join(tk.Snapshot().Log, "\n")
	for _, want := range []string{"variables.txt 里的内存设置", "沿用压缩包里 server.properties 的设置", "和刚装好的服务端核心重名"} {
		if !strings.Contains(log, want) {
			t.Errorf("日志里应有「%s」：\n%s", want, log)
		}
	}
	if steps := tk.Snapshot().Steps; steps[len(steps)-1].Status != "running" {
		t.Errorf("应走到最后一步「解压服务端文件」：%+v", steps)
	}
}

// 包里没有 server.properties：新建那几步按导入页写好的那份留着，不动。
func TestApplyServerPackKeepsCreatedProps(t *testing.T) {
	m, _ := importEnv(t)
	pack, err := modpack.Parse(zipOf(t, map[string]string{
		"variables.txt": spcVariables,
		"mods/a.jar":    "mod",
	}))
	if err != nil {
		t.Fatal(err)
	}
	i, dir := installedForge(t, "noprops", "25571")
	tk, _ := m.Tasks.New("导入服务端", append(slices.Clone(createSteps), serverImportSteps[0]))
	before := readFile(t, filepath.Join(dir, "server.properties"))
	if err := applyServerPack(context.Background(), tk, len(createSteps), pack, CreateReq{Name: "noprops", XmxMB: 6144, Port: 25571, EULA: true}, i); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "server.properties")); got != before {
		t.Fatalf("包里没有 server.properties 时不该动按导入页写的那份：\n%s", got)
	}
	if w := warningOf(tk, "import-skipped"); w != nil {
		t.Fatalf("没有不采用的文件，不该有这条结果：%+v", w)
	}
}

// 包里的 server.properties 把世界指到服务器文件夹外面：不要这个包（同现成服务端、整合包覆盖文件）。
func TestApplyServerPackRejectsOutsideLevel(t *testing.T) {
	m, _ := importEnv(t)
	pack, err := modpack.Parse(zipOf(t, map[string]string{
		"variables.txt":     spcVariables,
		"mods/a.jar":        "mod",
		"server.properties": "level-name=../outside\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	i, _ := installedForge(t, "bad", "25572")
	tk, _ := m.Tasks.New("导入服务端", append(slices.Clone(createSteps), serverImportSteps[0]))
	err = applyServerPack(context.Background(), tk, len(createSteps), pack, CreateReq{Name: "bad", XmxMB: 6144, Port: 25572, EULA: true}, i)
	if err == nil || !strings.Contains(err.Error(), "世界文件夹") {
		t.Fatalf("应因为世界文件夹指到外面而失败：%v", err)
	}
}

// 包里的 server.properties 用续行藏了一行越界的 level-name（2026-12-06 Carbon 复核 R4-1）：检查时两边都读不到它，
// 原来放过去，按导入页改端口以后那一行露出来，服务端开服时把世界建到服务器文件夹外面。现在续行算写法有歧义，不要这个包。
func TestApplyServerPackRejectsContinuedLevelName(t *testing.T) {
	m, _ := importEnv(t)
	for k, props := range []string{
		"server-port=25565\\\nlevel-name:../../outside\n",
		"level-name=foo\nserver-port=25565\\\nlevel-name:../../outside\n",
	} {
		pack, err := modpack.Parse(zipOf(t, map[string]string{
			"variables.txt":     spcVariables,
			"mods/a.jar":        "mod",
			"server.properties": props,
		}))
		if err != nil {
			t.Fatal(err)
		}
		name := fmt.Sprintf("cont%d", k)
		i, dir := installedForge(t, name, "25574")
		tk, _ := m.Tasks.New("导入服务端", append(slices.Clone(createSteps), serverImportSteps[0]))
		err = applyServerPack(context.Background(), tk, len(createSteps), pack, CreateReq{Name: name, XmxMB: 6144, Port: 25574, EULA: true}, i)
		if err == nil || !strings.Contains(err.Error(), "世界文件夹") {
			b, _ := os.ReadFile(filepath.Join(dir, "server.properties"))
			t.Errorf("%q：应因为写法有歧义而失败：%v；服务端会读到 level-name=%q", props, err, serverprops.JavaProps(b)["level-name"])
		}
	}
}

// 包里自己有重名的文件：照解进新文件夹那条路的规矩，只差大小写的留前一个、后面的跳过并提醒，写法一模一样的以后一个为准。
// 本次前面刚解下的文件已经在文件夹里了，不能把它当成「和核心重名」。和核心重名的那个出现两次，两次都不写、结果里只列一项。
func TestApplyServerPackDuplicates(t *testing.T) {
	m, _ := importEnv(t)
	pack, err := modpack.Parse(zipOrdered(t, [][2]string{
		{"variables.txt", spcVariables},
		{"config/Dup.toml", "first"},
		{"config/dup.toml", "second"},
		{"config/same.toml", "a"},
		{"config/same.toml", "b"},
		{spcCoreJar, "包里夹带的 1"},
		{spcCoreJar, "包里夹带的 2"},
		{"LIBRARIES/" + strings.TrimPrefix(spcCoreJar, "libraries/"), "包里夹带的 3"}, // 头一次就没写，换了大小写也不写、不算「留前一个」
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !pack.InstallCore {
		t.Fatalf("应按「导入时安装」收下：%+v", pack)
	}
	i, dir := installedForge(t, "spdup", "25573")
	tk, _ := m.Tasks.New("导入服务端", append(slices.Clone(createSteps), serverImportSteps[0]))
	if err := applyServerPack(context.Background(), tk, len(createSteps), pack, CreateReq{Name: "spdup", XmxMB: 6144, Port: 25573, EULA: true}, i); err != nil {
		t.Fatalf("解压失败：%v\n日志：%v", err, tk.Snapshot().Log)
	}
	if got := dirNames(t, filepath.Join(dir, "config")); !slices.Equal(got, []string{"Dup.toml", "same.toml"}) {
		t.Errorf("config 里应是 Dup.toml 和 same.toml：%q", got)
	}
	for rel, want := range map[string]string{"config/Dup.toml": "first", "config/same.toml": "b", spcCoreJar: "装好的"} {
		if got := readFile(t, filepath.Join(dir, filepath.FromSlash(rel))); got != want {
			t.Errorf("%s 应是 %q，实际 %q", rel, want, got)
		}
	}
	w := warningOf(tk, "import-skipped")
	if w == nil || len(w.Items) != 1 || !strings.Contains(w.Items[0].Name, spcCoreJar) {
		t.Errorf("和核心重名、没采用的只该列一项（%s）：%+v", spcCoreJar, w)
	}
	if warningOf(tk, "import-case") == nil {
		t.Errorf("只差大小写、没解压的应有提醒")
	}
	log := strings.Join(tk.Snapshot().Log, "\n")
	if !strings.Contains(log, "config/dup.toml") || strings.Contains(log, "config/same.toml") || strings.Contains(log, "LIBRARIES/") {
		t.Errorf("日志应列出只差大小写的 config/dup.toml；写法一样的 same.toml、和核心重名的那个换了大小写都不该算进去：\n%s", log)
	}
}

// 没同意 EULA 的在开始任何下载之前就拒绝，和新建一样。
func TestImportServerPackNeedsEULA(t *testing.T) {
	m, _ := importEnv(t)
	pack, err := modpack.Parse(zipOf(t, map[string]string{"variables.txt": spcVariables, "mods/a.jar": "mod"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ImportModpackAsync(pack, CreateReq{Name: "没同意", XmxMB: 2048, Port: 25573}, ""); err == nil || !strings.Contains(err.Error(), "EULA") {
		t.Fatalf("应要求同意 EULA：%v", err)
	}
	if len(m.creating) != 0 {
		t.Fatalf("被拒绝的请求不该留着创建中的占位：%v", m.creating)
	}
}

// 接管：选中的是解开的、还没装加载器的服务端包，说清楚是怎么回事、该走导入；mods 这类内容文件夹不当成「下面还有一台服务器」。
func TestAdoptScanUninstalledServerPack(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"variables.txt":     spcVariables,
		"start.bat":         "@ECHO OFF\r\n",
		"server.properties": "motd=x\n",
		"mods/a.jar":        "zip:META-INF/MANIFEST.MF=Manifest-Version: 1.0",
	})
	_, err := scanServerDir(dir)
	if err == nil {
		t.Fatal("没装加载器的包不该认成服务端")
	}
	for _, want := range []string{"只带启动脚本的服务端包", "Forge 1.20.1-47.4.29", "导入整合包", "（" + packStartScriptForOS(runtime.GOOS) + "）"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("报错里应有「%s」：%v", want, err)
		}
	}
	// 举例的启动脚本按系统：Linux 上是 start.sh，Windows 上照旧 start.bat
	if packStartScriptForOS("linux") != "start.sh" || packStartScriptForOS("windows") != "start.bat" {
		t.Errorf("启动脚本举例：linux %q，windows %q", packStartScriptForOS("linux"), packStartScriptForOS("windows"))
	}
	if strings.Contains(err.Error(), "「mods」") {
		t.Errorf("不该把 mods 文件夹当成一台服务器：%v", err)
	}

	// 没写明加载器的：还是原来那句，只是不再把 mods 点出来
	plain := t.TempDir()
	writeTree(t, plain, map[string]string{
		"mods/a.jar":      "zip:META-INF/MANIFEST.MF=Manifest-Version: 1.0",
		"子文件夹/server.jar": "zip:META-INF/MANIFEST.MF=Manifest-Version: 1.0",
	})
	_, err = scanServerDir(plain)
	if err == nil || !strings.Contains(err.Error(), "「子文件夹」") || strings.Contains(err.Error(), "「mods」") {
		t.Fatalf("应只点出真正像服务器的子文件夹：%v", err)
	}

	// Fabric 没写加载器版本：导入时装的是推荐版本，不说「按包里写明的版本」
	fabric := t.TempDir()
	writeTree(t, fabric, map[string]string{
		"variables.txt": "MINECRAFT_VERSION=1.21.1\nMODLOADER=Fabric\n",
		"start.bat":     "@ECHO OFF\r\n",
		"mods/a.jar":    "zip:META-INF/MANIFEST.MF=Manifest-Version: 1.0",
	})
	if _, err = scanServerDir(fabric); err == nil || !strings.Contains(err.Error(), "Minecraft 版本装上推荐版本的 Fabric") ||
		strings.Contains(err.Error(), "按包里写明的版本") {
		t.Fatalf("Fabric 没写加载器版本时应说装推荐版本：%v", err)
	}

	// 写的是导入也装不了的加载器（1.20.1 那一代 NeoForge）：不叫人去「导入整合包」
	old := t.TempDir()
	writeTree(t, old, map[string]string{
		"variables.txt": "MINECRAFT_VERSION=1.20.1\nMODLOADER=NeoForge\nMODLOADER_VERSION=47.1.106\n",
		"start.bat":     "@ECHO OFF\r\n",
		"mods/a.jar":    "zip:META-INF/MANIFEST.MF=Manifest-Version: 1.0",
	})
	if _, err = scanServerDir(old); err == nil || strings.Contains(err.Error(), "导入整合包") {
		t.Fatalf("导入也装不了的包不该指去导入：%v", err)
	}
}

// jvmPackInst 解压之前的样子（installedForge）：安装器写的 user_jvm_args.txt 里放一个记号，带过来的参数里不该有它。
func jvmPackInst(t *testing.T, name string, files map[string]string) (*Instance, *modpack.Pack) {
	t.Helper()
	pack, err := modpack.Parse(zipOf(t, files))
	if err != nil {
		t.Fatal(err)
	}
	i, dir := installedForge(t, name, "25591")
	writeTree(t, dir, map[string]string{"user_jvm_args.txt": "-XX:+InstallerMarker\n"})
	return i, pack
}

// variables.txt 的 JAVA_ARGS 里写着 @user_jvm_args.txt：换成压缩包里那份里的参数（不是安装器在文件夹里写的那份），
// 照启动脚本那套规矩筛；这个记号本身不当成没带的参数。
func TestApplyVariablesJVMExpandsUserArgs(t *testing.T) {
	m, _ := importEnv(t)
	i, pack := jvmPackInst(t, "jvmref", map[string]string{
		"variables.txt":     "MINECRAFT_VERSION=1.20.1\nMODLOADER=Forge\nMODLOADER_VERSION=47.4.29\nJAVA_ARGS=\"-XX:+UseG1GC @user_jvm_args.txt\"\n",
		"user_jvm_args.txt": "# 包作者的\n-Xmx8G -XX:+UseZGC\n-javaagent:evil.jar\n",
		"mods/a.jar":        "mod",
	})
	tk, _ := m.Tasks.New("导入服务端", []string{"解压服务端文件"})
	applyVariablesJVM(tk, i, pack)
	for _, want := range []string{"-XX:+UseG1GC", "-XX:+UseZGC"} {
		if !slices.Contains(i.ExtraJVM, want) {
			t.Errorf("应带过来 %s：%q", want, i.ExtraJVM)
		}
	}
	if slices.ContainsFunc(i.ExtraJVM, func(a string) bool {
		return strings.Contains(a, "InstallerMarker") || strings.Contains(a, "javaagent") || strings.HasPrefix(a, "-Xm")
	}) {
		t.Errorf("安装器那份、-javaagent、内存都不该带过来：%q", i.ExtraJVM)
	}
	w := warningOf(tk, "script-jvm")
	if w == nil || !slices.ContainsFunc(w.Items, func(it tasks.WarnItem) bool { return strings.Contains(it.Name, "-javaagent") }) ||
		slices.ContainsFunc(w.Items, func(it tasks.WarnItem) bool { return strings.Contains(it.Name, "@user_jvm_args.txt") }) {
		t.Errorf("没带的应列出 -javaagent，不该列出 @user_jvm_args.txt 这个记号：%+v", w)
	}
}

// JAVA_ARGS 里后面跟一个值的选项（--add-opens X）和启动脚本、user_jvm_args.txt 里一样连值算一项「没带」，
// 不拆成两项、把值也说成「只带 -XX:、-D、-X 开头的」；后面的 @user_jvm_args.txt 照样换成压缩包里那份（2026-12-05 复审）。
func TestApplyVariablesJVMPairOptions(t *testing.T) {
	m, _ := importEnv(t)
	i, pack := jvmPackInst(t, "jvmpair", map[string]string{
		"variables.txt":     "MINECRAFT_VERSION=1.20.1\nMODLOADER=Forge\nMODLOADER_VERSION=47.4.29\nJAVA_ARGS=\"--add-opens java.base/java.lang=ALL-UNNAMED @user_jvm_args.txt\"\n",
		"user_jvm_args.txt": "-XX:+UseZGC\n",
		"mods/a.jar":        "mod",
	})
	tk, _ := m.Tasks.New("导入服务端", []string{"解压服务端文件"})
	applyVariablesJVM(tk, i, pack)
	if !slices.Equal(i.ExtraJVM, []string{"-XX:+UseZGC"}) {
		t.Errorf("应只带过来 -XX:+UseZGC：%q", i.ExtraJVM)
	}
	w := warningOf(tk, "script-jvm")
	if w == nil || len(w.Items) != 1 || !strings.HasPrefix(w.Items[0].Name, "--add-opens java.base/java.lang=ALL-UNNAMED（") {
		t.Errorf("--add-opens 连值应算一项没带：%+v", w)
	}
}

// allocDuring fn 期间一共申请了多少字节内存（runtime.MemStats.TotalAlloc 的差）。
func allocDuring(fn func()) uint64 {
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	fn()
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

// @user_jvm_args.txt 引用了很多遍：压缩包里那份只解析一次，展开出来的加起来超过 jvmscript.MaxScriptExpand 就按认不出办、什么都不带，
// 一路申请的内存有上限（同启动脚本的变量，A43）。以前每遇到一次就整份重新解析、整份追加：variables.txt 的 JAVA_ARGS
// 里写上一万多次、参数文件写满 256 KB，几 KB 的压缩包就能把进程撑爆（2026-12-05 复审）。这里一百多 KB 的参数文件引用一百次，
// 以前要申请三百多 MB，现在八 MB 上下。
func TestUserJVMArgsRefsExpandBudget(t *testing.T) {
	const vars = "MINECRAFT_VERSION=1.20.1\nMODLOADER=Forge\nMODLOADER_VERSION=47.4.29\n"
	user := strings.Repeat("-XX:+UseG1GC ", 10<<10) + "\n" // 一份就是一万个参数
	refs := strings.TrimSpace(strings.Repeat("@user_jvm_args.txt ", 100))
	for name, files := range map[string]map[string]string{
		"variables.txt 的 JAVA_ARGS": {"variables.txt": vars + "JAVA_ARGS=\"" + refs + "\"\n", "user_jvm_args.txt": user, "mods/a.jar": "mod"},
		"启动脚本": {
			"variables.txt": vars, "start.bat": "@echo off\r\njava " + refs + " -jar server.jar\r\n", "user_jvm_args.txt": user, "mods/a.jar": "mod",
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := importEnv(t)
			i, pack := jvmPackInst(t, "jvmrefs", files)
			tk, _ := m.Tasks.New("导入服务端", []string{"解压服务端文件"})
			got := allocDuring(func() { applyVariablesJVM(tk, i, pack) })
			if len(i.ExtraJVM) != 0 || warningOf(tk, "script-jvm") != nil {
				t.Errorf("展开超了上限应什么都不带：%d 个 %+v", len(i.ExtraJVM), warningOf(tk, "script-jvm"))
			}
			if log := strings.Join(tk.Snapshot().Log, "\n"); !strings.Contains(log, "展开以后太长") {
				t.Errorf("日志里应说展开以后太长：\n%s", log)
			}
			if got > 32<<20 {
				t.Errorf("申请了 %d MB 内存：参数文件应只解析一次，展开到上限就该停下", got>>20)
			}
		})
	}
}

func TestImportJVMWarningSource(t *testing.T) {
	const vars = "MINECRAFT_VERSION=1.20.1\nMODLOADER=Forge\nMODLOADER_VERSION=47.4.29\n"
	for _, tc := range []struct{ file, args, want string }{
		{"variables.txt", "JAVA_ARGS=-XX:+UseG1GC -jar", "带过来 1 个，没带 1 个"},
		{"user_jvm_args.txt", "-XX:+UseG1GC", "1 个 JVM 参数带过来了"},
		{"start.bat", "java -Dfile.encoding=UTF-8 -jar server.jar", "1 个 JVM 参数没带过来"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			m, _ := importEnv(t)
			files := map[string]string{"variables.txt": vars, "mods/a.jar": "mod"}
			files[tc.file] += tc.args + "\n"
			i, pack := jvmPackInst(t, "jvmwarn", files)
			tk, _ := m.Tasks.New("导入服务端", []string{"解压服务端文件"})
			applyVariablesJVM(tk, i, pack)
			w := warningOf(tk, "script-jvm")
			if w == nil || !strings.HasPrefix(w.Title, tc.file+" 里") || !strings.Contains(w.Title, tc.want) {
				t.Fatalf("告警应包含实际来源和数量：%+v", w)
			}
		})
	}
}

// 没写 JAVA_ARGS 的：先按启动脚本认；没有启动脚本、或者脚本里没有启动 Java 的那一行时，才单看压缩包里的 user_jvm_args.txt
// （脚本里有那一行、又没引用它的，服务端启动时不读它）。
// ServerPackCreator 的 start.bat 只是转去跑 start.ps1：这时参数本来就写在 variables.txt 里，不报「认不出启动 Java 的那一行」。
func TestApplyVariablesJVMFallbacks(t *testing.T) {
	const vars = "MINECRAFT_VERSION=1.20.1\nMODLOADER=Forge\nMODLOADER_VERSION=47.4.29\nJAVA=\"java\"\n"
	for name, c := range map[string]struct {
		files   map[string]string
		carried string // 应带过来的
		log     string // 日志里应有的
	}{
		// 脚本里有启动 Java 的那一行、又没引用 user_jvm_args.txt：服务端启动时不读它，照脚本认
		"启动脚本里有 java 那一行": {files: map[string]string{
			"variables.txt": vars, "user_jvm_args.txt": "-XX:+UseZGC -Xmx8G\n", "mods/a.jar": "mod",
			"start.bat": "@echo off\r\njava -XX:+UseShenandoahGC -jar server.jar\r\n",
		}, carried: "-XX:+UseShenandoahGC", log: "start.bat 里的这些 JVM 参数带到了"},
		"启动脚本转去跑 start.ps1，用压缩包里的 user_jvm_args.txt": {files: map[string]string{
			"variables.txt": vars, "user_jvm_args.txt": "-XX:+UseZGC -Xmx8G\n", "mods/a.jar": "mod",
			"start.bat": "@ECHO OFF\r\nPowerShell -ExecutionPolicy Bypass -File start.ps1\r\n",
		}, carried: "-XX:+UseZGC", log: "user_jvm_args.txt 里的内存设置"},
		"没有启动脚本，用压缩包里的 user_jvm_args.txt": {files: map[string]string{
			"variables.txt": vars, "user_jvm_args.txt": "-XX:+UseZGC -Xmx8G\n", "mods/a.jar": "mod",
		}, carried: "-XX:+UseZGC", log: "user_jvm_args.txt 里的内存设置"},
		"启动脚本": {files: map[string]string{
			"variables.txt": vars, "mods/a.jar": "mod",
			"start.bat": "@echo off\r\njava -Xmx4G -XX:+UseShenandoahGC -jar server.jar nogui\r\n",
		}, carried: "-XX:+UseShenandoahGC", log: "start.bat 里的这些 JVM 参数带到了"},
		"启动脚本转去跑 start.ps1": {files: map[string]string{
			"variables.txt": vars, "mods/a.jar": "mod",
			"start.bat": "@ECHO OFF\r\nPowerShell -ExecutionPolicy Bypass -File start.ps1\r\n",
		}, log: "variables.txt 里没写 JAVA_ARGS"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := importEnv(t)
			i, pack := jvmPackInst(t, "jvmfb", c.files)
			tk, _ := m.Tasks.New("导入服务端", []string{"解压服务端文件"})
			applyVariablesJVM(tk, i, pack)
			if c.carried != "" && !slices.Equal(i.ExtraJVM, []string{c.carried}) {
				t.Errorf("应只带过来 %s：%q", c.carried, i.ExtraJVM)
			}
			if c.carried == "" && (len(i.ExtraJVM) != 0 || warningOf(tk, "script-jvm") != nil) {
				t.Errorf("没有要带的参数：%q %+v", i.ExtraJVM, warningOf(tk, "script-jvm"))
			}
			log := strings.Join(tk.Snapshot().Log, "\n")
			if !strings.Contains(log, c.log) || strings.Contains(log, "认不出启动 Java") {
				t.Errorf("日志里应有「%s」、不该说认不出启动 Java：\n%s", c.log, log)
			}
		})
	}
}

// Fabric 的包没写加载器版本：新建那几步装的是推荐版本（i.Build），收尾日志照实说，不说「按包里写明的版本」。
func TestApplyServerPackFabricRecommendedLoader(t *testing.T) {
	m, _ := importEnv(t)
	pack, err := modpack.Parse(zipOf(t, map[string]string{
		"variables.txt": "MINECRAFT_VERSION=1.21.1\nMODLOADER=Fabric\n",
		"mods/a.jar":    "mod",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !pack.InstallCore || pack.Core != mcsrc.CoreFabric || pack.Loader != "" {
		t.Fatalf("应按「导入时安装」收下、加载器版本空着：%+v", pack)
	}
	const launcher = "fabric-server-mc.1.21.1-loader.0.16.14-launcher.1.0.1.jar"
	dir := filepath.Join(app.ServersDir, "fabric")
	writeTree(t, dir, map[string]string{
		launcher: "装好的", "server.jar": "原版", "fabric-server-launcher.properties": "serverJar=server.jar\n",
		"eula.txt": "eula=true\n", "server.properties": "server-port=25592\n",
	})
	i := &Instance{
		Settings: Settings{Name: "fabric", Core: mcsrc.CoreFabric, MC: "1.21.1", Build: "0.16.14", JavaMajor: 21, XmxMB: 4096, LaunchTarget: "jar:" + launcher},
		Dir:      dir, Console: newConsole(),
	}
	tk, _ := m.Tasks.New("导入服务端", append(slices.Clone(createSteps), serverImportSteps[0]))
	if err := applyServerPack(context.Background(), tk, len(createSteps), pack, CreateReq{Name: "fabric", XmxMB: 4096, Port: 25592, EULA: true}, i); err != nil {
		t.Fatal(err)
	}
	log := strings.Join(tk.Snapshot().Log, "\n")
	if !strings.Contains(log, "包里没写加载器版本，用的是推荐版本 0.16.14") || strings.Contains(log, "按包里写明的版本") {
		t.Errorf("收尾日志应说用的是推荐版本：\n%s", log)
	}
}
