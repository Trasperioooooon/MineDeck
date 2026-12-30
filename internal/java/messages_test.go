package java

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"

	"minedeck/internal/errhint"
	"minedeck/internal/msg"
	"minedeck/internal/tasks"
)

// chineseArgs 列出消息参数里直接写着中文的字符串。它们不经词包，外语界面会原样显示。
func chineseArgs(m *msg.Message) []string {
	var found []string
	if m == nil {
		return found
	}
	for _, v := range m.Args {
		switch v := v.(type) {
		case *msg.Message:
			found = append(found, chineseArgs(v)...)
		case string:
			if strings.ContainsFunc(v, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
				found = append(found, v)
			}
		}
	}
	return found
}

// 两个来源都没成时，每条原因都带着自己的消息，外语界面不会夹着整段中文；文字和错误链与 errors.Join 相同。
func TestJoinedFailureMessages(t *testing.T) {
	cause := errors.New("connection refused")
	a := msg.Errorf("runtime.adoptiumFailed", msg.Args{"error": msg.Cause(cause)}, "Adoptium: %w", cause)
	b := msg.Errorf("runtime.mojangFailed", msg.Args{"error": "timeout"}, "Mojang 运行时: %s", "timeout")
	err := joinFailures(a, b)
	if err.Error() != errors.Join(a, b).Error() || !errors.Is(err, cause) {
		t.Fatal(err)
	}
	wire, _ := json.Marshal(msg.FromError(err))
	want := `{"id":"runtime.failures","args":{"first":{"id":"runtime.adoptiumFailed","args":{"error":"connection refused"}},"rest":{"id":"runtime.mojangFailed","args":{"error":"timeout"}}}}`
	if string(wire) != want {
		t.Fatalf("%s", wire)
	}
	if joinFailures(nil, nil) != nil || joinFailures(nil, a) != a {
		t.Fatal("没有或只有一条时不必组合")
	}
}

func TestRuntimeFailureMessages(t *testing.T) {
	runtimesIn(t)
	touch(t, Exe(21))
	touch(t, filepath.Join(incompleteMark(21), "keep"))
	_, err := finalize(21)
	var pe *os.PathError
	if !errors.As(err, &pe) || IsInstalled(21) {
		t.Fatal(err)
	}
	hint := errhint.FromError(err)
	m := msg.Hint(err, hint)
	if m == nil || m.ID != "runtime.markerHint" || !strings.Contains(m.Text, "重新安装") || !strings.Contains(err.Error(), "重新安装") || hint != m.Text {
		t.Fatal(hint, m)
	}
	tk, _ := tasks.NewManager().New("test", nil)
	tk.Fail(err)
	if tk.WebSnapshot().ErrHint != m.Text || tk.Snapshot().ErrHint != hint {
		t.Fatal("任务提示不符")
	}
	_, err = sanitizeTarPath("a/../b")
	if err == nil || err.Error() != "tar.gz 条目路径含上级目录段 ..，已拒绝: a/../b" || msg.FromError(err).ID != "runtime.tar.traversal" {
		t.Fatal(err)
	}
}

// 建服日志里说明用了哪个 Java 的两行要带消息。原文与原来的格式串相同。
func TestResolveLogMessages(t *testing.T) {
	setupJavaTestEnv(t)
	local := filepath.Join(t.TempDir(), "bin", exeName)
	touch(t, local)
	touch(t, Exe(21)) // 本机的用不了时改用这一份，不去下载
	scanMu.Lock()
	cached, loaded = []ScannedJava{{Path: local, Major: 21, Version: "21.0.5"}}, true
	scanMu.Unlock()
	oldRun := runJavaVersion
	t.Cleanup(func() { runJavaVersion = oldRun })

	for _, c := range []struct {
		out          string
		err          error
		use, id, log string
		args         msg.Args
	}{
		{`openjdk version "21.0.5" 2024-10-15`, nil, local, "runtime.local",
			"使用本机已安装的 Java 21（21.0.5）: " + local,
			msg.Args{"javaMajor": "21", "version": "21.0.5", "path": local}},
		{"", context.DeadlineExceeded, Exe(21), "runtime.localBroken",
			"本机已安装的 Java 21（" + local + "）无法正常启动（运行 java -version 超时（超过 5 秒未响应）），改用 MineDeck 下载的 Java",
			msg.Args{"javaMajor": "21", "path": local}},
	} {
		runJavaVersion = func(context.Context, string) ([]byte, error) { return []byte(c.out), c.err }
		tk, _ := tasks.NewManager().New("test", nil)
		exe, err := Resolve(t.Context(), 21, tk.Logf, nil, nil)
		if err != nil || exe != c.use {
			t.Fatalf("%s：%q %v", c.id, exe, err)
		}
		sn := tk.WebSnapshot()
		if !slices.Equal(sn.Log, []string{c.log}) || len(sn.LogMeta) != 1 || sn.LogMeta[0].Msg == nil || sn.LogMeta[0].Msg.ID != c.id {
			t.Fatalf("日志 %q，消息 %#v", sn.Log, sn.LogMeta)
		}
		m := sn.LogMeta[0].Msg
		for k, v := range c.args {
			if m.Args[k] != v {
				t.Errorf("%s：参数 %s 为 %v", c.id, k, m.Args[k])
			}
		}
		if bad := chineseArgs(m); len(bad) > 0 {
			t.Errorf("%s：参数里有不经词包的中文 %q", c.id, bad)
		}
	}
}
