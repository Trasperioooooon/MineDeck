package serverpack

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"minedeck/internal/clientpack"
	"minedeck/internal/diag"
	"minedeck/internal/dl"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
	"minedeck/internal/serverprops"
	"minedeck/internal/winname"
)

// fakeEnv 设了它时，测试程序自己扮演服务端进程（同 internal/fakeserver 的做法）：ok 起来、听 stop；crash 没起来就退；
// hang 一直不起来；deaf 起来以后不理 stop。
const fakeEnv = "MINEDECK_SERVERPACK_FAKE"

func TestMain(m *testing.M) {
	switch os.Getenv(fakeEnv) {
	case "":
		os.Exit(m.Run())
	case "ok":
		// 真机上的先后：加载器先打 invalid dist，mixin 随后说跳过了同一个类
		fmt.Println(`[12:00:00] [main/ERROR] [net.minecraftforge.fml.loading.RuntimeDistCleaner/DISTXFORM]: Attempted to load class net/minecraft/client/gui/screens/TitleScreen for invalid dist DEDICATED_SERVER`)
		fmt.Println(`[12:00:00] [main/WARN] [mixin/]: @Mixin target net.minecraft.client.gui.screens.TitleScreen was not found lib.mixins.json:TitleMixin`)
		fmt.Println(`[12:00:01] [Server thread/INFO] [minecraft/DedicatedServer]: Done (1.234s)! For help, type "help"`)
		buf := make([]byte, 64)
		for {
			n, err := os.Stdin.Read(buf)
			if err != nil || strings.Contains(string(buf[:n]), "stop") {
				fmt.Println(`[12:00:02] [Server thread/INFO] [minecraft/MinecraftServer]: Stopping server`)
				os.Exit(0)
			}
		}
	case "crash":
		fmt.Println(`[12:00:00] [main/ERROR] [net.minecraftforge.fml.loading.RuntimeDistCleaner/DISTXFORM]: Attempted to load class net/minecraft/client/Minecraft for invalid dist DEDICATED_SERVER`)
		fmt.Println(`[12:00:00] [main/FATAL] [net.minecraftforge.fml.ModLoader/]: Failed to complete lifecycle event CONSTRUCT`)
		os.Exit(1)
	case "hang":
		fmt.Println(`[12:00:00] [main/INFO]: Loading 300 mods`)
		time.Sleep(time.Hour)
	case "failhang": // 2026-12-05 真机上的样子：打了启动失败，JVM 却不退
		fmt.Println(`[12:00:00] [modloading-worker-0/ERROR] [net.minecraftforge.fml.loading.RuntimeDistCleaner/DISTXFORM]: Attempted to load class net/minecraft/client/gui/screens/Screen for invalid dist DEDICATED_SERVER`)
		fmt.Println(`	Forge: net.minecraftforge:47.3.33[12:00:01] [main/ERROR] [minecraft/Main]: Failed to start the minecraft server`)
		time.Sleep(time.Hour)
	case "failexit":
		fmt.Println(`[12:00:01] [main/ERROR] [minecraft/Main]: Failed to start the minecraft server`)
		os.Exit(1)
	case "deaf":
		fmt.Println(`[12:00:01] [Server thread/INFO] [minecraft/DedicatedServer]: Done (2.0s)! For help, type "help"`)
		time.Sleep(time.Hour)
	}
}

func boot(t *testing.T, mode string, timeout, stopWait time.Duration, ctx context.Context) BootResult {
	t.Helper()
	t.Setenv(fakeEnv, mode)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	res, err := Boot(ctx, BootOptions{Java: exe, Dir: t.TempDir(), Timeout: timeout, StopWait: stopWait})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// 开服验证：起来了算通过、发 stop 让它退；没起来、超时、不理 stop、取消各有各的说法。
// mixin 跳过了目标类引起的 invalid dist 行算不影响启动；没有 mixin 跳过的 invalid dist 照常报告服务端加载了客户端类。
func TestBootAndJudge(t *testing.T) {
	ctx := context.Background()
	ok := boot(t, "ok", 30*time.Second, 10*time.Second, ctx)
	if !ok.Ready || ok.Killed || ok.TimedOut {
		t.Fatalf("应起来并自己停下：%+v %q", ok, ok.Lines)
	}
	v := Judge(JudgeInput{Result: ok, Core: "forge", MC: "1.20.1"})
	if !v.Passed || len(v.Benign) != 1 {
		t.Fatalf("通过、一条不影响启动的提示：%+v", v)
	}
	for _, f := range v.Findings {
		if f.Rule == "client-only" || f.Rule == "crash" {
			t.Errorf("起来了的服不该报 %s：%+v", f.Rule, f)
		}
	}

	crash := boot(t, "crash", 30*time.Second, 10*time.Second, ctx)
	if crash.Ready || crash.TimedOut || crash.ExitErr == "" {
		t.Fatalf("应没起来就退出：%+v", crash)
	}
	v = Judge(JudgeInput{Result: crash, Core: "forge", MC: "1.20.1"})
	if v.Passed || !slices.ContainsFunc(v.Findings, func(f diag.Finding) bool { return f.Rule == "client-only" }) || !strings.Contains(v.Reason, "在服务端用到了客户端的类") {
		t.Fatalf("应指出服务端加载了客户端类：%+v", v)
	}

	hang := boot(t, "hang", 2*time.Second, time.Second, ctx)
	if hang.Ready || !hang.TimedOut {
		t.Fatalf("应超时：%+v", hang)
	}
	v = Judge(JudgeInput{Result: hang, Timeout: 2 * time.Second})
	if v.Passed || !strings.Contains(v.Title, "超时") {
		t.Fatalf("超时的结论：%+v", v)
	}

	// 服务端说了启动失败却不退：不等到超时，等一会儿就结束进程；说了以后自己退的照常收
	t.Setenv(fakeEnv, "failhang")
	exe, _ := os.Executable()
	fh, err := Boot(ctx, BootOptions{Java: exe, Dir: t.TempDir(), Timeout: time.Minute, FailWait: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if fh.Ready || fh.TimedOut || !fh.Failed || !fh.Killed || fh.Took > 30*time.Second {
		t.Fatalf("说了启动失败、不退：应很快结束进程，不等到超时：%+v", fh)
	}
	v = Judge(JudgeInput{Result: fh, Core: "forge", MC: "1.20.1", Timeout: time.Minute})
	if v.Passed || !strings.Contains(v.Title, "没有起来") || !strings.Contains(v.Reason, "在服务端用到了客户端的类") {
		t.Fatalf("启动失败的结论应说出原因（服务端加载了客户端类）：%+v", v)
	}
	fe := boot(t, "failexit", 30*time.Second, time.Second, ctx)
	if fe.Ready || !fe.Failed || fe.Killed {
		t.Fatalf("说了启动失败、自己退了：%+v", fe)
	}

	deaf := boot(t, "deaf", 30*time.Second, time.Second, ctx)
	if !deaf.Ready || !deaf.Killed {
		t.Fatalf("起来了但不理 stop，应结束进程：%+v", deaf)
	}

	cctx, cancel := context.WithCancel(ctx)
	go func() { time.Sleep(time.Second); cancel() }()
	cx := boot(t, "hang", 30*time.Second, time.Second, cctx)
	if !cx.Cancelled || cx.Ready {
		t.Fatalf("取消：%+v", cx)
	}
	if v := Judge(JudgeInput{Result: cx}); v.Passed || !strings.Contains(v.Title, "取消") {
		t.Fatalf("取消的结论：%+v", v)
	}
}

// 取消前日志已经命中了某条规则：结论仍是「取消了、没有结论」，不被那条规则的说法盖掉。
func TestJudgeCancelledKeepsReason(t *testing.T) {
	r := BootResult{Cancelled: true, Lines: []string{
		"[11:51:05] [main/ERROR] [ne.mi.fm.lo.RuntimeDistCleaner/DISTXFORM]: Attempted to load class net/minecraft/client/Minecraft for invalid dist DEDICATED_SERVER",
	}}
	v := Judge(JudgeInput{Result: r, Core: "forge", MC: "1.20.1"})
	if len(v.Findings) == 0 {
		t.Fatalf("样本应命中客户端模组那条规则：%+v", v)
	}
	if v.Passed || v.Reason != "验证中途取消，没有结论" {
		t.Errorf("取消的原因被盖掉了：%+v", v)
	}
}

// 开服验证的临时服务器没有设置页：加载器、Java 版本不对时，修复建议不能叫人到「设置 → 启动与内存」里换
// （界面把 Fixes 原样放进验证结果的悬停提示）。两种场合的全文对照在 diag 的 TestTempServerAdvice。
func TestJudgeAdviceHasNoSettingsPage(t *testing.T) {
	for _, c := range []struct {
		core, mc string
		lines    []string
		want     string
	}{
		{"neoforge", "1.21.1", []string{"\t- Mod farmersdelight requires neoforge 21.1.90 or above", "\t\tCurrently, neoforge is 21.1.77"}, "更新整合包的加载器"},
		{"fabric", "1.21.1", []string{"\t - 模组 'Example Core' (example_core) 1.0 需要 模组 'Fabric Loader' (fabricloader) 的 0.19.3 及以上版本，但已经安装了的版本 0.16.5 不对！"}, "更新整合包的加载器"},
		{"fabric", "1.21.1", []string{"\t - 模组 'A' (a) 1.0 需要 'OpenJDK 64-Bit Server VM' (java) 的 25 及以上版本，但已经安装了的版本 21 不对！"}, "正式开服时请使用 Java 25 或更高版本"},
	} {
		v := Judge(JudgeInput{Result: BootResult{Lines: c.lines, ExitErr: "exit status 1"}, Core: c.core, MC: c.mc})
		if v.Passed || len(v.Findings) != 1 {
			t.Errorf("%q：%+v", c.lines[0], v)
			continue
		}
		if fixes := strings.Join(v.Findings[0].Fixes, "\n"); !strings.Contains(fixes, c.want) || strings.Contains(fixes, "设置 → 启动与内存") || strings.Contains(fixes, "「构建」") {
			t.Errorf("%q 的修复建议：%q", c.lines[0], v.Findings[0].Fixes)
		}
	}
}

// CheckDeclarable：写进 variables.txt 以后 MineDeck 导入认不了、装不了的，分析时就拒绝。
func TestCheckDeclarable(t *testing.T) {
	for _, c := range []struct {
		core   mcsrc.Core
		mc, lv string
		ok     bool
	}{
		{mcsrc.CoreForge, "1.20.1", "47.4.29", true},
		{mcsrc.CoreNeoForge, "1.21.1", "21.1.80", true},
		{mcsrc.CoreFabric, "1.20.1", "", true},
		{mcsrc.CoreFabric, "26.1", "0.17.2", true},
		{mcsrc.CoreForge, "1.20.1", "", false},
		{mcsrc.CoreNeoForge, "1.20.1", "47.1.106", false},
		{mcsrc.CoreVanilla, "1.20.1", "", false},
		{"quilt", "1.20.1", "0.26.0", false},
	} {
		if err := CheckDeclarable(c.core, c.mc, c.lv); (err == nil) != c.ok {
			t.Errorf("%s %s %s：%v", c.core, c.mc, c.lv, err)
		}
	}
}

func zipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, b := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(b)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha1Hex(b []byte) string { s := sha1.Sum(b); return hex.EncodeToString(s[:]) }

// 一个合成的小 mrpack：两个下载的模组（一个服务端、一个客户端）、一个清单写明服务端不需要的文件、一个没有校验值的文件；
// 覆盖文件夹里有配置、客户端设置、启动器文件、两个资源包（一个带 data）、光影、两个存档（一个带单机残留）。
func samplePack(t *testing.T, dir string) (string, map[string][]byte) {
	serverJar := zipBytes(t, map[string][]byte{"META-INF/mods.toml": []byte("modLoader=\"javafml\"\n[[mods]]\nmodId=\"srv\"\nversion=\"1\"\n"),
		"data/srv/recipes/a.json": []byte("{}")})
	clientJar := zipBytes(t, map[string][]byte{"META-INF/mods.toml": []byte("modLoader=\"javafml\"\nclientSideOnly=true\n[[mods]]\nmodId=\"zoom\"\nversion=\"1\"\n")})
	blobs := map[string][]byte{"https://cdn.modrinth.com/data/a/srv.jar": serverJar, "https://cdn.modrinth.com/data/b/zoom.jar": clientJar}
	index := fmt.Sprintf(`{"formatVersion":1,"game":"minecraft","name":"测试包","versionId":"2.0","dependencies":{"minecraft":"1.20.1","forge":"47.4.29"},
"files":[
 {"path":"mods/srv.jar","hashes":{"sha1":"%s"},"downloads":["https://cdn.modrinth.com/data/a/srv.jar"],"fileSize":%d},
 {"path":"mods/zoom.jar","hashes":{"sha1":"%s"},"downloads":["https://cdn.modrinth.com/data/b/zoom.jar"],"fileSize":%d},
 {"path":"mods/fancymenu.jar","hashes":{"sha1":"%s"},"env":{"client":"required","server":"unsupported"},"downloads":["https://cdn.modrinth.com/data/c/f.jar"]},
 {"path":"mods/nohash.jar","downloads":["https://cdn.modrinth.com/data/d/n.jar"]}
]}`, sha1Hex(serverJar), len(serverJar), sha1Hex(clientJar), len(clientJar), strings.Repeat("a", 40))
	pure := zipBytes(t, map[string][]byte{"assets/minecraft/textures/a.png": []byte("png")})
	withData := zipBytes(t, map[string][]byte{"data/pack/recipes/x.json": []byte("{}"), "pack.mcmeta": []byte("{}")})
	p := filepath.Join(dir, "pack.mrpack")
	if err := os.WriteFile(p, zipBytes(t, map[string][]byte{
		"modrinth.index.json":                      []byte(index),
		"overrides/config/srv.toml":                []byte("a=1"),
		"overrides/options.txt":                    []byte("fov:70"),
		"overrides/servers.dat":                    []byte("x"),
		"overrides/eula.txt":                       []byte("eula=true"),
		"overrides/instance.json":                  []byte("{}"),
		"overrides/resourcepacks/pure.zip":         pure,
		"overrides/resourcepacks/data.zip":         withData,
		"overrides/shaderpacks/bsl.zip":            []byte("shader"),
		"overrides/saves/world/level.dat":          []byte("level"),
		"overrides/saves/world/region/r.0.0.mca":   []byte("region"),
		"overrides/saves/world/playerdata/p.dat":   []byte("player"),
		"overrides/saves/world/session.lock":       []byte("lock"),
		"overrides/saves/Creative/level.dat":       []byte("level2"),
		"overrides/mods/mcef-libraries/chrome.dll": []byte("dll"),
	}), 0o644); err != nil {
		t.Fatal(err)
	}
	return p, blobs
}

func fakeFetch(blobs map[string][]byte, calls *[]string) FetchFunc {
	var mu sync.Mutex // 下载是 6 路并发的
	return func(_ context.Context, f modpack.File, dest string) error {
		mu.Lock()
		*calls = append(*calls, f.Path)
		mu.Unlock()
		b, ok := blobs[f.URLs[0]]
		if !ok {
			return fmt.Errorf("没有这个地址：%s", f.URLs[0])
		}
		if f.SHA1 != "" && sha1Hex(b) != f.SHA1 {
			return fmt.Errorf("校验不对")
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dest, b, 0o644)
	}
}

// 整条转换：读包 → 摆工作区（下载走缓存）→ 净化 → 产物清单 → 写成压缩包，再用 MineDeck 的「导入整合包」读回来，
// 要认成「只写明加载器的服务端包、导入时安装」；产物里没有客户端清单、eula.txt、MineDeck 的控制文件和启动脚本，
// 客户端模组是 .jar.disabled，纯资源包和光影去掉，带 data 的资源包留着，存档提成世界、去掉单机残留。
func TestConvertAndImportBack(t *testing.T) {
	dir := t.TempDir()
	packPath, blobs := samplePack(t, dir)
	p, info, err := InspectPack(packPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Core != mcsrc.CoreForge || info.MC != "1.20.1" || info.Loader != "47.4.29" || info.Name != "测试包" {
		t.Fatalf("整合包信息：%+v", info)
	}
	var calls []string
	stage := filepath.Join(dir, "stage")
	cache := filepath.Join(dir, "jars")
	missing, err := StagePack(context.Background(), p, stage, StageOptions{Fetch: fakeFetch(blobs, &calls), JarCache: cache})
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Errorf("应下载两个文件：%v", calls)
	}
	if _, err := os.Stat(filepath.Join(cache, sha1Hex(blobs["https://cdn.modrinth.com/data/a/srv.jar"]))); err != nil {
		t.Errorf("下载的文件应按 SHA-1 进缓存：%v", err)
	}
	if len(missing) != 2 || !missing[0].Client || missing[1].Path != "mods/nohash.jar" {
		t.Errorf("没下载的：清单写明服务端不需要的一个、没有校验值的一个：%+v", missing)
	}
	sc, err := ScanStage(context.Background(), stage)
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Worlds) != 2 || len(sc.Shaders) != 1 || len(sc.ResourcePacks) != 2 {
		t.Fatalf("净化预览：%+v", sc)
	}
	plan, err := BuildPlan(context.Background(), PlanInput{
		Stage: stage, Scan: sc, Info: info, Missing: missing, Options: DefaultOptions(),
		Mods: []ModChoice{{File: "srv.jar", ID: "srv"}, {File: "zoom.jar", ID: "zoom", Disable: true, Reason: "mods.toml 声明只在客户端用"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.LevelName != "world" || plan.DisabledMods != 1 || plan.KeptMods != 1 {
		t.Fatalf("产物清单：level=%q disabled=%d kept=%d", plan.LevelName, plan.DisabledMods, plan.KeptMods)
	}
	out := filepath.Join(dir, "out.zip")
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	if err := plan.Emit(context.Background(), &ZipSink{W: zw, At: time.Now()}, nil); err != nil {
		t.Fatal(err)
	}
	zw.Close()
	f.Close()

	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, zf := range zr.File {
		if strings.HasSuffix(zf.Name, "/") {
			continue
		}
		rc, _ := zf.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		got[zf.Name] = string(b)
	}
	zr.Close()
	for _, want := range []string{"mods/srv.jar", "mods/zoom.jar.disabled", "config/srv.toml", "resourcepacks/data.zip",
		"world/level.dat", "world/region/r.0.0.mca", "server.properties", "variables.txt", ReadmeName} {
		if _, ok := got[want]; !ok {
			t.Errorf("产物里应有 %s", want)
		}
	}
	for _, bad := range []string{"mods/zoom.jar", "modrinth.index.json", "manifest.json", "eula.txt", "instance.json", "options.txt", "servers.dat",
		"resourcepacks/pure.zip", "shaderpacks/bsl.zip", "world/playerdata/p.dat", "world/session.lock", "saves/Creative/level.dat",
		"mods/mcef-libraries/chrome.dll", "start.bat", "start.sh", "start.ps1"} {
		if _, ok := got[bad]; ok {
			t.Errorf("产物里不该有 %s", bad)
		}
	}
	if got["server.properties"] != "level-name=world\n" {
		t.Errorf("server.properties：%q", got["server.properties"])
	}
	vars := got["variables.txt"]
	var keys []string
	for _, l := range strings.Split(vars, "\n") {
		if k, _, ok := strings.Cut(strings.TrimSpace(l), "="); ok && !strings.HasPrefix(strings.TrimSpace(l), "#") {
			keys = append(keys, k)
		}
	}
	if !slices.Equal(keys, []string{"MINECRAFT_VERSION", "MODLOADER", "MODLOADER_VERSION", "JAVA_ARGS"}) || strings.Contains(strings.ToLower(vars), "serverpackcreator") {
		t.Errorf("variables.txt 只写四项：%q", vars)
	}
	readme := got[ReadmeName]
	for _, want := range []string{"zoom.jar", "mods.toml 声明只在客户端用", "mods/nohash.jar", "world 文件夹"} {
		if !strings.Contains(readme, want) {
			t.Errorf("说明里应有「%s」：\n%s", want, readme)
		}
	}
	// MineDeck 的「导入整合包」读回来
	back, err := modpack.Parse(out)
	if err != nil {
		t.Fatalf("导入读不了产物：%v", err)
	}
	if back.Format != modpack.FormatServer || !back.InstallCore || back.Core != mcsrc.CoreForge || back.MC != "1.20.1" || back.Loader != "47.4.29" {
		t.Fatalf("导入应认成照写明的加载器安装的服务端包：%+v", back)
	}

	// 不提世界、不去光影：saves 整个不要，光影留着
	plan2, err := BuildPlan(context.Background(), PlanInput{Stage: stage, Scan: sc, Info: info, Options: Options{StripResourcePacks: false}})
	if err != nil {
		t.Fatal(err)
	}
	dests := map[string]bool{}
	for _, e := range plan2.Entries {
		dests[e.Dest] = true
	}
	if !dests["shaderpacks/bsl.zip"] || !dests["resourcepacks/pure.zip"] || dests["world/level.dat"] || dests["saves/world/level.dat"] || plan2.LevelName != "" {
		t.Errorf("选项关掉以后：%v level=%q", dests, plan2.LevelName)
	}
	if len(plan2.Generated) != 2 { // 没有世界、包里也没带 server.properties：不写它
		t.Errorf("只写 variables.txt 和说明：%+v", plan2.Generated)
	}
}

// 整合包自带的 server.properties 是网上下来的：level-name 指到服务端文件夹外面、或者写法有歧义的，换成安全的世界名
// （提了世界用世界文件夹，没提用 world）、说明里说一句；同一项写几行、空白分隔、键里带转义、行尾续行都按服务端的读法看。
// 产物要能被 MineDeck 自己的导入收下（inst.CheckLevelName），服务端读到的（Java 的读法）就是换上的名字。
func TestServerPropsLevelName(t *testing.T) {
	type propsCase struct {
		name, props string
		promote     bool
		want        string // 服务端读到的 level-name；空串表示原样留着
		note        bool
	}
	cases := []propsCase{
		{"往上跳出去", "motd=x\nlevel-name=../../x\n", false, "world", true},
		{"绝对路径", "level-name=/srv/other\n", false, "world", true},
		{"反斜杠转义的键藏在后面", "level-name=foo\nlevel\\-name=../evil\n", false, "world", true},
		{"空白分隔", "level-name ../evil\n", false, "world", true},
		{"行尾续行", "level-\\\nname=../evil\n", false, "world", true},
		{"同一项两行、都安全也算歧义", "level-name=a\nlevel-name=b\n", false, "world", true},
		{"值里有转义出来的换行（说明里不带控制字符）", "level-name=../a\\nb\\r\n", false, "world", true},
		{"安全的自定义名字原样留着", "motd=x\nlevel-name=myworld\n", false, "", false},
		{"提了世界：转义的键", "level-name=foo\nlevel\\-name=../evil\n", true, "world", false},
		{"提了世界：空白分隔", "level-name ../evil\n", true, "world", false},
		{"提了世界：行尾续行", "level-name=a\nlevel-\\\nname=../evil\n", true, "world", false},
		// 续行藏了一行：两边都读不到，原来原样（或者只改了 level-name）打进产物，别的开服工具改端口时那一行露出来（2026-12-06 Carbon 复核 R4-1）
		{"续行藏了一行越界的", "server-port=25565\\\nlevel-name:../../evil\n", false, "world", true},
		{"写了世界名、续行又藏了一行越界的", "level-name=foo\nserver-port=25565\\\nlevel-name:../../evil\n", false, "world", true},
		{"提了世界：续行藏了一行越界的", "level-name=foo\nserver-port=25565\\\nlevel-name:../../evil\n", true, "world", false},
	}
	if runtime.GOOS == "windows" { // 盘符路径在 macOS 上只是个普通的文件夹名
		cases = append(cases,
			propsCase{"盘符路径", "level-name=C:\\\\evil\n", false, "world", true},
			propsCase{"盘符路径（斜杠）", "level-name=D:/evil\n", false, "world", true})
	}
	for _, c := range cases {
		stage := t.TempDir()
		files := map[string]string{"mods/a.jar": "jar", "server.properties": c.props}
		if c.promote {
			files["saves/world/level.dat"] = "lv"
		}
		for rel, body := range files {
			p := filepath.Join(stage, filepath.FromSlash(rel))
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(body), 0o644)
		}
		sc, err := ScanStage(context.Background(), stage)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := BuildPlan(context.Background(), PlanInput{Stage: stage, Scan: sc, Options: Options{PromoteWorld: c.promote}})
		if err != nil {
			t.Fatal(err)
		}
		var props, readme []byte
		for _, g := range plan.Generated {
			switch g.Dest {
			case "server.properties":
				props = g.Data
			case ReadmeName:
				readme = g.Data
			}
		}
		out := t.TempDir()
		os.WriteFile(filepath.Join(out, "server.properties"), props, 0o644)
		if name, ok := inst.CheckLevelName(out); !ok {
			t.Errorf("%s：导入会拒收（%s）：%q", c.name, name, props)
		}
		got := serverprops.JavaProps(props)["level-name"]
		switch {
		case c.want == "" && string(props) != c.props:
			t.Errorf("%s：安全的应原样留着：%q", c.name, props)
		case c.want != "" && got != c.want:
			t.Errorf("%s：服务端读到 %q，应为 %q：%q", c.name, got, c.want, props)
		}
		// 别的开服工具导入时改端口：只把 server-port 那一行换掉，别的行原样。服务端读到的 level-name 不能跟着变
		lines := strings.Split(string(props), "\n")
		for k, l := range lines {
			if strings.HasPrefix(l, "server-port") {
				lines[k] = "server-port=25570"
			}
		}
		if again := serverprops.JavaProps([]byte(strings.Join(lines, "\n")))["level-name"]; again != got {
			t.Errorf("%s：别的工具改了端口以后，服务端读到的 level-name 从 %q 变成了 %q：%q", c.name, got, again, props)
		}
		if (plan.LevelNote != "") != c.note || c.note && !strings.Contains(string(readme), plan.LevelNote) || strings.ContainsAny(plan.LevelNote, "\r\n\t") {
			t.Errorf("%s：说明里该不该说 level-name 换了（%v）：%q / %q", c.name, c.note, plan.LevelNote, readme)
		}
	}
}

// mods 里同时有 foo.jar 和本来就禁用的 foo.jar.disabled（大小写不同也算），foo.jar 又要禁用：两份落到同一个名字。
// 只留刚禁用的那份，本来就禁用的列进去掉的东西；两种遍历先后（Foo.jar.disabled 排在 foo.jar 前面、foo.jar.disabled 排在后面）都对。
func TestDisabledModDestCollision(t *testing.T) {
	for _, old := range []string{"foo.jar.disabled", "Foo.jar.disabled"} {
		stage := t.TempDir()
		os.MkdirAll(filepath.Join(stage, "mods"), 0o755)
		os.WriteFile(filepath.Join(stage, "mods", "foo.jar"), []byte("new-version"), 0o644)
		os.WriteFile(filepath.Join(stage, "mods", old), []byte("old"), 0o644)
		os.WriteFile(filepath.Join(stage, "mods", "bar.jar"), []byte("bar"), 0o644)
		sc, err := ScanStage(context.Background(), stage)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := BuildPlan(context.Background(), PlanInput{Stage: stage, Scan: sc,
			Mods: []ModChoice{{File: "foo.jar", Disable: true}, {File: "bar.jar"}}})
		if err != nil {
			t.Fatal(err)
		}
		var hits []Entry
		var sum int64
		for _, e := range plan.Entries {
			sum += e.Size
			if winname.Fold(e.Dest) == winname.Fold("mods/foo.jar.disabled") {
				hits = append(hits, e)
			}
		}
		for _, g := range plan.Generated {
			sum += int64(len(g.Data))
		}
		if len(hits) != 1 || filepath.Base(hits[0].Src) != "foo.jar" || hits[0].Dest != "mods/foo.jar.disabled" {
			t.Fatalf("%s：落点只能有一份、是刚禁用的 foo.jar：%+v", old, hits)
		}
		if plan.PrevDisabled != 0 || plan.DisabledMods != 1 || plan.KeptMods != 1 || plan.Bytes != sum {
			t.Errorf("%s：计数 prev=%d disabled=%d kept=%d bytes=%d/%d", old, plan.PrevDisabled, plan.DisabledMods, plan.KeptMods, plan.Bytes, sum)
		}
		if !slices.ContainsFunc(plan.Removed, func(it Item) bool { return it.Path == "mods/"+old && strings.Contains(it.Reason, "mods/foo.jar") }) {
			t.Errorf("%s：本来就禁用的那份应列进去掉的东西：%+v", old, plan.Removed)
		}
	}
}

// 下载下来对不上校验值的（作者 12-05 定的第 11 条）：同导入整合包，列进没下载的文件，别的照常做完，续传残片删掉；
// 别的下载错误（连不上）仍然整次失败。下载好的文件逐个报给 Fetched（第 6 条记信任站点用）。
func TestStagePackHashMismatch(t *testing.T) {
	dir := t.TempDir()
	packPath, blobs := samplePack(t, dir)
	var calls []string
	ok := fakeFetch(blobs, &calls)
	cache := filepath.Join(dir, "jars")
	zoomSHA := sha1Hex(blobs["https://cdn.modrinth.com/data/b/zoom.jar"])
	verifyFail := func(ctx context.Context, f modpack.File, dest string) error {
		if f.Path == "mods/zoom.jar" {
			os.MkdirAll(filepath.Dir(dest), 0o755)
			os.WriteFile(dest+".part", []byte("坏的"), 0o644)
			return fmt.Errorf("%w：SHA-1 校验失败", dl.ErrVerify)
		}
		return ok(ctx, f, dest)
	}
	p, _, err := InspectPack(packPath)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var fetched []string
	stage := filepath.Join(dir, "stage")
	missing, err := StagePack(context.Background(), p, stage, StageOptions{Fetch: verifyFail, JarCache: cache,
		Fetched: func(f modpack.File) { mu.Lock(); fetched = append(fetched, f.Path); mu.Unlock() }})
	if err != nil {
		t.Fatalf("校验不符不该让整次失败：%v", err)
	}
	var bad *Missing
	for i := range missing {
		if missing[i].Path == "mods/zoom.jar" {
			bad = &missing[i]
		}
	}
	if bad == nil || !strings.Contains(bad.Reason, "校验值") {
		t.Fatalf("校验不符的应列进没下载的文件：%+v", missing)
	}
	if _, err := os.Stat(filepath.Join(stage, "mods", "srv.jar")); err != nil {
		t.Errorf("别的文件应照常放进工作区：%v", err)
	}
	if _, err := os.Stat(filepath.Join(stage, "mods", "zoom.jar")); err == nil {
		t.Error("校验不符的文件不该放进工作区")
	}
	if _, err := os.Stat(filepath.Join(cache, zoomSHA+".part")); err == nil {
		t.Error("校验不符时续传残片应删掉")
	}
	if !slices.Equal(fetched, []string{"mods/srv.jar"}) {
		t.Errorf("Fetched 只报下好的：%v", fetched)
	}

	p2, _, _ := InspectPack(packPath)
	netFail := func(ctx context.Context, f modpack.File, dest string) error {
		if f.Path == "mods/zoom.jar" {
			return fmt.Errorf("连不上")
		}
		return ok(ctx, f, dest)
	}
	if _, err := StagePack(context.Background(), p2, filepath.Join(dir, "stage2"), StageOptions{Fetch: netFail}); err == nil || !strings.Contains(err.Error(), "mods/zoom.jar") {
		t.Fatalf("连不上的仍应整次失败并说是哪个文件：%v", err)
	}
}

func TestStagePackControlDownload(t *testing.T) {
	file := filepath.Join(t.TempDir(), "pack.mrpack")
	const rel = "config/minedeck/settings.json"
	index := fmt.Sprintf(`{"formatVersion":1,"dependencies":{"minecraft":"1.20.1","fabric-loader":"0.16.9"},"files":[
{"path":%q,"hashes":{"sha1":%q},"downloads":["https://cdn.modrinth.com/data/settings.json"]}]}`, rel, sha1Hex([]byte("{}")))
	if err := os.WriteFile(file, zipBytes(t, map[string][]byte{"modrinth.index.json": []byte(index)}), 0o644); err != nil {
		t.Fatal(err)
	}
	p, _, err := InspectPack(file)
	if err != nil || len(p.Files) != 1 {
		t.Fatalf("清单下载项：%v %v", p, err)
	}
	var skipped []string
	_, err = StagePack(t.Context(), p, t.TempDir(), StageOptions{
		Fetch: func(context.Context, modpack.File, string) error {
			return fmt.Errorf("不应下载控制文件")
		},
		OnSkip: func(name string) { skipped = append(skipped, name) },
	})
	if err != nil || !slices.Equal(skipped, []string{rel}) {
		t.Fatalf("应在下载前拦截并记录控制文件：%v %v", skipped, err)
	}
}

// 已经是服务端包的、加载器装不了的，在下载之前就拒绝。
func TestInspectPackRejects(t *testing.T) {
	dir := t.TempDir()
	srv := filepath.Join(dir, "srv.zip")
	os.WriteFile(srv, zipBytes(t, map[string][]byte{"mods/a.jar": []byte("x"), "variables.txt": RenderVariables(mcsrc.CoreForge, "1.20.1", "47.4.29", "")}), 0o644)
	if _, _, err := InspectPack(srv); err != ErrNotClientPack {
		t.Errorf("服务端包：%v", err)
	}
	vanilla := filepath.Join(dir, "v.mrpack")
	os.WriteFile(vanilla, zipBytes(t, map[string][]byte{"modrinth.index.json": []byte(`{"formatVersion":1,"name":"v","dependencies":{"minecraft":"1.20.1"},"files":[]}`)}), 0o644)
	if _, _, err := InspectPack(vanilla); err == nil || !strings.Contains(err.Error(), "不需要转换") {
		t.Errorf("原版整合包：%v", err)
	}
}

// 客户端文件夹：选 .minecraft 时找到唯一一个带 mods 的版本隔离文件夹，从版本 JSON 认版本和加载器；复制时跳过启动器的文件夹，不改原文件夹。
func TestFolderSource(t *testing.T) {
	root := filepath.Join(t.TempDir(), ".minecraft")
	ver := filepath.Join(root, "versions", "MyPack")
	for rel, body := range map[string]string{
		"MyPack.json":       `{"id":"MyPack","inheritsFrom":"1.20.1","libraries":[{"name":"net.minecraftforge:forge:1.20.1-47.4.29"}]}`,
		"mods/a.jar":        "jar",
		"config/a.toml":     "a=1",
		"logs/latest.log":   "log",
		"options.txt":       "fov",
		"MyPack.jar":        "client",
		"saves/w/level.dat": "lv",
	} {
		p := filepath.Join(ver, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	os.MkdirAll(filepath.Join(root, "versions", "Vanilla"), 0o755)
	cs, err := clientpack.Discover(t.Context(), root, true)
	if err != nil || len(cs) != 1 || filepath.Join(root, cs[0].Game) != ver {
		t.Fatalf("应找到版本隔离文件夹：%+v %v", cs, err)
	}
	info, err := ClientInfo(cs[0], true)
	if err != nil || info.Core != mcsrc.CoreForge || info.MC != "1.20.1" || info.Loader != "47.4.29" || info.Name != "MyPack" {
		t.Fatalf("认版本：%+v %v", info, err)
	}
	stage := filepath.Join(t.TempDir(), "stage")
	skipped, err := StageClient(t.Context(), ClientSource{root, true, cs[0]}, stage, StageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(skipped, "logs") {
		t.Errorf("logs 应跳过：%v", skipped)
	}
	for _, rel := range []string{"mods/a.jar", "config/a.toml", "saves/w/level.dat"} {
		if _, err := os.Stat(filepath.Join(stage, filepath.FromSlash(rel))); err != nil {
			t.Errorf("工作区里应有 %s", rel)
		}
	}
	if _, err := os.Stat(filepath.Join(ver, "logs", "latest.log")); err != nil {
		t.Errorf("原文件夹不该被改：%v", err)
	}
	two := filepath.Join(root, "versions", "Other", "mods")
	os.MkdirAll(two, 0o755)
	if got, err := clientpack.Discover(t.Context(), root, true); err != nil || len(got) != 1 || got[0].Game != cs[0].Game {
		t.Fatalf("空 mods 不应成为候选：%+v %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(two, "b.jar"), []byte("jar"), 0644); err != nil {
		t.Fatal(err)
	}
	if got, err := clientpack.Discover(t.Context(), root, true); err != nil || len(got) != 2 || got[0].Game != cs[0].Game || got[1].Game != "versions/Other" {
		t.Errorf("两个版本都带模组时应让用户选择：%+v %v", got, err)
	}
}
