package main

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"strings"
	"testing"

	"minedeck/internal/app"
)

func TestWindowsMCPRejectsDataDir(t *testing.T) {
	if flag.Arg(0) == "-mcp" {
		// 子进程用 -- 后面的参数走真正的启动入口。
		os.Args = append([]string{os.Args[0]}, flag.Args()...)
		main()
		return
	}
	for _, tc := range []struct {
		args []string
		env  string
		want string
	}{
		{[]string{"-datadir", "data"}, "", "参数 -datadir"},
		{nil, "data", "环境变量 MINEDECK_DATA_DIR"},
	} {
		args := append([]string{"-test.run=^TestWindowsMCPRejectsDataDir$", "--", "-mcp"}, tc.args...)
		cmd := exec.CommandContext(t.Context(), os.Args[0], args...)
		cmd.Env = append(os.Environ(), app.EnvDataDir+"="+tc.env)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		exit, ok := err.(*exec.ExitError)
		if !ok || exit.ExitCode() != 1 || len(out) != 0 || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%s 应只向标准错误写出提示并以 1 退出，实际为 %v，标准输出 %q，标准错误 %q", tc.want, err, out, stderr.String())
		}
	}
}
