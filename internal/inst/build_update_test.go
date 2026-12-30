package inst

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"minedeck/internal/launch"
	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
)

func TestSwitchBuildValidation(t *testing.T) {
	mgr := &Manager{
		Tasks: tasks.NewManager(),
		insts: map[string]*Instance{
			"van":   {Settings: Settings{Name: "van", Core: mcsrc.CoreVanilla, MC: "1.21.4"}, Dir: t.TempDir(), state: "stopped"},
			"oth":   {Settings: Settings{Name: "oth", Core: mcsrc.CoreOther, MC: "1.20.1"}, Dir: t.TempDir(), state: "stopped"},
			"proxy": {Settings: Settings{Name: "proxy", Core: mcsrc.CoreVelocity, MC: "3.4.0"}, Dir: t.TempDir(), state: "stopped"},
			"run":   {Settings: Settings{Name: "run", Core: mcsrc.CorePaper, MC: "1.21.4"}, Dir: t.TempDir(), state: "running"},
			"busy":  {Settings: Settings{Name: "busy", Core: mcsrc.CorePaper, MC: "1.21.4"}, Dir: t.TempDir(), state: "stopped"},
		},
	}

	for _, name := range []string{"van", "oth", "proxy"} {
		if _, err := mgr.SwitchBuildAsync(name, "100"); err == nil || !strings.Contains(err.Error(), "不支持指定构建") {
			t.Fatalf("%s 应拒绝指定构建，实际：%v", name, err)
		}
	}

	if _, err := mgr.SwitchBuildAsync("run", "100"); err == nil || !strings.Contains(err.Error(), "停止服务器") {
		t.Fatalf("运行中服务器应拒绝切换构建，实际：%v", err)
	}

	if _, err := mgr.SwitchBuildAsync("busy", "../100"); err == nil || !strings.Contains(err.Error(), "格式") {
		t.Fatalf("非法构建号应拒绝，实际：%v", err)
	}

	release, err := mgr.BeginWorldChangeInstance(mgr.insts["busy"], "换地图测试占位")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := mgr.SwitchBuildAsync("busy", "100"); err == nil {
		t.Fatalf("存在并发占位时应拒绝切换构建")
	}
}

const (
	forgeLibDir = "libraries/net/minecraftforge/forge/"
	neoLibDir   = "libraries/net/neoforged/neoforge/"
)

// 服务器文件夹里并排放着几个版本的启动文件时（换构建是原地跑安装器，旧的都还留着），按这一次装的构建号挑。
// 以前是见到第一个就用：下面标了「以前取错」的几条，按字面排旧的在前，取到的是旧版本。
func TestLocateLaunchTargetByBuild(t *testing.T) {
	forgeArgs := func(ver string) string { return forgeLibDir + "1.20.1-" + ver + "/win_args.txt" }
	neoArgs := func(ver string) string { return neoLibDir + ver + "/win_args.txt" }
	cases := []struct {
		name      string
		core      mcsrc.Core
		mc, build string
		files     []string
		want      string // 空串是应当报错
		wantErr   string
	}{
		{"Forge 往新换（47.4.20 换 47.4.29，以前取错）", mcsrc.CoreForge, "1.20.1", "47.4.29",
			[]string{forgeArgs("47.4.20"), forgeArgs("47.4.29")}, "args:" + forgeArgs("47.4.29"), ""},
		{"Forge 往旧换（47.4.29 换 47.4.20）", mcsrc.CoreForge, "1.20.1", "47.4.20",
			[]string{forgeArgs("47.4.20"), forgeArgs("47.4.29")}, "args:" + forgeArgs("47.4.20"), ""},
		{"Forge 往旧换（47.4.29 换 47.4.9，以前取错）", mcsrc.CoreForge, "1.20.1", "47.4.9",
			[]string{forgeArgs("47.4.29"), forgeArgs("47.4.9")}, "args:" + forgeArgs("47.4.9"), ""},
		{"Forge 往新换（47.4.9 换 47.4.29）", mcsrc.CoreForge, "1.20.1", "47.4.29",
			[]string{forgeArgs("47.4.29"), forgeArgs("47.4.9")}, "args:" + forgeArgs("47.4.29"), ""},
		{"Forge 三个版本并排，要中间那个（以前取错）", mcsrc.CoreForge, "1.20.1", "47.4.29",
			[]string{forgeArgs("47.4.20"), forgeArgs("47.4.29"), forgeArgs("47.4.9")}, "args:" + forgeArgs("47.4.29"), ""},
		{"NeoForge 往新换（21.1.77 换 21.1.90，以前取错）", mcsrc.CoreNeoForge, "1.21.1", "21.1.90",
			[]string{neoArgs("21.1.77"), neoArgs("21.1.90")}, "args:" + neoArgs("21.1.90"), ""},
		{"NeoForge 往旧换（21.1.90 换 21.1.77）", mcsrc.CoreNeoForge, "1.21.1", "21.1.77",
			[]string{neoArgs("21.1.77"), neoArgs("21.1.90")}, "args:" + neoArgs("21.1.77"), ""},
		{"老 Forge 往新换：根目录新旧两个 jar（以前取错）", mcsrc.CoreForge, "1.16.5", "36.2.39",
			[]string{"forge-1.16.5-36.2.34.jar", "forge-1.16.5-36.2.39.jar", "forge-1.16.5-36.2.39-installer.jar", "minecraft_server.1.16.5.jar"},
			"jar:forge-1.16.5-36.2.39.jar", ""},
		{"老 Forge 往旧换", mcsrc.CoreForge, "1.16.5", "36.2.34",
			[]string{"forge-1.16.5-36.2.34.jar", "forge-1.16.5-36.2.39.jar", "forge-1.16.5-36.2.34-installer.jar"},
			"jar:forge-1.16.5-36.2.34.jar", ""},
		{"老 Forge：一个构建号是另一个的前缀（36.2.3 和 36.2.34，以前取错）", mcsrc.CoreForge, "1.16.5", "36.2.34",
			[]string{"forge-1.16.5-36.2.3.jar", "forge-1.16.5-36.2.34.jar"}, "jar:forge-1.16.5-36.2.34.jar", ""},
		{"老 Forge：要的是短的那个", mcsrc.CoreForge, "1.16.5", "36.2.3",
			[]string{"forge-1.16.5-36.2.3.jar", "forge-1.16.5-36.2.34.jar"}, "jar:forge-1.16.5-36.2.3.jar", ""},
		{"老 Forge：只有前缀对得上的不算（要 36.2.3，文件夹里是 36.2.34 和 36.2.39）", mcsrc.CoreForge, "1.16.5", "36.2.3",
			[]string{"forge-1.16.5-36.2.34.jar", "forge-1.16.5-36.2.39.jar"}, "", "没有找到构建 36.2.3 的启动文件"},
		{"更老的 Forge：jar 名后面还带一段（以前取错）", mcsrc.CoreForge, "1.7.10", "10.13.4.1614",
			[]string{"forge-1.7.10-10.13.4.1558-1.7.10-universal.jar", "forge-1.7.10-10.13.4.1614-1.7.10-universal.jar"},
			"jar:forge-1.7.10-10.13.4.1614-1.7.10-universal.jar", ""},
		{"更老的 Forge，构建号带着分支后缀", mcsrc.CoreForge, "1.7.10", "10.13.4.1614-1.7.10",
			[]string{"forge-1.7.10-10.13.4.1558-1.7.10-universal.jar", "forge-1.7.10-10.13.4.1614-1.7.10-universal.jar"},
			"jar:forge-1.7.10-10.13.4.1614-1.7.10-universal.jar", ""},
		{"更老的 Forge，带后缀的往旧换", mcsrc.CoreForge, "1.7.10", "10.13.3.1389-1710ls",
			[]string{"forge-1.7.10-10.13.3.1389-1710ls-universal.jar", "forge-1.7.10-10.13.4.1614-1.7.10-universal.jar"},
			"jar:forge-1.7.10-10.13.3.1389-1710ls-universal.jar", ""},
		{"只有一个、名字和构建号对不上：照用（空文件夹里新装只会有这一个）", mcsrc.CoreForge, "1.20.1", "47.4.29",
			[]string{forgeArgs("47.4.20")}, "args:" + forgeArgs("47.4.20"), ""},
		{"好几个、都对不上：报错，不猜", mcsrc.CoreForge, "1.20.1", "47.4.29",
			[]string{forgeArgs("47.4.20"), forgeArgs("47.4.9")}, "", "没有找到构建 47.4.29 的启动文件"},
		{"不知道构建号：同以前，取第一个", mcsrc.CoreForge, "1.20.1", "",
			[]string{forgeArgs("47.4.20"), forgeArgs("47.4.29")}, "args:" + forgeArgs("47.4.20"), ""},
		{"NeoForge 服务器里留着以前的 Forge：先看 NeoForge 的（以前取错）", mcsrc.CoreNeoForge, "1.21.1", "",
			[]string{forgeArgs("47.4.20"), neoArgs("21.1.77")}, "args:" + neoArgs("21.1.77"), ""},
		{"Forge 服务器里留着以前的 NeoForge", mcsrc.CoreForge, "1.20.1", "",
			[]string{forgeArgs("47.4.20"), neoArgs("21.1.77")}, "args:" + forgeArgs("47.4.20"), ""},
		{"什么都没装出来", mcsrc.CoreForge, "1.20.1", "47.4.29",
			[]string{"forge-1.20.1-47.4.29-installer.jar", "eula.txt"}, "", "未生成可识别的服务端启动文件"},
	}
	for _, c := range cases {
		dir := t.TempDir()
		files := map[string]string{}
		for _, f := range c.files {
			files[f] = "x"
		}
		writeTree(t, dir, files)
		got, err := locateLaunchTarget(dir, c.core, context.Background(), c.mc, c.build)
		if c.want == "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("%s：应报错「%s」，实际 %q %v", c.name, c.wantErr, got, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s：应是 %s，实际 %q %v", c.name, c.want, got, err)
		}
	}
}

// fakeInstallerFiles 照官方安装器的样子，给出它为这个构建在服务器文件夹里放下的文件：1.17 起的 Forge 是 libraries 下
// 「<mc>-<构建>」的几个文件夹（不只 forge 一个，旁边的 fmlcore 等也各有一个），NeoForge 是「<构建>」，
// 老 Forge（这里拿 1.16.5 当代表）是根目录的 forge-<mc>-<构建>.jar。安装器还会放一份它自带的 run.bat。
func fakeInstallerFiles(core mcsrc.Core, mc, build string) map[string]string {
	switch {
	case core == mcsrc.CoreNeoForge:
		return map[string]string{
			neoLibDir + build + "/win_args.txt":               "--fml.neoForgeVersion " + build + "\n",
			neoLibDir + build + "/unix_args.txt":              "--fml.neoForgeVersion " + build + "\n",
			neoLibDir + build + "/neoforge-" + build + ".jar": "neoforge " + build,
			launch.ScriptName(runtime.GOOS):                   "neoforge 自带",
		}
	case mc == "1.16.5":
		return map[string]string{"forge-" + mc + "-" + build + ".jar": "forge " + build}
	}
	ver := mc + "-" + build
	return map[string]string{
		forgeLibDir + ver + "/win_args.txt":                                        "--fml.forgeVersion " + build + " --fml.mcVersion " + mc + "\n",
		forgeLibDir + ver + "/unix_args.txt":                                       "--fml.forgeVersion " + build + " --fml.mcVersion " + mc + "\n",
		"libraries/net/minecraftforge/fmlcore/" + ver + "/fmlcore-" + ver + ".jar": "fmlcore " + build,
		launch.ScriptName(runtime.GOOS):                                            "forge 自带",
	}
}

// fakeLaunchTarget fakeInstallerFiles 装出来的那个构建该怎么启动。
func fakeLaunchTarget(core mcsrc.Core, mc, build string) string {
	argsName, _ := preferredArgsFiles(runtime.GOOS)
	switch {
	case core == mcsrc.CoreNeoForge:
		return "args:" + neoLibDir + build + "/" + argsName
	case mc == "1.16.5":
		return "jar:forge-" + mc + "-" + build + ".jar"
	}
	return "args:" + forgeLibDir + mc + "-" + build + "/" + argsName
}

// switchServer 一台装着构建 build 的 Forge / NeoForge 服务器（文件同 fakeInstallerFiles），换构建里联网和跑安装器的部分换成假的：
// 照官方安装器在原地装的样子，把 produce 给的文件放进服务器文件夹，旧版本的一个都不删。produce 为 nil 时放的是目标构建的那一套。
func switchServer(t *testing.T, core mcsrc.Core, mc, build string, produce func(build string) map[string]string) (*Manager, *Instance) {
	t.Helper()
	files := fakeInstallerFiles(core, mc, build)
	files["world/level.dat"] = "world"
	files[launch.ScriptName(runtime.GOOS)] = "old"
	m, i := reinstallManager(t, Settings{Name: "换构建", Core: core, MC: mc, Build: build, XmxMB: 4096, XmsMB: 1024,
		JavaPath: `C:\Java\bin\java.exe`, LaunchTarget: fakeLaunchTarget(core, mc, build)}, files)
	if produce == nil {
		produce = func(build string) map[string]string { return fakeInstallerFiles(core, mc, build) }
	}
	orig := switchBuildInstall
	switchBuildInstall = func(_ context.Context, tk *tasks.Task, inst *Instance, build string, needInstaller bool, beforeInstaller func() error) (string, error) {
		tk.StartStep(0)
		tk.StartStep(1)
		if needInstaller {
			tk.StartStep(2)
			if err := beforeInstaller(); err != nil {
				return "", err
			}
		}
		return "", putTree(inst.Dir, produce(build))
	}
	t.Cleanup(func() { switchBuildInstall = orig })
	return m, i
}

// waitSwitch 等换构建的任务结束、占位放掉。换构建是先标任务结束、再放占位（SwitchBuildAsync 里 release 在 defer 里），
// 任务刚显示结束的那一瞬间占位可能还在，紧接着再换一次会撞上。
func waitSwitch(t *testing.T, m *Manager, id string) tasks.Snapshot {
	t.Helper()
	snap := waitTask(t, m, id)
	deadline := time.Now().Add(taskWaitLimit)
	for m.WorldBusy(snap.Inst) != "" {
		if time.Now().After(deadline) {
			t.Fatalf("任务结束以后占位一直没放：%s", m.WorldBusy(snap.Inst))
		}
		time.Sleep(time.Millisecond)
	}
	return snap
}

// launchFileInBat 启动方式在 run.bat 里的写法：参数文件是「@相对路径」（Windows 上是反斜杠），jar 是文件名。
func launchFileInBat(target string) string {
	_, rel, _ := strings.Cut(target, ":")
	return filepath.FromSlash(rel)
}

// 换构建以后，记下的构建号、启动方式、run.bat 三样说的是同一个构建：往新换、往旧换都一样。
// 以前启动方式是从并排的几个版本里取按名字排的第一个，下面每台的第一步（都是旧的排在前）换完启动的还是旧版本。
func TestSwitchBuildLaunchesChosenBuild(t *testing.T) {
	cases := []struct {
		name  string
		core  mcsrc.Core
		mc    string
		from  string
		steps []string // 依次换到这几个构建，旧的都留在文件夹里
	}{
		// 12-13 真机上复现的那两种：47.4.29 换 47.4.9（往旧）、47.4.20 换 47.4.29（往新），以前都取到旧的
		{"Forge", mcsrc.CoreForge, "1.20.1", "47.4.29", []string{"47.4.9", "47.4.20", "47.4.29"}},
		{"NeoForge", mcsrc.CoreNeoForge, "1.21.1", "21.1.77", []string{"21.1.90", "21.1.77", "21.1.90"}},
		{"老 Forge", mcsrc.CoreForge, "1.16.5", "36.2.34", []string{"36.2.39", "36.2.4", "36.2.34"}},
	}
	for _, c := range cases {
		m, i := switchServer(t, c.core, c.mc, c.from, nil)
		seen := []string{c.from}
		for _, build := range c.steps {
			id, err := m.SwitchBuildAsync(i.Name, build)
			if err != nil {
				t.Fatalf("%s 换到 %s：%v", c.name, build, err)
			}
			snap := waitSwitch(t, m, id)
			if snap.Err != "" || snap.Kind != "build" {
				t.Fatalf("%s 换到 %s：任务应成功：%+v", c.name, build, snap)
			}
			want := fakeLaunchTarget(c.core, c.mc, build)
			s := i.SettingsSnapshot()
			if s.Build != build || s.LaunchTarget != want {
				t.Errorf("%s 换到 %s：设置里应是构建 %s、启动方式 %s，实际 %s、%s", c.name, build, build, want, s.Build, s.LaunchTarget)
			}
			var saved Settings
			if err := json.Unmarshal([]byte(mustRead(t, filepath.Join(i.Dir, "instance.json"))), &saved); err != nil {
				t.Fatalf("%s 换到 %s：instance.json 读不出来：%v", c.name, build, err)
			}
			if saved.Build != build || saved.LaunchTarget != want {
				t.Errorf("%s 换到 %s：instance.json 里应是构建 %s、启动方式 %s，实际 %s、%s", c.name, build, build, want, saved.Build, saved.LaunchTarget)
			}
			bat := mustRead(t, filepath.Join(i.Dir, launch.ScriptName(runtime.GOOS)))
			if !strings.Contains(bat, launchFileInBat(want)) || !strings.Contains(bat, "-Xmx4096M") {
				t.Errorf("%s 换到 %s：%s 应按设置重写、启动 %s：%q", c.name, build, launch.ScriptName(runtime.GOOS), launchFileInBat(want), bat)
			}
			if !slices.Contains(seen, build) {
				seen = append(seen, build)
			}
			for _, other := range seen {
				if other == build {
					continue
				}
				old := fakeLaunchTarget(c.core, c.mc, other)
				if strings.Contains(bat, launchFileInBat(old)) {
					t.Errorf("%s 换到 %s：run.bat 还在启动构建 %s：%q", c.name, build, other, bat)
				}
				// 旧构建的文件留着不删（删不删另说，见日志），所以每一步都是好几个版本并排
				if _, err := os.Stat(filepath.Join(i.Dir, launchFileInBat(old))); err != nil {
					t.Errorf("%s 换到 %s：构建 %s 的启动文件不该动：%v", c.name, build, other, err)
				}
			}
			if log := strings.Join(snap.Log, "\n"); !strings.Contains(log, "启动目标: "+want) || !strings.Contains(log, "已切换至构建 "+build) {
				t.Errorf("%s 换到 %s：任务日志应写明启动目标和换到了哪个构建：%q", c.name, build, snap.Log)
			}
		}
	}
}

// 换构建只换核心，不动世界：备份页「当前世界：从某某备份还原」那一笔不清，内存里和 instance.json 里都还在。
func TestSwitchBuildKeepsWorldFrom(t *testing.T) {
	m, i := switchServer(t, mcsrc.CoreForge, "1.20.1", "47.4.20", nil)
	want := &WorldFrom{Backup: "2026-12-01_10-00-00.zip", At: "2026-12-01 10:05:00"}
	m.setWorldFrom(i, want)
	id, err := m.SwitchBuildAsync(i.Name, "47.4.29")
	if err != nil {
		t.Fatal(err)
	}
	if snap := waitSwitch(t, m, id); snap.Err != "" {
		t.Fatalf("任务应成功：%+v", snap)
	}
	saved, err := readSettings(i.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := i.WorldFromSnapshot(); got == nil || *got != *want || saved.WorldFrom == nil || *saved.WorldFrom != *want {
		t.Errorf("更换服务端构建不该清掉世界的来源：内存 %+v，instance.json %+v", got, saved.WorldFrom)
	}
}

// 以前装过 Forge、后来改成 NeoForge 的服务器（Forge 的文件夹都还在）换构建：先看当前核心自己的参数文件，不拿 Forge 的那几个比。
// 以前 Forge 的文件夹先找到：留着两个就报「不确定该用哪一个」，只留着一个就把它当成装出来的、说没有装出目标构建。
func TestSwitchBuildIgnoresOtherLoaderLeftovers(t *testing.T) {
	for _, olds := range [][]string{{"47.4.20"}, {"47.4.20", "47.4.29"}} {
		m, i := switchServer(t, mcsrc.CoreNeoForge, "1.20.2", "20.2.86", nil)
		for _, b := range olds {
			writeTree(t, i.Dir, fakeInstallerFiles(mcsrc.CoreForge, "1.20.1", b))
		}
		id, err := m.SwitchBuildAsync(i.Name, "20.2.93")
		if err != nil {
			t.Fatal(err)
		}
		if snap := waitSwitch(t, m, id); snap.Err != "" {
			t.Errorf("留着 Forge %v：换构建应成功：%s", olds, snap.Err)
			continue
		}
		if s, want := i.SettingsSnapshot(), fakeLaunchTarget(mcsrc.CoreNeoForge, "1.20.2", "20.2.93"); s.Build != "20.2.93" || s.LaunchTarget != want {
			t.Errorf("留着 Forge %v：应换成 20.2.93、启动 %s，实际 %s、%s", olds, want, s.Build, s.LaunchTarget)
		}
	}
}

// 已经中了这个毛病的服务器：记下的构建是 47.4.29，启动方式还指着 47.4.20，两个版本的文件夹都在。
// 再换一次构建（接口上可以直接再提交 47.4.29）就对上了。
func TestSwitchBuildRepairsStaleLaunchTarget(t *testing.T) {
	m, i := switchServer(t, mcsrc.CoreForge, "1.20.1", "47.4.20", nil)
	writeTree(t, i.Dir, fakeInstallerFiles(mcsrc.CoreForge, "1.20.1", "47.4.29"))
	i.Build = "47.4.29" // 启动方式还是 47.4.20 的
	id, err := m.SwitchBuildAsync(i.Name, "47.4.29")
	if err != nil {
		t.Fatal(err)
	}
	if snap := waitSwitch(t, m, id); snap.Err != "" {
		t.Fatalf("任务应成功：%+v", snap)
	}
	want := fakeLaunchTarget(mcsrc.CoreForge, "1.20.1", "47.4.29")
	if s := i.SettingsSnapshot(); s.Build != "47.4.29" || s.LaunchTarget != want {
		t.Errorf("再换一次以后启动方式应跟上记下的构建：%s、%s", s.Build, s.LaunchTarget)
	}
	if bat := mustRead(t, filepath.Join(i.Dir, launch.ScriptName(runtime.GOOS))); !strings.Contains(bat, launchFileInBat(want)) {
		t.Errorf("%s 应启动 47.4.29：%q", launch.ScriptName(runtime.GOOS), bat)
	}
}

// 安装器正常退出、却没有装出目标构建的启动文件：任务失败，记下的构建、启动方式和文件都不动。
// 不能拿文件夹里剩下的旧版本充数——那样界面上显示换好了，启动的还是旧的。
func TestSwitchBuildFailsWithoutNewLaunchFile(t *testing.T) {
	nothing := func(string) map[string]string { return nil }
	for _, c := range []struct {
		name    string
		extra   string // 文件夹里另外还留着的一个旧构建
		wantErr string
	}{
		{"只剩原来那一个", "", "没有装出构建 47.4.29 的启动文件"},
		{"留着两个旧的", "47.4.9", "没有找到构建 47.4.29 的启动文件"},
	} {
		m, i := switchServer(t, mcsrc.CoreForge, "1.20.1", "47.4.20", nothing)
		if c.extra != "" {
			writeTree(t, i.Dir, fakeInstallerFiles(mcsrc.CoreForge, "1.20.1", c.extra))
			writeTree(t, i.Dir, map[string]string{launch.ScriptName(runtime.GOOS): "old"})
		}
		before := treeOf(t, i.Dir)
		id, err := m.SwitchBuildAsync(i.Name, "47.4.29")
		if err != nil {
			t.Fatal(err)
		}
		snap := waitSwitch(t, m, id)
		if !strings.Contains(snap.Err, c.wantErr) || !strings.Contains(snap.Err, "构建没有更换") {
			t.Errorf("%s：任务应失败并说明构建没有更换：%q", c.name, snap.Err)
		}
		if s := i.SettingsSnapshot(); s.Build != "47.4.20" || s.LaunchTarget != fakeLaunchTarget(mcsrc.CoreForge, "1.20.1", "47.4.20") {
			t.Errorf("%s：记下的构建和启动方式不该动：%s、%s", c.name, s.Build, s.LaunchTarget)
		}
		if got := treeOf(t, i.Dir); !maps2Equal(got, before) {
			t.Errorf("%s：服务器文件夹不该动：%v", c.name, got)
		}
	}
}
