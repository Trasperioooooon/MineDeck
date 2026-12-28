package inst

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/dl"
	"minedeck/internal/launch"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
)

// 整合包的覆盖目录（v3.1.0 正式版前检查 C-2e）：名字在 Windows 上写不出原样的不采用（带扩展名的设备名、结尾是点或空格的）；
// 只差大小写的两个文件在 Windows 上是同一个，照旧以后写的为准，但都记下来给日志：后一层（server-overrides）本来就要盖掉
// 前一层（overrides），跨层只差大小写时也该它说了算。写法一模一样的不算重名。
func TestOverrideSinkNamesAndCaseDuplicates(t *testing.T) {
	z := zipOrdered(t, [][2]string{
		{"overrides/config/A.toml", "a1"},
		{"overrides/config/a.toml", "a2"},
		{"overrides/config/b.toml", "b1"},
		{"overrides/instance.json", "{}"},
		{"overrides/config/CON.txt", "x"},
		{"overrides/config/trail.toml.", "x"},
		{"server-overrides/config/b.toml", "b2"},
		{"server-overrides/config/A.TOML", "a3"},
	})
	dir := t.TempDir()
	sink := newOverrideSink(dir)
	if err := modpack.ExtractOverrides(&modpack.Pack{ZipPath: z, OverrideDirs: []string{"overrides", "server-overrides"}}, dir, sink.write); err != nil {
		t.Fatal(err)
	}
	if got := dirNames(t, filepath.Join(dir, "config")); !slices.Equal(got, []string{"A.toml", "b.toml"}) {
		t.Errorf("config 里应是 A.toml 和 b.toml：%q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "config", "A.toml")); string(b) != "a3" {
		t.Errorf("只差大小写的以后写的为准，跨层时 server-overrides 说了算：%q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "config", "b.toml")); string(b) != "b2" {
		t.Errorf("后一层覆盖目录里写法一样的应盖掉前一层：%q", b)
	}
	if want := []string{"instance.json", "config/CON.txt", "config/trail.toml."}; !slices.Equal(sink.notTaken, want) {
		t.Errorf("没采用的：%q，应为 %q", sink.notTaken, want)
	}
	if want := []string{"config/a.toml", "config/A.TOML"}; !slices.Equal(sink.dups, want) {
		t.Errorf("只差大小写的：%q，应为 %q", sink.dups, want)
	}
}

// 整合包清单里落点只差大小写的（一模一样的也算）只下载第一条：Windows 上是同一个文件，并发下载会同时写它。
func TestDedupeDownloads(t *testing.T) {
	kept, dups := dedupeDownloads([]modpack.File{
		{Path: "mods/A.jar"}, {Path: "mods/b.jar"}, {Path: "mods/a.jar"}, {Path: "MODS/B.JAR"}, {Path: "mods/b.jar"},
		{Path: "mods/sub/../c.jar"}, {Path: "mods/c.jar"},
	})
	var paths []string
	for _, f := range kept {
		paths = append(paths, f.Path)
	}
	if want := []string{"mods/A.jar", "mods/b.jar", "mods/sub/../c.jar"}; !slices.Equal(paths, want) {
		t.Errorf("留下的：%q，应为 %q", paths, want)
	}
	if want := []string{"mods/a.jar", "MODS/B.JAR", "mods/b.jar", "mods/c.jar"}; !slices.Equal(dups, want) {
		t.Errorf("没下载的：%q，应为 %q", dups, want)
	}
}

// 导入整合包：只差大小写的落点导入前就找出来，写进任务结果（A13、A47）——清单里下载的之间留前面那个，下载的和覆盖文件夹里的
// 以覆盖文件夹为准，覆盖文件夹里的之间后写的为准；导入时没装进来的文件也写进任务结果（A46），原版服导入完也看得到。
func TestModpackImportListsCaseConflictsAndSkipped(t *testing.T) {
	m, root := importEnv(t)
	req := CreateReq{Name: "大小写", Core: mcsrc.CoreVanilla, MC: "1.20.1", EULA: true, Root: root}
	dir, err := m.validateCreate(&req)
	if err != nil {
		t.Fatal(err)
	}
	defer m.releaseCreating(req.Name)
	defer m.releaseCreating(dirKey(dir))
	writeTree(t, dir, map[string]string{"server.jar": "core"})
	data := []byte("下载的内容")
	old := modpackHTTP
	modpackHTTP = func() *http.Client { return dl.GuardedClientWithTransport(fakeTransport{content: data}) }
	t.Cleanup(func() { modpackHTTP = old })
	dlFile := func(p string) modpack.File {
		return modpack.File{Path: p, SHA1: sha1Of(t, data), URLs: []string{"https://93.184.216.34/" + path.Base(p)}, Size: int64(len(data))}
	}
	pack := &modpack.Pack{
		Format: modpack.FormatMrpack, Name: "大小写包",
		Files:      []modpack.File{dlFile("mods/A.jar"), dlFile("config/X.toml"), dlFile("mods/a.jar"), dlFile("instance.json")},
		Pending:    []modpack.PendingFile{{Path: "gameai.json", Reason: modpack.ReasonNoHash}},
		ClientOnly: []string{"resourcepacks/光影.zip"},
		ZipPath: zipOrdered(t, [][2]string{
			{"overrides/CONFIG/x.toml", "覆盖的"},
			{"overrides/config/b.txt", "b1"},
			{"overrides/run.bat", "evil"},
			{"overrides/config/CON.txt", "x"},
			{"server-overrides/config/B.txt", "b2"},
		}),
		OverrideDirs: []string{"overrides", "server-overrides"},
	}
	i := &Instance{Settings: Settings{Name: req.Name, Core: req.Core, MC: req.MC, JavaPath: testJava17, JavaMajor: 17, LaunchTarget: "jar:server.jar", CreatedAt: time.Now()}, Dir: dir, Console: newConsole()}
	task, ctx := m.Tasks.New("导入", append(append([]string{}, createSteps...), "下载", "覆盖"))
	if err := m.completeCreate(ctx, task, i, func(i *Instance) error { return m.applyModpack(ctx, task, pack, req, i, "") }); err != nil {
		t.Fatalf("%v\n%s", err, strings.Join(task.Snapshot().Log, "\n"))
	}

	if got := []string{caseSystemFor("windows"), caseSystemFor("darwin")}; got[0] != "Windows" || got[1] != "Mac" {
		t.Errorf("只差大小写的说法提到的系统：%v", got)
	}
	w := warningOf(task, "import-case")
	if w != nil && !strings.HasPrefix(w.Note, caseSystem+" 上文件名不分大小写") {
		t.Errorf("说明应提到本机的系统：%q", w.Note)
	}
	if w == nil || w.Title != "3 组文件名只差大小写" {
		t.Fatalf("只差大小写的应写进结果：%+v", w)
	}
	for k, want := range []string{
		"mods/A.jar、mods/a.jar：留下的是「mods/A.jar」（清单里重名的只下载前面那个）",
		"config/X.toml、CONFIG/x.toml：留下的是「CONFIG/x.toml」（覆盖文件夹里的盖掉清单里下载的）",
		"config/b.txt、config/B.txt：留下的是「config/B.txt」（覆盖文件夹里后写的盖掉先写的）",
	} {
		if w.Items[k].Name != want {
			t.Errorf("第 %d 组：%q，应为 %q", k+1, w.Items[k].Name, want)
		}
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		if b := mustRead(t, filepath.Join(dir, "config", "X.toml")); b != "覆盖的" {
			t.Errorf("留下的内容应和结果里说的一样，是覆盖文件夹里那份：%q", b)
		}
		if runtime.GOOS == "linux" {
			if _, err := os.Stat(filepath.Join(dir, "CONFIG")); !os.IsNotExist(err) {
				t.Errorf("Linux 上覆盖目录应沿用已下载文件的目录大小写，不另留 CONFIG 目录：%v", err)
			}
		}
	}

	s := warningOf(task, "import-skipped")
	if s == nil || s.Title != "5 个文件没有装进来" {
		t.Fatalf("没装进来的应写进结果：%+v", s)
	}
	var got []string
	for _, it := range s.Items {
		got = append(got, it.Name)
	}
	for _, want := range []string{
		"resourcepacks/光影.zip（整合包清单里写明只给客户端用）",
		"instance.json（是 MineDeck 自己的文件，由 MineDeck 生成）",
		"run.bat（是 MineDeck 自己的文件，由 MineDeck 生成）",
		"config/CON.txt（名字在 Windows 上写不出来）",
		"gameai.json（是 MineDeck 自己的文件，由 MineDeck 生成）",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("没装进来的里面应有 %q：%q", want, got)
		}
	}
}

// 导入现成服务端：名字在 Windows 上写不出来的、和前面只差大小写的，也写进任务结果（A46、A47）。
func TestServerImportListsSkippedAndCaseConflicts(t *testing.T) {
	m, _ := importEnv(t)
	pack, err := modpack.Parse(zipOrdered(t, [][2]string{
		{"paper-1.20.1-100.jar", paperJarBytes(t)},
		{"eula.txt", "eula=true\n"},
		{"config/Dup.toml", "first"},
		{"config/dup.toml", "second"},
		{"config/CON.txt", "x"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	tk, _ := m.Tasks.New("导入服务端", serverImportSteps)
	if err := m.runServerImport(context.Background(), tk, pack, CreateReq{Name: "跳过的", XmxMB: 2048, Port: 25579, EULA: true}, filepath.Join(app.ServersDir, "skipped")); err != nil {
		t.Fatalf("导入失败：%v", err)
	}
	if w := warningOf(tk, "import-case"); w == nil || len(w.Items) != 1 || w.Items[0].Name != "config/Dup.toml、config/dup.toml：留下的是「config/Dup.toml」（压缩包里只差大小写的只解压前面那个）" {
		t.Fatalf("只差大小写的应写进结果：%+v", w)
	}
	if w := warningOf(tk, "import-skipped"); w == nil || len(w.Items) != 1 || w.Items[0].Name != "config/CON.txt（名字在 Windows 上写不出来）" {
		t.Fatalf("名字写不出来的应写进结果：%+v", w)
	}
}

// 现成服务端里写不出名字的、只差大小写的比告警能列的多：标题和日志写一共几个，列表只列前面一部分（A46、A47）。
func TestServerImportCountsAllSkippedAndCaseConflicts(t *testing.T) {
	m, _ := importEnv(t)
	entries := [][2]string{{"paper-1.20.1-100.jar", paperJarBytes(t)}, {"eula.txt", "eula=true\n"}}
	for k := 0; k < maxWarnItems+10; k++ {
		entries = append(entries, [2]string{fmt.Sprintf("config/CON.%02d.txt", k), "x"})
	}
	for k := 0; k < maxWarnItems+5; k++ {
		entries = append(entries, [2]string{fmt.Sprintf("data/f%02d.txt", k), "a"}, [2]string{fmt.Sprintf("data/F%02d.txt", k), "b"})
	}
	pack, err := modpack.Parse(zipOrdered(t, entries))
	if err != nil {
		t.Fatal(err)
	}
	tk, _ := m.Tasks.New("导入服务端", serverImportSteps)
	if err := m.runServerImport(context.Background(), tk, pack, CreateReq{Name: "好多", XmxMB: 2048, Port: 25581, EULA: true}, filepath.Join(app.ServersDir, "many")); err != nil {
		t.Fatalf("导入失败：%v", err)
	}
	for kind, want := range map[string]struct {
		title string
		total int
	}{"import-skipped": {fmt.Sprintf("%d 个文件没有装进来", maxWarnItems+10), maxWarnItems + 10}, "import-case": {fmt.Sprintf("%d 组文件名只差大小写", maxWarnItems+5), maxWarnItems + 5}} {
		w := warningOf(tk, kind)
		if w == nil || w.Title != want.title || len(w.Items) != maxWarnItems+1 || !strings.Contains(w.Items[maxWarnItems].Name, fmt.Sprintf("一共 %d", want.total)) {
			t.Errorf("%s：标题写一共几个、只列前 %d 项：%+v", kind, maxWarnItems, w)
		}
	}
	log := strings.Join(tk.Snapshot().Log, "\n")
	if !strings.Contains(log, fmt.Sprintf("…等 %d 个", maxWarnItems+10)) || !strings.Contains(log, fmt.Sprintf("…等 %d 个", maxWarnItems+5)) {
		t.Fatalf("日志里也写一共几个：%s", log)
	}
}

// 导入整合包在收尾时失败：只差大小写的、没装进来的这两条结果不留在任务上，失败了就没有这台服务器（同导入现成服务端）。
func TestModpackImportFailureDropsResultWarnings(t *testing.T) {
	stubWaterfallDownloads(t)
	m, _ := importEnv(t)
	pack := testPendingPack(t)
	pack.ZipPath = zipOrdered(t, [][2]string{{"overrides/config/a.txt", "hi"}, {"overrides/config/A.txt", "HI"}})
	pack.ClientOnly = []string{"resourcepacks/光影.zip"}
	old := atomicfile.Hook
	t.Cleanup(func() { atomicfile.Hook = old })
	atomicfile.Hook = func(p string) {
		if filepath.Base(p) == PendingReportFile { // 写没装上的文件的清单的时候：让收尾写启动脚本失败
			_ = os.Mkdir(filepath.Join(filepath.Dir(p), launch.ScriptName(runtime.GOOS)), 0o755)
		}
	}
	id, err := m.ImportModpackAsync(pack, CreateReq{Name: "整合包收尾失败"}, "")
	if err != nil {
		t.Fatal(err)
	}
	sn := waitTask(t, m, id)
	if sn.Err == "" || !strings.Contains(strings.Join(sn.Log, "\n"), "只差大小写") {
		t.Fatalf("应走到写这些结果的地方、随后失败：%+v", sn)
	}
	for _, w := range sn.Warnings {
		if w.Kind == "import-case" || w.Kind == "import-skipped" {
			t.Fatalf("失败以后不该留着这条结果：%+v", w)
		}
	}
}

// 覆盖目录里有跨目录大小写不同的写入（先 config/sub1/a.txt 再 CONFIG/sub2/b.txt）：
// Linux 上同样沿用先落盘的目录大小写写进同一套目录树，并保持与 Windows/Mac 一致的合并结果。
func TestOverrideSinkMergesParentDirCaseAcrossWrites(t *testing.T) {
	z := zipOrdered(t, [][2]string{
		{"overrides/config/sub1/a.txt", "a1"},
		{"server-overrides/CONFIG/sub2/b.txt", "b1"},
		{"server-overrides/CONFIG/sub1/A.TXT", "a2"},
	})
	dir := t.TempDir()
	sink := newOverrideSink(dir)
	if err := modpack.ExtractOverrides(&modpack.Pack{ZipPath: z, OverrideDirs: []string{"overrides", "server-overrides"}}, dir, sink.write); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, filepath.Join(dir, "config", "sub1", "a.txt")); got != "a2" {
		t.Errorf("跨层只差大小写应以后写的为准：%q", got)
	}
	if got := mustRead(t, filepath.Join(dir, "config", "sub2", "b.txt")); got != "b1" {
		t.Errorf("跨层同目录大小写不同的另一个文件应落入 config/sub2：%q", got)
	}
	if runtime.GOOS == "linux" {
		if ents := dirNames(t, dir); !slices.Equal(ents, []string{"config"}) {
			t.Errorf("Linux 上不应额外生成 CONFIG 目录：%q", ents)
		}
		if ents := dirNames(t, filepath.Join(dir, "config", "sub1")); !slices.Equal(ents, []string{"a.txt"}) {
			t.Errorf("Linux 上 sub1 里只应留下一份 a.txt：%q", ents)
		}
	}
}

// resolveCaseTarget 与 overrideSink 在大小写模糊匹配时绝不能拐进符号链接或目录联接导致越界覆写外部文件
// （覆盖中间目录段、嵌套子目录段、末段文件、悬空末段链接以及根目录本身为链接）。
func TestOverrideSinkAndResolveCaseTargetSymlinkSafety(t *testing.T) {
	if runtime.GOOS == "windows" {
		outside := t.TempDir()
		writeTree(t, outside, map[string]string{"Config/X.toml": "outside"})
		linkRoot := filepath.Join(t.TempDir(), "root-link")
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", linkRoot, outside).CombinedOutput(); err != nil {
			skipOrFailJunction(t, err, out)
		}
		t.Cleanup(func() { _ = os.Remove(linkRoot) })
		if got := resolveCaseTarget(linkRoot, "config/x.toml"); got != "config/x.toml" {
			t.Errorf("根目录为目录联接时不应沿外部目录折算大小写：got %q", got)
		}
		if got := resolveCaseTarget(linkRoot+string(os.PathSeparator), "config/x.toml"); got != "config/x.toml" {
			t.Errorf("根目录带尾斜杠为目录联接时不应沿外部目录折算大小写：got %q", got)
		}

		dir := t.TempDir()
		cfgLink := filepath.Join(dir, "Config")
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", cfgLink, outside).CombinedOutput(); err != nil {
			skipOrFailJunction(t, err, out)
		}
		t.Cleanup(func() { _ = os.Remove(cfgLink) })
		if got := resolveCaseTarget(dir, "config/escaped.toml"); got != "config/escaped.toml" {
			t.Errorf("中间目录为目录联接时不应折算到联接名：got %q", got)
		}
		return
	}

	t.Run("intermediate_dir_case_symlink", func(t *testing.T) {
		outside := t.TempDir()
		dir := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(dir, "Config")); err != nil {
			t.Fatal(err)
		}
		if got := resolveCaseTarget(dir, "config/escaped.toml"); got != "config/escaped.toml" {
			t.Fatalf("中间目录为异大小写符号链接时不应折算到 Config：got %q", got)
		}
		if runtime.GOOS == "linux" {
			if err := newOverrideSink(dir).write("config/escaped.toml", strings.NewReader("payload")); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(filepath.Join(outside, "escaped.toml")); !os.IsNotExist(err) {
				t.Fatalf("绝不能顺着异大小写符号链接 Config 写进外部目录：%v", err)
			}
			if got := mustRead(t, filepath.Join(dir, "config", "escaped.toml")); got != "payload" {
				t.Fatalf("应写入实例内真实目录 config/escaped.toml：%q", got)
			}
		}
	})

	t.Run("nested_intermediate_case_symlink", func(t *testing.T) {
		outside := t.TempDir()
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "Config"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dir, "Config", "Sub")); err != nil {
			t.Fatal(err)
		}
		got := resolveCaseTarget(dir, "config/sub/escaped.toml")
		if strings.Contains(got, "/Sub/") {
			t.Fatalf("嵌套中间目录为异大小写符号链接时不应折算到 Sub：got %q", got)
		}
		if runtime.GOOS == "linux" {
			if got != "Config/sub/escaped.toml" {
				t.Fatalf("外层真实目录应折算为 Config、内层符号链接应保持原段 sub：got %q", got)
			}
			if err := newOverrideSink(dir).write("config/sub/escaped.toml", strings.NewReader("nested")); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(filepath.Join(outside, "escaped.toml")); !os.IsNotExist(err) {
				t.Fatalf("绝不能顺着嵌套符号链接 Config/Sub 写进外部目录：%v", err)
			}
			if b := mustRead(t, filepath.Join(dir, "Config", "sub", "escaped.toml")); b != "nested" {
				t.Fatalf("应写入真实子目录 Config/sub/escaped.toml：%q", b)
			}
		}
	})

	t.Run("leaf_file_case_symlink", func(t *testing.T) {
		outside := t.TempDir()
		secret := filepath.Join(outside, "secret.toml")
		if err := os.WriteFile(secret, []byte("keep-outside"), 0o644); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "config"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(secret, filepath.Join(dir, "config", "X.toml")); err != nil {
			t.Fatal(err)
		}
		if got := resolveCaseTarget(dir, "config/x.toml"); got != "config/x.toml" {
			t.Fatalf("末段为异大小写符号链接时不应折算到 X.toml：got %q", got)
		}
		if runtime.GOOS == "linux" {
			if err := newOverrideSink(dir).write("config/x.toml", strings.NewReader("override")); err != nil {
				t.Fatal(err)
			}
			if got := mustRead(t, secret); got != "keep-outside" {
				t.Fatalf("绝不能顺着末段异大小写符号链接覆写外部文件：%q", got)
			}
			if got := mustRead(t, filepath.Join(dir, "config", "x.toml")); got != "override" {
				t.Fatalf("应写入实例内独立文件 config/x.toml：%q", got)
			}
		}
	})

	t.Run("leaf_dangling_case_symlink", func(t *testing.T) {
		outside := t.TempDir()
		missing := filepath.Join(outside, "should-not-create.toml")
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "config"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(missing, filepath.Join(dir, "config", "Dangling.toml")); err != nil {
			t.Fatal(err)
		}
		if got := resolveCaseTarget(dir, "config/dangling.toml"); got != "config/dangling.toml" {
			t.Fatalf("末段为悬空异大小写符号链接时不应折算到 Dangling.toml：got %q", got)
		}
		if runtime.GOOS == "linux" {
			if err := newOverrideSink(dir).write("config/dangling.toml", strings.NewReader("local")); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(missing); !os.IsNotExist(err) {
				t.Fatalf("绝不能顺着悬空符号链接在外部目录建文件：%v", err)
			}
			if got := mustRead(t, filepath.Join(dir, "config", "dangling.toml")); got != "local" {
				t.Fatalf("应写入实例内文件 config/dangling.toml：%q", got)
			}
		}
	})

	t.Run("root_itself_is_symlink", func(t *testing.T) {
		outside := t.TempDir()
		writeTree(t, outside, map[string]string{"Config/X.toml": "outside"})
		linkRoot := filepath.Join(t.TempDir(), "root-link")
		if err := os.Symlink(outside, linkRoot); err != nil {
			t.Fatal(err)
		}
		if got := resolveCaseTarget(linkRoot, "config/x.toml"); got != "config/x.toml" {
			t.Fatalf("根目录为符号链接时不应沿外部目录折算大小写：got %q", got)
		}
		if got := resolveCaseTarget(linkRoot+"/", "config/x.toml"); got != "config/x.toml" {
			t.Fatalf("根目录带尾斜杠为符号链接时不应沿外部目录折算大小写：got %q", got)
		}
	})

	if runtime.GOOS == "linux" {
		t.Run("skips_symlink_and_matches_real_sibling", func(t *testing.T) {
			outside := t.TempDir()
			secret := filepath.Join(outside, "secret.toml")
			if err := os.WriteFile(secret, []byte("keep-outside"), 0o644); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if err := os.Symlink(outside, filepath.Join(dir, "Config")); err != nil {
				t.Fatal(err)
			}
			writeTree(t, dir, map[string]string{"cOnfig/x.TOML": "old"})
			if err := os.Symlink(secret, filepath.Join(dir, "cOnfig", "X.toml")); err != nil {
				t.Fatal(err)
			}

			sink := newOverrideSink(dir)
			if err := sink.write("config/a.toml", strings.NewReader("new-a")); err != nil {
				t.Fatal(err)
			}
			if err := sink.write("config/x.toml", strings.NewReader("new-x")); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(filepath.Join(outside, "a.toml")); !os.IsNotExist(err) {
				t.Fatalf("存在同名真实目录时绝不能拐进符号链接 Config：%v", err)
			}
			if got := mustRead(t, filepath.Join(dir, "cOnfig", "a.toml")); got != "new-a" {
				t.Fatalf("应跳过符号链接 Config 落进真实目录 cOnfig：%q", got)
			}
			if got := mustRead(t, secret); got != "keep-outside" {
				t.Fatalf("存在同名真实文件时绝不能拐进符号链接 X.toml：%q", got)
			}
			if got := mustRead(t, filepath.Join(dir, "cOnfig", "x.TOML")); got != "new-x" {
				t.Fatalf("应跳过符号链接 X.toml 覆写真实文件 cOnfig/x.TOML：%q", got)
			}
		})
	}
}
