package inst

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/linkmode"
	"minedeck/internal/mcsrc"
)

// 名字和里面的文件都照 v3.3.0 真装出来的样子写死，不用产品代码里的常量：那边写错了，这里才看得出来。
const (
	libDirName = "{LIBRARY_DIR}"
	libDirJar  = "{LIBRARY_DIR}/net/minecraft/server/1.20.1/server-1.20.1.jar"
)

// libDirEnv 空的数据目录，返回默认存放位置。先把临时文件夹的符号链接解开：Mac 的临时文件夹在 /var 下面，
// /var 自己就是符号链接，照规矩「上级有链接」的一律不清。
func libDirEnv(t *testing.T) string {
	t.Helper()
	adoptEnv(t)
	base, err := filepath.EvalSymlinks(app.Base)
	if err != nil {
		t.Fatal(err)
	}
	app.Base = base
	app.ServersDir = filepath.Join(base, "servers")
	app.BackupsDir = filepath.Join(base, "backups")
	app.RuntimesDir = filepath.Join(base, "runtimes")
	return app.ServersDir
}

// libDirServer 在 dir 建一台 MineDeck 装的 Forge 服务器；extra 接在 instance.json 末尾（逗号开头），files 是另外放的文件。
func libDirServer(t *testing.T, dir, name, mc, extra string, files map[string]string) {
	t.Helper()
	args := "libraries/net/minecraftforge/forge/" + mc + "-47.4.29/win_args.txt"
	writeTree(t, dir, map[string]string{
		"instance.json": fmt.Sprintf(`{"name":%q,"core":"forge","mc":%q,"build":"47.4.29","javaMajor":17,"xmxMb":2048,"xmsMb":1024,`+
			`"launchTarget":"args:%s","policies":{},"createdAt":"2026-12-04T10:00:00+09:00"%s}`, name, mc, args, extra),
		args: forgeArgsBody(mc, "47.4.29"),
		"libraries/net/minecraft/server/" + mc + "/server-" + mc + ".jar": "安装器自己下的原版服务端",
		"run.bat":           "@echo off\r\n",
		"server.properties": "level-name=world\nserver-port=25570\n",
		"world/level.dat":   "world",
	})
	writeTree(t, dir, files)
}

// libDirTree dir 下面的全部条目：文件夹以斜杠结尾，链接只写它是链接、不进去，文件带内容。
// 和 treeOf 的区别是空文件夹、链接本身也算，删掉一个联接看得出来。
func libDirTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		switch {
		case linkmode.IsLink(d.Type()):
			out[rel] = "（链接）"
		case d.IsDir():
			out[rel+"/"] = ""
		default:
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			out[rel] = string(b)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// libDirUnchanged 核对 dir 和 before 一模一样。
func libDirUnchanged(t *testing.T, what, dir string, before map[string]string) {
	t.Helper()
	if got := libDirTree(t, dir); !maps2Equal(got, before) {
		t.Errorf("%s：不该动任何东西\n原来 %v\n现在 %v", what, before, got)
	}
}

// libDirCleaned 核对多余的文件夹没了，dir 里别的和 before 一模一样。
func libDirCleaned(t *testing.T, what, dir string, before map[string]string) {
	t.Helper()
	want := map[string]string{}
	for k, v := range before {
		if !strings.HasPrefix(k, libDirName+"/") {
			want[k] = v
		}
	}
	if len(want) == len(before) {
		t.Fatalf("%s：用例没摆好，本来就没有多余的文件夹", what)
	}
	if got := libDirTree(t, dir); !maps2Equal(got, want) {
		t.Errorf("%s：应只少了 %s，别的一样不动\n应是 %v\n现在 %v", what, libDirName, want, got)
	}
}

// libDirLink 在 link 建一个指到 target 的链接：Windows 上是目录联接（不用管理员权限），别的系统上是符号链接。
// 测试结束时只删链接本身。
func libDirLink(t *testing.T, link, target string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	} else if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		skipOrFailJunction(t, err, out)
	}
	t.Cleanup(func() { _ = os.Remove(link) })
}

// libDirLog 收下 fn 执行时的程序日志。
func libDirLog(fn func()) string {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(io.MultiWriter(old, &buf))
	defer log.SetOutput(old)
	fn()
	return buf.String()
}

// libDirKeptLog 没清掉时那一行日志里的字。
const libDirKeptLog = "多余的 {LIBRARY_DIR} 文件夹没有清理"

// 程序启动、加载服务器时把多余的文件夹清掉：只少了它，instance.json（带着「当前世界从哪份备份来」的也一样）、
// libraries、世界一个字节不变；做完占位放掉，控制台不多话。
func TestLibraryDirCleanedOnLoad(t *testing.T) {
	root := libDirEnv(t)
	jar := map[string]string{libDirJar: "多余的一份"}
	cases := []struct {
		name, mc, extra string
		files           map[string]string
		empty           string // 另外建的空文件夹
	}{
		{name: "v3.3.0 建的 1.20.1", mc: "1.20.1", files: jar},
		{name: "新版 Forge 的文件名带 bundled", mc: "1.21.11", files: map[string]string{"{LIBRARY_DIR}/net/minecraft/server/1.21.11/server-1.21.11-bundled.jar": "多余的一份"}},
		{name: "还原过备份的", mc: "1.20.1", extra: `,"worldFrom":{"backup":"a.zip","at":"2026-12-05 10:00:00"}`, files: jar},
		{name: "上次删到一半，只剩空文件夹", mc: "1.20.1", empty: "{LIBRARY_DIR}/net/minecraft/server/1.20.1"},
		{name: "上次删到一半，只剩最外层", mc: "1.20.1", empty: "{LIBRARY_DIR}"},
		{name: "重新安装过核心的接管服务器", mc: "1.20.1", extra: `,"adopted":true,"coreForeign":false`, files: jar},
	}
	before := map[string]map[string]string{}
	for k, c := range cases {
		dir := filepath.Join(root, fmt.Sprintf("srv-%d", k))
		libDirServer(t, dir, c.name, c.mc, c.extra, c.files)
		if c.empty != "" {
			if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(c.empty)), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		before[c.name] = libDirTree(t, dir)
	}
	var m *Manager
	out := libDirLog(func() { m = loadManager(t) })
	for k, c := range cases {
		libDirCleaned(t, c.name, filepath.Join(root, fmt.Sprintf("srv-%d", k)), before[c.name])
		if !strings.Contains(out, "「"+c.name+"」里多余的 {LIBRARY_DIR} 文件夹已清理") {
			t.Errorf("%s：清掉了应记一行日志：%s", c.name, out)
		}
		i, err := m.Get(c.name)
		if err != nil {
			t.Fatal(err)
		}
		if why := m.WorldBusy(c.name); why != "" {
			t.Errorf("%s：清完应放掉占位：%s", c.name, why)
		}
		if len(i.Console.Lines()) != 0 {
			t.Errorf("%s：控制台不该多出话来：%v", c.name, i.Console.Lines())
		}
	}
	// 再启动一次没有东西可清，也不再说话
	if out := libDirLog(func() { loadManager(t) }); strings.Contains(out, libDirName) {
		t.Errorf("已经清掉的，再启动不该再记日志：%s", out)
	}
}

// 只认这个字面名字、只看服务器文件夹这一层：名字差一点的、在子文件夹里的、只差大小写的，里面的东西一样也不动。
func TestLibraryDirLookalikesKept(t *testing.T) {
	root := libDirEnv(t)
	const inner = "/net/minecraft/server/1.20.1/server-1.20.1.jar"
	dir := filepath.Join(root, "lookalikes")
	files := map[string]string{libDirJar: "多余的一份"}
	for _, d := range []string{"LIBRARY_DIR", "{LIBRARY_DIR", "LIBRARY_DIR}", "{LIBRARY_DIR}1", "{LIBRARY_DIR} - 副本", "{LIBRARY_DIRS}", "{ROOT}",
		"mods/{LIBRARY_DIR}", "world/{LIBRARY_DIR}", "libraries/{LIBRARY_DIR}"} {
		files[d+inner] = "用户的"
	}
	libDirServer(t, dir, "名字差一点", "1.20.1", "", files)
	before := libDirTree(t, dir)

	// 只差大小写的各放一台：Windows、Mac 上同一个文件夹里放不下两个只差大小写的名字
	cased := map[string]map[string]string{}
	for k, d := range []string{"{library_dir}", "{Library_Dir}", "{LIBRARY_dir}"} {
		sub := filepath.Join(root, fmt.Sprintf("case-%d", k))
		libDirServer(t, sub, "大小写"+d, "1.20.1", "", map[string]string{d + inner: "用户的"})
		cased[sub] = libDirTree(t, sub)
	}

	loadManager(t)
	libDirCleaned(t, "名字差一点的都留着", dir, before)
	for sub, was := range cased {
		libDirUnchanged(t, "只差大小写", sub, was)
	}
}

// 里面有不是 MineDeck 放进去的东西就整个留着，连那份多余的原版服务端也不删，记一行日志；服务器照常加载。
func TestLibraryDirWithOtherContentKept(t *testing.T) {
	root := libDirEnv(t)
	const at = "{LIBRARY_DIR}/net/minecraft/server/1.20.1/"
	cases := []struct {
		name  string
		files map[string]string
		empty string // 另外建的空文件夹
	}{
		{name: "旁边放了别的文件", files: map[string]string{libDirJar: "多余的一份", at + "我的存档.zip": "用户的"}},
		{name: "旁边留了一份带编号的副本", files: map[string]string{libDirJar: "多余的一份", at + "server-1.20.1 (2).jar": "用户的"}},
		{name: "旁边留了别的服务端", files: map[string]string{libDirJar: "多余的一份", at + "server-backup.jar": "用户的"}},
		{name: "文件名的版本对不上", files: map[string]string{at + "server-1.19.2.jar": "用户的"}},
		{name: "是别的版本的", files: map[string]string{"{LIBRARY_DIR}/net/minecraft/server/1.19.2/server-1.19.2.jar": "用户的"}},
		{name: "jar 放得更深一层", files: map[string]string{at + "old/server-1.20.1.jar": "用户的"}},
		{name: "另有别的依赖库", files: map[string]string{libDirJar: "多余的一份", "{LIBRARY_DIR}/com/example/a/1.0/a-1.0.jar": "用户的"}},
		{name: "最外层放了文件", files: map[string]string{libDirJar: "多余的一份", "{LIBRARY_DIR}/说明.txt": "用户的"}},
		{name: "多了一个空文件夹", files: map[string]string{libDirJar: "多余的一份"}, empty: "{LIBRARY_DIR}/net/我的"},
		{name: "同名的是一个文件", files: map[string]string{"{LIBRARY_DIR}": "用户的"}},
	}
	before := map[string]map[string]string{}
	for k, c := range cases {
		dir := filepath.Join(root, fmt.Sprintf("srv-%d", k))
		libDirServer(t, dir, c.name, "1.20.1", "", c.files)
		if c.empty != "" {
			if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(c.empty)), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		before[c.name] = libDirTree(t, dir)
	}
	var m *Manager
	out := libDirLog(func() { m = loadManager(t) })
	for k, c := range cases {
		libDirUnchanged(t, c.name, filepath.Join(root, fmt.Sprintf("srv-%d", k)), before[c.name])
		if strings.Count(out, "「"+c.name+"」里"+libDirKeptLog) != 1 {
			t.Errorf("%s：没清掉应记一行日志：%s", c.name, out)
		}
	}
	if n := len(m.List()); n != len(cases) {
		t.Errorf("没清掉不该影响加载：%d 台", n)
	}
}

// 只清核心是 MineDeck 装的 Forge 服务器：接管来的、用包里核心的，和别的核心，里面有同样的文件夹也不碰。
func TestLibraryDirOnlyForgeInstalledByMineDeck(t *testing.T) {
	root := libDirEnv(t)
	cases := []struct{ name, extra, core string }{
		{"原地接管的", `,"adopted":true`, "forge"},
		{"用包里核心的", `,"coreForeign":true`, "forge"},
		{"NeoForge", "", "neoforge"},
		{"其他核心", "", "other"},
	}
	before := map[string]map[string]string{}
	for k, c := range cases {
		dir := filepath.Join(root, fmt.Sprintf("srv-%d", k))
		libDirServer(t, dir, c.name, "1.20.1", c.extra, map[string]string{libDirJar: "用户的"})
		p := filepath.Join(dir, "instance.json")
		s := strings.Replace(mustRead(t, p), `"core":"forge"`, `"core":"`+c.core+`"`, 1)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		before[c.name] = libDirTree(t, dir)
	}
	loadManager(t)
	for k, c := range cases {
		libDirUnchanged(t, c.name, filepath.Join(root, fmt.Sprintf("srv-%d", k)), before[c.name])
	}
}

// 服务器开着，或者正在重新安装核心、更换构建、打包、修改文件时不清，记一行日志；都结束以后照常清掉。
func TestLibraryDirKeptWhileServerBusy(t *testing.T) {
	root := libDirEnv(t)
	dir := filepath.Join(root, "busy")
	libDirServer(t, dir, "忙着", "1.20.1", "", nil)
	m := loadManager(t)
	i, err := m.Get("忙着")
	if err != nil {
		t.Fatal(err)
	}
	writeTree(t, dir, map[string]string{libDirJar: "多余的一份"}) // 加载以后才放进来：加载时那一遍清不到它
	before := libDirTree(t, dir)
	state := func(s string) func() {
		i.procMu.Lock()
		i.state = s
		i.procMu.Unlock()
		return func() {
			i.procMu.Lock()
			i.state = "stopped"
			i.procMu.Unlock()
		}
	}
	hold := func(why string) func() {
		release, err := m.BeginWorldChangeInstance(i, why)
		if err != nil {
			t.Fatal(err)
		}
		return release
	}
	cases := []struct {
		name  string
		begin func() (end func())
	}{
		{"启动中", func() func() { return state("starting") }},
		{"运行中", func() func() { return state("running") }},
		{"停止中", func() func() { return state("stopping") }},
		{"双击 run.bat 开着的：MineDeck 当它停着，它的端口有程序在听", func() func() {
			return SetPortProbesForTest(map[int]string{25570: "java.exe"}, nil)
		}},
		{"正在重新安装核心", func() func() { return hold(reinstallHold) }},
		{"正在更换服务端构建", func() func() { return hold("更换服务端构建") }},
		{"正在打包交接包", func() func() {
			release, ok := m.BeginPackingInstance(i)
			if !ok {
				t.Fatal("占不上打包的位")
			}
			return release
		}},
		{"正在修改文件", func() func() {
			release, err := m.UseFilesInstance(i)
			if err != nil {
				t.Fatal(err)
			}
			return release
		}},
	}
	for _, c := range cases {
		end := c.begin()
		out := libDirLog(m.cleanLibraryDirs)
		end()
		libDirUnchanged(t, c.name, dir, before)
		if strings.Count(out, libDirKeptLog) != 1 {
			t.Errorf("%s：没清应记一行日志：%q", c.name, out)
		}
		if why := m.WorldBusy("忙着"); why != "" {
			t.Errorf("%s：没清也应放掉占位：%s", c.name, why)
		}
	}
	defer SetPortProbesForTest(map[int]string{25571: "java.exe"}, nil)() // 别的端口有人用不碍事
	m.cleanLibraryDirs()
	libDirCleaned(t, "都结束以后", dir, before)
}

// 多余的文件夹里的文件被别的程序占着：不算错，服务器照常加载、没有留下占位，记一行日志；放开以后下次启动清掉。
func TestLibraryDirInUseDoesNotBlockLoad(t *testing.T) {
	root := libDirEnv(t)
	dir := filepath.Join(root, "locked")
	libDirServer(t, dir, "被占用", "1.20.1", "", map[string]string{libDirJar: "多余的一份"})
	before := libDirTree(t, dir)
	unlock := lockExclusive(t, filepath.Join(dir, filepath.FromSlash(libDirJar)))
	defer unlock()
	var m *Manager
	out := libDirLog(func() { m = loadManager(t) })
	if _, err := m.Get("被占用"); err != nil {
		t.Errorf("删不掉不该影响加载：%v", err)
	}
	if why := m.WorldBusy("被占用"); why != "" {
		t.Errorf("删不掉也应放掉占位，不然开不了服：%s", why)
	}
	if strings.Count(out, libDirKeptLog) != 1 {
		t.Errorf("删不掉应记一行日志：%q", out)
	}
	unlock()
	libDirUnchanged(t, "被占用", dir, before)
	loadManager(t)
	libDirCleaned(t, "放开以后", dir, before)
}

// 有没有这个文件夹都查不出来（没有权限、网络盘出错）时也记一行日志，不当成没有。这里用一个哪个系统都查不了的路径代替。
func TestLibraryDirUnknownIsLogged(t *testing.T) {
	libDirEnv(t)
	m := loadManager(t)
	i := &Instance{Settings: Settings{Name: "查不了", Core: mcsrc.CoreForge, MC: "1.20.1"}, Dir: filepath.Join(app.ServersDir, "a\x00b"), Console: newConsole()}
	m.mu.Lock()
	m.insts[i.Name] = i
	m.mu.Unlock()
	if out := libDirLog(m.cleanLibraryDirs); strings.Count(out, libDirKeptLog) != 1 {
		t.Errorf("查不出来应记一行日志：%q", out)
	}
}

// 不跟着目录联接（别的系统上是符号链接）走：文件夹自己是联接、它的上级是联接、它里面有联接，都一样不动，
// 联接本身也还在。只看「联接那头的东西还在」不够：os.RemoveAll 本来就只删联接本身，不会删到那头去。
func TestLibraryDirLinksKept(t *testing.T) {
	outside := func(t *testing.T) string {
		dir := filepath.Join(app.Base, "外面")
		writeTree(t, dir, map[string]string{"net/minecraft/server/1.20.1/server-1.20.1.jar": "外面的原版服务端"})
		return dir
	}
	t.Run("它自己是联接", func(t *testing.T) {
		root := libDirEnv(t)
		dir, out := filepath.Join(root, "srv"), outside(t)
		libDirServer(t, dir, "自己是联接", "1.20.1", "", nil)
		libDirLink(t, filepath.Join(dir, libDirName), out)
		before, there := libDirTree(t, dir), libDirTree(t, out)
		loadManager(t)
		libDirUnchanged(t, "服务器文件夹", dir, before)
		libDirUnchanged(t, "联接那头", out, there)
	})
	t.Run("里面有联接", func(t *testing.T) {
		// 前三处是 MineDeck 自己的文件夹、文件该在的位置，光看名字分不出来
		for _, at := range []string{"net", "net/minecraft/server/1.20.1", "net/minecraft/server/1.20.1/server-1.20.1.jar", "net/minecraft/server/1.20.1/more"} {
			t.Run(strings.ReplaceAll(at, "/", "_"), func(t *testing.T) {
				root := libDirEnv(t)
				dir, out := filepath.Join(root, "srv"), outside(t)
				libDirServer(t, dir, "里面有联接", "1.20.1", "", nil)
				if strings.HasSuffix(at, "/more") {
					writeTree(t, dir, map[string]string{libDirJar: "多余的一份"})
				}
				libDirLink(t, filepath.Join(dir, libDirName, filepath.FromSlash(at)), out)
				before, there := libDirTree(t, dir), libDirTree(t, out)
				loadManager(t)
				libDirUnchanged(t, "服务器文件夹", dir, before)
				libDirUnchanged(t, "联接那头", out, there)
			})
		}
	})
	t.Run("服务器文件夹是经联接登记的", func(t *testing.T) {
		libDirEnv(t)
		real, link := filepath.Join(app.Base, "别处", "srv"), filepath.Join(app.Base, "link")
		libDirServer(t, real, "经联接登记", "1.20.1", "", map[string]string{libDirJar: "多余的一份"})
		libDirLink(t, link, real)
		app.RememberInstanceDir(link)
		before := libDirTree(t, real)
		m := loadManager(t)
		if i, err := m.Get("经联接登记"); err != nil || i.Dir != link {
			t.Fatalf("用例没摆好，这台应经联接加载：%v", err)
		}
		libDirUnchanged(t, "服务器文件夹", real, before)
	})
	t.Run("存放位置的上一级是联接", func(t *testing.T) {
		libDirEnv(t)
		real, link := filepath.Join(app.Base, "别处"), filepath.Join(app.Base, "link")
		libDirServer(t, filepath.Join(real, "servers", "srv"), "上级是联接", "1.20.1", "", map[string]string{libDirJar: "多余的一份"})
		libDirLink(t, link, real)
		app.RememberRoot(filepath.Join(link, "servers"))
		before := libDirTree(t, real)
		m := loadManager(t)
		if i, err := m.Get("上级是联接"); err != nil || i.Dir != filepath.Join(link, "servers", "srv") {
			t.Fatalf("用例没摆好，这台应经联接下面的存放位置加载：%v", err)
		}
		libDirUnchanged(t, "服务器文件夹", real, before)
	})
}

// 第一次打开、还没同意协议时不动盘上的东西；同意以后再启动才清。
func TestLibraryDirKeptBeforeTerms(t *testing.T) {
	root := libDirEnv(t)
	dir := filepath.Join(root, "srv")
	libDirServer(t, dir, "还没同意协议", "1.20.1", "", map[string]string{libDirJar: "多余的一份"})
	before := libDirTree(t, dir)
	app.SetStorageReady(false)
	t.Cleanup(func() { app.SetStorageReady(true) })
	loadManager(t)
	libDirUnchanged(t, "还没同意协议", dir, before)
	app.SetStorageReady(true)
	loadManager(t)
	libDirCleaned(t, "同意以后", dir, before)
}

// 类型位里只有 ModeDir 的才算普通文件夹：云同步的真文件夹（ModeDir|ModeIrregular）在测试里造不出来，直接测判断。
func TestPlainDirMode(t *testing.T) {
	for _, c := range []struct {
		name string
		mode fs.FileMode
		want bool
	}{
		{"普通文件夹", fs.ModeDir | 0o755, true},
		{"云同步的真文件夹", fs.ModeDir | fs.ModeIrregular | 0o755, false},
		{"目录联接", fs.ModeIrregular | 0o644, false},
		{"符号链接", fs.ModeSymlink | 0o777, false},
		{"普通文件", 0o644, false},
	} {
		if got := plainDirMode(c.mode); got != c.want {
			t.Errorf("%s：%v，应是 %v", c.name, got, c.want)
		}
	}
}
