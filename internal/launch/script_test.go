package launch

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// 参数怎么写进 run.bat：都加引号；% 写两个；自带的双引号写两个；挨着双引号的反斜杠、结尾的反斜杠写两个
// （java.exe 按 VC 运行库的规矩拆参数，反斜杠挨着双引号才算转义）；别处的反斜杠原样。
func TestBatQuoteArgForJava(t *testing.T) {
	for in, want := range map[string]string{
		`C:\My Server\`: `"C:\My Server\\"`,
		`C:\a\\`:        `"C:\a\\\\"`,
		`a\b`:           `"a\b"`,
		`say "hi"`:      `"say ""hi"""`,
		`a\"b`:          `"a\\""b"`,
		"%PATH%":        `"%%PATH%%"`,
		`a\%b`:          `"a\%%b"`,
		"a\nb":          `"a b"`,
		"":              `""`,
	} {
		if got := batQuoteArg(in); got != want {
			t.Errorf("batQuoteArg(%q) = %s，应为 %s", in, got, want)
		}
	}
}

func TestShQuoteArg(t *testing.T) {
	cases := map[string]string{
		"":                      `''`,
		"simple":                `'simple'`,
		"a'b":                   `'a'\''b'`,
		"'":                     `''\'''`,
		`say "hi"`:              `'say "hi"'`,
		`$(touch injected)`:     `'$(touch injected)'`,
		"`id`":                  "'`id`'",
		"$PATH/${IFS}":          `'$PATH/${IFS}'`,
		`a\b\c`:                 `'a\b\c'`,
		"*?[a-z]~":              `'*?[a-z]~'`,
		"x; echo pwn | cat > y": `'x; echo pwn | cat > y'`,
		"-leading-dash":         `'-leading-dash'`,
		"a\nb\rc\td\x00e":       `'a b c de'`,
		`!PATH!`:                `'!PATH!'`,
	}
	for in, want := range cases {
		if got := shQuoteArg(in); got != want {
			t.Errorf("shQuoteArg(%q) = %s，应为 %s", in, got, want)
		}
	}
}

func TestWriteRunShContentAndMarkers(t *testing.T) {
	dir := t.TempDir()
	argsRel := "libraries/net/neoforged/neoforge/21.1.265/unix_args.txt"
	argsFull := filepath.Join(dir, filepath.FromSlash(argsRel))
	if err := os.MkdirAll(filepath.Dir(argsFull), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(argsFull, []byte("-p libraries/a.jar\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	s := Spec{
		Name:     "demo\r\ntouch NAME_INJECTED\r\n# end",
		JavaPath: "/opt/jdk '21'/bin/java",
		XmxMB:    4096,
		XmsMB:    1024,
		Target:   "args:" + argsRel,
		ExtraJVM: []string{
			"-Dmsg=it's $(id) `uname` $PATH * ? [x] ~ ; & | > <",
			"-Dctrl=line1\r\nline2",
		},
		Dir: dir,
	}
	if err := WriteScript(s, "linux"); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "run.sh"))
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	if strings.Contains(script, "\r") {
		t.Fatalf("run.sh 不得包含 CR（\\r）：%q", script)
	}
	lines := strings.Split(strings.TrimSuffix(script, "\n"), "\n")
	if len(lines) != 4 || !strings.HasSuffix(script, "\n") {
		t.Fatalf("run.sh 应恰好 4 行纯 LF 脚本（实际 %d 行）：\n%q", len(lines), script)
	}
	if lines[0] != "#!/usr/bin/env sh" {
		t.Errorf("第 1 行不对：%q", lines[0])
	}
	if !strings.HasPrefix(lines[1], "# MineDeck 生成 — ") || strings.Contains(lines[1], "\n") {
		t.Errorf("第 2 行注释标记或控制字符清洗不对：%q", lines[1])
	}
	if lines[2] != `cd "$(dirname "$0")" || exit 1` {
		t.Errorf("第 3 行 cd 不对：%q", lines[2])
	}
	if !strings.HasPrefix(lines[3], "exec ") {
		t.Errorf("第 4 行应以 exec 开头：%q", lines[3])
	}

	userArgs, err := os.ReadFile(filepath.Join(dir, "user_jvm_args.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(userArgs) != "# MineDeck 生成\n-Xms1024M\n-Xmx4096M\n" {
		t.Errorf("args: 模式下应同步维护 user_jvm_args.txt，实际：\n%q", string(userArgs))
	}

	if runtime.GOOS != "windows" {
		st, err := os.Stat(filepath.Join(dir, "run.sh"))
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o755 {
			t.Errorf("run.sh 权限位应为 0755，实际 %#o", st.Mode().Perm())
		}
	}
}
