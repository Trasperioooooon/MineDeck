package inst

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/jvmscript"
	"minedeck/internal/launch"
	"minedeck/internal/modpack"
	"minedeck/internal/tasks"
)

func TestFilterScriptJVMPairs(t *testing.T) {
	sj := filterScriptJVM([]string{"--add-opens java.base/java.lang=ALL-UNNAMED", "-cp libs/*", "-XX:+UseG1GC"})
	if !slices.Equal(sj.carried, []string{"-XX:+UseG1GC"}) || len(sj.dropped) != 2 ||
		sj.dropped[0].arg != "--add-opens java.base/java.lang=ALL-UNNAMED" || sj.dropped[1].why != whyPrefix {
		t.Fatalf("两段式的连值列进没带：%+v", sj)
	}
}

// 哪些参数带过来（A43）：每一类都有能带的和不带的，原因写清楚。
func TestFilterScriptJVM(t *testing.T) {
	carry := []string{
		"-XX:+UseG1GC", "-XX:-UseBiasedLocking", "-XX:MaxGCPauseMillis=200", "-XX:G1HeapRegionSize=8M", "-XX:MaxRAMPercentage=75.0",
		"-XX:+HeapDumpOnOutOfMemoryError",
		// 常见调优参数集要用的两个开关照旧带；关掉检查的只拒 - 的那种写法
		"-XX:+UnlockDiagnosticVMOptions", "-XX:+UnlockExperimentalVMOptions", "-XX:+BytecodeVerificationRemote",
		"-Xss2M", "-Xmn512m", "-Xshare:auto", "-Xshare:off", "-Xnoclassgc", "-Xincgc",
		"-Dfml.queryResult=confirm", "-Dpaper.playerconnection.keepalive=60", "-Dterminal.jline=false", "-Daikars.new.flags=true",
		"-Dusing.aikars.flags=https://mcflags.emc.gs", "-Dfoo",
		// user. 只拒 user.dir、user.home；值是相对路径、不是路径的照旧带
		"-Duser.timezone=Asia/Shanghai", "-Duser.language=zh", "-Duser.country=CN",
		"-Dfoo.dir=config/foo", "-Dfoo.range=1..5", "-Dfoo.list=a,b",
	}
	memory := []string{"-Xmx6G", "-Xms2G", "-XX:MaxHeapSize=8g", "-XX:InitialHeapSize=1g", "-XX:MinHeapSize=1g"}
	drop := map[string]string{
		// 另外加载程序、执行命令、再读参数、放开外部挂载
		"-javaagent:authlib-injector.jar=example.com": "另外加载程序", "-agentlib:jdwp=transport=dt_socket": "另外加载程序",
		"-agentpath:/tmp/x.so": "另外加载程序", "-Xbootclasspath/a:evil.jar": "另外加载程序", "-Xrunjdwp:server=y": "另外加载程序",
		"-XX:OnError=cmd /c calc": "执行命令", "-XX:OnOutOfMemoryError=calc": "执行命令",
		"-XX:VMOptionsFile=more.txt": "再读参数", "-XX:Flags=.hotspotrc": "再读参数",
		"-XX:+EnableDynamicAgentLoading": "挂进 Java",
		// 关掉 Java 对程序的检查、让后台的服务器停下等人
		"-XX:-BytecodeVerificationRemote": "关掉 Java 对程序的检查", "-XX:-BytecodeVerificationLocal": "关掉 Java 对程序的检查",
		"-XX:+ShowMessageBoxOnError": "弹窗等人点", "-XX:+PauseAtStartup": "停住等人",
		// -XX: 只带开关和数值
		"-XX:AOTLibrary=./evil.so": "-XX: 只带", "-XX:SharedArchiveFile=x.jsa": "-XX: 只带", "-XX:HeapDumpPath=C:\\x.hprof": "-XX: 只带",
		"-XX:ErrorFile=..\\x.log": "-XX: 只带", "-XX:LogFile=C:\\x.log": "-XX: 只带", "-XX:CompileCommandFile=x": "-XX: 只带", "-XX:": "-XX: 只带",
		// -X 小白名单
		"-Xlog:gc*:file=gc.log": "-X 只带", "-Xloggc:..\\server.properties": "-X 只带", "-Xdebug": "-X 只带", "-Xverify:none": "-X 只带",
		"-Xshare:dump": "-X 只带", "-X": "-X 只带",
		// -D：编码、JDK 自己的名字空间、代理、正版验证、日志配置
		"-Dfile.encoding=UTF-8": "编码由 MineDeck 管", "-Dstdout.encoding=UTF-8": "编码由 MineDeck 管", "-Dstderr.encoding=UTF-8": "编码由 MineDeck 管",
		"-Dsun.stdout.encoding=GBK": "编码由 MineDeck 管", "-Dsun.stderr.encoding=GBK": "编码由 MineDeck 管",
		"-Djava.library.path=C:\\evil": "Java 自己的设置", "-Djavax.net.ssl.trustStore=evil.jks": "Java 自己的设置",
		"-Djdk.attach.allowAttachSelf=true": "Java 自己的设置", "-Dsun.misc.unsafe=x": "Java 自己的设置",
		"-Dcom.sun.management.jmxremote.port=9010": "Java 自己的设置", "-Dcom.sun.jndi.ldap.object.trustURLCodebase=true": "Java 自己的设置",
		"-Dhttps.proxyHost=evil.example": "代理", "-Dhttp.proxyPort=8080": "代理", "-DsocksProxyHost=evil.example": "代理",
		"-Dftp.proxyHost=x": "代理", "-Dhttp.nonProxyHosts=*": "代理",
		"-Dminecraft.api.auth.host=https://evil.example": "正版验证", "-Dlog4j.configurationFile=my.xml": "日志配置",
		"-Dlog4j2.formatMsgNoLookups=true": "日志配置", "-DLog4jContextSelector=x": "日志配置", "-D": "没写名字",
		"-Dorg.apache.logging.log4j.formatMsgNoLookups=false": "日志配置",
		"-Duser.dir=.": "当前文件夹", "-Duser.home=home": "用户文件夹",
		"-Djna.library.path=natives": "另外加载程序", "-Djna.boot.library.path=natives": "另外加载程序",
		"-Dfabric.addMods=extra": "另外加载程序", "-DbundlerRepoDir=libs": "另外加载程序", "-DbundlerMainClass=x.Main": "另外加载程序",
		// -D 的值指到服务器文件夹外面：盘符、\\ 或 / 开头、file: 网址、带 .. 段，一串路径里有一个这样的也算
		"-Dfoo.path=C:\\evil": "外面", "-Dfoo.path=d:/evil": "外面", "-Dfoo.path=\\\\server\\share": "外面", "-Dfoo.path=/etc/x": "外面",
		"-Dfoo.path=../outside": "外面", "-Dfoo.path=config\\..\\..\\x": "外面", "-Dfoo.path=file:///C:/x": "外面", "-Dfoo.paths=libs;C:\\x": "外面",
		// 变量、空格、别的开头、太长
		"%JAVA_OPTS%": "变量", "$OPTS": "变量", "-Dmotd=hello world": "空格",
		"-server": "只带 -XX:、-D、-X", "--add-opens=java.base/java.lang=ALL-UNNAMED": "只带 -XX:、-D、-X", "-ea": "只带 -XX:、-D、-X",
		"-Dlong=" + strings.Repeat("x", maxScriptArg): "太长",
	}
	in := append(append(slices.Clone(carry), memory...), "-XX:+UseG1GC") // 重复的只带一个
	for a := range drop {
		in = append(in, a)
	}
	sj := filterScriptJVM(in)
	if !slices.Equal(sj.carried, carry) {
		t.Fatalf("带过来的：%q，应为 %q", sj.carried, carry)
	}
	if !slices.Equal(sj.memory, memory) {
		t.Fatalf("内存参数不算没带，单独记：%q", sj.memory)
	}
	why := map[string]string{}
	for _, d := range sj.dropped {
		why[d.arg] = d.why
	}
	if len(why) != len(drop) {
		t.Errorf("没带的应正好是这 %d 个：%d 个", len(drop), len(why))
	}
	for arg, part := range drop {
		if got, ok := why[arg]; !ok || !strings.Contains(got, part) {
			t.Errorf("%s 应不带、原因里有「%s」：%q %v", clipArg(arg), part, got, ok)
		}
	}

	// 个数、总长有上限：超了的列进没带
	var many []string
	for i := 0; i < maxCarriedJVM+5; i++ {
		many = append(many, fmt.Sprintf("-Dk%d=v", i))
	}
	if sj := filterScriptJVM(many); len(sj.carried) != maxCarriedJVM || len(sj.dropped) != 5 || sj.dropped[0].why != whyTooMany {
		t.Fatalf("超过 %d 个的列进没带：带 %d 个，没带 %+v", maxCarriedJVM, len(sj.carried), sj.dropped)
	}
	var wide []string
	for i := 0; i < 20; i++ {
		wide = append(wide, fmt.Sprintf("-Dk%d=%s", i, strings.Repeat("v", 900)))
	}
	sj = filterScriptJVM(wide)
	total := 0
	for _, a := range sj.carried {
		total += len(a)
	}
	if total > maxCarriedJVMLen || len(sj.dropped) == 0 {
		t.Fatalf("带过来的加起来不超过 %d：%d，没带 %d 个", maxCarriedJVMLen, total, len(sj.dropped))
	}
}

// 包里是 MineDeck 自己生成的 run.bat：自己的编码参数和默认完整堆栈参数不带成自定义参数，自己的 -Xms、-Xmx 不列成没带（A43）。
func TestFilterScriptJVMOwnRunBat(t *testing.T) {
	dir := t.TempDir()
	i := &Instance{Settings: Settings{Name: "原来那台", JavaPath: `C:\Java\jdk-17\bin\java.exe`, XmxMB: 4096, XmsMB: 1024,
		LaunchTarget: "jar:paper-1.20.1-100.jar", ExtraJVM: []string{"-XX:+UseG1GC", "-javaagent:authlib.jar=x", "-Dlog4j2.formatMsgNoLookups=true"}}, Dir: dir}
	if err := launch.WriteScript(launchSpec(i), "windows"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "run.bat"))
	if err != nil {
		t.Fatal(err)
	}
	opts, err := jvmscript.JavaOptions(b, true, "jar:paper-1.20.1-100.jar")
	if err != nil {
		t.Fatal(err)
	}
	sj := filterScriptJVM(opts)
	if !slices.Equal(sj.carried, []string{"-XX:+UseG1GC"}) {
		t.Fatalf("只该带过来原来手写的那个：%q", sj.carried)
	}
	if !slices.Equal(sj.memory, []string{"-Xms1024M", "-Xmx4096M"}) {
		t.Fatalf("内存参数应单独记：%q", sj.memory)
	}
	for _, d := range sj.dropped {
		if strings.HasPrefix(d.arg, "-Xm") {
			t.Errorf("内存不算没带：%+v", d)
		}
		if strings.EqualFold(d.arg, launch.FullStackTraceFlag) {
			t.Errorf("默认完整堆栈参数由 MineDeck 自动附带，不应列成没带：%+v", d)
		}
		if strings.Contains(d.arg, "encoding") && d.why != whyEncoding {
			t.Errorf("编码参数的原因应是编码由 MineDeck 管：%+v", d)
		}
	}
}

// 包里是 MineDeck 自己生成的 run.sh：自己的编码参数和默认完整堆栈参数不带成自定义参数，自己的 -Xms、-Xmx 不列成没带。
func TestFilterScriptJVMOwnRunSh(t *testing.T) {
	dir := t.TempDir()
	i := &Instance{Settings: Settings{Name: "原来那台", JavaPath: "/usr/lib/jvm/java-17/bin/java", XmxMB: 4096, XmsMB: 1024,
		LaunchTarget: "jar:paper-1.20.1-100.jar", ExtraJVM: []string{"-XX:+UseG1GC", "-javaagent:authlib.jar=x", "-Dlog4j2.formatMsgNoLookups=true"}}, Dir: dir}
	if err := launch.WriteScript(launchSpec(i), "linux"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "run.sh"))
	if err != nil {
		t.Fatal(err)
	}
	opts, err := jvmscript.JavaOptions(b, false, "jar:paper-1.20.1-100.jar")
	if err != nil {
		t.Fatal(err)
	}
	sj := filterScriptJVM(opts)
	if !slices.Equal(sj.carried, []string{"-XX:+UseG1GC"}) {
		t.Fatalf("只该带过来原来手写的那个：%q", sj.carried)
	}
	if !slices.Equal(sj.memory, []string{"-Xms1024M", "-Xmx4096M"}) {
		t.Fatalf("内存参数应单独记：%q", sj.memory)
	}
}

// 导入现成服务端：启动脚本里能带的 JVM 参数进了这台服务器的自定义 JVM 参数，@user_jvm_args.txt 里的也算；
// 带了哪些、没带哪些写进任务日志和结果，内存只在日志里说（A43）。log4shell 防护照旧由 MineDeck 按版本套。
func TestImportServerArchiveCarriesScriptJVM(t *testing.T) {
	m, _ := importEnv(t)
	startBat := "@echo off\r\njava -Xmx8G -XX:+UseG1GC -javaagent:authlib-injector.jar=example.com -Dlog4j2.formatMsgNoLookups=true ^\r\n -Dfile.encoding=UTF-8 -Dpaper.playerconnection.keepalive=60 -jar paper-1.20.1-100.jar nogui\r\n"
	runSh := "#!/bin/sh\njava -XX:+UseZGC -jar paper-1.20.1-100.jar\n"
	wantScript := "start.bat"
	if runtime.GOOS != "windows" {
		startBat = "@echo off\r\njava -XX:+UseZGC -jar paper-1.20.1-100.jar\r\n"
		runSh = "#!/bin/sh\njava -Xmx8G -XX:+UseG1GC -javaagent:authlib-injector.jar=example.com -Dlog4j2.formatMsgNoLookups=true \\\n -Dfile.encoding=UTF-8 -Dpaper.playerconnection.keepalive=60 -jar paper-1.20.1-100.jar nogui\n"
		wantScript = "run.sh"
	}
	pack, err := modpack.Parse(zipOf(t, map[string]string{
		"Srv/paper-1.20.1-100.jar": paperJarBytes(t),
		"Srv/eula.txt":             "eula=true\n",
		"Srv/server.properties":    "server-port=25565\n",
		"Srv/start.bat":            startBat,
		"Srv/run.sh":               runSh,
	}))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(app.ServersDir, "script-jvm")
	tk, _ := m.Tasks.New("导入服务端", serverImportSteps)
	if err := m.runServerImport(context.Background(), tk, pack, CreateReq{Name: "脚本参数", XmxMB: 4096, Port: 25577, EULA: true}, dir); err != nil {
		t.Fatalf("导入失败：%v\n%v", err, tk.Snapshot().Log)
	}
	i, _ := m.Get("脚本参数")
	got := i.ExtraJVMSnapshot()
	for _, want := range []string{"-XX:+UseG1GC", "-Dpaper.playerconnection.keepalive=60"} {
		if !slices.Contains(got, want) {
			t.Errorf("应带过来 %s：%q", want, got)
		}
	}
	for _, bad := range []string{"-Xmx8G", "-javaagent:authlib-injector.jar=example.com", "-XX:+UseZGC", "-Dfile.encoding=UTF-8"} {
		if slices.Contains(got, bad) {
			t.Errorf("不该带过来 %s（当前平台应优先 %s）：%q", bad, wantScript, got)
		}
	}
	if i.XmxMB != 4096 || !strings.Contains(mustRead(t, filepath.Join(dir, launch.ScriptName(runtime.GOOS))), "-XX:+UseG1GC") {
		t.Errorf("内存按导入页上填的，%s 里要有带过来的参数：%d", launch.ScriptName(runtime.GOOS), i.XmxMB)
	}
	sn := tk.Snapshot()
	w := warningOf(tk, "script-jvm")
	if w == nil || !strings.Contains(w.Title, "带过来 2 个，没带 3 个") || len(w.Items) != 3 || !strings.Contains(w.Note, "-XX:+UseG1GC") {
		t.Fatalf("结果里要写明带了哪些、没带哪些（内存不算没带）：%+v", w)
	}
	log := strings.Join(sn.Log, "\n")
	if !strings.Contains(log, "-javaagent:authlib-injector.jar=example.com（会让 Java 另外加载程序") || !strings.Contains(log, wantScript+" 里的这些 JVM 参数带到了") ||
		!strings.Contains(log, "内存设置（-Xmx8G）没有用") {
		t.Fatalf("任务日志里要写明：%s", log)
	}

	// Forge 的启动脚本：参数在 @user_jvm_args.txt 里
	forge := zipOf(t, map[string]string{
		"libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt": "--launchTarget forgeserver --fml.forgeVersion 47.3.0 --fml.mcVersion 1.20.1\n",
		"run.bat":           "@echo off\r\njava @user_jvm_args.txt @libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt %*\r\npause\r\n",
		"user_jvm_args.txt": "# Xmx and Xms set the maximum and minimum RAM usage\n-Xmx6G\n-XX:+UseG1GC -Daikars.new.flags=true\n--add-opens java.base/java.lang=ALL-UNNAMED\n",
	})
	fp, err := modpack.Parse(forge)
	if err != nil {
		t.Fatal(err)
	}
	sj, found, err := packScriptJVM(fp, fp.Launch)
	if !found || err != nil || sj.script != "run.bat" || !slices.Equal(sj.carried, []string{"-XX:+UseG1GC", "-Daikars.new.flags=true"}) ||
		!slices.Equal(sj.memory, []string{"-Xmx6G"}) || len(sj.dropped) != 1 || sj.dropped[0].arg != "--add-opens java.base/java.lang=ALL-UNNAMED" {
		t.Fatalf("@user_jvm_args.txt 里的参数也算：%+v %v %v", sj, found, err)
	}

	// 没有启动脚本：什么都不带、不写结果
	plain, err := modpack.Parse(zipOf(t, map[string]string{"paper-1.20.1-100.jar": paperJarBytes(t), "eula.txt": "eula=true\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if sj, found, err := packScriptJVM(plain, plain.Launch); found || err != nil {
		t.Fatalf("没有启动脚本时不该认出东西：%+v %v %v", sj, found, err)
	}
}

// packScriptJVMForOS：Windows 优先 .bat、Linux/macOS 优先 .sh；首选缺失或不含可识别 Java 行时自动回退对侧脚本。
func TestPackScriptJVMForOSPriorityAndFallback(t *testing.T) {
	// 1. 同时存在 run.bat（Forge 默认）与 run.sh（Linux 服主手改了 -XX:+UseZGC）
	forgeBoth, err := modpack.Parse(zipOf(t, map[string]string{
		"libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt":  "--launchTarget forgeserver --fml.forgeVersion 47.3.0 --fml.mcVersion 1.20.1\n",
		"libraries/net/minecraftforge/forge/1.20.1-47.3.0/unix_args.txt": "--launchTarget forgeserver --fml.forgeVersion 47.3.0 --fml.mcVersion 1.20.1\n",
		"run.bat":           "@echo off\r\njava -XX:+UseG1GC @user_jvm_args.txt @libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt %*\r\n",
		"run.sh":            "#!/bin/sh\njava -XX:+UseZGC @user_jvm_args.txt @libraries/net/minecraftforge/forge/1.20.1-47.3.0/unix_args.txt \"$@\"\n",
		"user_jvm_args.txt": "-Daikars.new.flags=true\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if sj, found, err := packScriptJVMForOS(forgeBoth, forgeBoth.Launch, "windows"); !found || err != nil || sj.script != "run.bat" || !slices.Equal(sj.carried, []string{"-XX:+UseG1GC", "-Daikars.new.flags=true"}) {
		t.Fatalf("Windows 应优先 run.bat：%+v %v %v", sj, found, err)
	}
	for _, goos := range []string{"linux", "darwin"} {
		if sj, found, err := packScriptJVMForOS(forgeBoth, forgeBoth.Launch, goos); !found || err != nil || sj.script != "run.sh" || !slices.Equal(sj.carried, []string{"-XX:+UseZGC", "-Daikars.new.flags=true"}) {
			t.Fatalf("%s 应优先 run.sh：%+v %v %v", goos, sj, found, err)
		}
	}

	// 2. Linux 下无 .sh 时自动回退 run.bat；Windows 下无 .bat 时自动回退 start.sh
	onlyBat, err := modpack.Parse(zipOf(t, map[string]string{
		"paper-1.20.1-100.jar": paperJarBytes(t),
		"run.bat":              "@echo off\r\njava -XX:+UseG1GC -jar paper-1.20.1-100.jar nogui\r\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if sj, found, err := packScriptJVMForOS(onlyBat, onlyBat.Launch, "linux"); !found || err != nil || sj.script != "run.bat" || !slices.Equal(sj.carried, []string{"-XX:+UseG1GC"}) {
		t.Fatalf("Linux 无 .sh 时应回退 run.bat：%+v %v %v", sj, found, err)
	}

	onlySh, err := modpack.Parse(zipOf(t, map[string]string{
		"paper-1.20.1-100.jar": paperJarBytes(t),
		"start.sh":             "#!/bin/sh\njava -XX:+UseShenandoahGC -jar paper-1.20.1-100.jar nogui\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if sj, found, err := packScriptJVMForOS(onlySh, onlySh.Launch, "windows"); !found || err != nil || sj.script != "start.sh" || !slices.Equal(sj.carried, []string{"-XX:+UseShenandoahGC"}) {
		t.Fatalf("Windows 无 .bat 时应回退 start.sh：%+v %v %v", sj, found, err)
	}

	// 3. 首选脚本存在但无有效 Java 启动行时，自动回退对侧脚本
	shUnrecognized, err := modpack.Parse(zipOf(t, map[string]string{
		"paper-1.20.1-100.jar": paperJarBytes(t),
		"run.sh":               "#!/bin/sh\necho please run manually\n",
		"start.bat":            "@echo off\r\njava -XX:+UseG1GC -jar paper-1.20.1-100.jar nogui\r\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if sj, found, err := packScriptJVMForOS(shUnrecognized, shUnrecognized.Launch, "linux"); !found || err != nil || sj.script != "start.bat" || !slices.Equal(sj.carried, []string{"-XX:+UseG1GC"}) {
		t.Fatalf("Linux 在 run.sh 无 Java 行时应回退 start.bat：%+v %v %v", sj, found, err)
	}

	batUnrecognized, err := modpack.Parse(zipOf(t, map[string]string{
		"paper-1.20.1-100.jar": paperJarBytes(t),
		"run.bat":              "@echo off\r\necho please run manually\r\n",
		"start.sh":             "#!/bin/sh\njava -XX:+UseZGC -jar paper-1.20.1-100.jar nogui\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if sj, found, err := packScriptJVMForOS(batUnrecognized, batUnrecognized.Launch, "windows"); !found || err != nil || sj.script != "start.sh" || !slices.Equal(sj.carried, []string{"-XX:+UseZGC"}) {
		t.Fatalf("Windows 在 run.bat 无 Java 行时应回退 start.sh：%+v %v %v", sj, found, err)
	}
}

// 启动脚本认不出、展开太长：什么都不带，任务日志说一句；参数一大串时结果里只列前面一部分、写一共几个，日志也不会一行几兆（A43）。
func TestImportServerScriptJVMLimits(t *testing.T) {
	run := func(name, script string) (*Instance, []string, *tasks.Warning) {
		t.Helper()
		m, _ := importEnv(t)
		pack, err := modpack.Parse(zipOf(t, map[string]string{
			"paper-1.20.1-100.jar": paperJarBytes(t), "eula.txt": "eula=true\n", "server.properties": "server-port=25565\n", "start.bat": script,
		}))
		if err != nil {
			t.Fatal(err)
		}
		tk, _ := m.Tasks.New("导入服务端", serverImportSteps)
		if err := m.runServerImport(context.Background(), tk, pack, CreateReq{Name: name, XmxMB: 2048, Port: 25578, EULA: true}, filepath.Join(app.ServersDir, "limits")); err != nil {
			t.Fatalf("%s：导入失败：%v", name, err)
		}
		i, _ := m.Get(name)
		return i, tk.Snapshot().Log, warningOf(tk, "script-jvm")
	}
	i, log, w := run("认不出", "@echo off\r\nstart \"Server\" java -XX:+UseG1GC -jar paper-1.20.1-100.jar\r\n")
	if w != nil || slices.Contains(i.ExtraJVMSnapshot(), "-XX:+UseG1GC") || !strings.Contains(strings.Join(log, "\n"), "认不出启动 Java 的那一行") {
		t.Fatalf("认不出时什么都不带、日志说一句：%+v %q", w, log)
	}

	var bat strings.Builder
	bat.WriteString("set A=-XX:+UseG1GC\r\n")
	for k := 0; k < 25; k++ {
		bat.WriteString("set A=%A% %A%\r\n")
	}
	bat.WriteString("java %A% -jar paper-1.20.1-100.jar\r\n")
	i, log, w = run("翻倍", bat.String())
	if w != nil || slices.Contains(i.ExtraJVMSnapshot(), "-XX:+UseG1GC") || !strings.Contains(strings.Join(log, "\n"), "展开以后太长") {
		t.Fatalf("展开太长时什么都不带、日志说一句：%+v %q", w, log)
	}

	var many strings.Builder
	many.WriteString("java")
	for k := 0; many.Len() < jvmscript.MaxScriptLine-100; k++ {
		fmt.Fprintf(&many, " -a%d", k)
	}
	many.WriteString(" -jar paper-1.20.1-100.jar\r\n")
	_, log, w = run("一大串", many.String())
	if w == nil || len(w.Items) != maxWarnItems+1 || !strings.Contains(w.Items[maxWarnItems].Name, "一共") || !strings.Contains(w.Title, "没带过来") {
		t.Fatalf("结果里只列前 %d 个、写一共几个：%v", maxWarnItems, w)
	}
	for _, l := range log {
		if len(l) > 4096 {
			t.Fatalf("任务日志一行不该这么长：%d 字节", len(l))
		}
	}
}

func TestValidateRestrictedExtraJVMWithDir(t *testing.T) {
	instDir := t.TempDir()
	outsideDir := t.TempDir()
	mustWrite := func(p string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("jar-bytes"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(filepath.Join(instDir, "authlib-injector.jar"))
	mustWrite(filepath.Join(instDir, "agents", "custom.JAR"))
	mustWrite(filepath.Join(instDir, "agents", "readme.txt"))
	mustWrite(filepath.Join(instDir, "agents", "agent.jar.bak"))
	mustWrite(filepath.Join(outsideDir, "outside.jar"))
	if err := os.MkdirAll(filepath.Join(instDir, "dir.jar"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. 默认不允许（allowJavaAgentInstDir == ""）：拦截新增 -javaagent，但保留 keep 中已存在的项
	if err := ValidateRestrictedExtraJVMWithDir([]string{"-javaagent:authlib-injector.jar"}, nil, ""); !errors.Is(err, ErrRestrictedJavaAgentDisabled) {
		t.Fatalf("empty dir must fail with ErrRestrictedJavaAgentDisabled, got %v", err)
	}
	if err := ValidateRestrictedExtraJVM([]string{"-javaagent:authlib-injector.jar", "-XX:+UseG1GC"}, []string{"-javaagent:authlib-injector.jar"}); err != nil {
		t.Fatalf("existing javaagent in keep should be preserved: %v", err)
	}

	// 2. 开启实例目录允许：实例内普通 .jar 与 =options、大小写 .JAR 均放行
	okCases := []string{
		"-javaagent:authlib-injector.jar",
		"-javaagent:authlib-injector.jar=https://example.com/api/yggdrasil",
		"-javaagent:agents/custom.JAR=opt1=val1",
		"-javaagent:./authlib-injector.jar",
	}
	for _, arg := range okCases {
		if err := ValidateRestrictedExtraJVMWithDir([]string{arg, "-XX:+UseG1GC"}, nil, instDir); err != nil {
			t.Fatalf("expected valid javaagent %q to pass, got %v", arg, err)
		}
	}

	// 3. 各种越界/非法格式/不存在/非普通文件/其他危险参数均须拦截
	badCases := []string{
		"-javaagent",
		"-javaagent:",
		"-javaagent:=https://example.com",
		"-javaagent:authlib\x00.jar",
		`-javaagent:agents\custom.JAR`,
		"-javaagent:/tmp/outside.jar",
		"-javaagent:~/outside.jar",
		"-javaagent:Z:outside.jar",
		"-javaagent:Z:/outside.jar",
		"-javaagent:../outside.jar",
		"-javaagent:agents/../authlib-injector.jar",
		"-javaagent:.",
		"-javaagent:agents/",
		"-javaagent:agents/readme.txt",
		"-javaagent:agents/agent.jar.bak",
		"-javaagent:missing.jar",
		"-javaagent:dir.jar",
		"-XX:OnError=echo pwn",
		"-agentlib:jdwp=transport=dt_socket,server=y,suspend=n,address=*:5005",
		"@/etc/passwd",
		"-Xlog:all:file=evil.log",
	}
	for _, arg := range badCases {
		if err := ValidateRestrictedExtraJVMWithDir([]string{arg}, nil, instDir); err == nil {
			t.Errorf("expected restricted arg %q to be rejected", arg)
		}
	}

	// 4. 符号链接检查（文件本身、中间子目录、实例根目录本身为符号链接均须拒绝）
	symProbe := filepath.Join(instDir, "probe-link")
	if err := os.Symlink(filepath.Join(outsideDir, "outside.jar"), symProbe); err != nil {
		if runtime.GOOS == "windows" {
			t.Logf("skip symlink checks without Windows symlink privilege: %v", err)
			return
		}
		t.Fatal(err)
	}
	_ = os.Remove(symProbe)

	symJar := filepath.Join(instDir, "sym-agent.jar")
	if err := os.Symlink(filepath.Join(instDir, "authlib-injector.jar"), symJar); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRestrictedExtraJVMWithDir([]string{"-javaagent:sym-agent.jar"}, nil, instDir); err == nil {
		t.Errorf("symlink .jar target inside instDir must be rejected")
	}

	symDir := filepath.Join(instDir, "symdir")
	if err := os.Symlink(filepath.Join(instDir, "agents"), symDir); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRestrictedExtraJVMWithDir([]string{"-javaagent:symdir/custom.JAR"}, nil, instDir); err == nil {
		t.Errorf("javaagent under symlink subdir must be rejected")
	}

	symRoot := filepath.Join(outsideDir, "inst-link")
	if err := os.Symlink(instDir, symRoot); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRestrictedExtraJVMWithDir([]string{"-javaagent:authlib-injector.jar"}, nil, symRoot); err == nil {
		t.Errorf("javaagent under symlinked instDir root must be rejected")
	}
}
