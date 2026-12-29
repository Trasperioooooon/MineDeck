package java

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
