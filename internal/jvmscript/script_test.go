package jvmscript

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// 启动脚本里启动 Java 的那一行：cmd 的 ^ 续行、set 过的 %变量%、%~dp0、引号里的空格（A43）。
func TestScriptJavaOptionsBat(t *testing.T) {
	src := "@echo off\r\n" +
		"rem java -XX:+ThisIsAComment -jar server.jar\r\n" +
		"set MEM=-Xmx6G -Xms2G\r\n" +
		"set \"GC=-XX:+UseG1GC -XX:MaxGCPauseMillis=200\"\r\n" +
		"\"%~dp0jre\\bin\\java.exe\" %MEM% %GC% ^\r\n" +
		"  \"-Dmotd=hello world\" -Dfile.encoding=UTF-8 %JAVA_OPTS% ^\r\n" +
		"  -jar \"%~dp0server.jar\" nogui %*\r\n" +
		"pause\r\n"
	opts, err := JavaOptions([]byte(src), true, "jar:server.jar")
	want := []string{"-Xmx6G", "-Xms2G", "-XX:+UseG1GC", "-XX:MaxGCPauseMillis=200", "-Dmotd=hello world", "-Dfile.encoding=UTF-8", "%JAVA_OPTS%"}
	if err != nil || !slices.Equal(opts, want) {
		t.Fatalf("认出的参数：%q %v，应为 %q", opts, err, want)
	}
}

// sh 的 \ 续行、赋值过的 $变量 和 ${变量}、单双引号、exec（A43）。
func TestScriptJavaOptionsSh(t *testing.T) {
	src := "#!/bin/sh\n" +
		"# java -XX:+Commented -jar server.jar\n" +
		"MEM=\"-Xmx4G\"\n" +
		"export FLAGS='-XX:+UseZGC -Dlog.dir=logs'\n" +
		"cd \"$(dirname \"$0\")\"\n" +
		"exec java $MEM ${FLAGS} \\\n" +
		"  '-Dname=a b' -Dpath=\"c d\" $UNKNOWN \\\n" +
		"  -jar ./server.jar --nogui \"$@\"\n"
	opts, err := JavaOptions([]byte(src), false, "jar:server.jar")
	want := []string{"-Xmx4G", "-XX:+UseZGC", "-Dlog.dir=logs", "-Dname=a b", "-Dpath=c d", "$UNKNOWN"}
	if err != nil || !slices.Equal(opts, want) {
		t.Fatalf("认出的参数：%q %v，应为 %q", opts, err, want)
	}
}

// 好几行都在启动 Java 时用点名启动文件的那一行；没有启动 Java 的那一行就认不出（A43）。
func TestScriptJavaOptionsPicksLaunchLine(t *testing.T) {
	src := "java -Xmx1G -jar forge-installer.jar --installServer\r\n" +
		"java @user_jvm_args.txt @libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt %*\r\n"
	opts, err := JavaOptions([]byte(src), true, "args:libraries/net/minecraftforge/forge/1.20.1-47.3.0/win_args.txt")
	if err != nil || !slices.Equal(opts, []string{"@user_jvm_args.txt"}) {
		t.Fatalf("应挑启动服务端的那一行：%q %v", opts, err)
	}
	if opts, err := JavaOptions([]byte(src), true, "jar:server.jar"); err != nil || !slices.Equal(opts, []string{"-Xmx1G"}) {
		t.Fatalf("没有点名启动文件的就用第一行：%q %v", opts, err)
	}
	for _, src := range []string{"@echo off\r\necho 先运行安装器\r\npause\r\n", "", "javac Foo.java\n"} {
		if opts, err := JavaOptions([]byte(src), true, "jar:server.jar"); !errors.Is(err, ErrNoJavaLine) {
			t.Fatalf("没有启动 Java 的那一行，不该认出东西：%q %v", opts, err)
		}
	}
}

// 后面跟一个值的选项（--add-opens X、-cp X）连值算一项，不吞掉后面的 JVM 参数；用 start、if、& 起的 java 认不出（A43）。
func TestScriptJavaOptionsPairsAndUnrecognized(t *testing.T) {
	for src, want := range map[string][]string{
		"java --add-opens java.base/java.lang=ALL-UNNAMED -XX:+UseG1GC -Dfoo=1 -jar server.jar nogui\r\n": {"--add-opens java.base/java.lang=ALL-UNNAMED", "-XX:+UseG1GC", "-Dfoo=1"},
		"java -cp libs/* -XX:+UseG1GC -Dfoo=1 net.minecraft.server.Main nogui\r\n":                        {"-cp libs/*", "-XX:+UseG1GC", "-Dfoo=1"},
		"java -Xss2M --add-exports a/b=c -m my.module/Main\r\n":                                           {"-Xss2M", "--add-exports a/b=c"},
	} {
		if opts, err := JavaOptions([]byte(src), true, "jar:server.jar"); err != nil || !slices.Equal(opts, want) {
			t.Errorf("%q：认出 %q %v，应为 %q", src, opts, err, want)
		}
	}
	for _, src := range []string{
		"start \"Server\" java -XX:+UseG1GC -jar server.jar\r\n",
		"if exist server.jar java -XX:+UseG1GC -jar server.jar\r\n",
		"cd /d %~dp0 & java -XX:+UseG1GC -jar server.jar & pause\r\n",
	} {
		if opts, err := JavaOptions([]byte(src), true, "jar:server.jar"); !errors.Is(err, ErrNoJavaLine) {
			t.Errorf("%q 应认不出：%q %v", src, opts, err)
		}
	}
}

// 变量每行翻一倍（set A=%A%%A%）：变量的值、展开以后的一行超过上限就整份按认不出办，很快返回（A43）。
func TestScriptJavaOptionsVarBlowup(t *testing.T) {
	var bat, sh strings.Builder
	bat.WriteString("set A=-Dx=0123456789abcdef\r\n")
	sh.WriteString("A=-Dx=0123456789abcdef\n")
	for i := 0; i < 30; i++ {
		bat.WriteString("set A=%A%%A%\r\n")
		sh.WriteString("A=$A$A\n")
	}
	bat.WriteString("java %A% -jar server.jar\r\n")
	sh.WriteString("java $A -jar server.jar\n")
	long := "java " + strings.Repeat("-XX:+UseG1GC ", 3000) + "-jar server.jar\r\n" // 一行本身就超过上限
	for name, c := range map[string]struct {
		src string
		bat bool
	}{"bat 翻倍": {bat.String(), true}, "sh 翻倍": {sh.String(), false}, "一行太长": {long, true}} {
		start := time.Now()
		opts, err := JavaOptions([]byte(c.src), c.bat, "jar:server.jar")
		if !errors.Is(err, ErrScriptTooLong) || opts != nil {
			t.Errorf("%s：应按认不出办：%d 个参数 %v", name, len(opts), err)
		}
		if took := time.Since(start); took > time.Second {
			t.Errorf("%s：用了 %v", name, took)
		}
	}
	// 不到上限的照常展开
	ok := "set A=-XX:+UseG1GC\r\nset A=%A% %A%\r\njava %A% -jar server.jar\r\n"
	if opts, err := JavaOptions([]byte(ok), true, "jar:server.jar"); err != nil || !slices.Equal(opts, []string{"-XX:+UseG1GC", "-XX:+UseG1GC"}) {
		t.Fatalf("没超上限的照常认：%q %v", opts, err)
	}
}

// allocDuring fn 期间一共申请了多少字节内存（runtime.MemStats.TotalAlloc 的差）。
func allocDuring(fn func()) uint64 {
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	fn()
	runtime.ReadMemStats(&b)
	return b.TotalAlloc - a.TotalAlloc
}

// 单个变量、单行都没超上限，整份加起来很大（A43）：一个一万六千字的变量在一千行启动 Java 的命令里各用两次（脚本才 29 KB），
// 或者两千个变量各存两份它。都要在整份的上限那里停下、按认不出办，一路申请的内存有上限：一千行那份现在四十几 MB
// （停下之前展开的三十来行拆成参数），以前要申请一个多 GB；两千个变量那份现在两三 MB，以前一百多 MB。
func TestScriptJavaOptionsExpandBudget(t *testing.T) {
	half := strings.Repeat("a ", 8190) // 拆开是八千多个参数
	var bat, sh, vars strings.Builder
	bat.WriteString("set A=" + half + "\r\n")
	sh.WriteString("A=\"" + half + "\"\n")
	for i := 0; i < 1000; i++ {
		bat.WriteString("java %A%%A%\r\n")
		sh.WriteString("java $A$A\n")
	}
	vars.WriteString("set A=" + strings.Repeat("a", 16380) + "\r\n")
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&vars, "set V%d=%%A%%%%A%%\r\n", i)
	}
	vars.WriteString("java -XX:+UseG1GC -jar server.jar\r\n")
	for name, c := range map[string]struct {
		src   string
		bat   bool
		limit uint64
	}{
		"bat 一千行": {bat.String(), true, 128 << 20},
		"sh 一千行":  {sh.String(), false, 128 << 20},
		"两千个变量":   {vars.String(), true, 32 << 20},
	} {
		var opts []string
		var err error
		got := allocDuring(func() { opts, err = JavaOptions([]byte(c.src), c.bat, "jar:server.jar") })
		if !errors.Is(err, ErrScriptTooLong) || opts != nil {
			t.Errorf("%s：整份展开超了上限，应按认不出办：%d 个参数 %v", name, len(opts), err)
		}
		if got > c.limit {
			t.Errorf("%s：申请了 %d MB 内存，应在 %d MB 以内：展开到整份的上限就该停下", name, got>>20, c.limit>>20)
		}
	}
}

// 一行里把一个将近 32 KB 的变量引用两万次：一边换一边量，超过一行的上限立刻停下，不先拼出几百 MB 再看（A43）。
func TestScriptJavaOptionsManyRefsStopEarly(t *testing.T) {
	a := strings.Repeat("a", MaxScriptLine-10)
	for name, c := range map[string]struct {
		src string
		bat bool
	}{
		"bat": {"set A=" + a + "\r\njava " + strings.Repeat("%A%", 20000) + " -jar server.jar\r\n", true},
		"sh":  {"A=" + a + "\njava " + strings.Repeat("$A ", 20000) + "-jar server.jar\n", false},
	} {
		var err error
		got := allocDuring(func() { _, err = JavaOptions([]byte(c.src), c.bat, "jar:server.jar") })
		if !errors.Is(err, ErrScriptTooLong) {
			t.Errorf("%s：应按认不出办：%v", name, err)
		}
		if got > 16<<20 {
			t.Errorf("%s：申请了 %d MB 内存，超过一行的上限就该停下", name, got>>20)
		}
	}
}
