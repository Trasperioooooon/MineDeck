package inst

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"minedeck/internal/dl"
	"minedeck/internal/dl/dltest"
	"minedeck/internal/java"
	"minedeck/internal/launch"
	"minedeck/internal/mcsrc"
)

func proxyFillJar(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.CreateHeader(&zip.FileHeader{Name: "pad", Method: zip.Store}) // 不压缩：核心太小会被当成没下全
	if err == nil {
		_, err = w.Write(bytes.Repeat([]byte("V"), 256*1024))
	}
	if err = errors.Join(err, zw.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// stubProxyFill 让 Fill v3 有一个 ver 版本的代理端 project（构建 59），写着要 Java need（0 = 查不到这个版本要什么）；
// 别的地址一律不通，Java 的下载源也是。返回问过哪些地址。
func stubProxyFill(t *testing.T, project, ver string, need int) func() []string {
	t.Helper()
	jar := proxyFillJar(t)
	sum := sha256.Sum256(jar)
	root := "https://fill.papermc.io/v3/projects/" + project + "/versions/" + ver
	build := fmt.Sprintf(`{"id":59,"channel":"BETA","downloads":{"server:default":{"name":"%s.jar","url":"https://fill-data.example/%s.jar","size":%d,"checksums":{"sha256":%q}}}}`,
		project, project, len(jar), hex.EncodeToString(sum[:]))
	replies := map[string][]byte{
		root + "/builds/latest":                         []byte(build),
		root + "/builds":                                []byte("[" + build + "]"),
		"https://fill-data.example/" + project + ".jar": jar,
	}
	if need > 0 {
		replies[root] = fmt.Appendf(nil, `{"version":{"id":%q,"java":{"version":{"minimum":%d}}},"builds":[59]}`, ver, need)
	}
	var mu sync.Mutex
	var asked []string
	old := dl.Client.Transport
	t.Cleanup(func() { dl.Client.Transport = old })
	dl.Client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		asked = append(asked, r.URL.String())
		mu.Unlock()
		b, ok := replies[r.URL.String()]
		if !ok {
			return nil, fmt.Errorf("测试不应联网请求：%s", r.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(b))}, nil
	})
	return func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(asked) }
}

// putPortable 放一套装好的便携 Java（假的）：要用时直接用，不下载。
func putPortable(t *testing.T, major int) string {
	t.Helper()
	p := java.Exe(major)
	writeTree(t, filepath.Dir(p), map[string]string{filepath.Base(p): "java"})
	return p
}

// 新建、接管 Velocity 都按这个版本要的 Java 准备和登记：Fill 说了算，问不到时 4.0 起按 25；3.x 照旧 21。
func TestProxyUsesJavaItsVersionNeeds(t *testing.T) {
	for _, c := range []struct {
		ver        string
		need, want int
	}{
		{"4.3.2-SNAPSHOT", 25, 25},
		{"4.8.0", 0, 25},
		{"3.4.0", 17, 21},
	} {
		t.Run(c.ver, func(t *testing.T) {
			m, user := adoptEnv(t)
			for _, major := range []int{21, 25} { // 装好的便携 Java：直接用，不下载
				putPortable(t, major)
			}
			stubProxyFill(t, "velocity", c.ver, c.need)

			id, err := m.CreateAsync(CreateReq{Name: "新建的", Core: mcsrc.CoreVelocity, MC: c.ver})
			if err != nil {
				t.Fatal(err)
			}
			if sn := waitTask(t, m, id); sn.Err != "" {
				t.Fatalf("新建失败：%s\n%s", sn.Err, strings.Join(sn.Log, "\n"))
			}

			dir := filepath.Join(user, "proxy")
			writeTree(t, dir, map[string]string{"velocity.jar": "zip:" + manifestOf("com.velocitypowered.proxy.Velocity")})
			// 不用 adopt：它拿已经取消的 ctx 当「不联网」，问不到 PaperMC
			id, err = m.AdoptAsync(AdoptReq{Dir: dir, Name: "接管的", Core: mcsrc.CoreVelocity, MC: c.ver, LaunchTarget: "jar:velocity.jar"})
			if err != nil {
				t.Fatal(err)
			}
			if sn := waitTask(t, m, id); sn.Err != "" {
				t.Fatalf("接管失败：%s\n%s", sn.Err, strings.Join(sn.Log, "\n"))
			}

			for _, name := range []string{"新建的", "接管的"} {
				i, err := m.Get(name)
				if err != nil {
					t.Fatal(err)
				}
				if major, p := i.JavaSnapshot(); major != c.want || p != java.Exe(c.want) {
					t.Errorf("%s：Java %d %s，应为 %d", name, major, p, c.want)
				}
			}
		})
	}
}

// 没写构建号（空的、latest）时装的是当时最新的，要把实际装的那个记下来：不记的话以后重新安装核心会说「未记录该服务器的构建号」。
// 写了构建号的照写的记。走真的新建流水线，只替换网络上的回答。
func TestCreateRecordsActualBuild(t *testing.T) {
	for _, asked := range []string{"", "latest", "59"} {
		t.Run("构建="+asked, func(t *testing.T) {
			m, _ := adoptEnv(t)
			putPortable(t, 21)
			stubProxyFill(t, "velocity", "3.4.0", 17)
			id, err := m.CreateAsync(CreateReq{Name: "代理", Core: mcsrc.CoreVelocity, MC: "3.4.0", Build: asked})
			if err != nil {
				t.Fatal(err)
			}
			sn := waitTask(t, m, id)
			if sn.Err != "" {
				t.Fatalf("新建失败：%s\n%s", sn.Err, strings.Join(sn.Log, "\n"))
			}
			i, err := m.Get("代理")
			if err != nil {
				t.Fatal(err)
			}
			saved, err := readSettings(i.Dir)
			if err != nil {
				t.Fatal(err)
			}
			if s := i.SettingsSnapshot(); s.Build != "59" || saved.Build != "59" {
				t.Errorf("应记下实际装的构建 59：内存 %q，instance.json %q", s.Build, saved.Build)
			}
			if why := ReinstallBlock(saved); why != "" {
				t.Errorf("记下构建以后应能重新安装核心：%s", why)
			}
			if said := strings.Contains(strings.Join(sn.Log, "\n"), "没有指定构建，用最新的 59"); said != (asked != "59") {
				t.Errorf("任务日志该不该说「没有指定构建」：%q", sn.Log)
			}
		})
	}
}

// 重装代理端走真的安装流水线（只替换网络上的回答）：服务器现在用的 Java 够这个版本真的要求（PaperMC 写的最低版本）就原样留着，
// 不换、也不去准备别的；不够才换。MineDeck 自己的默认（Velocity 21、Waterfall 17）不是版本的要求，不能拿来比。
func TestReinstallProxyKeepsUsableJava(t *testing.T) {
	for _, c := range []struct {
		name      string
		core      mcsrc.Core
		ver       string
		need      int // PaperMC 写的最低版本，0 = 问不到
		have      int
		installed int // 本机有哪套便携 Java，0 = 都没有（要用就得下，下载源不通）
		want      int // 重装完配的大版本；和 have 一样 = 路径也应原样
		log       string
		path      string // 现有 Java 的路径，空 = 用户自己的一个、文件在、扫描结果里没有
		actual    int    // 那个路径上实际的大版本，0 = 同 have
	}{
		{"3.x 手选了较低的", mcsrc.CoreVelocity, "3.4.0-SNAPSHOT", 17, 17, 21, 17, "", "", 0},
		{"配着更高的、本机没有 25、下载源不通", mcsrc.CoreVelocity, "4.3.2-SNAPSHOT", 25, 26, 0, 26, "", "", 0},
		{"正好够的也不准备另一份", mcsrc.CoreVelocity, "3.5.1", 21, 21, 0, 21, "", "", 0},
		{"旧的 4.x 配着 21", mcsrc.CoreVelocity, "4.3.1", 25, 21, 25, 25, "需要 Java 25", "", 0},
		{"问不到时按版本号推", mcsrc.CoreVelocity, "4.9.0", 0, 21, 25, 25, "需要 Java 25", "", 0},
		{"3.x 配得比要求还低：说真的要求，换成默认的", mcsrc.CoreVelocity, "3.3.0-SNAPSHOT", 17, 11, 21, 21, "需要 Java 17", "", 0},
		{"Waterfall 不知道要求，不换", mcsrc.CoreWaterfall, "1.21", 8, 11, 17, 11, "", "", 0},
		{"原路径上升级过，记的还是 21、实际是 26", mcsrc.CoreVelocity, "4.3.2-SNAPSHOT", 25, 21, 25, 21, "", testJava26, 26},
		{"原路径上换成了更低的，记的是 25、实际是 17", mcsrc.CoreVelocity, "4.3.2-SNAPSHOT", 25, 25, 25, 25, "需要 Java 25", testJava17, 17},
	} {
		t.Run(c.name, func(t *testing.T) {
			dltest.FastRetry(t)
			adoptEnv(t) // 便携 Java 放在临时的 runtimes 里
			if c.installed > 0 {
				putPortable(t, c.installed)
			}
			asked := stubProxyFill(t, string(c.core), c.ver, c.need)
			actual := cmp.Or(c.actual, c.have)
			oldJava := c.path
			if oldJava == "" {
				oldJava = filepath.Join(t.TempDir(), "old", fakeJavaBin())
				writeTree(t, filepath.Dir(oldJava), map[string]string{filepath.Base(oldJava): "java"})
			}
			m, i := reinstallManager(t, Settings{Name: "代理", Core: c.core, MC: c.ver, Build: "59", XmxMB: 1024, XmsMB: 512,
				JavaMajor: c.have, JavaPath: oldJava, LaunchTarget: "jar:server.jar"}, map[string]string{"server.jar": "OLD"})
			dlgFrom, dlgTo := ReinstallJava(i.SettingsSnapshot()) // 确认框说的
			id, err := m.ReinstallCoreAsync(i.Name)
			if err != nil {
				t.Fatal(err)
			}
			snap := waitReinstall(t, m, id)
			log := strings.Join(snap.Log, "\n")
			if snap.Err != "" {
				t.Fatalf("应成功：%s\n%s", snap.Err, log)
			}
			wantPath := oldJava
			if c.log != "" {
				wantPath = java.Exe(c.want)
				if dlgFrom != actual || dlgTo != c.want {
					t.Errorf("确认框说从 %d 换成 %d，任务里是从 %d 换成 %d", dlgFrom, dlgTo, actual, c.want)
				}
			} else if dlgTo != 0 || !strings.Contains(log, fmt.Sprintf("继续使用这台服务器现在的 Java %d", actual)) {
				t.Errorf("不换时确认框不该提（说换成 %d），日志应写继续使用 Java %d：%s", dlgTo, actual, log)
			}
			if major, p := i.JavaSnapshot(); major != c.want || p != wantPath {
				t.Errorf("Java %d %s，应为 %d %s", major, p, c.want, wantPath)
			}
			if got := mustRead(t, filepath.Join(i.Dir, "instance.json")); !strings.Contains(got, fmt.Sprintf(`"javaMajor": %d`, c.want)) {
				t.Errorf("instance.json 应是 Java %d：%s", c.want, got)
			}
			if got := mustRead(t, filepath.Join(i.Dir, launch.ScriptName(runtime.GOOS))); !strings.Contains(got, wantPath) {
				t.Errorf("%s 应用 %s：%s", launch.ScriptName(runtime.GOOS), wantPath, got)
			}
			swapped := fmt.Sprintf("已从 Java %d 换成 Java %d", actual, c.want)
			if c.log == "" && strings.Contains(log, "换成") || c.log != "" && !(strings.Contains(log, c.log) && strings.Contains(log, swapped)) {
				t.Errorf("日志应含 %q（空 = 没换），换了的写 %q：%s", c.log, swapped, log)
			}
			for _, u := range asked() { // 只该问 PaperMC，不去找 Java
				if !strings.HasPrefix(u, "https://fill") {
					t.Errorf("不该去下载 Java：%s", u)
				}
			}
			if marks, _ := filepath.Glob(filepath.Join(filepath.Dir(java.Dir(25)), "*.incomplete")); len(marks) > 0 {
				t.Errorf("不该留下「没装完整」的记号：%v", marks)
			}
			if b, err := os.ReadFile(filepath.Join(i.Dir, "server.jar")); err != nil || len(b) < 256*1024 {
				t.Errorf("核心应换成新装的：%d 字节 %v", len(b), err)
			}
		})
	}
}

// 现有的 Java 够用、文件却没了：MineDeck 的便携 Java 照原来的大版本补回原来的位置，补不回来就算重装失败、原有核心不动；
// 用户自己的不替他换，日志说清找不到了、到哪里换。两种都不动服务器的设置。
func TestReinstallProxyJavaFileGone(t *testing.T) {
	portableGone := func(t *testing.T) string { return java.Exe(21) }
	for _, c := range []struct {
		name     string
		path     func(t *testing.T) string
		offline  bool // 便携 Java 下不下来
		refilled []int
		err, log string
	}{
		{"便携的没了，补回来", portableGone, false, []int{21}, "", "Java 就绪: "},
		{"便携的没装完整，补回来", func(t *testing.T) string {
			p := putPortable(t, 21)
			if err := os.WriteFile(java.Dir(21)+".incomplete", nil, 0o644); err != nil {
				t.Fatal(err)
			}
			return p
		}, false, []int{21}, "", "Java 就绪: "},
		{"便携的没了，下载源不通", portableGone, true, nil, "Java 21", "重新下载"},
		{"便携的还在，不重下", func(t *testing.T) string { return putPortable(t, 21) }, false, nil, "", "继续使用这台服务器现在的 Java 21"},
		{"用户自己的没了", func(t *testing.T) string { return filepath.Join(t.TempDir(), "jdk", fakeJavaBin()) }, false, nil, "", "找不到这台服务器使用的 Java 21"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dltest.FastRetry(t)
			adoptEnv(t)
			p := c.path(t)
			stubProxyFill(t, "velocity", "3.4.0-SNAPSHOT", 17)
			var refilled []int
			if !c.offline { // 真的去下要几份假的官方清单，这里只换掉「装好一套便携 Java」这一步
				old := ensurePortable
				t.Cleanup(func() { ensurePortable = old })
				ensurePortable = func(_ context.Context, major int, _ func(string, ...any), _ dl.Progress, onSwitch java.SwitchFunc) (string, error) {
					if onSwitch == nil {
						return "", errors.New("补 Java 时没有接上换线路的提示")
					}
					refilled = append(refilled, major)
					return putPortable(t, major), nil
				}
			}
			m, i := reinstallManager(t, Settings{Name: "代理", Core: mcsrc.CoreVelocity, MC: "3.4.0-SNAPSHOT", Build: "59", XmxMB: 1024, XmsMB: 512,
				JavaMajor: 21, JavaPath: p, LaunchTarget: "jar:server.jar"}, map[string]string{"server.jar": "OLD"})
			id, err := m.ReinstallCoreAsync(i.Name)
			if err != nil {
				t.Fatal(err)
			}
			snap := waitReinstall(t, m, id)
			log := strings.Join(snap.Log, "\n")
			if (c.err == "") != (snap.Err == "") || !strings.Contains(snap.Err, c.err) || !strings.Contains(log, c.log) {
				t.Errorf("结束时应是 %q、日志应含 %q：%q\n%s", c.err, c.log, snap.Err, log)
			}
			if !slices.Equal(refilled, c.refilled) {
				t.Errorf("补了 %v，应为 %v", refilled, c.refilled)
			}
			if major, got := i.JavaSnapshot(); major != 21 || got != p {
				t.Errorf("设置不该动：Java %d %s", major, got)
			}
			if core := mustRead(t, filepath.Join(i.Dir, "server.jar")); (core == "OLD") != (c.err != "") {
				t.Errorf("没装成才留着原来的核心：%d 字节", len(core))
			}
			if c.name == "用户自己的没了" && (strings.Contains(log, "继续使用") || !strings.Contains(log, p) || !strings.Contains(log, "设置 → 启动与内存")) {
				t.Errorf("应说清是哪个路径找不到了、到哪里换，不能写成继续使用：%s", log)
			}
		})
	}
}

// 换 Java 时写盘失败：instance.json 没存上的，内存里也放回原来的 Java；只是 run.bat 没写上的，Java 已经换好了，日志分别说清。
func TestRaiseProxyJavaWriteFails(t *testing.T) {
	for _, c := range []struct {
		name, block string // block 换成非空文件夹，写不进去
		want        int
		log         string
	}{
		{"instance.json 没存上", "instance.json", 21, "没能把 Java 21 换成 Java 25"},
		{"启动脚本没写上", launch.ScriptName(runtime.GOOS), 25, "已从 Java 21 换成 Java 25，在 MineDeck 中启动时生效；但没能更新 " + launch.ScriptName(runtime.GOOS)},
	} {
		t.Run(c.name, func(t *testing.T) {
			adoptEnv(t)
			staged := &Instance{Settings: Settings{JavaMajor: 25, JavaPath: putPortable(t, 25)}}
			oldJava := filepath.Join(t.TempDir(), fakeJavaBin())
			m, i := reinstallManager(t, Settings{Name: "代理", Core: mcsrc.CoreVelocity, MC: "4.3.2-SNAPSHOT", Build: "59",
				JavaMajor: 21, JavaPath: oldJava, LaunchTarget: "jar:server.jar"}, map[string]string{c.block + "/x": "占着"})
			tk, _ := m.Tasks.New("重装", ReinstallSteps)
			m.raiseProxyJava(tk, i, staged)
			if warnings := tk.Snapshot().Warnings; c.want == 25 && (len(warnings) != 1 || warnings[0].Kind != "launch-script") {
				t.Errorf("代理 Java 已保存应登记脚本警告：%+v", warnings)
			}
			wantPath := oldJava
			if c.want == 25 {
				wantPath = staged.JavaPath
			}
			if major, p := i.JavaSnapshot(); major != c.want || p != wantPath {
				t.Errorf("内存里是 Java %d %s，应为 %d %s", major, p, c.want, wantPath)
			}
			if log := strings.Join(tk.Snapshot().Log, "\n"); !strings.Contains(log, c.log) || strings.Contains(log, "点一次保存") || c.want == 21 && !strings.Contains(log, "设置 → 启动与内存") || c.want == 25 && !strings.Contains(log, "暂勿直接运行") {
				t.Errorf("日志应含 %q，并说到哪里补：%s", c.log, log)
			}
		})
	}
}

// 确认框、预览里说的「会连 Java 一起换」：不联网，拿版本真的要求比，不拿 MineDeck 的默认比。
func TestReinstallJava(t *testing.T) {
	for _, c := range []struct {
		core       mcsrc.Core
		ver        string
		have, want int
	}{
		{mcsrc.CoreVelocity, "4.7.0", 21, 25},
		{mcsrc.CoreVelocity, "4.7.0", 25, 0},
		{mcsrc.CoreVelocity, "4.7.0", 26, 0},
		{mcsrc.CoreVelocity, "3.4.9", 17, 0},
		{mcsrc.CoreVelocity, "3.4.9", 11, 21}, // 要 17，换的话用默认的 21
		{mcsrc.CoreVelocity, "认不出的版本", 8, 0},
		{mcsrc.CoreWaterfall, "1.21", 11, 0},
		{mcsrc.CorePaper, "1.21.4", 17, 0},
	} {
		from, to := ReinstallJava(Settings{Core: c.core, MC: c.ver, JavaMajor: c.have})
		if to != c.want || (to > 0 && from != c.have) || (to == 0 && from != 0) {
			t.Errorf("%s %s 配着 Java %d：从 %d 换成 %d，应换成 %d", c.core, c.ver, c.have, from, to, c.want)
		}
	}
}

// 等 PaperMC 回答时点了取消：直接按已取消结束，不接着走备用规则去准备 Java（会留下「没装完整」的记号）。
func TestCreateProxyCancelWhileAsking(t *testing.T) {
	dltest.FastRetry(t)
	m, _ := adoptEnv(t)
	asking := make(chan struct{}, 8)
	var mu sync.Mutex
	var others []string
	old := dl.Client.Transport
	t.Cleanup(func() { dl.Client.Transport = old })
	dl.Client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "fill.papermc.io" {
			mu.Lock()
			others = append(others, r.URL.String())
			mu.Unlock()
			return nil, fmt.Errorf("测试不应联网请求：%s", r.URL)
		}
		asking <- struct{}{}
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	id, err := m.CreateAsync(CreateReq{Name: "代理", Core: mcsrc.CoreVelocity, MC: "4.6.0"})
	if err != nil {
		t.Fatal(err)
	}
	<-asking
	if !m.Tasks.Cancel(id) {
		t.Fatal("应能取消")
	}
	snap := waitTask(t, m, id)
	if !snap.Cancelled {
		t.Errorf("应按已取消结束：%+v", snap)
	}
	if log := strings.Join(snap.Log, "\n"); strings.Contains(log, "需要 Java") || strings.Contains(log, "使用 Java") {
		t.Errorf("取消了就不该接着选 Java：%s", log)
	}
	mu.Lock()
	defer mu.Unlock()
	if _, err := os.Stat(java.Dir(25) + ".incomplete"); err == nil || len(others) > 0 {
		t.Errorf("不该去准备 Java：记号 %v，请求 %v", err == nil, others)
	}
}
