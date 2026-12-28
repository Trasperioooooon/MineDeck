package launch

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// 控制台输出一律 UTF-8：Java 18 起 System.out 不跟 file.encoding、跟 stdout.encoding（没设时是系统编码，中文 Windows 上是 GBK，
// 「@小木 停」的 GBK 恰好是合法的 UTF-8，会被解成乱码）。三个参数都在内存参数之后、实例自己的 JVM 参数和启动目标之前，run.bat 里也有。
func TestLaunchArgsConsoleUTF8(t *testing.T) {
	dir := t.TempDir()
	s := Spec{Name: "t", Dir: dir, JavaPath: `C:\java\bin\java.exe`, XmxMB: 4096, XmsMB: 1024,
		Target: "args:libraries/net/neoforged/neoforge/21.1.265/win_args.txt", ExtraJVM: []string{"-XX:+UseG1GC"}}
	got := Args(s)
	want := []string{"-Xms1024M", "-Xmx4096M", "-Dfile.encoding=UTF-8", "-Dstdout.encoding=UTF-8", "-Dstderr.encoding=UTF-8", "-XX:-OmitStackTraceInFastThrow", "-XX:+UseG1GC",
		"@" + filepath.FromSlash("libraries/net/neoforged/neoforge/21.1.265/win_args.txt"), "nogui"}
	if !slices.Equal(got, want) {
		t.Fatalf("launchArgs = %q\nwant %q", got, want)
	}
	if err := WriteScript(s, "windows"); err != nil {
		t.Fatal(err)
	}
	bat, err := os.ReadFile(filepath.Join(dir, "run.bat"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range consoleUTF8 {
		if !strings.Contains(string(bat), batQuoteArg(f)) {
			t.Errorf("run.bat 里没有 %s：\n%s", f, bat)
		}
	}

	// 控制台编码手动选了 GBK：只留 file.encoding，输出还是系统编码，按 GBK 解才对得上
	s.ConsoleEncoding = "gbk"
	got = Args(s)
	want = []string{"-Xms1024M", "-Xmx4096M", "-Dfile.encoding=UTF-8", "-XX:-OmitStackTraceInFastThrow", "-XX:+UseG1GC",
		"@" + filepath.FromSlash("libraries/net/neoforged/neoforge/21.1.265/win_args.txt"), "nogui"}
	if !slices.Equal(got, want) {
		t.Fatalf("GBK 时 launchArgs = %q\nwant %q", got, want)
	}

	// 用户已显式配置 OmitStackTraceInFastThrow 时不重复追加
	s.ExtraJVM = []string{"-XX:+OmitStackTraceInFastThrow"}
	got = Args(s)
	if slices.Contains(got, "-XX:-OmitStackTraceInFastThrow") {
		t.Fatalf("用户已指定 OmitStackTraceInFastThrow 时不应覆盖/重复追加: %q", got)
	}
}
