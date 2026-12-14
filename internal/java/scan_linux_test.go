package java

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

var defaultAutoInstallOK bool

// Linux 仅在 amd64 / arm64 默认放开自动下载（见 autoInstallErr）；其他架构跑测试时也打开以验证平台无关的状态机逻辑。
func init() {
	defaultAutoInstallOK = autoInstallOK
	autoInstallOK = true
}

func TestLinuxJavaHelpers(t *testing.T) {
	if exeName != "java" {
		t.Fatalf("exeName = %q, want java", exeName)
	}
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"java", true},
		{"JAVA", false},
		{"java.exe", false},
		{"javaw", false},
		{"javac", false},
		{"", false},
	} {
		if got := IsExeName(tc.name); got != tc.want {
			t.Errorf("IsExeName(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}

	if got, want := homeExe("/usr/lib/jvm/java-21"), "/usr/lib/jvm/java-21/bin/java"; got != want {
		t.Fatalf("homeExe = %q, want %q", got, want)
	}

	dir := t.TempDir()
	realJava := filepath.Join(dir, "jdk-21", "bin", "java")
	if err := os.MkdirAll(filepath.Dir(realJava), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(realJava, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	linkJava := filepath.Join(dir, "current-java")
	if err := os.Symlink(realJava, linkJava); err != nil {
		t.Fatal(err)
	}
	if seenKey(linkJava) != seenKey(realJava) {
		t.Fatalf("符号链接和真实路径去重键应一致: link=%q real=%q", seenKey(linkJava), seenKey(realJava))
	}
	upperJava := filepath.Join(dir, "JDK-21", "bin", "java")
	if seenKey(upperJava) == seenKey(realJava) {
		t.Fatalf("Linux 路径去重键应区分大小写: %q vs %q", seenKey(upperJava), seenKey(realJava))
	}
}

func TestAutoInstallGateDefaultAndHint(t *testing.T) {
	wantDefault := runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64"
	if defaultAutoInstallOK != wantDefault {
		t.Fatalf("autoInstallOK 默认值 = %v, want %v (GOARCH=%s)", defaultAutoInstallOK, wantDefault, runtime.GOARCH)
	}
	if err := autoInstallErr(21); err != nil {
		t.Fatalf("开启闸门时 autoInstallErr 应返回 nil，实际: %v", err)
	}
	old := autoInstallOK
	t.Cleanup(func() { autoInstallOK = old })

	autoInstallOK = false
	err := autoInstallErr(21)
	if err == nil {
		t.Fatal("关闭闸门时 autoInstallErr 应报错")
	}
	msg := err.Error()
	for _, want := range []string{"Java 21", "apt", "dnf", "pacman", "重新扫描本机 Java"} {
		if !strings.Contains(msg, want) {
			t.Errorf("错误提示缺少 %q：%s", want, msg)
		}
	}
	if !strings.Contains(msg, "dnf install java-21-openjdk-headless") {
		t.Errorf("Java 21 的 dnf 包名不对：%s", msg)
	}
	if err := autoInstallErr(8); err == nil || !strings.Contains(err.Error(), "dnf install java-1.8.0-openjdk-headless") {
		t.Errorf("Java 8 的 dnf 包名不对：%v", err)
	}
}

func TestScanJavaGlobsSkipsBrokenSymlinksAndOrdersRealAfterLink(t *testing.T) {
	home := t.TempDir()
	sdkDir := filepath.Join(home, ".sdkman", "candidates", "java")
	realJDK := filepath.Join(sdkDir, "21.0.5-tem")
	if err := os.MkdirAll(filepath.Join(realJDK, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realJDK, "bin", "java"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	currentLink := filepath.Join(sdkDir, "current")
	if err := os.Symlink(realJDK, currentLink); err != nil {
		t.Fatal(err)
	}
	brokenLink := filepath.Join(sdkDir, "broken-jdk")
	if err := os.Symlink(filepath.Join(home, "nonexistent-jdk"), brokenLink); err != nil {
		t.Fatal(err)
	}
	mcDir := filepath.Join(home, ".minecraft", "runtime", "java-runtime-delta", "linux", "java-runtime-delta")
	if err := os.MkdirAll(filepath.Join(mcDir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mcDir, "bin", "java"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	var got []string
	globs := []string{
		filepath.Join(home, ".sdkman", "candidates", "java", "*"),
		filepath.Join(home, ".minecraft", "runtime", "*", "linux*", "*"),
	}
	scanJavaGlobs(globs, func(p string) {
		got = append(got, p)
	})

	if slices.Contains(got, brokenLink) {
		t.Fatalf("断掉的符号链接应被跳过：%v", got)
	}
	idxLink := slices.Index(got, currentLink)
	idxReal := slices.Index(got, realJDK)
	if idxLink < 0 || idxReal < 0 || idxLink > idxReal {
		t.Fatalf("同一目录内符号链接应排在真实目录前以便真实目录覆盖：%v", got)
	}
	if !slices.Contains(got, mcDir) {
		t.Fatalf("应包含官方启动器运行时目录 %q：%v", mcDir, got)
	}
}

func TestScanLinuxFindsFakeJavaAndSkipsBrokenExeSymlink(t *testing.T) {
	setupJavaTestEnv(t)

	root := t.TempDir()
	goodHome := filepath.Join(root, "good-jdk")
	goodExe := filepath.Join(goodHome, "bin", "java")
	if err := os.MkdirAll(filepath.Dir(goodExe), 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho 'openjdk version \"21.0.4\"' >&2\n"
	if err := os.WriteFile(goodExe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	// PATH 里放一个指向不存在目标的断掉 java 符号链接，不得导致扫描崩溃或错误收录
	brokenPathDir := filepath.Join(root, "broken-bin")
	if err := os.MkdirAll(brokenPathDir, 0o755); err != nil {
		t.Fatal(err)
	}
	brokenJava := filepath.Join(brokenPathDir, "java")
	if err := os.Symlink(filepath.Join(root, "missing-target"), brokenJava); err != nil {
		t.Fatal(err)
	}

	t.Setenv("JAVA_HOME", goodHome)
	t.Setenv("PATH", brokenPathDir)

	list := Scan()
	foundGood := false
	for _, j := range list {
		if j.Path == brokenJava {
			t.Fatalf("断掉的符号链接不应出现在扫描结果中: %+v", j)
		}
		if j.Path == goodExe && j.Major == 21 && j.Version == "21.0.4" {
			foundGood = true
		}
	}
	if !foundGood {
		t.Fatalf("Scan() 未扫到模拟的 JAVA_HOME (%s): %+v", goodExe, list)
	}
}
