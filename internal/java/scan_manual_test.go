package java

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"minedeck/internal/app"
)

// manualEnv 手动添加 Java 的用例共用的环境：扫描看的那几处（环境变量、常见安装目录）都换成空的临时文件夹，java -version 换成按路径
// 给版本（versions 里没有的当作运行不了：这台电脑上注册表里登记的真 Java 也走这一条，不进结果）。
type manualEnv struct {
	mu       sync.Mutex
	versions map[string]string
	onProbe  func(path string) // 每次探测时调，不拿锁
}

func newManualEnv(t *testing.T) *manualEnv {
	t.Helper()
	setupJavaTestEnv(t)
	if err := os.MkdirAll(app.CacheDir, 0o755); err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE", "APPDATA", "ProgramFiles", "ProgramFiles(x86)"} {
		t.Setenv(k, empty)
	}
	t.Setenv("JAVA_HOME", "")
	t.Setenv("PATH", "")
	e := &manualEnv{versions: map[string]string{}}
	old := runJavaVersion
	t.Cleanup(func() { runJavaVersion = old })
	runJavaVersion = func(_ context.Context, exe string) ([]byte, error) {
		e.mu.Lock()
		ver, ok := e.versions[exe]
		hook := e.onProbe
		e.mu.Unlock()
		if hook != nil {
			hook(exe)
		}
		if !ok {
			return nil, errors.New("运行不了")
		}
		return []byte(`openjdk version "` + ver + `"`), nil
	}
	return e
}

func (e *manualEnv) set(exe, ver string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if ver == "" {
		delete(e.versions, exe)
	} else {
		e.versions[exe] = ver
	}
}

// install 在 home 里放一个能跑的 Java，返回它的 java 程序。
func (e *manualEnv) install(t *testing.T, home, ver string) string {
	t.Helper()
	exe := homeExe(home)
	touch(t, exe)
	e.set(exe, ver)
	return exe
}

// restartJava 模拟程序重开：内存里的缓存没了，只剩磁盘上那份。
func restartJava() {
	scanMu.Lock()
	cached, loaded = nil, false
	scanMu.Unlock()
}

func findJava(list []ScannedJava, exe string) *ScannedJava {
	for i := range list {
		if list[i].Path == exe {
			return &list[i]
		}
	}
	return nil
}

// 手动添加的 Java 不在扫描看的那几处里：程序重开（启动时后台扫描一次）、重新扫描以后都还在列表里，磁盘上也在。
func TestManualJavaSurvivesRescan(t *testing.T) {
	e := newManualEnv(t)
	exe := e.install(t, filepath.Join(t.TempDir(), "my-jdk"), "21.0.4")
	if j, err := AddManual(filepath.Dir(filepath.Dir(exe))); err != nil || j.Path != exe || j.Major != 21 {
		t.Fatalf("添加安装文件夹应认出里面的 java：%+v %v", j, err)
	}
	for _, step := range []string{"重开后第一次扫描", "再重开一次"} {
		restartJava()
		if j := findJava(Scan(), exe); j == nil || j.Major != 21 {
			t.Fatalf("%s：扫描结果里应有手动添加的 %s：%+v", step, exe, j)
		}
		if findJava(Cached(), exe) == nil {
			t.Fatalf("%s：列表里应有手动添加的", step)
		}
	}
	// 同一个路径上换了版本：跟着更新
	e.set(exe, "25.0.1")
	if j := findJava(Scan(), exe); j == nil || j.Major != 25 || j.Version != "25.0.1" {
		t.Errorf("原路径上升级过，应按现在的版本记：%+v", j)
	}
	// 这次没探测出来（机器忙时超时）：留着，版本照原来记的
	e.set(exe, "")
	if j := findJava(Scan(), exe); j == nil || j.Major != 25 {
		t.Errorf("文件还在，只是这次没探测出来，不该剔掉：%+v", j)
	}
	// 文件没了：剔掉，磁盘上的缓存里也没有了
	if err := os.Remove(exe); err != nil {
		t.Fatal(err)
	}
	if j := findJava(Scan(), exe); j != nil {
		t.Errorf("文件已经不在了，应剔掉：%+v", j)
	}
	restartJava()
	if j := findJava(Cached(), exe); j != nil {
		t.Errorf("磁盘上的缓存里也不该留着：%+v", j)
	}
}

// 扫描要好几秒，正扫着的时候手动添加的那个也得留下（程序刚打开、后台扫描还没完就去添加）。
func TestManualJavaAddedDuringScanIsKept(t *testing.T) {
	e := newManualEnv(t)
	first := e.install(t, filepath.Join(t.TempDir(), "first"), "17.0.1")
	second := e.install(t, filepath.Join(t.TempDir(), "second"), "21.0.4")
	if _, err := AddManual(first); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	e.mu.Lock()
	e.onProbe = func(exe string) {
		if exe == first {
			once.Do(func() {
				if _, err := AddManual(second); err != nil {
					t.Errorf("扫描途中添加：%v", err)
				}
			})
		}
	}
	e.mu.Unlock()
	list := Scan()
	if findJava(list, first) == nil || findJava(list, second) == nil || findJava(Cached(), second) == nil {
		t.Errorf("扫描途中添加的也应留下：%+v", list)
	}
}

// 扫描自己找得到的：手动添加过一次就一直留着；没手动添加过的，扫描找不到了就去掉，和以前一样。
func TestScannedJavaKeptOnlyWhenAdded(t *testing.T) {
	e := newManualEnv(t)
	added := e.install(t, filepath.Join(t.TempDir(), "added"), "17.0.1")
	plain := e.install(t, filepath.Join(t.TempDir(), "plain"), "21.0.4")
	t.Setenv("PATH", filepath.Dir(added)+string(os.PathListSeparator)+filepath.Dir(plain))
	if list := Scan(); findJava(list, added) == nil || findJava(list, plain) == nil {
		t.Fatalf("PATH 里的两个都应扫到：%+v", list)
	}
	if _, err := AddManual(added); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, j := range Scan() { // PATH 里还有它：只列一份，记号留着
		if j.Path == added {
			n++
		}
	}
	if n != 1 {
		t.Errorf("手动添加过、扫描也找得到的只该列一份：%d", n)
	}
	t.Setenv("PATH", "")
	list := Scan()
	if findJava(list, added) == nil {
		t.Error("手动添加过的，从 PATH 里去掉以后应还在")
	}
	if findJava(list, plain) != nil {
		t.Error("没手动添加过的，扫描找不到了就该去掉")
	}
}

// MineDeck 自己的便携 Java 不记成手动添加的：它由 MineDeck 装和卸，另有一栏列着。
func TestPortableJavaNotRecordedAsManual(t *testing.T) {
	e := newManualEnv(t)
	exe := e.install(t, Dir(21), "21.0.4")
	if j, err := AddManual(exe); err != nil || j.Manual {
		t.Fatalf("便携 Java 不该记成手动添加的：%+v %v", j, err)
	}
	if j := findJava(Scan(), exe); j != nil {
		t.Errorf("重新扫描以后不该混在本机 Java 里：%+v", j)
	}
}

// 以前版本留下的缓存（没有 manual 这一项）照样读得出来；存盘是原子替换，不留临时文件。
func TestJavaCacheFileFormat(t *testing.T) {
	e := newManualEnv(t)
	if err := os.WriteFile(cacheFile(), []byte(`[{"path":"old-java","major":17,"version":"17.0.1"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if j := findJava(Cached(), "old-java"); j == nil || j.Major != 17 || j.Manual {
		t.Fatalf("旧缓存应照常读出来：%+v", j)
	}
	exe := e.install(t, filepath.Join(t.TempDir(), "jdk"), "21.0.4")
	if _, err := AddManual(exe); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(cacheFile())
	if err != nil {
		t.Fatal(err)
	}
	var onDisk []ScannedJava
	if err := json.Unmarshal(b, &onDisk); err != nil || len(onDisk) != 2 {
		t.Fatalf("存盘的缓存：%v %s", err, b)
	}
	if ents, _ := os.ReadDir(app.CacheDir); len(ents) != 1 {
		t.Errorf("缓存文件夹里不该留下临时文件：%v", ents)
	}
}
