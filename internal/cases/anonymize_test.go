package cases

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"minedeck/internal/diag"
)

var known = Known{Players: []string{"Steve_01", "Tom", "小明同学", "create"}, Servers: []string{"周末生存服", "weekend-smp"}, Worlds: []string{"world", "MyBase2024"},
	Hosts: []string{"127.0.0.1", "frp-abc.example-tunnel.xyz:34567", "frp-abc.example-tunnel.xyz"}, Dirs: []string{`D:\Games\My Servers\weekend-smp`}, User: "zhangsan", Keep: []string{"create"}}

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
		{"(/opt/my server/x)", "(<路径>/my server/x)"},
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
		{"at a@1.20.1.jar and Foo@com.example.Bar", "at a@1.20.1.jar and Foo@com.example.Bar"},
		{"id 069a79f4-44e9-4726-a5be-fca90e38aaf5", "id <UUID>"},
		{"args [--username, Alex, --uuid, 12ab, --version, x]", "args [--username, ***, --uuid, ***, --version, x]"},
		// 排错要用的不能换坏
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

// 仓库里的日志样本全部过一遍：种进玩家、地址、路径，再走和真的一样的「挑行、匿名化」，一个都不能剩。
func TestCorpusLeaksNothing(t *testing.T) {
	var files []string
	for _, g := range []string{"../diag/testdata/*/*.log", "../diag/testdata/*/*.txt", "../mclog/testdata/logs/*.log", "../chatai/testdata/logs/*.log"} {
		m, _ := filepath.Glob(g)
		files = append(files, m...)
	}
	if len(files) < 40 {
		t.Fatalf("样本只找到 %d 份", len(files))
	}
	plant := []string{
		"[12:00:00] [Server thread/ERROR]: Failed to handle packet for Planted_One (/203.0.113.77:51234), disconnecting",
		"[12:00:00] [Server thread/ERROR] [minecraft/ServerGamePacketListenerImpl]: Planted_One was kicked: 069a79f4-44e9-4726-a5be-fca90e38aaf5",
		"[12:00:00 ERROR]: Could not pass event to D:\\Private\\张三的服\\plugins\\x.yml for Planted_One at planted.example.top:25565",
		"java.lang.IllegalStateException: Planted_One / 2409:8a00:1:2::77 / someone@example.cn / C:\\Users\\planteduser\\Desktop\\a.txt",
		"\tat com.example.Foo.bar(Foo.java:1)",
		"[12:00:00] [Server thread/INFO]: <Planted_One> 我的QQ是 987654321",
		"[12:00:00] [Server thread/INFO]: Planted_One issued server command: /login hunter2secret",
		"[12:00:00] [Server thread/INFO]: Planted_One[/203.0.113.77:51234] logged in with entity id 5 at (123.4, 64.0, -987.6)",
	}
	leak := regexp.MustCompile(`(?i)planted|203\.0\.113\.77|069a79f4|2409:8a00|someone@|987654321|hunter2secret|张三|-987\.6`)
	// 样本里本来就有的：公网和局域网地址、用户目录、带连字符的 UUID、进出服和聊天
	native := regexp.MustCompile(`(?i)[A-Z]:\\+Users\\+\w|/home/\w|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-|/\d+\.\d+\.\d+\.\d+:\d+|(?:joined|left) the game|issued server command`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		raw := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
		mid := len(raw) / 2
		lines := slices.Concat(raw[:mid], plant, raw[mid:])
		rep := diag.Analyze(diag.Input{Lines: lines, Core: coreOf(f)})
		var ev []string
		for _, x := range rep.Findings {
			ev = append(ev, x.Evidence...)
		}
		players := PlayersIn(lines)
		pub := NewPublic(nil, Known{Players: players})
		out := pub.Lines(PickLog(lines, ev))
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
				if regexp.MustCompile(`(^|\W)` + regexp.QuoteMeta(n) + `(\W|$)`).MatchString(l) {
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
		log := PickLog(lines, rep.Findings[0].Evidence)
		if len(log) == 0 {
			t.Errorf("%s：一行都没留", filepath.Base(f))
			continue
		}
		first := clip(strings.TrimSpace(rep.Findings[0].Evidence[0]), maxLineBytes)
		if !slices.ContainsFunc(log, func(l string) bool { return strings.TrimSpace(l) == first }) {
			t.Errorf("%s：没留下证据 %s", filepath.Base(f), first)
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
}
