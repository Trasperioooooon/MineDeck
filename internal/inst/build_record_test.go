package inst

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/mcsrc"
)

// 官方安装器写的参数文件里带着的那几个版本号（照真装出来的样子）。
func forgeArgsBody(mc, build string) string {
	return "--launchTarget forgeserver --fml.forgeVersion " + build + " --fml.mcVersion " + mc + " --fml.forgeGroup net.minecraftforge\n"
}

func neoArgsBody(mc, build string) string {
	return "--fml.neoForgeVersion " + build + " --fml.fmlVersion 4.0.24 --fml.mcVersion " + mc + "\n"
}

// recCase 一台磁盘上的服务器：记下的构建是 build，启动方式是 target；want 是加载以后记下的构建，和 build 一样就是一个字都不该动。
type recCase struct {
	name      string
	core      mcsrc.Core
	mc, build string
	target    string
	files     map[string]string // 服务器文件夹里另外放的文件
	want      string
	adopted   bool // 接管来的：文件夹在存放位置外面、单独登记
}

// recSettingsJSON 这台服务器的 instance.json，一行的紧凑写法：程序只要重写过这个文件，字节就对不上。
func recSettingsJSON(c recCase) string {
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	extra := ""
	if c.adopted {
		extra = `,"adopted":true,"coreForeign":true`
	}
	return fmt.Sprintf(`{"name":%s,"core":%s,"mc":%s,"build":%s,"javaMajor":17,"javaPath":"C:\\Java\\bin\\java.exe","xmxMb":4096,"xmsMb":1024,"launchTarget":%s,"extraJvm":["-XX:+UseG1GC"],"policies":{"crashRestart":true},"createdAt":"2026-12-01T10:00:00+09:00"%s}`,
		q(c.name), q(string(c.core)), q(c.mc), q(c.build), q(c.target), extra)
}

const recBat = "@echo off\r\nrem 原来的 run.bat\r\n"

func recNoteCount(i *Instance) int {
	n := 0
	for _, l := range i.Console.Lines() {
		if strings.Contains(l, "已更正构建记录") {
			n++
		}
	}
	return n
}

func loadManager(t *testing.T) *Manager {
	t.Helper()
	m, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.ShutdownAll(time.Second) })
	return m
}

// 加载时，记下的构建和启动方式对不上的 Forge / NeoForge 服务器，把记录改成启动方式实际指着的那个构建；
// 启动方式、run.bat、别的设置都不动。认不准的、对得上的、别的核心的，一个字节都不改。再加载一遍什么都不做。
func TestRecordedBuildFixedOnLoad(t *testing.T) {
	_, user := adoptEnv(t)
	fa := func(ver string) string { return forgeLibDir + ver + "/win_args.txt" }
	fua := func(ver string) string { return forgeLibDir + ver + "/unix_args.txt" }
	na := func(ver string) string { return neoLibDir + ver + "/win_args.txt" }
	nua := func(ver string) string { return neoLibDir + ver + "/unix_args.txt" }
	cases := []recCase{
		// ---- 该改的 ----
		{name: "新式 Forge", core: mcsrc.CoreForge, mc: "1.20.1", build: "47.4.29", target: "args:" + fa("1.20.1-47.4.20"), want: "47.4.20",
			files: map[string]string{fa("1.20.1-47.4.20"): forgeArgsBody("1.20.1", "47.4.20"), fa("1.20.1-47.4.29"): forgeArgsBody("1.20.1", "47.4.29")}},
		{name: "新式 Forge（unix_args.txt）", core: mcsrc.CoreForge, mc: "1.20.1", build: "47.4.29", target: "args:" + fua("1.20.1-47.4.20"), want: "47.4.20",
			files: map[string]string{fua("1.20.1-47.4.20"): forgeArgsBody("1.20.1", "47.4.20"), fua("1.20.1-47.4.29"): forgeArgsBody("1.20.1", "47.4.29")}},
		{name: "NeoForge", core: mcsrc.CoreNeoForge, mc: "1.21.1", build: "21.1.90", target: "args:" + na("21.1.77"), want: "21.1.77",
			files: map[string]string{na("21.1.77"): neoArgsBody("1.21.1", "21.1.77"), na("21.1.90"): neoArgsBody("1.21.1", "21.1.90")}},
		{name: "NeoForge（unix_args.txt）", core: mcsrc.CoreNeoForge, mc: "1.21.1", build: "21.1.90", target: "args:" + nua("21.1.77"), want: "21.1.77",
			files: map[string]string{nua("21.1.77"): neoArgsBody("1.21.1", "21.1.77"), nua("21.1.90"): neoArgsBody("1.21.1", "21.1.90")}},
		{name: "NeoForge 测试版的构建号", core: mcsrc.CoreNeoForge, mc: "1.21.4", build: "21.4.10-beta", target: "args:" + na("21.4.0-beta"), want: "21.4.0-beta",
			files: map[string]string{na("21.4.0-beta"): neoArgsBody("1.21.4", "21.4.0-beta")}},
		{name: "老 Forge 根目录的 jar", core: mcsrc.CoreForge, mc: "1.16.5", build: "36.2.39", target: "jar:forge-1.16.5-36.2.34.jar", want: "36.2.34",
			files: map[string]string{"forge-1.16.5-36.2.34.jar": "old", "forge-1.16.5-36.2.39.jar": "new"}},
		{name: "老 Forge 带 -universal 的 jar", core: mcsrc.CoreForge, mc: "1.12.2", build: "14.23.5.2860", target: "jar:forge-1.12.2-14.23.5.2847-universal.jar", want: "14.23.5.2847",
			files: map[string]string{"forge-1.12.2-14.23.5.2847-universal.jar": "old", "forge-1.12.2-14.23.5.2860.jar": "new"}},
		{name: "构建号互为前缀：记的是短的，启动的是长的", core: mcsrc.CoreForge, mc: "1.16.5", build: "36.2.3", target: "jar:forge-1.16.5-36.2.34.jar", want: "36.2.34",
			files: map[string]string{"forge-1.16.5-36.2.3.jar": "a", "forge-1.16.5-36.2.34.jar": "b"}},
		{name: "构建号互为前缀：记的是长的，启动的是短的", core: mcsrc.CoreForge, mc: "1.16.5", build: "36.2.34", target: "jar:forge-1.16.5-36.2.3.jar", want: "36.2.3",
			files: map[string]string{"forge-1.16.5-36.2.3.jar": "a", "forge-1.16.5-36.2.34.jar": "b"}},
		{name: "接管来的，后来在 MineDeck 里换过构建", core: mcsrc.CoreForge, mc: "1.20.1", build: "47.4.29", target: "args:" + fa("1.20.1-47.4.20"), want: "47.4.20", adopted: true,
			files: map[string]string{fa("1.20.1-47.4.20"): forgeArgsBody("1.20.1", "47.4.20"), fa("1.20.1-47.4.29"): forgeArgsBody("1.20.1", "47.4.29")}},
		{name: "参数文件里没写版本号：只按文件夹名认", core: mcsrc.CoreForge, mc: "1.21.1", build: "52.0.40", target: "args:" + fa("1.21.1-52.0.28"), want: "52.0.28",
			files: map[string]string{fa("1.21.1-52.0.28"): "-DlibraryDirectory=libraries\n"}},

		// ---- 不该动的 ----
		{name: "对得上的 Forge（旁边还留着旧构建的文件夹）", core: mcsrc.CoreForge, mc: "1.20.1", build: "47.4.29", target: "args:" + fa("1.20.1-47.4.29"), want: "47.4.29",
			files: map[string]string{fa("1.20.1-47.4.20"): forgeArgsBody("1.20.1", "47.4.20"), fa("1.20.1-47.4.29"): forgeArgsBody("1.20.1", "47.4.29")}},
		{name: "对得上的 Forge（unix_args.txt）", core: mcsrc.CoreForge, mc: "1.20.1", build: "47.4.29", target: "args:" + fua("1.20.1-47.4.29"), want: "47.4.29",
			files: map[string]string{fua("1.20.1-47.4.20"): forgeArgsBody("1.20.1", "47.4.20"), fua("1.20.1-47.4.29"): forgeArgsBody("1.20.1", "47.4.29")}},
		{name: "对得上的老 Forge，jar 名后面带分支", core: mcsrc.CoreForge, mc: "1.7.10", build: "10.13.4.1614", target: "jar:forge-1.7.10-10.13.4.1614-1.7.10-universal.jar", want: "10.13.4.1614",
			files: map[string]string{"forge-1.7.10-10.13.4.1614-1.7.10-universal.jar": "x"}},
		{name: "对得上的老 Forge，记下的构建也带分支", core: mcsrc.CoreForge, mc: "1.7.10", build: "10.13.4.1614-1.7.10", target: "jar:forge-1.7.10-10.13.4.1614-1.7.10-universal.jar", want: "10.13.4.1614-1.7.10",
			files: map[string]string{"forge-1.7.10-10.13.4.1558-1.7.10-universal.jar": "old", "forge-1.7.10-10.13.4.1614-1.7.10-universal.jar": "x"}},
		{name: "构建号记成了带 Minecraft 版本的整段", core: mcsrc.CoreForge, mc: "1.20.1", build: "1.20.1-47.4.20", target: "args:" + fa("1.20.1-47.4.20"), want: "1.20.1-47.4.20",
			files: map[string]string{fa("1.20.1-47.4.20"): forgeArgsBody("1.20.1", "47.4.20")}},
		{name: "Paper", core: mcsrc.CorePaper, mc: "1.21.4", build: "196", target: "jar:server.jar", want: "196",
			files: map[string]string{"server.jar": "paper"}},
		{name: "Fabric", core: mcsrc.CoreFabric, mc: "1.21.1", build: "0.16.9", target: "jar:fabric-server-mc.1.21.1-loader.0.16.10-launcher.1.0.1.jar", want: "0.16.9",
			files: map[string]string{"fabric-server-mc.1.21.1-loader.0.16.10-launcher.1.0.1.jar": "fabric"}},
		{name: "别的核心用着 Forge 式的 jar 名", core: mcsrc.CoreMohist, mc: "1.16.5", build: "1215", target: "jar:forge-1.16.5-36.2.34.jar", want: "1215",
			files: map[string]string{"forge-1.16.5-36.2.34.jar": "mohist"}},
		{name: "核心是 NeoForge，启动方式却在 Forge 的文件夹里", core: mcsrc.CoreNeoForge, mc: "1.20.1", build: "47.1.3", target: "args:" + fa("1.20.1-47.4.20"), want: "47.1.3",
			files: map[string]string{fa("1.20.1-47.4.20"): forgeArgsBody("1.20.1", "47.4.20")}},
		{name: "用户自己起名的 jar", core: mcsrc.CoreForge, mc: "1.16.5", build: "36.2.39", target: "jar:server-forge.jar", want: "36.2.39",
			files: map[string]string{"server-forge.jar": "x", "forge-1.16.5-36.2.34.jar": "y"}},
		{name: "参数文件不在安装器放的位置", core: mcsrc.CoreForge, mc: "1.20.1", build: "47.4.29", target: "args:libraries/net/x/1.20.1-47.4.20/win_args.txt", want: "47.4.29",
			files: map[string]string{"libraries/net/x/1.20.1-47.4.20/win_args.txt": forgeArgsBody("1.20.1", "47.4.20")}},
		{name: "参数文件叫别的名字", core: mcsrc.CoreForge, mc: "1.20.1", build: "47.4.29", target: "args:" + forgeLibDir + "1.20.1-47.4.20/other_args.txt", want: "47.4.29",
			files: map[string]string{forgeLibDir + "1.20.1-47.4.20/other_args.txt": forgeArgsBody("1.20.1", "47.4.20")}},
		{name: "新版 Forge 根目录的 -shim.jar", core: mcsrc.CoreForge, mc: "1.20.6", build: "50.0.9", target: "jar:forge-1.20.6-50.1.0-shim.jar", want: "50.0.9",
			files: map[string]string{"forge-1.20.6-50.1.0-shim.jar": "shim"}},
		{name: "老 Forge 的 jar 名后面带分支、又对不上：分不清构建号到哪里", core: mcsrc.CoreForge, mc: "1.7.10", build: "10.13.4.1558", target: "jar:forge-1.7.10-10.13.4.1614-1.7.10-universal.jar", want: "10.13.4.1558",
			files: map[string]string{"forge-1.7.10-10.13.4.1614-1.7.10-universal.jar": "x"}},
		{name: "启动文件不在磁盘上", core: mcsrc.CoreForge, mc: "1.20.1", build: "47.4.29", target: "args:" + fa("1.20.1-47.4.20"), want: "47.4.29",
			files: map[string]string{fa("1.20.1-47.4.29"): forgeArgsBody("1.20.1", "47.4.29")}},
		{name: "启动方式指着的是个文件夹", core: mcsrc.CoreForge, mc: "1.20.1", build: "47.4.29", target: "args:" + fa("1.20.1-47.4.20"), want: "47.4.29",
			files: map[string]string{fa("1.20.1-47.4.20") + "/里面的文件": "x"}},
		{name: "文件夹名里的 Minecraft 版本和记下的不一样", core: mcsrc.CoreForge, mc: "1.20.1", build: "47.4.29", target: "args:" + fa("1.19.2-43.3.0"), want: "47.4.29",
			files: map[string]string{fa("1.19.2-43.3.0"): forgeArgsBody("1.19.2", "43.3.0")}},
		{name: "文件夹名里的 Minecraft 版本和记下的不一样，参数文件里也没写版本号", core: mcsrc.CoreForge, mc: "1.20.1", build: "47.4.29", target: "args:" + fa("1.19.2-43.3.0"), want: "47.4.29",
			files: map[string]string{fa("1.19.2-43.3.0"): "-DlibraryDirectory=libraries\n"}},
		{name: "参数文件里写的版本和文件夹名不一样（文件夹改过名，记的是文件里写的）", core: mcsrc.CoreForge, mc: "1.20.1", build: "47.4.29", target: "args:" + fa("1.20.1-47.4.20"), want: "47.4.29", adopted: true,
			files: map[string]string{fa("1.20.1-47.4.20"): forgeArgsBody("1.20.1", "47.4.29")}},
		{name: "NeoForge 参数文件里的 Minecraft 版本和记下的不一样", core: mcsrc.CoreNeoForge, mc: "1.21.1", build: "21.1.90", target: "args:" + na("20.4.237"), want: "21.1.90",
			files: map[string]string{na("20.4.237"): neoArgsBody("1.20.4", "20.4.237")}},
		{name: "没记构建号", core: mcsrc.CoreForge, mc: "1.20.1", build: "", target: "args:" + fa("1.20.1-47.4.20"), want: "",
			files: map[string]string{fa("1.20.1-47.4.20"): forgeArgsBody("1.20.1", "47.4.20")}},
		{name: "构建号记的是 latest", core: mcsrc.CoreForge, mc: "1.20.1", build: "latest", target: "args:" + fa("1.20.1-47.4.20"), want: "latest",
			files: map[string]string{fa("1.20.1-47.4.20"): forgeArgsBody("1.20.1", "47.4.20")}},
		{name: "没记启动方式", core: mcsrc.CoreForge, mc: "1.20.1", build: "47.4.29", target: "", want: "47.4.29",
			files: map[string]string{fa("1.20.1-47.4.20"): forgeArgsBody("1.20.1", "47.4.20")}},
		// 拼出来的名字指到了服务器文件夹外面（存放位置里放着这么一个文件，见下面）
		{name: "手改过的 Minecraft 版本带着路径", core: mcsrc.CoreForge, mc: "1.16.5/../../x", build: "36.2.39", target: "jar:forge-1.16.5/../../x-36.2.34.jar", want: "36.2.39"},
	}
	dirs := make([]string, len(cases))
	before := make([]string, len(cases))
	for n, c := range cases {
		dirs[n] = filepath.Join(app.ServersDir, fmt.Sprintf("s%02d", n))
		if c.adopted {
			dirs[n] = filepath.Join(user, fmt.Sprintf("adopted%02d", n))
		}
		before[n] = recSettingsJSON(c)
		writeTree(t, dirs[n], c.files)
		writeTree(t, dirs[n], map[string]string{"instance.json": before[n], "run.bat": recBat})
		if c.adopted {
			app.RememberInstanceDir(dirs[n])
		}
	}
	writeTree(t, app.ServersDir, map[string]string{"x-36.2.34.jar": "服务器文件夹外面的文件"})

	check := func(m *Manager, round string, afterFirst []string) []string {
		t.Helper()
		if got := len(m.List()); got != len(cases) {
			t.Fatalf("%s：应加载出 %d 台，实际 %d 台", round, len(cases), got)
		}
		after := make([]string, len(cases))
		for n, c := range cases {
			i, err := m.Get(c.name)
			if err != nil {
				t.Errorf("%s「%s」：没有加载出来：%v", round, c.name, err)
				continue
			}
			s := i.SettingsSnapshot()
			after[n] = mustRead(t, filepath.Join(dirs[n], "instance.json"))
			if s.Build != c.want || s.LaunchTarget != c.target {
				t.Errorf("%s「%s」：记下的构建应是 %q、启动方式不变，实际 %q、%q", round, c.name, c.want, s.Build, s.LaunchTarget)
			}
			if bat := mustRead(t, filepath.Join(dirs[n], "run.bat")); bat != recBat {
				t.Errorf("%s「%s」：run.bat 不该动：%q", round, c.name, bat)
			}
			changed := c.want != c.build
			wantNotes := 0
			if changed && afterFirst == nil {
				wantNotes = 1
			}
			if got := recNoteCount(i); got != wantNotes {
				t.Errorf("%s「%s」：控制台里的更正提示应有 %d 行，实际 %d 行：%q", round, c.name, wantNotes, got, i.Console.Lines())
			}
			switch {
			case afterFirst != nil:
				// 第二遍：谁的文件都不该再写。光比内容证明不了（第一遍存过以后，再存一遍字节也一样），所以还看修改时间：
				// 第一遍以后每个 instance.json 的修改时间都拨到了 recPinned，只要又存过一次就会变
				if after[n] != afterFirst[n] {
					t.Errorf("%s「%s」：instance.json 不该再写：%s", round, c.name, after[n])
				}
				if st, err := os.Stat(filepath.Join(dirs[n], "instance.json")); err != nil || !st.ModTime().Equal(recPinned) {
					t.Errorf("%s「%s」：instance.json 又被写了一次：修改时间应还是 %s，实际 %v（%v）", round, c.name, recPinned.Format(time.DateTime), st.ModTime().UTC().Format(time.DateTime), err)
				}
			case !changed:
				if after[n] != before[n] {
					t.Errorf("%s「%s」：instance.json 一个字节都不该动：%s", round, c.name, after[n])
				}
			default:
				var was, now Settings
				if err := json.Unmarshal([]byte(before[n]), &was); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal([]byte(after[n]), &now); err != nil {
					t.Errorf("%s「%s」：改过的 instance.json 读不出来：%v", round, c.name, err)
					continue
				}
				was.Build = c.want
				if !reflect.DeepEqual(was, now) {
					t.Errorf("%s「%s」：instance.json 里除了构建别的都不该变：\n原来 %+v\n现在 %+v", round, c.name, was, now)
				}
				want := "[MineDeck] " + recordedBuildNote(c.build, c.want)
				if !slices.Contains(i.Console.Lines(), want) {
					t.Errorf("%s「%s」：控制台里应有这一行：%s\n实际：%q", round, c.name, want, i.Console.Lines())
				}
			}
		}
		return after
	}
	first := check(loadManager(t), "第一遍", nil)
	for _, dir := range dirs {
		if err := os.Chtimes(filepath.Join(dir, "instance.json"), recPinned, recPinned); err != nil {
			t.Fatal(err)
		}
	}
	check(loadManager(t), "第二遍", first)
}

// recPinned 两遍加载之间把 instance.json 的修改时间拨到的一个固定的旧时间（整秒、偶数秒，各种文件系统都存得准）。
var recPinned = time.Date(2020, 1, 2, 3, 4, 6, 0, time.UTC)

// 改过的 instance.json 和原来的比，只有构建那一行不一样（原来的是程序自己存的那种写法，各项设置都有值）。
func TestRecordedBuildOnlyTouchesBuildLine(t *testing.T) {
	adoptEnv(t)
	dir := filepath.Join(app.ServersDir, "full")
	old := forgeLibDir + "1.20.1-47.4.20/win_args.txt"
	writeTree(t, dir, map[string]string{old: forgeArgsBody("1.20.1", "47.4.20"), "run.bat": recBat})
	yes := true
	saved := &Instance{Dir: dir, Settings: Settings{Name: "各项都有值", Core: mcsrc.CoreForge, MC: "1.20.1", Build: "47.4.29", JavaMajor: 17,
		JavaPath: `C:\Java\bin\java.exe`, XmxMB: 6144, XmsMB: 1024, LaunchTarget: "args:" + old, ExtraJVM: []string{"-XX:+UseG1GC", "-Dfoo=bar"},
		ConsoleEncoding: "gbk", Policies: Policies{CrashRestart: true}, CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		WorldFrom:     &WorldFrom{Backup: "b.zip", At: "2026-12-02 08:00:00"},
		LastStartedAt: time.Date(2026, 12, 13, 17, 7, 55, 0, time.UTC), TotalUptimeSec: 722, LanBroadcast: &yes, CoreForeign: &yes}}
	if err := (&Manager{}).saveInstance(saved); err != nil {
		t.Fatal(err)
	}
	before := strings.Split(mustRead(t, filepath.Join(dir, "instance.json")), "\n")
	m := loadManager(t)
	i, err := m.Get("各项都有值")
	if err != nil {
		t.Fatal(err)
	}
	after := strings.Split(mustRead(t, filepath.Join(dir, "instance.json")), "\n")
	if len(before) != len(after) {
		t.Fatalf("行数不该变：%d → %d", len(before), len(after))
	}
	var diff []string
	for n := range before {
		if before[n] != after[n] {
			diff = append(diff, after[n])
		}
	}
	if len(diff) != 1 || strings.TrimSpace(diff[0]) != `"build": "47.4.20",` || i.SettingsSnapshot().Build != "47.4.20" {
		t.Errorf("只该有构建那一行变成 47.4.20，实际变了的行：%q", diff)
	}
	// 提示的原文逐字写在这里。别处核对用的预期值是 recordedBuildNote 自己算出来的，两个构建号写反了它也跟着反，查不出来
	const wantNote = "[MineDeck] 已更正构建记录：此前记录的构建为 47.4.29，而启动方式指向的是 47.4.20。现已将记录改为 47.4.20，启动方式未作改动；" +
		"如需使用 47.4.29，请在「设置 → 启动与内存」中重新选择构建。"
	if lines := i.Console.Lines(); recNoteCount(i) != 1 || !slices.Contains(lines, wantNote) {
		t.Errorf("控制台里应正好有这一行：\n%s\n实际：%q", wantNote, lines)
	}
}

// 存不进 instance.json（只读、被占着）：这一台照样加载出来，内存里的构建和文件保持一致、还是原来的，不提示；
// 别的服务器照常处理。下次加载存得进去了再改。
func TestRecordedBuildSaveFailure(t *testing.T) {
	adoptEnv(t)
	old := forgeLibDir + "1.20.1-47.4.20/win_args.txt"
	mk := func(folder, name string) (string, string) {
		c := recCase{name: name, core: mcsrc.CoreForge, mc: "1.20.1", build: "47.4.29", target: "args:" + old}
		dir := filepath.Join(app.ServersDir, folder)
		writeTree(t, dir, map[string]string{old: forgeArgsBody("1.20.1", "47.4.20"), "instance.json": recSettingsJSON(c), "run.bat": recBat})
		return dir, recSettingsJSON(c)
	}
	stuck, stuckJSON := mk("a-stuck", "存不进去的")
	mk("b-ok", "存得进去的")
	writeTree(t, filepath.Join(app.ServersDir, "c-paper"), map[string]string{
		"instance.json": `{"name":"旁边的 Paper","core":"paper","mc":"1.21.4","build":"196","launchTarget":"jar:server.jar"}`})
	// saveInstance 先写 instance.json.tmp 再改名：这个名字被一个文件夹占着，就写不进去
	blocker := filepath.Join(stuck, "instance.json.tmp")
	if err := os.Mkdir(blocker, 0o755); err != nil {
		t.Fatal(err)
	}

	m := loadManager(t)
	if got := len(m.List()); got != 3 {
		t.Fatalf("三台都应加载出来，实际 %d 台", got)
	}
	i, err := m.Get("存不进去的")
	if err != nil {
		t.Fatal(err)
	}
	if s := i.SettingsSnapshot(); s.Build != "47.4.29" || s.LaunchTarget != "args:"+old || recNoteCount(i) != 0 {
		t.Errorf("存不进去时内存里也不改、不提示：%s、%s，控制台 %q", s.Build, s.LaunchTarget, i.Console.Lines())
	}
	if got := mustRead(t, filepath.Join(stuck, "instance.json")); got != stuckJSON {
		t.Errorf("存不进去时文件不该动：%s", got)
	}
	if ok, err := m.Get("存得进去的"); err != nil || ok.SettingsSnapshot().Build != "47.4.20" || recNoteCount(ok) != 1 {
		t.Errorf("别的服务器照常改：%v", err)
	}

	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	m2 := loadManager(t)
	i2, err := m2.Get("存不进去的")
	if err != nil {
		t.Fatal(err)
	}
	if s := i2.SettingsSnapshot(); s.Build != "47.4.20" || recNoteCount(i2) != 1 {
		t.Errorf("下次加载存得进去了就改过来：%s，控制台 %q", s.Build, i2.Console.Lines())
	}
}

// 从启动方式里认构建号的规矩，和它跟 launchTargetIsBuild 的关系：认出来的构建号一定过得了 launchTargetIsBuild
// （换构建、装核心时认启动文件用的是它）。两边的规矩要是只改了一边，这里会挂。
func TestLaunchTargetBuild(t *testing.T) {
	for _, c := range []struct {
		core   mcsrc.Core
		mc     string
		target string
		want   string // 空串是不认
	}{
		{mcsrc.CoreForge, "1.20.1", "args:" + forgeLibDir + "1.20.1-47.4.29/win_args.txt", "47.4.29"},
		{mcsrc.CoreForge, "1.20.1", "args:" + forgeLibDir + "1.20.1-47.4.29/unix_args.txt", "47.4.29"},
		{mcsrc.CoreForge, "1.17.1", "args:" + forgeLibDir + "1.17.1-37.1.1/win_args.txt", "37.1.1"},
		{mcsrc.CoreNeoForge, "1.21.1", "args:" + neoLibDir + "21.1.77/win_args.txt", "21.1.77"},
		{mcsrc.CoreNeoForge, "1.21.1", "args:" + neoLibDir + "21.1.77/unix_args.txt", "21.1.77"},
		{mcsrc.CoreNeoForge, "1.21.4", "args:" + neoLibDir + "21.4.0-beta/win_args.txt", "21.4.0-beta"},
		{mcsrc.CoreForge, "1.16.5", "jar:forge-1.16.5-36.2.34.jar", "36.2.34"},
		{mcsrc.CoreForge, "1.12.2", "jar:forge-1.12.2-14.23.5.2859.jar", "14.23.5.2859"},
		{mcsrc.CoreForge, "1.12.2", "jar:forge-1.12.2-14.23.5.2847-universal.jar", "14.23.5.2847"},
		// 不认的
		{mcsrc.CoreForge, "1.20.1", "args:" + forgeLibDir + "1.20.1-/win_args.txt", ""},
		{mcsrc.CoreForge, "1.20.1", "args:" + forgeLibDir + "1.20.1-/unix_args.txt", ""},
		{mcsrc.CoreForge, "1.20.1", "args:" + forgeLibDir + "47.4.29/win_args.txt", ""},
		{mcsrc.CoreForge, "1.20.1", "args:" + forgeLibDir + "1.20.1-47.4.29/sub/win_args.txt", ""},
		{mcsrc.CoreForge, "1.20.1", "args:" + forgeLibDir + "1.20.1-47.4.29/sub/unix_args.txt", ""},
		{mcsrc.CoreForge, "1.20.1", "args:" + forgeLibDir + "1.20.1-47.4.29/other_args.txt", ""},
		{mcsrc.CoreForge, "1.20.1", "args:" + neoLibDir + "1.20.1-47.4.29/win_args.txt", ""},
		{mcsrc.CoreNeoForge, "1.21.1", "args:" + neoLibDir + "/win_args.txt", ""},
		{mcsrc.CoreNeoForge, "1.21.1", "args:" + neoLibDir + "/unix_args.txt", ""},
		{mcsrc.CoreNeoForge, "1.21.1", "args:" + neoLibDir + "win_args.txt", ""},
		{mcsrc.CoreNeoForge, "1.21.1", "jar:forge-1.21.1-21.1.77.jar", ""},
		{mcsrc.CoreForge, "1.16.5", "jar:forge-1.16.5-36.2.34-installer.jar", ""},
		{mcsrc.CoreForge, "1.16.5", "jar:forge-1.16.5-36.2.34.zip", ""},
		{mcsrc.CoreForge, "1.16.5", "jar:forge-1.16.5-.jar", ""},
		{mcsrc.CoreForge, "1.16.5", "jar:forge-1.16.5-36.jar", ""},
		{mcsrc.CoreForge, "1.16.5", "jar:sub/forge-1.16.5-36.2.34.jar", ""},
		{mcsrc.CoreForge, "1.16.5", "jar:Forge-1.16.5-36.2.34.jar", ""},
		{mcsrc.CoreForge, "", "jar:forge--36.2.34.jar", ""},
		{mcsrc.CorePaper, "1.21.4", "jar:server.jar", ""},
		{mcsrc.CoreForge, "1.20.1", "libraries/net/minecraftforge/forge/1.20.1-47.4.29/win_args.txt", ""},
	} {
		got, rel, ok := launchTargetBuild(c.core, c.mc, c.target)
		if c.want == "" {
			if ok {
				t.Errorf("%s %s %s：不该认，实际认成了 %q", c.core, c.mc, c.target, got)
			}
			continue
		}
		_, file, _ := strings.Cut(c.target, ":")
		if !ok || got != c.want || rel != file {
			t.Errorf("%s %s %s：应认出 %s，实际 %q %q %v", c.core, c.mc, c.target, c.want, got, rel, ok)
			continue
		}
		if !launchTargetIsBuild(c.target, c.mc, got) {
			t.Errorf("%s %s %s：认出来的 %s 过不了 launchTargetIsBuild", c.core, c.mc, c.target, got)
		}
	}
}
