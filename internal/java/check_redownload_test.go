package java

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/app"
	"minedeck/internal/dl"
)

func setupJavaTestEnv(t *testing.T) {
	t.Helper()
	oldBase, oldRT, oldCache := app.Base, app.RuntimesDir, app.CacheDir
	dir := t.TempDir()
	app.Base = dir
	app.RuntimesDir = filepath.Join(dir, "runtimes")
	app.CacheDir = filepath.Join(dir, "cache")
	checkMu.Lock()
	checkCache = map[string]CheckResult{}
	checkMu.Unlock()
	scanMu.Lock()
	cached, loaded = nil, false
	scanMu.Unlock()
	t.Cleanup(func() {
		app.Base, app.RuntimesDir, app.CacheDir = oldBase, oldRT, oldCache
		checkMu.Lock()
		checkCache = map[string]CheckResult{}
		checkMu.Unlock()
		scanMu.Lock()
		cached, loaded = nil, false
		scanMu.Unlock()
	})
}

func TestCheckKnownPortableAndFailureReasons(t *testing.T) {
	setupJavaTestEnv(t)
	exe17 := Exe(17)
	if err := os.MkdirAll(filepath.Dir(exe17), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe17, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 检查前 Installed() 不带 check 字段
	list := Installed()
	if len(list) != 1 || list[0].Check != nil {
		t.Fatalf("未检查前不应带 check：%+v", list)
	}

	// 非列表路径应被拒绝，不执行外部进程
	called := false
	oldRun := runJavaVersion
	t.Cleanup(func() { runJavaVersion = oldRun })
	runJavaVersion = func(_ context.Context, _ string) ([]byte, error) {
		called = true
		return []byte(`openjdk version "17.0.12"`), nil
	}
	if _, err := CheckKnown(context.Background(), filepath.Join(t.TempDir(), "bin", exeName)); !errors.Is(err, ErrUnknownJavaPath) || called {
		t.Fatalf("未知路径应拒绝且不执行进程：err=%v called=%v", err, called)
	}

	// 1. 缺 jvm.dll
	runJavaVersion = func(_ context.Context, _ string) ([]byte, error) {
		return []byte("Error: missing `server' JVM at `D:\\MineDeck\\runtimes\\java-17\\bin\\server\\jvm.dll'."), errors.New("exit status 1")
	}
	r, err := CheckKnown(context.Background(), exe17)
	if err != nil || r.OK || !strings.Contains(r.Reason, `bin\server\jvm.dll`) {
		t.Fatalf("缺 jvm.dll 检查结果不对：r=%+v err=%v", r, err)
	}
	if list := Installed(); len(list) != 1 || list[0].Check == nil || list[0].Check.OK {
		t.Fatalf("Installed() 应带上失败检查结果：%+v", list)
	}

	// 2. 报出版本与目录预期不一致
	runJavaVersion = func(_ context.Context, _ string) ([]byte, error) {
		return []byte(`openjdk version "21.0.4"`), nil
	}
	r, err = CheckKnown(context.Background(), exe17)
	if err != nil || r.OK || r.Major != 21 || !strings.Contains(r.Reason, "Java 21") {
		t.Fatalf("版本不匹配应不通过：r=%+v err=%v", r, err)
	}

	// 3. 正常通过
	runJavaVersion = func(_ context.Context, _ string) ([]byte, error) {
		return []byte(`openjdk version "17.0.12"`), nil
	}
	r, err = CheckKnown(context.Background(), exe17)
	if err != nil || !r.OK || r.Major != 17 || r.Reason != "" {
		t.Fatalf("正常检查应通过：r=%+v err=%v", r, err)
	}
	if list := Installed(); len(list) != 1 || list[0].Check == nil || !list[0].Check.OK {
		t.Fatalf("Installed() 应带上通过状态：%+v", list)
	}
}

func TestRedownloadPortableAtomicSwapAndRollback(t *testing.T) {
	setupJavaTestEnv(t)
	exe17 := Exe(17)
	if err := os.MkdirAll(filepath.Dir(exe17), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe17, []byte("old-broken"), 0o644); err != nil {
		t.Fatal(err)
	}

	oldFetch, oldRun := fetchRuntimeTo, runJavaVersion
	t.Cleanup(func() { fetchRuntimeTo, runJavaVersion = oldFetch, oldRun })

	// 1. 新下载的副本未通过检查时，不得动原有的 java-17 目录
	fetchRuntimeTo = func(_ context.Context, major int, dest string, _ func(string, ...any), _ dl.Progress, _ SwitchFunc) error {
		p := homeExe(dest)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		return os.WriteFile(p, []byte("new-bad"), 0o644)
	}
	runJavaVersion = func(_ context.Context, _ string) ([]byte, error) {
		return []byte("Error: could not find java.dll"), errors.New("exit status 1")
	}
	if err := RedownloadPortable(context.Background(), 17, nil, nil, func(string, ...any) {}, nil, nil); err == nil {
		t.Fatal("新副本检查不通过应报错")
	}
	if b, _ := os.ReadFile(exe17); string(b) != "old-broken" {
		t.Fatalf("检查不通过时原目录不应被改掉：%q", b)
	}

	// 2. 下载成功且检查通过，但 beforeSwap 拒绝（有服务器正在运行）时，原目录不动
	runJavaVersion = func(_ context.Context, _ string) ([]byte, error) {
		return []byte(`openjdk version "17.0.14"`), nil
	}
	errBusy := errors.New("服务器正在使用 Java 17 运行")
	if err := RedownloadPortable(context.Background(), 17, func(string) error { return errBusy }, nil, func(string, ...any) {}, nil, nil); !errors.Is(err, errBusy) {
		t.Fatalf("beforeSwap 拒绝应直接返回：%v", err)
	}
	if b, _ := os.ReadFile(exe17); string(b) != "old-broken" {
		t.Fatalf("beforeSwap 拒绝时原目录不应被换掉：%q", b)
	}

	// 3. 完整成功：同路径替换为新副本，并记录 check.ok=true
	fetchRuntimeTo = func(_ context.Context, major int, dest string, _ func(string, ...any), _ dl.Progress, _ SwitchFunc) error {
		p := homeExe(dest)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		return os.WriteFile(p, []byte("new-good"), 0o644)
	}
	checkStepCalled := false
	if err := RedownloadPortable(context.Background(), 17, func(string) error { return nil }, func() { checkStepCalled = true }, func(string, ...any) {}, nil, nil); err != nil {
		t.Fatalf("重新下载应成功：%v", err)
	}
	if !checkStepCalled {
		t.Fatal("未回调 onCheckStep")
	}
	if b, _ := os.ReadFile(exe17); string(b) != "new-good" {
		t.Fatalf("原路径应被替换为新内容：%q", b)
	}
	if list := Installed(); len(list) != 1 || list[0].Check == nil || !list[0].Check.OK {
		t.Fatalf("替换成功后 check 应为 ok=true：%+v", list)
	}
}

func TestCheckForStartTimeoutInconclusiveVsKnownBad(t *testing.T) {
	setupJavaTestEnv(t)
	exe17 := Exe(17)
	if err := os.MkdirAll(filepath.Dir(exe17), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe17, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}

	oldRun := runJavaVersion
	t.Cleanup(func() { runJavaVersion = oldRun })

	// 1. 超时：标为 TimedOut + Inconclusive，且不把这套 Java 记坏进缓存
	runJavaVersion = func(_ context.Context, _ string) ([]byte, error) {
		return nil, context.DeadlineExceeded
	}
	r := CheckForStart(context.Background(), exe17, 17)
	if r.OK || !r.TimedOut || !r.Inconclusive {
		t.Fatalf("超时应标记 TimedOut 和 Inconclusive：%+v", r)
	}
	if got := cachedCheck(exe17); got != nil {
		t.Fatalf("超时未得出结论不应写入失败缓存：%+v", got)
	}

	// 2. 缺 jvm.dll：认得出的坏，Inconclusive=false 并记入缓存
	runJavaVersion = func(_ context.Context, _ string) ([]byte, error) {
		return []byte("Error: missing `server' JVM at `D:\\MineDeck\\runtimes\\java-17\\bin\\server\\jvm.dll'."), errors.New("exit status 1")
	}
	r = CheckForStart(context.Background(), exe17, 17)
	if r.OK || r.TimedOut || r.Inconclusive {
		t.Fatalf("缺 jvm.dll 应为明确失败：%+v", r)
	}
	if got := cachedCheck(exe17); got == nil || got.OK {
		t.Fatalf("明确失败应写入缓存：%+v", got)
	}

	// 3. 退出码非零且有输出：认得出的坏
	clearCheck(exe17)
	runJavaVersion = func(_ context.Context, _ string) ([]byte, error) {
		return []byte("Error: Could not create the Java Virtual Machine."), errors.New("exit status 1")
	}
	r = CheckForStart(context.Background(), exe17, 17)
	if r.OK || r.Inconclusive {
		t.Fatalf("非零退出且有输出应为明确失败：%+v", r)
	}

	// 4. 便携版大版本对不上：认得出的坏
	clearCheck(exe17)
	runJavaVersion = func(_ context.Context, _ string) ([]byte, error) {
		return []byte(`openjdk version "21.0.4"`), nil
	}
	r = CheckForStart(context.Background(), exe17, 17)
	if r.OK || r.Inconclusive || r.Major != 21 {
		t.Fatalf("便携版大版本不匹配应为明确失败：%+v", r)
	}

	// 5. 退出非零但无输出：没得出结论，不写缓存
	clearCheck(exe17)
	runJavaVersion = func(_ context.Context, _ string) ([]byte, error) {
		return nil, errors.New("exit status 1")
	}
	r = CheckForStart(context.Background(), exe17, 17)
	if r.OK || r.TimedOut || !r.Inconclusive {
		t.Fatalf("无输出失败应标记 Inconclusive：%+v", r)
	}
	if got := cachedCheck(exe17); got != nil {
		t.Fatalf("无结论不应写入缓存：%+v", got)
	}
}
