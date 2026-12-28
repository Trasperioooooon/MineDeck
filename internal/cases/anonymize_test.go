package cases

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/diag"
	"minedeck/internal/mclog"
)

var known = Known{Players: []string{"123456", "Steve_01", "Tom", "小明同学", "create"}, Servers: []string{"周末生存服", "weekend-smp"}, Worlds: []string{"world", "MyBase2024"},
	Hosts: []string{"127.0.0.1", "frp-abc.example-tunnel.xyz:34567", "frp-abc.example-tunnel.xyz"}, Dirs: []string{`D:\Games\My Servers\weekend-smp`}, Users: []string{"zhangsan"}, Keep: []string{"create"}}

func TestPublicText(t *testing.T) {
	p := NewPublic(nil, known)
	for _, x := range []struct{ in, want string }{
		// 名字
		{"Kicked Steve_01: bad", "Kicked <玩家>: bad"},
		{"Failed to save player data for steve_01", "Failed to save player data for <玩家>"},
		{"Tomcat and Tom", "Tomcat and <玩家>"},
		{"玩家小明同学的背包", "玩家<玩家>的背包"},
		{"Mod create requires flywheel", "Mod create requires flywheel"},
		{"周末生存服 启动失败", "<服务器名> 启动失败"},
		{"Exception in world 'MyBase2024' / world", "Exception in world '<存档名>' / world"},
		// 路径
		{`Failed to load D:\Games\My Servers\weekend-smp\config\create-common.toml`, `Failed to load <服务器文件夹>\config\create-common.toml`},
		{`at D:/Games/My Servers/weekend-smp/mods/a.jar`, `at <服务器文件夹>/mods/a.jar`},
		{`Could not find C:\Program Files\Java\jdk-21\bin\java.exe here`, `Could not find <路径>\java.exe here`},
		{`open C:\Users\zhangsan\Desktop\整合包 1\x.log failed`, `open <路径>\x.log failed`},
		{`\\NAS-01\share\mc\a.jar missing`, `<路径>\a.jar missing`},
		{"No such file: /home/zhangsan/mc/server.jar", "No such file: <路径>/server.jar"},
		{"NoSuchFileException: /opt/Family Backups/PrivateRealm/level.dat", "NoSuchFileException: <路径>/level.dat"},
		{"AccessDeniedException: /data/PrivateArchive/x/level.dat", "AccessDeniedException: <路径>/level.dat"},
		{"load /assets/create/lang/en_us.json and /data/create/recipes/a.json", "load /assets/create/lang/en_us.json and /data/create/recipes/a.json"},
		{`plugins\WorldGuard\worlds\MyBase2024_nether\regions.yml`, `plugins\WorldGuard\worlds\<存档名>\regions.yml`},
		{"world_nether and world_the_end", "world_nether and world_the_end"},
		{"run as zhangsan", "run as <用户名>"},
		// 地址
		{"Connection from /123.45.67.89:50123", "Connection from /<IP 地址>:50123"},
		{"Failed to bind to 10.0.0.5:25565", "Failed to bind to <IP 地址>:25565"},
		{"bound 127.0.0.1:25565 and 0.0.0.0:25565", "bound 127.0.0.1:25565 and 0.0.0.0:25565"},
		{"client 123.45.67.89 timed out", "client <IP 地址> timed out"},
		{"peer 2409:8a00:1:2::5 gone at 12:30:45", "peer <IP 地址> gone at 12:30:45"},
		{"Foo::be ::1 a::b", "Foo::be ::1 a::b"},
		{"connect mc.somebody.top:25565 refused", "connect <网址> refused"},
		{"connect frp-abc.example-tunnel.xyz:34567", "connect <网址>"},
		{"dynmap at play.somebody.fun is down", "dynmap at <网址> is down"},
		{"GET https://api.somebody.com/hook?id=5 failed", "GET <网址> failed"},
		{"GET https://api.modrinth.com/v2/project/abc?x=1 failed", "GET https://api.modrinth.com/v2/project/abc failed"},
		{"mail admin@somebody.cn now", "mail <邮箱> now"},
		{"mail to [fox42@campus.edu] via smtp.maple.network:465", "mail to [<邮箱>] via <网址>"},
		{"smtp.maple.whatever:465 refused", "<网址> refused"},
		{"java.net.UnknownHostException: Failed to resolve 'maplebox.io' [A(1)]", "java.net.UnknownHostException: Failed to resolve '<网址>' [A(1)]"},
		{"550 5.1.1 <fox42@live.com>: rejected, fox42@163.com, a@me.com, b@corp.lan", "550 5.1.1 <<邮箱>>: rejected, <邮箱>, <邮箱>, <邮箱>"},
		{"see live.com, me.com and db.home.lan", "see <网址>, <网址> and <网址>"},
		{"AccessDeniedException: /data/minecraft/FamilyBackups/PrivateRealm/level.dat", "AccessDeniedException: <路径>/level.dat"},
		{"at TRANSFORMER/jei@15.3.0.4/mezz.jei.Foo.bar(Foo.java:1)", "at TRANSFORMER/jei@15.3.0.4/mezz.jei.Foo.bar(Foo.java:1)"},
		{"Kicked 123456 (/1.2.3.4:5)", "Kicked <玩家> (/<IP 地址>:5)"},
		{"Caused by: java.net.UnknownHostException: maplebox.io", "Caused by: java.net.UnknownHostException: <网址>"},
		{"at a@1.20.1.jar and Foo@com.example.Bar", "at a@1.20.1.jar and Foo@com.example.Bar"},
		{"id 069a79f4-44e9-4726-a5be-fca90e38aaf5", "id <UUID>"},
		{"args [--username, Alex, --uuid, 12ab, --version, x]", "args [--username, ***, --uuid, ***, --version, x]"},
		// 排错要用的不能换坏
		{"Mekanism-1.20.1-10.4.9.61.jar", "Mekanism-1.20.1-10.4.9.61.jar"},
		{"Expected range: '[10.4.9.61,)', Actual version: '10.4.8.43'", "Expected range: '[10.4.9.61,)', Actual version: '10.4.8.43'"},
		{"Main.kt:12 config/a.toml:3 Foo.java:9", "Main.kt:12 config/a.toml:3 Foo.java:9"},
		{"jei-1.20.1-forge-15.3.0.4.jar", "jei-1.20.1-forge-15.3.0.4.jar"},
		{"Expected range: '[15.3.0.4,)', Actual version: '15.2.0.27'", "Expected range: '[15.3.0.4,)', Actual version: '15.2.0.27'"},
		{"at java.net.http/jdk.internal.net.Foo.run(Foo.java:12)", "at java.net.http/jdk.internal.net.Foo.run(Foo.java:12)"},
		{"at TRANSFORMER/create@0.5.1.j/com.simibubi.create.content.io.Reader.read(Reader.java:3)", "at TRANSFORMER/create@0.5.1.j/com.simibubi.create.content.io.Reader.read(Reader.java:3)"},
		{"java.io.IOException: java.net.BindException", "java.io.IOException: java.net.BindException"},
		{"LOGGER.info(x) general.world=1", "LOGGER.info(x) general.world=1"},
		{"minecraft:overworld in server.properties", "minecraft:overworld in server.properties"},
	} {
		got := p.Text(x.in)
		if got != x.want {
			t.Errorf("%s\n得到 %s\n应为 %s", x.in, got, x.want)
		}
		if again := p.Text(got); again != got {
			t.Errorf("再处理一遍变了：%s → %s", got, again)
		}
	}
}

// 服务器名、玩家名和占位符里的字重名时，占位符不能换坏。
func TestPlaceholderSurvives(t *testing.T) {
	if got := NewPublic(nil, known).Names("Steve_01 069a79f4-44e9-4726-a5be-fca90e38aaf5 15.3.0.4"); got != "<玩家> <UUID> 15.3.0.4" {
		t.Fatal(got)
	}
	p := NewPublic(nil, Known{Players: []string{"Steve_01", "UUID"}, Servers: []string{"玩家"}})
	if got := p.Text("Steve_01 在玩家服 069a79f4-44e9-4726-a5be-fca90e38aaf5"); got != "<玩家> 在<服务器名>服 <UUID>" {
		t.Fatal(got)
	}
}

func TestPlayersIn(t *testing.T) {
	got := PlayersIn([]string{
		"[12:00:00] [User Authenticator #1/INFO]: UUID of player Alpha is 069a79f4-44e9-4726-a5be-fca90e38aaf5",
		"[12:00:01] [Server thread/INFO]: Bravo[/1.2.3.4:5000] logged in with entity id 5 at (1.0, 2.0, 3.0)",
		"[12:00:02] [Server thread/INFO]: Charlie issued server command: /home",
		"[12:00:03 INFO]: Delta joined the game",
		"[12:00:04] [Server thread/INFO]: <Echo> hi",
		"[12:00:05] [Server thread/INFO]: com.mojang.authlib.GameProfile@1a[id=<null>,name=Foxtrot,properties={}] (/1.2.3.4:5) lost connection: x",
		"[12:00:06 INFO]: [connected player] Golf (/1.2.3.4:5) has connected",
		"Player Count: 1 / 5; [ServerPlayer['Hotel'/277, l='ServerLevel[world]', x=1]]",
		"[12:00:07] [Server thread/WARN]: India (/1.2.3.4:5) moved too quickly!",
	})
	for _, n := range []string{"Alpha", "Bravo", "Charlie", "Delta", "Echo", "Foxtrot", "Golf", "Hotel", "India"} {
		if !slices.Contains(got, n) {
			t.Errorf("没认出 %s：%v", n, got)
		}
	}
}

// 启动完成以后种进去的行：前三行带异常，要留下骨架、换掉名字；其余整行不要。都是真的见过的格式。
var plantedKept = []string{
	"[12:00:00] [Server thread/ERROR]: Failed to handle packet for Planted_One (/203.0.113.77:51234) 069a79f4-44e9-4726-a5be-fca90e38aaf5 D:\\Private\\张三的服\\x.yml planted.example.top:25565",
	"java.lang.IllegalStateException: Planted_One / 2409:8a00:1:2::77 / someone@example.cn / C:\\Users\\planteduser\\Desktop\\a.txt",
	"\tat com.example.Foo.bar(Foo.java:1)",
}

var plantedGone = []string{
	"[12:00:01] [User Authenticator #1/ERROR]: Username 'PlantedTwo' tried to join with an invalid session",
	"[12:00:01 WARN]: PlantedTwo moved too quickly! 12.34,0.0,8.91",
	"[12:00:01 INFO]: [VIP] PlantedTwo: 我这边还是 java.net.SocketException: Connection reset，QQ 987654321",
	"[12:00:01 ERROR]: [connected player] PlantedTwo (/203.0.113.77:3326): unable to connect to server PlantedHub",
	"[12:00:01] [Server thread/ERROR]: Planted region file is odd",
	"[12:00:01] [Server thread/INFO]: <Planted_One> 我的QQ是 987654321",
	"[12:00:01] [Server thread/INFO]: Planted_One issued server command: /login hunter2secret",
	"[12:00:01] [Server thread/INFO]: Planted_One[/203.0.113.77:51234] logged in with entity id 5 at (123.4, 64.0, -987.6)",
	"[12:00:01 ERROR]: Command exception: /login hunter2secret",
	"java.lang.NullPointerException: null",
}

// 仓库里的日志样本全部过一遍：种进玩家、地址、路径，再走和真的一样的「挑行、匿名化」，一个都不能剩，而该留的骨架要在。
func TestCorpusLeaksNothing(t *testing.T) {
	var files []string
	for _, g := range []string{"../diag/testdata/*/*.log", "../diag/testdata/*/*.txt", "../mclog/testdata/logs/*.log", "../chatai/testdata/logs/*.log"} {
		m, _ := filepath.Glob(g)
		files = append(files, m...)
	}
	if len(files) < 40 {
		t.Fatalf("样本只找到 %d 份", len(files))
	}
	leak := regexp.MustCompile(`(?i)planted|203\.0\.113\.77|069a79f4|2409:8a00|someone@|987654321|hunter2secret|张三|-987\.6|12\.34,`)
	// 样本里本来就有的：用户目录、带连字符的 UUID、地址加端口、进出服
	native := regexp.MustCompile(`(?i)[A-Z]:\\+Users\\+\w|/home/\w|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-|/\d+\.\d+\.\d+\.\d+:\d+|(?:joined|left) the game|issued server command`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		raw := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
		lines := slices.Concat(raw, []string{"[12:00:00] [Server thread/INFO]: Done (1.0s)! For help, type \"help\""}, plantedGone, plantedKept)
		rep := diag.Analyze(diag.Input{Lines: raw, Core: coreOf(f)})
		var ev []string
		for _, x := range rep.Findings {
			ev = append(ev, x.Evidence...)
		}
		players := PlayersIn(lines)
		pub := NewPublic(nil, Known{Players: players})
		out := pub.Lines(PickLog(lines, ev))
		all := strings.Join(out, "\n")
		if !strings.Contains(all, "Failed to handle packet for <玩家> (/<IP 地址>:51234) <UUID> <路径>\\x.yml <网址>\njava.lang.IllegalStateException: <玩家> / <IP 地址> / <邮箱> / <路径>\\a.txt\n\tat com.example.Foo.bar(Foo.java:1)") {
			t.Errorf("%s：带异常的那一段没有完整留下", filepath.Base(f))
		}
		for _, x := range rep.Findings {
			out = append(out, pub.Text(x.Summary))
			out = append(out, pub.Lines(x.Details)...)
		}
		for _, l := range out {
			if m := leak.FindString(l); m != "" {
				t.Errorf("%s：漏了种进去的 %q：%s", filepath.Base(f), m, l)
			}
			if m := native.FindString(l); m != "" {
				t.Errorf("%s：漏了样本里的 %q：%s", filepath.Base(f), m, l)
			}
			for _, n := range players {
				if len(n) >= 3 && regexp.MustCompile(`(^|\W)`+regexp.QuoteMeta(n)+`(\W|$)`).MatchString(l) {
					t.Errorf("%s：漏了玩家名 %s：%s", filepath.Base(f), n, l)
				}
			}
		}
	}
}

func coreOf(f string) string {
	for _, c := range []string{"neoforge", "forge", "fabric", "paper", "velocity"} {
		if strings.Contains(filepath.Base(f), c) {
			return c
		}
	}
	return "vanilla"
}

// 认出问题的那几行一定要在，否则这份报告没有用。
func TestPickLogKeepsEvidence(t *testing.T) {
	files, _ := filepath.Glob("../diag/testdata/positive/*.log")
	for _, f := range files {
		b, _ := os.ReadFile(f)
		lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
		rep := diag.Analyze(diag.Input{Lines: lines, Core: coreOf(f)})
		if len(rep.Findings) == 0 || rep.Findings[0].Severity != "error" || ruleOnly[rep.Findings[0].Rule] {
			continue
		}
		log := strings.Join(PickLog(lines, rep.Findings[0].Evidence), "\n")
		for k, e := range rep.Findings[0].Evidence {
			if k < maxFrames && !strings.Contains(log, clip(strings.TrimSpace(e), maxLineBytes)) {
				t.Errorf("%s：没留下证据 %s", filepath.Base(f), e)
			}
		}
	}
}

func TestPickLogLimits(t *testing.T) {
	var in []string
	for i := range 500 {
		in = append(in, "[12:00:00] [main/ERROR]: boom "+itoa(i), "\tat com.example.A.b(A.java:1)")
	}
	out := PickLog(in, nil)
	if len(out) > maxLogLines+1 || len(strings.Join(out, "\n")) > maxLogBytes+100 {
		t.Fatalf("没截住：%d 行", len(out))
	}
	if !strings.HasSuffix(out[0], "boom 0") || !strings.Contains(out[len(out)-2], "boom 499") {
		t.Fatalf("头尾要都在：%s … %s", out[0], out[len(out)-1])
	}
	// 警告只留最后几条，堆栈只留前几行
	in = nil
	for i := range 40 {
		in = append(in, "[12:00:00] [main/WARN]: warn "+itoa(i))
	}
	in = append(in, "[12:00:00] [main/ERROR]: bad", "java.lang.Error: x")
	for i := range 60 {
		in = append(in, "\tat com.example.A.m"+itoa(i)+"(A.java:1)")
	}
	out = PickLog(in, nil)
	if out[0] != "[12:00:00] [main/WARN]: warn 28" || len(out) != maxWarns+2+maxFrames+1 || out[len(out)-1] != "\t……（省略 35 行）" {
		t.Fatalf("%d 行：%s … %s", len(out), out[0], out[len(out)-1])
	}
	// 启动完成以后的异常只留最后几段
	in = []string{"[12:00:00] [Server thread/INFO]: Done (1.0s)!"}
	for i := range 10 {
		in = append(in, "[12:00:00] [Server thread/ERROR]: late "+itoa(i), "java.lang.Error: x"+itoa(i))
	}
	if out = PickLog(in, nil); len(out) != maxBlocks*2 || !strings.HasSuffix(out[0], "late 6") {
		t.Fatalf("%v", out)
	}
}

// INFO 一律不要，哪怕里面有异常的字样；异常自己那几行照收。
func TestPickLogDropsInfo(t *testing.T) {
	out := PickLog([]string{"[12:00:00] [main/INFO]: Loading for 小明", "[12:00:00 INFO]: [VIP] 小明: java.net.SocketException: 又断了", "java.net.SocketException: x", "\tat a.B.c(B.java:1)"}, nil)
	if strings.Join(out, "|") != "java.net.SocketException: x|\tat a.B.c(B.java:1)" {
		t.Fatal(out)
	}
}

// 崩溃的几种常见写法都要留得下：看门狗的线程转储、Paper 逐行打成 WARN 的堆栈、启动完成以后的 FATAL。
func TestPickLogCrashShapes(t *testing.T) {
	done := "[12:00:00 INFO]: Done (1.0s)!"
	for name, keep := range map[string][]string{
		"看门狗": {"[12:00:00 ERROR]: Current Thread: Server thread", "[12:00:00 ERROR]:     java.base@21.0.4/jdk.internal.misc.Unsafe.park(Native Method)",
			"[12:00:00 ERROR]:     ExamplePlugin.jar//com.example.Main.tick(Main.java:42)"},
		"逐行的堆栈": {"[12:05:00 WARN]: java.lang.IllegalStateException: Failed to save data", "[12:05:00 WARN]:     at com.example.Storage.save(Storage.java:42)"},
		"致命错误":  {"[12:05:00] [Server thread/FATAL]: Preparing crash report"},
	} {
		if got := PickLog(append([]string{done, "[12:00:00 WARN]: 小明 lost something"}, keep...), nil); strings.Join(got, "\n") != strings.Join(keep, "\n") {
			t.Errorf("%s：\n%s", name, strings.Join(got, "\n"))
		}
	}
	// 时间写法不一样的：Forge 带日期、Waterfall 的级别在外面。INFO 照样不收，进服照样认
	odd := []string{"[02Nov2026 12:00:00.100] [Server thread/INFO] [net.minecraft.server.dedicated.DedicatedServer/]: Done (12.3s)!", "[02Nov2026 12:01:00.100] [Server thread/INFO] [net.minecraft.server.MinecraftServer/]: 小明同学 joined the game",
		"[02Nov2026 12:02:00.100] [Server thread/INFO] [net.minecraft.server.MinecraftServer/]: [VIP] 小明同学: 有人遇到 java.lang.OutOfMemoryError: Java heap space 吗", "[02Nov2026 12:02:00.100] [Server thread/ERROR] [x/]: 小明同学 broke it",
		"20:15:00 [INFO] Listening on /0.0.0.0:25577", "20:16:00 [INFO] [小红] 说了 java.lang.Error: x", "哪种格式都不是的一行 小红: java.lang.Error: x"}
	if got := PickLog(odd, []string{odd[2], odd[5], odd[6]}); len(got) != 0 {
		t.Errorf("不该收：%v", got)
	}
	if got := PlayersIn(odd); !slices.Contains(got, "小明同学") {
		t.Errorf("没认出：%v", got)
	}
	// 看门狗：主线程的堆栈要在，后台线程的不要
	dog := []string{done, "[12:05:00 ERROR]: Current Thread: Server thread", "[12:05:00 ERROR]: \tPID: 29 | Suspended: false", "[12:05:00 ERROR]: \tStack:", "[12:05:00 ERROR]: \t\tA.jar//com.example.Main.tick(Main.java:42)", "[12:05:00 ERROR]: Entire Thread Dump:"}
	for i := range 30 {
		dog = append(dog, "[12:05:00 ERROR]: Current Thread: Worker "+itoa(i), "[12:05:00 ERROR]: \t\tio.netty.Foo.wait(Foo.java:1)")
	}
	if got := strings.Join(PickLog(dog, nil), "\n"); !strings.Contains(got, "com.example.Main.tick") || strings.Contains(got, "Worker") {
		t.Errorf("看门狗：%s", got)
	}
	// 有的代理端不打「Done」那一行：见到玩家就算启动完成了
	if got := PickLog([]string{"[12:00:00 INFO]: 小明 joined the game", "[12:00:01 WARN]: 小明 lost something", "[12:00:02 ERROR]: 小明 broke it"}, nil); len(got) != 0 {
		t.Errorf("有玩家以后的单行警告、报错不该收：%v", got)
	}
	// Waterfall 的警告也只留最后几条；Java 申请不到内存时直接打的几行，开着的时候也要
	var warns []string
	for i := range 30 {
		warns = append(warns, "20:15:00 [WARNING] could not load "+itoa(i))
	}
	if got := PickLog(warns, nil); len(got) != maxWarns {
		t.Errorf("警告留了 %d 条", len(got))
	}
	oom := "# There is insufficient memory for the Java Runtime Environment to continue."
	if got := PickLog([]string{done, "[12:00:01 WARN]: 小明 lost something", oom}, []string{oom}); len(got) != 1 || got[0] != oom {
		t.Errorf("内存不够的证据：%v", got)
	}
	// 聊天里说到报错的字样，被规则当成证据，也不收；YAML 报错引用的配置原文不收
	chat := "[12:30:05 INFO]: 小明: 有人知道 java.lang.OutOfMemoryError: Java heap space 怎么解决吗"
	if got := PickLog([]string{done, chat}, []string{chat}); len(got) != 0 {
		t.Errorf("聊天不该收：%v", got)
	}
	if got := PickLog([]string{"[12:00:00 ERROR]: Cannot load config.yml", "    address: \"db.home.lan", "\t- needs x"}, nil); len(got) != 2 {
		t.Errorf("配置原文不该收：%v", got)
	}
}

func TestSafeJVM(t *testing.T) {
	got := SafeJVM([]string{"-Xmx4G", "-XX:+UseG1GC", "-XX:MaxGCPauseMillis=200", "-Xss1M", "-Dfoo=bar", "-javaagent:x.jar", "-Xlog:gc:file=/x/gc.log",
		"-Xrunjdwp:transport=dt_socket,address=192.168.1.20:5005", "-XX:OnOutOfMemoryError=curl x.y", "-XX:HeapDumpPath=C:\\x"})
	if strings.Join(got, " ") != "-XX:+UseG1GC -XX:MaxGCPauseMillis=200 -Xss1M" {
		t.Fatal(got)
	}
}

func TestPickLogProcessEvents(t *testing.T) {
	lines := []string{"[MineDeck] 服务器进程已退出（命令）", "stop", "clean", "exit"}
	marks := mclog.Events{0: mclog.Start, 1: mclog.Stop, 2: mclog.CleanExit, 3: mclog.ProcessExit}
	if got := pickLog(lines, lines, marks); !slices.Equal(got, []string{"exit"}) {
		t.Fatalf("只应收进程退出原文：%q", got)
	}
}
